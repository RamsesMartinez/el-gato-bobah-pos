package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// MenuPublisher es lo que una plataforma sabe hacer con el menú de su tienda (spec 123).
//
// Interfaz aparte de PlatformClient, como StoreStatusManager: hoy solo Uber la ofrece. El menú viaja
// crudo: solo el paquete de la plataforma conoce su forma, y así nada de lo que no se entiende se pierde.
type MenuPublisher interface {
	FetchMenu(ctx context.Context, store string) ([]byte, error)
	// PutMenu reemplaza el menú completo. ErrPlatformMenuRejected: no se aplicó;
	// ErrPlatformDidNotConfirm: no se sabe.
	PutMenu(ctx context.Context, store string, menu []byte) error
	SetItemOut(ctx context.Context, store, itemID string, out bool, now time.Time) error

	EditMenu(base, current []byte, edit domain.MenuEdit, now time.Time) ([]byte, []domain.MenuSkip, error)
	DiffMenus(before, after []byte) ([]domain.MenuDiff, error)
	DescribeMenu(menu []byte, now time.Time) ([]domain.PublishedItem, error)
	MenuFingerprint(menu []byte) (string, error)
	// SameMenu dice si lo publicado es lo que se envió, para resolver una subida sin respuesta.
	SameMenu(previous, sent, published []byte) (bool, error)
}

// MenuPublishers entrega el de la empresa del contexto; interfaz para probar sin credenciales cifradas.
type MenuPublishers interface {
	MenuPublisherFor(ctx context.Context, platform string) (MenuPublisher, error)
}

// MenuPublisherFor devuelve quien publica menús en esa plataforma, o ErrPlatformFeatureUnsupported.
func (s *PlatformCredentialsService) MenuPublisherFor(ctx context.Context, platform string) (MenuPublisher, error) {
	c, err := s.clientFor(ctx, platform)
	if err != nil {
		return nil, err
	}
	p, ok := c.(MenuPublisher)
	if !ok {
		return nil, fmt.Errorf("%w: el menú de %s no se maneja desde aquí", domain.ErrPlatformFeatureUnsupported, platform)
	}
	return p, nil
}

const (
	// menuUploadTimeout: pasado esto, una subida «en curso» es de un proceso que murió a la mitad.
	menuUploadTimeout = 5 * time.Minute
	// publishedMenuTTL: la pantalla vuelve a pedir la lista tras cada cambio por subir, y eso no debe
	// bajar el menú de la plataforma otra vez. La revisión nunca usa esta copia.
	publishedMenuTTL = 2 * time.Minute
	// maxMenuChanges acota lo que se guarda y lo que se arma en una subida.
	maxMenuChanges = 500
)

// PlatformMenuService prepara, revisa y sube el menú de una tienda a cargo del POS (spec 123).
type PlatformMenuService struct {
	store      *store.Store
	publishers MenuPublishers
	// reader relee el menú tras una subida: copia precios por tienda y avisa a las tabletas.
	reader *MenusDePlataformaService
	now    func() time.Time

	mu    sync.Mutex
	menus map[menuKey]cachedMenu
}

type menuKey struct{ company, connection int64 }

type cachedMenu struct {
	raw []byte
	at  time.Time
}

// NewPlatformMenuService arma el servicio; `now` nil es el reloj real.
func NewPlatformMenuService(st *store.Store, p MenuPublishers, reader *MenusDePlataformaService, now func() time.Time) *PlatformMenuService {
	if now == nil {
		now = time.Now
	}
	return &PlatformMenuService{store: st, publishers: p, reader: reader, now: now, menus: map[menuKey]cachedMenu{}}
}

func (s *PlatformMenuService) connection(ctx context.Context, id int64) (db.GetPlatformConnectionRow, error) {
	c, err := s.store.QC(ctx).GetPlatformConnection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, domain.ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("leer la conexión %d: %w", id, err)
	}
	return c, nil
}

// managed es el candado de toda escritura (FR-003): sin el POS a cargo no se llega a la plataforma.
func (s *PlatformMenuService) managed(ctx context.Context, id int64) (db.GetPlatformConnectionRow, MenuPublisher, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return c, nil, err
	}
	if !c.IsActive || c.MenuManager != domain.MenuManagerPOS {
		return c, nil, domain.ErrMenuNotManagedHere
	}
	p, err := s.publishers.MenuPublisherFor(ctx, c.PlatformName)
	return c, p, err
}

// --- Quién maneja el menú ---

// SetManager cambia quién maneja el menú de la tienda. Al volver a la plataforma se descartan los
// cambios por subir y lo que el POS agotó queda por reactivar.
func (s *PlatformMenuService) SetManager(ctx context.Context, id int64, manager string, actor int64) error {
	if manager != domain.MenuManagerPOS && manager != domain.MenuManagerPlatform {
		return fmt.Errorf("%w: responsable desconocido %q", domain.ErrValidation, manager)
	}
	c, err := s.connection(ctx, id)
	if err != nil {
		return err
	}
	if manager == domain.MenuManagerPOS {
		if !c.IsActive {
			return domain.ErrMenuNotManagedHere
		}
		if _, err := s.publishers.MenuPublisherFor(ctx, c.PlatformName); err != nil {
			return err
		}
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		locked, err := q.LockConnectionForMenu(ctx, id)
		if err != nil {
			return fmt.Errorf("tomar la tienda %d: %w", id, err)
		}
		if manager == domain.MenuManagerPOS && !locked.IsActive {
			return domain.ErrMenuNotManagedHere
		}
		if locked.MenuManager == manager {
			return nil
		}
		var discarded int64
		if manager == domain.MenuManagerPlatform {
			if err := s.noUploadRunning(ctx, q, id); err != nil {
				return err
			}
			if discarded, err = q.DiscardMenuChanges(ctx, id); err != nil {
				return fmt.Errorf("descartar los cambios: %w", err)
			}
			if err := q.ReleaseAvailability(ctx, id); err != nil {
				return fmt.Errorf("soltar lo agotado: %w", err)
			}
			if err := q.ForgetUnsentAvailability(ctx, id); err != nil {
				return fmt.Errorf("olvidar lo que no se agotó: %w", err)
			}
		}
		if err := q.SetMenuManager(ctx, db.SetMenuManagerParams{ID: id, MenuManager: manager}); err != nil {
			return fmt.Errorf("cambiar el responsable: %w", err)
		}
		return auditEntity(ctx, q, domain.AuditPlatformStoreMenuManagerChanged, "platform_connection", id, &locked.BranchID, &actor,
			map[string]any{"menuManager": locked.MenuManager},
			map[string]any{"store": locked.Label, "menuManager": manager, "discardedChanges": discarded})
	})
}

// noUploadRunning rechaza si hay una subida que todavía puede estar viajando.
func (s *PlatformMenuService) noUploadRunning(ctx context.Context, q *db.Queries, id int64) error {
	open, err := q.OpenMenuUploadState(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("subida abierta de %d: %w", id, err)
	}
	if s.running(open.Status, open.CreatedAt) {
		return domain.ErrMenuUploadInProgress
	}
	return nil
}

func (s *PlatformMenuService) running(status string, createdAt time.Time) bool {
	return status == domain.MenuUploadInProgress && s.now().Sub(createdAt) < menuUploadTimeout
}

// menuStillHeld dice si soltar la tienda dejaría platillos agotados sin quién los reactive. Lo usan
// desconectar y quitar la tienda.
func menuStillHeld(ctx context.Context, q *db.Queries, id int64, manager string) error {
	n, err := q.CountSentOut(ctx, id)
	if err != nil {
		return fmt.Errorf("contar lo agotado de %d: %w", id, err)
	}
	if manager == domain.MenuManagerPOS || n > 0 {
		return domain.ErrMenuStillManagedHere
	}
	return nil
}

// --- Lo publicado y los cambios por subir ---

// PublishedMenuView es la pantalla «Menú y precios» de una tienda a cargo del POS.
type PublishedMenuView struct {
	Manager string              `json:"manager"`
	ReadAt  time.Time           `json:"readAt"`
	Items   []PublishedMenuItem `json:"items"`
	Changes []MenuChangeView    `json:"changes"`
	// OpenUpload es la subida en curso o sin confirmar: mientras exista no se ofrece otra.
	OpenUpload *OpenUploadView `json:"openUpload"`
	// OutByPOS: cuántos platillos se reactivarían al regresar la tienda a la plataforma.
	OutByPOS int64 `json:"outByPos"`
}

// OpenUploadView es una subida que no ha terminado de resolverse.
type OpenUploadView struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// PublishedMenuItem es un renglón publicado. Out: "pos", "uber" o nada.
type PublishedMenuItem struct {
	ExternalID      string           `json:"externalId"`
	Kind            string           `json:"kind"`
	Name            string           `json:"name"`
	Category        string           `json:"category"`
	Price           decimal.Decimal  `json:"price"`
	LinkedProductID *int64           `json:"linkedProductId"`
	CounterPrice    *decimal.Decimal `json:"counterPrice"`
	Out             *string          `json:"out"`
}

// MenuChangeView es un cambio por subir.
type MenuChangeView struct {
	ID         int64            `json:"id"`
	Action     string           `json:"action"`
	ExternalID *string          `json:"externalId"`
	ProductID  *int64           `json:"productId"`
	Name       string           `json:"name"`
	Price      *decimal.Decimal `json:"price"`
}

// Published lista lo publicado con los cambios por subir.
func (s *PlatformMenuService) Published(ctx context.Context, id int64) (*PublishedMenuView, error) {
	c, pub, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	menu, err := s.publishedMenu(ctx, c, pub, false, false)
	if err != nil {
		return nil, err
	}
	items, err := pub.DescribeMenu(menu.raw, s.now())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	q := s.store.QC(ctx)
	view := &PublishedMenuView{Manager: c.MenuManager, ReadAt: menu.at, Items: make([]PublishedMenuItem, 0, len(items))}

	links, err := q.ListPublishedLinks(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("parejas de %d: %w", id, err)
	}
	products, err := q.ListActiveProductsForCompare(ctx)
	if err != nil {
		return nil, fmt.Errorf("precios de mostrador: %w", err)
	}
	options, err := q.ListActiveOptionsForCompare(ctx)
	if err != nil {
		return nil, fmt.Errorf("precios de extras: %w", err)
	}
	counter := map[domain.PriceTarget]decimal.Decimal{}
	for _, p := range products {
		counter[domain.PriceTarget{Kind: domain.LocalProducto, ID: p.ID}] = p.Price
	}
	for _, o := range options {
		counter[domain.PriceTarget{Kind: domain.LocalOpcion, ID: o.ID}] = o.PriceDelta
	}
	linked := map[string]db.ListPublishedLinksRow{}
	for _, l := range links {
		linked[l.ExternalID] = l
	}
	rows, err := q.ListAvailability(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("agotados de %d: %w", id, err)
	}
	ours := map[string]bool{}
	for _, r := range rows {
		ours[r.ExternalID] = r.SentOut
		if r.SentOut {
			view.OutByPOS++
		}
	}
	names := map[string]string{}
	for _, it := range items {
		names[it.ID] = it.Name
		row := PublishedMenuItem{ExternalID: it.ID, Kind: string(it.Kind), Name: it.Name, Category: it.Category, Price: domain.Pesos(it.PriceCents)}
		if l, ok := linked[it.ID]; ok {
			row.LinkedProductID = l.ProductID
			if p, ok := counter[linkPriceTarget(l)]; ok {
				row.CounterPrice = &p
			}
		}
		switch out := "pos"; {
		case ours[it.ID]:
			row.Out = &out
		case !it.Available && !it.OutByPOS:
			out = "uber"
			row.Out = &out
		}
		view.Items = append(view.Items, row)
	}

	changes, err := q.ListMenuChanges(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("cambios por subir de %d: %w", id, err)
	}
	if err := addGoneNames(ctx, q, id, changes, names); err != nil {
		return nil, err
	}
	view.Changes = make([]MenuChangeView, 0, len(changes))
	for _, ch := range changes {
		view.Changes = append(view.Changes, MenuChangeView{ID: ch.ID, Action: ch.Action, ExternalID: ch.ExternalID,
			ProductID: ch.ProductID, Name: changeName(ch, names), Price: ch.Price})
	}
	open, err := q.OpenMenuUploadState(ctx, id)
	if err == nil {
		view.OpenUpload = &OpenUploadView{ID: open.ID, Status: s.visibleStatus(open.Status, open.CreatedAt)}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("subida abierta de %d: %w", id, err)
	}
	return view, nil
}

// visibleStatus: una «en curso» de un proceso que murió no se sabe si llegó.
func (s *PlatformMenuService) visibleStatus(status string, createdAt time.Time) string {
	if status == domain.MenuUploadInProgress && !s.running(status, createdAt) {
		return domain.MenuUploadUnconfirmed
	}
	return status
}

func linkPriceTarget(l db.ListPublishedLinksRow) domain.PriceTarget {
	if l.ModifierOptionID != nil {
		return domain.PriceTarget{Kind: domain.LocalOpcion, ID: *l.ModifierOptionID}
	}
	return domain.PriceTarget{Kind: domain.LocalProducto, ID: *l.ProductID}
}

func changeName(ch db.ListMenuChangesRow, published map[string]string) string {
	if ch.ProductName != nil {
		return *ch.ProductName
	}
	if n := published[*ch.ExternalID]; n != "" {
		return n
	}
	return "Un platillo que ya no está"
}

// addGoneNames agrega el nombre que tenía lo que un cambio pide y ya no está publicado.
func addGoneNames(ctx context.Context, q *db.Queries, connection int64, changes []db.ListMenuChangesRow, names map[string]string) error {
	var gone []string
	for _, ch := range changes {
		if ch.ExternalID != nil && names[*ch.ExternalID] == "" {
			gone = append(gone, *ch.ExternalID)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	rows, err := q.LastPublishedNames(ctx, db.LastPublishedNamesParams{ConnectionID: connection, Ids: gone})
	if err != nil {
		return fmt.Errorf("nombres de lo que ya no está: %w", err)
	}
	for _, r := range rows {
		names[r.ExternalID] = r.Name
	}
	return nil
}

// publishedMenu trae el menú vigente. `fresh` se salta la copia. Un menú vacío en una tienda que ya tuvo
// platillos se toma por ilegible (la plataforma contesta 404 también cuando falla): subir encima borraría
// el de verdad sin haberlo guardado. Restaurar sí puede partir de vacío; es su caso de uso.
func (s *PlatformMenuService) publishedMenu(ctx context.Context, c db.GetPlatformConnectionRow, pub MenuPublisher, fresh, mayBeEmpty bool) (cachedMenu, error) {
	company, _ := store.CompanyFrom(ctx)
	key := menuKey{company, c.ID}
	s.mu.Lock()
	m, ok := s.menus[key]
	s.mu.Unlock()
	if ok && !fresh && s.now().Sub(m.at) < publishedMenuTTL {
		return m, nil
	}
	raw, err := pub.FetchMenu(ctx, c.ExternalStoreID)
	if err != nil {
		return cachedMenu{}, err
	}
	if !mayBeEmpty {
		items, err := pub.DescribeMenu(raw, s.now())
		if err != nil {
			return cachedMenu{}, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
		}
		if len(items) == 0 {
			had, err := s.store.QC(ctx).StoreHasPublishedDishes(ctx, c.ID)
			if err != nil {
				return cachedMenu{}, fmt.Errorf("menú anterior de %d: %w", c.ID, err)
			}
			if had {
				return cachedMenu{}, fmt.Errorf("%w: llegó vacío", domain.ErrPlatformMenuUnreadable)
			}
		}
	}
	m = cachedMenu{raw: raw, at: s.now()}
	s.mu.Lock()
	s.menus[key] = m
	s.mu.Unlock()
	return m, nil
}

// MenuChangeInput es lo que la pantalla pide guardar.
type MenuChangeInput struct {
	Action     string
	ExternalID string
	ProductID  int64
	Price      *decimal.Decimal
}

// SaveChange guarda un cambio por subir; nada llega todavía a la plataforma. Devuelve 0 si el cambio
// deja el artículo como está publicado: entonces no hay nada que subir de él.
func (s *PlatformMenuService) SaveChange(ctx context.Context, id int64, in MenuChangeInput, actor int64) (int64, error) {
	c, pub, err := s.managed(ctx, id)
	if err != nil {
		return 0, err
	}
	menu, err := s.publishedMenu(ctx, c, pub, false, false)
	if err != nil {
		return 0, err
	}
	items, err := pub.DescribeMenu(menu.raw, s.now())
	if err != nil {
		return 0, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	q := s.store.QC(ctx)
	n, err := q.CountMenuChanges(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("contar cambios de %d: %w", id, err)
	}
	if n >= maxMenuChanges {
		return 0, fmt.Errorf("%w: sube primero los %d cambios que hay", domain.ErrValidation, n)
	}
	if in.Action == domain.MenuChangeAdd {
		return s.saveAdd(ctx, q, c, items, in, actor)
	}

	var item *domain.PublishedItem
	for i := range items {
		if items[i].ID == in.ExternalID {
			item = &items[i]
		}
	}
	if item == nil {
		return 0, domain.ErrNotFound
	}
	p := db.SaveItemChangeParams{ConnectionID: id, Action: in.Action, ExternalID: &in.ExternalID, CreatedBy: actor}
	switch in.Action {
	case domain.MenuChangePrice:
		if in.Price == nil {
			return 0, fmt.Errorf("%w: falta el precio", domain.ErrValidation)
		}
		if err := domain.ValidMenuPrice(*in.Price, item.Kind == domain.ItemOpcion); err != nil {
			return 0, err
		}
		if domain.Cents(*in.Price) == item.PriceCents {
			return 0, s.dropItemChange(ctx, q, id, in.ExternalID)
		}
		p.Price = in.Price
	case domain.MenuChangeRemove:
		if item.Kind != domain.ItemPlatillo {
			return 0, fmt.Errorf("%w: un extra se quita desde su platillo", domain.ErrValidation)
		}
		if in.Price != nil {
			return 0, fmt.Errorf("%w: quitar no lleva precio", domain.ErrValidation)
		}
	default:
		return 0, fmt.Errorf("%w: cambio desconocido %q", domain.ErrValidation, in.Action)
	}
	changeID, err := q.SaveItemChange(ctx, p)
	if err != nil {
		return 0, fmt.Errorf("guardar el cambio: %w", err)
	}
	return changeID, nil
}

func (s *PlatformMenuService) dropItemChange(ctx context.Context, q *db.Queries, id int64, externalID string) error {
	changes, err := q.ListMenuChanges(ctx, id)
	if err != nil {
		return fmt.Errorf("cambios por subir de %d: %w", id, err)
	}
	for _, ch := range changes {
		if ch.ExternalID != nil && *ch.ExternalID == externalID {
			if _, err := q.DeleteMenuChange(ctx, db.DeleteMenuChangeParams{ConnectionID: id, ID: ch.ID}); err != nil {
				return fmt.Errorf("descartar el cambio: %w", err)
			}
			return nil
		}
	}
	return nil
}

// saveAdd guarda un producto que entra. Sin precio, propone el que el POS ya usa para esa plataforma.
func (s *PlatformMenuService) saveAdd(ctx context.Context, q *db.Queries, c db.GetPlatformConnectionRow,
	items []domain.PublishedItem, in MenuChangeInput, actor int64) (int64, error) {
	found, err := q.ProductsForPublishing(ctx, []int64{in.ProductID})
	if err != nil {
		return 0, fmt.Errorf("leer el producto %d: %w", in.ProductID, err)
	}
	if len(found) == 0 {
		return 0, domain.ErrNotFound
	}
	if !found[0].IsActive {
		return 0, fmt.Errorf("%w: ese producto está inactivo", domain.ErrValidation)
	}
	links, err := q.ListPublishedLinks(ctx, c.ID)
	if err != nil {
		return 0, fmt.Errorf("parejas de %d: %w", c.ID, err)
	}
	if publishedProducts(items, links)[in.ProductID] {
		return 0, domain.ErrMenuItemAlreadyPublished
	}
	price := in.Price
	if price == nil {
		prices, err := proposedPrices(ctx, q, c.DeliveryPlatformID)
		if err != nil {
			return 0, err
		}
		p := prices.product(in.ProductID, found[0].Price)
		price = &p
	}
	if err := domain.ValidMenuPrice(*price, false); err != nil {
		return 0, err
	}
	id, err := q.SaveAddChange(ctx, db.SaveAddChangeParams{ConnectionID: c.ID, ProductID: &in.ProductID, Price: price, CreatedBy: actor})
	if err != nil {
		return 0, fmt.Errorf("guardar el producto que entra: %w", err)
	}
	return id, nil
}

// publishedProducts son los productos del POS que ya tienen un platillo publicado, por pareja o porque
// los publicó el POS.
func publishedProducts(items []domain.PublishedItem, links []db.ListPublishedLinksRow) map[int64]bool {
	dishes := map[string]bool{}
	for _, it := range items {
		if it.Kind == domain.ItemPlatillo {
			dishes[it.ID] = true
		}
	}
	out := map[int64]bool{}
	for _, l := range links {
		if l.ProductID != nil && dishes[l.ExternalID] {
			out[*l.ProductID] = true
		}
	}
	return out
}

// DiscardChange quita un cambio por subir.
func (s *PlatformMenuService) DiscardChange(ctx context.Context, id, changeID int64) error {
	c, err := s.connection(ctx, id)
	if err != nil {
		return err
	}
	if c.MenuManager != domain.MenuManagerPOS {
		return domain.ErrMenuNotManagedHere
	}
	n, err := s.store.QC(ctx).DeleteMenuChange(ctx, db.DeleteMenuChangeParams{ConnectionID: id, ID: changeID})
	if err != nil {
		return fmt.Errorf("descartar el cambio %d: %w", changeID, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// platformPrices propone el precio de lo que entra con la misma regla con la que el POS cobra.
type platformPrices struct {
	products, options map[int64]effectivePrice
	markup            decimal.Decimal
}

func proposedPrices(ctx context.Context, q *db.Queries, platformID int16) (platformPrices, error) {
	plat, err := q.GetPlatformByID(ctx, platformID)
	if err != nil {
		return platformPrices{}, fmt.Errorf("plataforma %d: %w", platformID, err)
	}
	products, options, err := effectivePlatformPrices(ctx, q, platformID)
	if err != nil {
		return platformPrices{}, fmt.Errorf("precios de la plataforma: %w", err)
	}
	return platformPrices{products: products, options: options, markup: plat.PriceMarkupPct}, nil
}

func priceWith(m map[int64]effectivePrice, id int64, base, markup decimal.Decimal) decimal.Decimal {
	if e, ok := m[id]; ok {
		return domain.PlatformPrice(base, markup, &e.Price)
	}
	return domain.PlatformPrice(base, markup, nil)
}

func (p platformPrices) product(id int64, base decimal.Decimal) decimal.Decimal {
	return domain.Round2(priceWith(p.products, id, base, p.markup))
}

// option: la plataforma no acepta un extra que resta; el más barato posible es cero.
func (p platformPrices) option(id int64, base decimal.Decimal) decimal.Decimal {
	return decimal.Max(decimal.Zero, domain.Round2(priceWith(p.options, id, base, p.markup)))
}

// --- Revisar y subir ---

// MenuReview es lo que cambiaría en la plataforma, comparado contra lo publicado en este momento.
type MenuReview struct {
	Fingerprint  string         `json:"fingerprint"`
	Changes      []MenuDiffView `json:"changes"`
	Skipped      []MenuSkipView `json:"skipped"`
	WouldBeEmpty bool           `json:"wouldBeEmpty"`
}

// MenuDiffView es un renglón de la revisión.
type MenuDiffView struct {
	Kind   string           `json:"kind"`
	Name   string           `json:"name"`
	Before *decimal.Decimal `json:"before"`
	After  *decimal.Decimal `json:"after"`
	// Extras son las opciones nuevas que se publican con un platillo que entra.
	Extras []MenuExtraView `json:"extras"`
}

// MenuExtraView es un extra que entra y su precio.
type MenuExtraView struct {
	Name  string          `json:"name"`
	Price decimal.Decimal `json:"price"`
}

// MenuSkipView es un cambio por subir que ya no aplica.
type MenuSkipView struct {
	ChangeID int64  `json:"changeId"`
	Name     string `json:"name"`
	Reason   string `json:"reason"`
}

// uploadedChange es un cambio como se reclamó: al cerrar solo se borra si sigue igual.
type uploadedChange struct {
	ID         int64            `json:"id"`
	Action     string           `json:"action"`
	ExternalID *string          `json:"externalId,omitempty"`
	ProductID  *int64           `json:"productId,omitempty"`
	Price      *decimal.Decimal `json:"price,omitempty"`
	// OptionIDs son los extras que entraron con el producto: también quedan emparejados.
	OptionIDs []int64 `json:"optionIds,omitempty"`
	// Skipped: ya no aplicaba. No se subió nada de él, pero al cerrar la subida también sale de la lista.
	Skipped bool `json:"skipped,omitempty"`
}

// uploadPlan es todo lo que revisar y subir comparten: se arma igual en los dos, así que la pantalla no
// puede decir algo distinto de lo que se manda.
type uploadPlan struct {
	review  MenuReview
	current []byte
	menu    []byte
	applied []uploadedChange
	// lastUpload es la última subida que existía ANTES de leer el menú: si al apartar la tienda hay otra,
	// lo preparado salió de un menú que ya no es el vigente.
	lastUpload int64
}

// Review lee lo publicado y dice qué cambiaría. Con restoreFrom, qué cambiaría al volver a ese menú.
func (s *PlatformMenuService) Review(ctx context.Context, id int64, restoreFrom *int64) (*MenuReview, error) {
	c, pub, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	p, err := s.plan(ctx, c, pub, restoreFrom)
	if err != nil {
		return nil, err
	}
	return &p.review, nil
}

func (s *PlatformMenuService) plan(ctx context.Context, c db.GetPlatformConnectionRow, pub MenuPublisher, restoreFrom *int64) (*uploadPlan, error) {
	q := s.store.QC(ctx)
	last, err := q.LatestMenuUploadID(ctx, c.ID)
	if err != nil {
		return nil, fmt.Errorf("última subida de %d: %w", c.ID, err)
	}
	// La subida abierta se resuelve con un menú leído DESPUÉS de verla: al revés, se leería el de antes de
	// que llegara y se daría por rechazada una que sí se aplicó.
	open, err := s.openUpload(ctx, q, c.ID)
	if err != nil {
		return nil, err
	}
	m, err := s.publishedMenu(ctx, c, pub, true, restoreFrom != nil)
	if err != nil {
		return nil, err
	}
	if open != nil {
		status, err := s.resolve(ctx, c, pub, *open, m.raw)
		if err != nil {
			return nil, err
		}
		if status == domain.MenuUploadUnconfirmed {
			return nil, domain.ErrMenuUploadInProgress
		}
	}

	p := &uploadPlan{current: m.raw, lastUpload: last, review: MenuReview{Changes: []MenuDiffView{}, Skipped: []MenuSkipView{}}}
	edit := domain.MenuEdit{}
	base := m.raw
	owner := map[string]db.ListMenuChangesRow{} // id publicado → cambio que lo pide
	var changes []db.ListMenuChangesRow
	if restoreFrom != nil {
		base, err = q.GetMenuBackup(ctx, db.GetMenuBackupParams{ConnectionID: c.ID, ID: *restoreFrom})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("leer el menú guardado: %w", err)
		}
	} else {
		if changes, err = q.ListMenuChanges(ctx, c.ID); err != nil {
			return nil, fmt.Errorf("cambios por subir: %w", err)
		}
		if edit, owner, err = s.editFrom(ctx, q, c, pub, m.raw, changes, &p.review); err != nil {
			return nil, err
		}
	}
	rows, err := q.ListAvailability(ctx, c.ID)
	if err != nil {
		return nil, fmt.Errorf("agotados: %w", err)
	}
	for _, r := range rows {
		if r.SentOut {
			edit.Out = append(edit.Out, r.ExternalID)
		}
	}

	menu, skipped, err := pub.EditMenu(base, m.raw, edit, s.now())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	p.menu = menu
	dropped, names := map[int64]bool{}, map[string]string{}
	if err := addGoneNames(ctx, q, c.ID, changes, names); err != nil {
		return nil, err
	}
	for _, sk := range skipped {
		ch := owner[sk.ID]
		dropped[ch.ID] = true
		p.review.Skipped = append(p.review.Skipped, MenuSkipView{ChangeID: ch.ID, Name: changeName(ch, names), Reason: sk.Reason})
	}
	for _, v := range p.review.Skipped {
		dropped[v.ChangeID] = true
	}
	for _, ch := range changes {
		u := uploadedChange{ID: ch.ID, Action: ch.Action, ExternalID: ch.ExternalID, ProductID: ch.ProductID, Price: ch.Price,
			Skipped: dropped[ch.ID]}
		for _, a := range edit.Add {
			if ch.ProductID != nil && a.ProductID == *ch.ProductID {
				u.OptionIDs = optionsOf(a)
			}
		}
		p.applied = append(p.applied, u)
	}

	diffs, err := pub.DiffMenus(m.raw, menu)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	for _, d := range diffs {
		v := MenuDiffView{Kind: d.Kind, Name: d.Name, Extras: make([]MenuExtraView, 0, len(d.Extras))}
		for _, e := range d.Extras {
			v.Extras = append(v.Extras, MenuExtraView{Name: e.Name, Price: domain.Pesos(e.Cents)})
		}
		if d.BeforeCents != nil {
			b := domain.Pesos(*d.BeforeCents)
			v.Before = &b
		}
		if d.AfterCents != nil {
			a := domain.Pesos(*d.AfterCents)
			v.After = &a
		}
		p.review.Changes = append(p.review.Changes, v)
	}
	left, err := pub.DescribeMenu(menu, s.now())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	p.review.WouldBeEmpty = true
	for _, it := range left {
		if it.Kind == domain.ItemPlatillo {
			p.review.WouldBeEmpty = false
		}
	}
	p.review.Fingerprint, err = planFingerprint(pub, m.raw, menu, p.applied, restoreFrom)
	return p, err
}

// planFingerprint identifica lo revisado: lo publicado, lo que se enviaría y los cambios que lo causan.
// Ninguno cuenta la disponibilidad, así que un «se acabó» de por medio no obliga a revisar otra vez.
func planFingerprint(pub MenuPublisher, current, menu []byte, applied []uploadedChange, restoreFrom *int64) (string, error) {
	h := sha256.New()
	for _, m := range [][]byte{current, menu} {
		fp, err := pub.MenuFingerprint(m)
		if err != nil {
			return "", fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
		}
		_, _ = h.Write([]byte(fp))
	}
	b, err := json.Marshal(struct {
		Applied     []uploadedChange
		RestoreFrom *int64
	}{applied, restoreFrom})
	if err != nil {
		return "", fmt.Errorf("huella de la revisión: %w", err)
	}
	_, _ = h.Write(b)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func optionsOf(a domain.MenuAddition) []int64 {
	var out []int64
	for _, g := range a.Groups {
		for _, o := range g.Options {
			out = append(out, o.OptionID)
		}
	}
	return out
}

// editFrom pasa los cambios por subir a una edición del menú. Lo que ya no aplica por el lado del POS va
// directo a la revisión.
func (s *PlatformMenuService) editFrom(ctx context.Context, q *db.Queries, c db.GetPlatformConnectionRow, pub MenuPublisher,
	raw []byte, changes []db.ListMenuChangesRow, review *MenuReview) (domain.MenuEdit, map[string]db.ListMenuChangesRow, error) {
	edit := domain.MenuEdit{Prices: map[string]int64{}}
	owner := map[string]db.ListMenuChangesRow{}
	adds := map[int64]db.ListMenuChangesRow{}
	for _, ch := range changes {
		switch ch.Action {
		case domain.MenuChangePrice:
			edit.Prices[*ch.ExternalID] = domain.Cents(*ch.Price)
			owner[*ch.ExternalID] = ch
		case domain.MenuChangeRemove:
			edit.Remove = append(edit.Remove, *ch.ExternalID)
			owner[*ch.ExternalID] = ch
		case domain.MenuChangeAdd:
			adds[*ch.ProductID] = ch
			owner[domain.AddedItemID(*ch.ProductID)] = ch
		}
	}
	if len(adds) == 0 {
		return edit, owner, nil
	}
	skip := func(ch db.ListMenuChangesRow, reason string) {
		review.Skipped = append(review.Skipped, MenuSkipView{ChangeID: ch.ID, Name: changeName(ch, nil), Reason: reason})
	}
	items, err := pub.DescribeMenu(raw, s.now())
	if err != nil {
		return edit, nil, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	links, err := q.ListPublishedLinks(ctx, c.ID)
	if err != nil {
		return edit, nil, fmt.Errorf("parejas: %w", err)
	}
	published := publishedProducts(items, links)
	var ids []int64
	for id := range adds {
		ids = append(ids, id)
	}
	products, err := q.ProductsForPublishing(ctx, ids)
	if err != nil {
		return edit, nil, fmt.Errorf("productos que entran: %w", err)
	}
	groups, err := q.MenuProductGroups(ctx)
	if err != nil {
		return edit, nil, fmt.Errorf("grupos de extras: %w", err)
	}
	options, err := q.MenuOptions(ctx)
	if err != nil {
		return edit, nil, fmt.Errorf("extras: %w", err)
	}
	prices, err := proposedPrices(ctx, q, c.DeliveryPlatformID)
	if err != nil {
		return edit, nil, err
	}
	byID := map[int64]db.ProductsForPublishingRow{}
	for _, p := range products {
		byID[p.ID] = p
	}
	for _, ch := range changes { // en el orden en que se prepararon
		if ch.Action != domain.MenuChangeAdd {
			continue
		}
		p := byID[*ch.ProductID]
		switch {
		case !p.IsActive:
			skip(ch, domain.MenuSkipProductInactive)
			continue
		case published[p.ID]:
			skip(ch, domain.MenuSkipAlreadyPublished)
			continue
		}
		a := domain.MenuAddition{ProductID: p.ID, Name: p.Name, CategoryID: p.CategoryID, CategoryName: p.CategoryName,
			PriceCents: domain.Cents(*ch.Price)}
		if p.Description != nil {
			a.Description = *p.Description
		}
		// Solo una dirección pública: la plataforma baja la foto de ahí.
		if p.ImageUrl != nil && strings.HasPrefix(*p.ImageUrl, "https://") {
			a.ImageURL = *p.ImageUrl
		}
		for _, g := range groups {
			if g.ProductID != p.ID {
				continue
			}
			ag := domain.MenuAdditionGroup{GroupID: g.GroupID, Name: g.Title, Min: int(g.MinSelect), Max: int(g.MaxSelect)}
			for _, o := range options {
				if o.GroupID == g.GroupID {
					ag.Options = append(ag.Options, domain.MenuAdditionOption{OptionID: o.ID, Name: o.Name,
						PriceCents: domain.Cents(prices.option(o.ID, o.PriceDelta)), Max: int(o.MaxPerLine)})
				}
			}
			a.Groups = append(a.Groups, ag)
		}
		edit.Add = append(edit.Add, a)
	}
	return edit, owner, nil
}

// UploadResult es en qué quedó una subida.
type UploadResult struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// Upload sube lo revisado. El menú vigente queda guardado y confirmado en la base ANTES de llamar a la
// plataforma: allá no se deshace.
func (s *PlatformMenuService) Upload(ctx context.Context, id int64, fingerprint string, restoreFrom *int64, actor int64) (*UploadResult, error) {
	// Cerrar la pestaña a media subida no debe dejarla sin resultado.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	c, pub, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	p, err := s.plan(ctx, c, pub, restoreFrom)
	if err != nil {
		return nil, err
	}
	switch {
	case p.review.Fingerprint != fingerprint:
		return nil, domain.ErrMenuReviewStale
	case p.review.WouldBeEmpty:
		return nil, domain.ErrMenuWouldBeEmpty
	case len(p.review.Changes) == 0:
		return nil, domain.ErrMenuNothingToUpload
	}
	open, err := s.claim(ctx, c, p, restoreFrom, actor)
	if err != nil {
		return nil, err
	}

	err = pub.PutMenu(ctx, c.ExternalStoreID, p.menu)
	status := domain.MenuUploadUploaded
	switch {
	case errors.Is(err, domain.ErrPlatformMenuRejected):
		status = domain.MenuUploadRejected
	case err != nil:
		status = domain.MenuUploadUnconfirmed
	}
	if err != nil {
		slog.WarnContext(ctx, "platform_menu_upload_failed", "connection_id", id, "upload_id", open.ID, "status", status)
	}
	// Con contexto propio: si la llamada se comió el plazo, el desenlace igual se escribe.
	fctx, done := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer done()
	if ferr := s.finish(fctx, c, pub, *open, status, p.menu); ferr != nil {
		// La plataforma ya contestó y aquí no se pudo anotar: queda abierta y se resuelve leyendo el menú.
		slog.ErrorContext(ctx, "platform_menu_upload_finish_failed", "connection_id", id, "upload_id", open.ID, "error", ferr.Error())
		return &UploadResult{ID: open.ID, Status: domain.MenuUploadUnconfirmed}, nil
	}
	if status == domain.MenuUploadRejected {
		return nil, err
	}
	return &UploadResult{ID: open.ID, Status: status}, nil
}

func (s *PlatformMenuService) claim(ctx context.Context, c db.GetPlatformConnectionRow, p *uploadPlan, restoreFrom *int64, actor int64) (*db.GetOpenMenuUploadRow, error) {
	if p.applied == nil {
		p.applied = []uploadedChange{}
	}
	changes, err := json.Marshal(p.applied)
	if err != nil {
		return nil, fmt.Errorf("guardar los cambios de la subida: %w", err)
	}
	up := &db.GetOpenMenuUploadRow{Status: domain.MenuUploadInProgress, PreviousMenu: p.current, SentMenu: p.menu,
		Changes: changes, ChangeCount: int32(len(p.review.Changes)), RestoredFrom: restoreFrom, CreatedBy: actor} //nolint:gosec // acotado por el tamaño del menú
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		// Con la tienda tomada: regresarla a la plataforma y subirle un menú no pueden cruzarse.
		locked, err := q.LockConnectionForMenu(ctx, c.ID)
		if err != nil {
			return fmt.Errorf("tomar la tienda %d: %w", c.ID, err)
		}
		if !locked.IsActive || locked.MenuManager != domain.MenuManagerPOS {
			return domain.ErrMenuNotManagedHere
		}
		if last, err := q.LatestMenuUploadID(ctx, c.ID); err != nil {
			return fmt.Errorf("última subida de %d: %w", c.ID, err)
		} else if last != p.lastUpload {
			return domain.ErrMenuReviewStale
		}
		up.ID, err = q.InsertMenuUpload(ctx, db.InsertMenuUploadParams{ConnectionID: c.ID, PreviousMenu: up.PreviousMenu,
			SentMenu: up.SentMenu, Changes: up.Changes, ChangeCount: up.ChangeCount, RestoredFrom: restoreFrom, CreatedBy: actor})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return domain.ErrMenuUploadInProgress
		}
		if err != nil {
			return fmt.Errorf("guardar el menú vigente: %w", err)
		}
		return nil
	})
	return up, err
}

// openUpload devuelve la subida por resolver, o el error si todavía puede estar viajando.
func (s *PlatformMenuService) openUpload(ctx context.Context, q *db.Queries, id int64) (*db.GetOpenMenuUploadRow, error) {
	open, err := q.GetOpenMenuUpload(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // no hay ninguna abierta
	}
	if err != nil {
		return nil, fmt.Errorf("subida abierta de %d: %w", id, err)
	}
	if s.running(open.Status, open.CreatedAt) {
		return nil, domain.ErrMenuUploadInProgress
	}
	return &open, nil
}

// resolve decide en qué quedó una subida sin respuesta comparando lo publicado con lo enviado. Si todavía
// no aparece y es reciente, sigue sin confirmar: darla por rechazada dejaría subir otra, y la primera
// podría aterrizar después y pisarla.
func (s *PlatformMenuService) resolve(ctx context.Context, c db.GetPlatformConnectionRow, pub MenuPublisher, open db.GetOpenMenuUploadRow, published []byte) (string, error) {
	same, err := pub.SameMenu(open.PreviousMenu, open.SentMenu, published)
	if err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	status := domain.MenuUploadRejected
	switch {
	case same:
		status = domain.MenuUploadUploaded
	case s.now().Sub(open.CreatedAt) < menuUploadTimeout:
		return domain.MenuUploadUnconfirmed, nil
	}
	return status, s.finish(ctx, c, pub, open, status, published)
}

// Check comprueba una subida sin confirmar leyendo el menú publicado.
func (s *PlatformMenuService) Check(ctx context.Context, id, uploadID int64) (*UploadResult, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return nil, err
	}
	q := s.store.QC(ctx)
	status, err := q.GetMenuUploadStatus(ctx, db.GetMenuUploadStatusParams{ConnectionID: id, ID: uploadID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("subida %d: %w", uploadID, err)
	}
	open, err := s.openUpload(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if open == nil || open.ID != uploadID {
		return &UploadResult{ID: uploadID, Status: status}, nil
	}
	pub, err := s.publishers.MenuPublisherFor(ctx, c.PlatformName)
	if err != nil {
		return nil, err
	}
	m, err := s.publishedMenu(ctx, c, pub, true, false)
	if err != nil {
		return nil, err
	}
	if status, err = s.resolve(ctx, c, pub, *open, m.raw); err != nil {
		return nil, err
	}
	return &UploadResult{ID: uploadID, Status: status}, nil
}

// finish escribe el desenlace de una subida. `published` es el menú que quedó en la plataforma.
func (s *PlatformMenuService) finish(ctx context.Context, c db.GetPlatformConnectionRow, pub MenuPublisher,
	open db.GetOpenMenuUploadRow, status string, published []byte) error {
	var changes []uploadedChange
	if err := json.Unmarshal(open.Changes, &changes); err != nil {
		return fmt.Errorf("leer los cambios de la subida %d: %w", open.ID, err)
	}
	items, err := pub.DescribeMenu(published, s.now())
	if err != nil {
		return fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	won := false
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		n, err := q.FinishMenuUpload(ctx, db.FinishMenuUploadParams{ID: open.ID, Status: status, FromStatus: open.Status})
		if err != nil {
			return fmt.Errorf("cerrar la subida %d: %w", open.ID, err)
		}
		won = n > 0
		if won && status == domain.MenuUploadUnconfirmed {
			if err := q.RecheckAvailability(ctx, c.ID); err != nil {
				return fmt.Errorf("volver a mandar lo agotado: %w", err)
			}
		}
		if !won || status != domain.MenuUploadUploaded {
			return nil // otra persona ya la cerró, o no se aplicó: los cambios siguen por subir
		}
		for _, ch := range changes {
			if err := q.DeleteUploadedChange(ctx, db.DeleteUploadedChangeParams{ID: ch.ID, Action: ch.Action, Price: ch.Price}); err != nil {
				return fmt.Errorf("quitar un cambio ya subido: %w", err)
			}
		}
		if err := linkAdded(ctx, q, c.ID, open.CreatedBy, changes, items); err != nil {
			return err
		}
		out, outNames := []string{}, []string{}
		for _, it := range items {
			if it.OutByPOS {
				out, outNames = append(out, it.ID), append(outNames, domain.CleanText(it.Name, 300))
			}
		}
		if err := q.AdoptSentOut(ctx, db.AdoptSentOutParams{ConnectionID: c.ID, Ids: out, Names: outNames}); err != nil {
			return fmt.Errorf("anotar lo agotado que llevaba el menú: %w", err)
		}
		if err := q.AlignAvailability(ctx, db.AlignAvailabilityParams{ConnectionID: c.ID, Out: out}); err != nil {
			return fmt.Errorf("igualar lo agotado: %w", err)
		}
		action := domain.AuditPlatformStoreMenuUploaded
		if open.RestoredFrom != nil {
			action = domain.AuditPlatformStoreMenuRestored
		}
		return auditEntity(ctx, q, action, "platform_connection", c.ID, &c.BranchID, &open.CreatedBy, nil,
			map[string]any{"store": c.Label, "changes": open.ChangeCount, "uploadId": open.ID})
	})
	if err != nil || !won || status != domain.MenuUploadUploaded {
		return err
	}
	company, _ := store.CompanyFrom(ctx)
	s.mu.Lock()
	delete(s.menus, menuKey{company, c.ID})
	s.mu.Unlock()
	s.readAgain(ctx, company, c.ID, open.CreatedBy)
	return nil
}

// readAgain dispara la lectura normal, que copia los precios por tienda. Una que ya venía corriendo
// pudo leer el menú de antes: se espera a que termine y se pide otra.
func (s *PlatformMenuService) readAgain(ctx context.Context, company, id, user int64) {
	var err error
	for range 5 {
		if _, _, err = s.reader.DispararLecturaPor(ctx, company, id, user); !errors.Is(err, domain.ErrLecturaEnCurso) {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "platform_menu_reread_failed", "connection_id", id, "error_kind", fmt.Sprintf("%T", err))
	}
}

// linkAdded empareja lo que entró: el producto con su platillo y cada extra con el suyo.
func linkAdded(ctx context.Context, q *db.Queries, connection, user int64, changes []uploadedChange, items []domain.PublishedItem) error {
	live := map[string]bool{}
	for _, it := range items {
		live[it.ID] = true
	}
	link := func(externalID string, kind domain.ClaseDeItem, local domain.ClaseLocal, id int64) error {
		if !live[externalID] {
			return nil
		}
		product, option := targetOf(local, id)
		others, err := q.ListLinksOfTarget(ctx, db.ListLinksOfTargetParams{ConnectionID: connection, ProductID: product, ModifierOptionID: option})
		if err != nil {
			return fmt.Errorf("parejas del mismo destino: %w", err)
		}
		// El precio lo da lo recién publicado, salvo que otra pareja que SIGUE en el menú ya lo dé: una de
		// un platillo que se quitó no puede quedarse con él.
		capture := true
		for _, o := range others {
			if o.IsCapturePrice && live[o.ExternalID] && o.ExternalID != externalID {
				capture = false
			}
		}
		if capture {
			if err := q.ClearCapturePrice(ctx, db.ClearCapturePriceParams{ConnectionID: connection, ProductID: product, ModifierOptionID: option}); err != nil {
				return fmt.Errorf("soltar el precio de captura: %w", err)
			}
		}
		if err := q.UpsertItemLink(ctx, db.UpsertItemLinkParams{ConnectionID: connection, ExternalID: externalID,
			Kind: db.PlatformItemKind(kind), ProductID: product, ModifierOptionID: option, LocalKind: string(local),
			ConfirmedBy: &user, IsCapturePrice: capture}); err != nil {
			return fmt.Errorf("emparejar lo agregado: %w", err)
		}
		if _, err := q.DeleteItemExclusion(ctx, db.DeleteItemExclusionParams{ConnectionID: connection, ExternalID: externalID}); err != nil {
			return fmt.Errorf("quitar la decisión sin pareja: %w", err)
		}
		if _, err := q.DeleteLocalExclusion(ctx, db.DeleteLocalExclusionParams{ConnectionID: connection, ProductID: product, ModifierOptionID: option}); err != nil {
			return fmt.Errorf("quitar la decisión «no se vende ahí»: %w", err)
		}
		return nil
	}
	for _, ch := range changes {
		if ch.Action != domain.MenuChangeAdd || ch.Skipped {
			continue
		}
		if err := link(domain.AddedItemID(*ch.ProductID), domain.ItemPlatillo, domain.LocalProducto, *ch.ProductID); err != nil {
			return err
		}
		for _, o := range ch.OptionIDs {
			if err := link(domain.AddedOptionID(o), domain.ItemOpcion, domain.LocalOpcion, o); err != nil {
				return err
			}
		}
	}
	return nil
}

// MenuUploadView es un renglón de «Subidas».
type MenuUploadView struct {
	ID           int64     `json:"id"`
	Status       string    `json:"status"`
	ChangeCount  int32     `json:"changeCount"`
	RestoredFrom *int64    `json:"restoredFrom"`
	By           string    `json:"by"`
	At           time.Time `json:"at"`
}

// Uploads lista las últimas subidas de una tienda, sin los menús.
func (s *PlatformMenuService) Uploads(ctx context.Context, id int64) ([]MenuUploadView, error) {
	if _, err := s.connection(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.store.QC(ctx).ListMenuUploads(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("subidas de %d: %w", id, err)
	}
	out := make([]MenuUploadView, 0, len(rows))
	for _, r := range rows {
		out = append(out, MenuUploadView{ID: r.ID, Status: s.visibleStatus(r.Status, r.CreatedAt), ChangeCount: r.ChangeCount,
			RestoredFrom: r.RestoredFrom, By: r.UserName, At: r.CreatedAt})
	}
	return out, nil
}
