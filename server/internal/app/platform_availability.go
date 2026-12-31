package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// PlatformAvailabilityService agota y reactiva en la plataforma lo que se acabó en el POS (spec 123).
//
// Es un barrido y no un gancho en «Se acabó»: hay ocho caminos que cierran un aviso (deshacer, llegó,
// conteo, compra, traspaso…) y uno nuevo se olvidaría. Aquí se compara lo que debería estar agotado con
// lo último que se mandó, y se manda solo la diferencia. Quien opera no espera nada ni ve los errores.
type PlatformAvailabilityService struct {
	store      *store.Store
	publishers MenuPublishers
	// environment es el host de la app, para el correo de alerta (config.AlertEnvironment).
	environment string
	now         func() time.Time
	alert       func(domain.ServerAlert)
}

// NewPlatformAvailabilityService arma el servicio; `now` nil es el reloj real.
func NewPlatformAvailabilityService(st *store.Store, p MenuPublishers, environment string, now func() time.Time) *PlatformAvailabilityService {
	if now == nil {
		now = time.Now
	}
	return &PlatformAvailabilityService{store: st, publishers: p, environment: environment, now: now}
}

// WithAlerts conecta el correo de errores de la spec 070.
func (s *PlatformAvailabilityService) WithAlerts(report func(domain.ServerAlert)) { s.alert = report }

// stockContext es la composición de la empresa; se carga una vez por vuelta y solo si hace falta.
type stockContext struct {
	graph  domain.StockGraph
	strict map[int64]bool
}

// Pass hace una vuelta para una empresa.
func (s *PlatformAvailabilityService) Pass(ctx context.Context, company int64) error {
	ctx, release, err := s.store.AcquireTenant(ctx, company)
	if err != nil {
		return fmt.Errorf("tomar la empresa %d: %w", company, err)
	}
	defer release()
	q := s.store.QC(ctx)
	stores, err := q.ListStoresToSync(ctx)
	if err != nil {
		return fmt.Errorf("tiendas por igualar: %w", err)
	}
	var stock *stockContext
	for _, st := range stores {
		if st.Managed && stock == nil {
			if stock, err = loadStockContext(ctx, q); err != nil {
				return err
			}
		}
		if err := s.syncStore(ctx, q, company, st, stock); err != nil {
			// Una tienda con problemas no deja a las demás sin igualar.
			slog.WarnContext(ctx, "platform_availability_store_failed", "connection_id", st.ID, "error", err.Error())
		}
	}
	return nil
}

func loadStockContext(ctx context.Context, q *db.Queries) (*stockContext, error) {
	g, err := loadStockGraph(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("composición: %w", err)
	}
	ids, err := q.SoldOutCandidates(ctx)
	if err != nil {
		return nil, fmt.Errorf("productos que no se venden sin existencia: %w", err)
	}
	out := &stockContext{graph: g, strict: map[int64]bool{}}
	for _, id := range ids {
		out.strict[id] = true
	}
	return out, nil
}

// availabilityItem es un artículo publicado con todo lo que decide si se agota.
type availabilityItem struct {
	id, name string
	state    domain.AvailabilityState
	row      *db.ListAvailabilityRow
}

func (s *PlatformAvailabilityService) syncStore(ctx context.Context, q *db.Queries, company int64, st db.ListStoresToSyncRow, stock *stockContext) error {
	// Con una subida viajando, el menú que llega trae su propia disponibilidad: se iguala al terminar.
	open, err := q.OpenMenuUploadState(ctx, st.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("subida abierta: %w", err)
	}
	if err == nil && open.Status == domain.MenuUploadInProgress && s.now().Sub(open.CreatedAt) < menuUploadTimeout {
		return nil
	}
	items, err := s.items(ctx, q, st, stock)
	if err != nil {
		return err
	}
	var suspend, resume []availabilityItem
	for _, it := range items {
		due := it.row == nil || !it.row.NextAt.After(s.now())
		switch {
		case it.row != nil && it.state.Forgettable():
			if err := q.ForgetAvailability(ctx, db.ForgetAvailabilityParams{ConnectionID: st.ID, ExternalID: it.id}); err != nil {
				return fmt.Errorf("olvidar un agotado: %w", err)
			}
		case !due || !it.state.NeedsSend():
		case it.state.WantOut():
			suspend = append(suspend, it)
		default:
			resume = append(resume, it)
		}
	}
	if len(suspend)+len(resume) == 0 {
		return nil
	}
	pub, err := s.publishers.MenuPublisherFor(ctx, st.PlatformName)
	if err != nil {
		return err
	}
	// Reactivar va primero: es lo que está costando ventas.
	for _, it := range resume {
		if s.claim(ctx, q, st.ID, it) && !s.send(ctx, q, company, st, pub, it, false) {
			return nil // la plataforma no contesta: lo demás se intenta en la siguiente vuelta
		}
	}
	return s.suspend(ctx, q, company, st, pub, suspend)
}

// items junta lo emparejado con lo que ya se agotó o se pidió a mano.
func (s *PlatformAvailabilityService) items(ctx context.Context, q *db.Queries, st db.ListStoresToSyncRow, stock *stockContext) ([]availabilityItem, error) {
	rows, err := q.ListAvailability(ctx, st.ID)
	if err != nil {
		return nil, fmt.Errorf("agotados: %w", err)
	}
	byID := map[string]*availabilityItem{}
	var order []string
	for i := range rows {
		r := &rows[i]
		byID[r.ExternalID] = &availabilityItem{id: r.ExternalID, name: r.Name, row: r, state: domain.AvailabilityState{
			Managed: st.Managed, ManualOut: r.ManualOut, SentOut: r.SentOut, Unconfirmed: r.Attempts > 0, AlreadyOut: r.AlreadyOut}}
		order = append(order, r.ExternalID)
	}
	if st.Managed {
		reported, err := reportedOut(ctx, q, st.WarehouseID)
		if err != nil {
			return nil, err
		}
		levels, err := warehouseStock(ctx, q, st.WarehouseID)
		if err != nil {
			return nil, err
		}
		links, err := q.ListPublishedLinks(ctx, st.ID)
		if err != nil {
			return nil, fmt.Errorf("parejas: %w", err)
		}
		for _, l := range links {
			if !domain.OutByStock(stock.graph, levels, reported, stock.strict, linkPriceTarget(l)) {
				continue
			}
			it, ok := byID[l.ExternalID]
			if !ok {
				it = &availabilityItem{id: l.ExternalID, name: l.Name, state: domain.AvailabilityState{Managed: true}}
				byID[l.ExternalID] = it
				order = append(order, l.ExternalID)
			}
			it.state.Auto = true
		}
	}
	out := make([]availabilityItem, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, nil
}

func reportedOut(ctx context.Context, q *db.Queries, warehouse int64) (map[domain.StockKey]bool, error) {
	rows, err := q.ListReportedOut(ctx, warehouse)
	if err != nil {
		return nil, fmt.Errorf("se acabó reportados: %w", err)
	}
	out := map[domain.StockKey]bool{}
	for _, r := range rows {
		kind := "ingrediente"
		if r.ProductID != nil {
			kind = "producto"
		}
		out[salesStockKey(kind, r.IngredientID, r.ProductID)] = true
	}
	return out, nil
}

// warehouseStock es la existencia del almacén de venta de la sucursal de la TIENDA; salesStock usa la de
// la sesión, y con dos sucursales truena.
func warehouseStock(ctx context.Context, q *db.Queries, warehouse int64) (domain.StockLevels, error) {
	rows, err := q.WarehouseStockLevels(ctx, warehouse)
	if err != nil {
		return nil, fmt.Errorf("existencias: %w", err)
	}
	out := domain.StockLevels{}
	for _, r := range rows {
		out[salesStockKey(string(r.ItemType), r.IngredientID, r.ProductID)] = r.OnHand
	}
	return out, nil
}

// suspend agota lo que falta. Antes lee el menú: lo que ya estaba agotado en la plataforma y no fue el
// POS se anota y no se toca, ni ahora ni al reactivar.
func (s *PlatformAvailabilityService) suspend(ctx context.Context, q *db.Queries, company int64, st db.ListStoresToSyncRow, pub MenuPublisher, items []availabilityItem) error {
	if len(items) == 0 {
		return nil
	}
	var published []domain.PublishedItem
	raw, err := pub.FetchMenu(ctx, st.ExternalStoreID)
	if err == nil {
		published, err = pub.DescribeMenu(raw, s.now())
	}
	if err == nil && len(published) == 0 {
		err = domain.ErrPlatformMenuUnreadable // hay parejas y no hay menú: es una falla, no un platillo que se quitó
	}
	if err != nil {
		for _, it := range items {
			if s.claim(ctx, q, st.ID, it) {
				s.failed(ctx, q, company, st, it, err)
			}
		}
		return nil
	}
	live := map[string]domain.PublishedItem{}
	for _, p := range published {
		live[p.ID] = p
	}
	// Se aparta uno por uno: si la plataforma deja de contestar, los demás no gastan su intento.
	for _, it := range items {
		if !s.claim(ctx, q, st.ID, it) {
			continue
		}
		p, ok := live[it.id]
		switch {
		case !ok:
			// Una pareja de un platillo que ya no está publicado: no hay qué agotar. Se vuelve a ver en una hora.
			s.settle(ctx, q, st.ID, it.id, false, false, s.now().Add(time.Hour))
			continue
		case !p.Available && p.OutByPOS:
			s.settle(ctx, q, st.ID, it.id, true, false, s.now())
			continue
		case !p.Available && !it.state.SentOut:
			s.settle(ctx, q, st.ID, it.id, false, true, s.now())
			continue
		}
		// Marcado ANTES de llamar: si el proceso muere aquí, queda dicho que hay algo que reactivar.
		n, err := q.MarkSendingOut(ctx, db.MarkSendingOutParams{ConnectionID: st.ID, ExternalID: it.id})
		if err != nil {
			return fmt.Errorf("anotar un agotado: %w", err)
		}
		if n == 0 {
			continue // la tienda ya no está a cargo del POS
		}
		if !s.send(ctx, q, company, st, pub, it, true) {
			return nil
		}
	}
	return nil
}

// claim aparta un artículo; falso si otro proceso lo tomó.
func (s *PlatformAvailabilityService) claim(ctx context.Context, q *db.Queries, connection int64, it availabilityItem) bool {
	wait, _ := domain.AvailabilityRetry(attemptOf(it), false)
	n, err := q.ClaimAvailability(ctx, db.ClaimAvailabilityParams{ConnectionID: connection, ExternalID: it.id,
		Name: domain.CleanText(it.name, 300), NextAt: s.now().Add(wait), Now: s.now()})
	if err != nil {
		slog.WarnContext(ctx, "platform_availability_claim_failed", "connection_id", connection, "error_kind", fmt.Sprintf("%T", err))
		return false
	}
	return n > 0
}

// attemptOf es el número del intento en curso.
func attemptOf(it availabilityItem) int {
	if it.row == nil {
		return 1
	}
	return int(it.row.Attempts) + 1
}

// send manda un artículo ya apartado. Falso si la plataforma no contestó: no vale la pena seguir.
func (s *PlatformAvailabilityService) send(ctx context.Context, q *db.Queries, company int64, st db.ListStoresToSyncRow, pub MenuPublisher, it availabilityItem, out bool) bool {
	err := pub.SetItemOut(ctx, st.ExternalStoreID, it.id, out, s.now())
	// Reactivar algo que ya no existe allá es haber terminado.
	if err == nil || (!out && errors.Is(err, domain.ErrPlatformItemUnknown)) {
		s.settle(ctx, q, st.ID, it.id, out, false, s.now())
		slog.InfoContext(ctx, "platform_item_availability_sent", "connection_id", st.ID, "out", out)
		return true
	}
	s.failed(ctx, q, company, st, it, err)
	return !errors.Is(err, domain.ErrPlatformDidNotConfirm)
}

func (s *PlatformAvailabilityService) settle(ctx context.Context, q *db.Queries, connection int64, id string, out, already bool, next time.Time) {
	if err := q.SettleAvailability(ctx, db.SettleAvailabilityParams{ConnectionID: connection, ExternalID: id,
		SentOut: out, AlreadyOut: already, NextAt: next}); err != nil {
		// Se repite en la siguiente vuelta: agotar o reactivar dos veces no cambia nada.
		slog.WarnContext(ctx, "platform_availability_settle_failed", "connection_id", connection, "error_kind", fmt.Sprintf("%T", err))
	}
}

// failed programa el siguiente intento y, si ya van muchos, nos avisa una sola vez.
func (s *PlatformAvailabilityService) failed(ctx context.Context, q *db.Queries, company int64, st db.ListStoresToSyncRow, it availabilityItem, cause error) {
	attempts := attemptOf(it)
	unknown := errors.Is(cause, domain.ErrPlatformItemUnknown)
	wait, alert := domain.AvailabilityRetry(attempts, unknown)
	slog.WarnContext(ctx, "platform_item_availability_retry", "connection_id", st.ID, "attempts", attempts, "unknown_item", unknown)
	if unknown {
		if err := q.PostponeAvailability(ctx, db.PostponeAvailabilityParams{ConnectionID: st.ID, ExternalID: it.id, NextAt: s.now().Add(wait)}); err != nil {
			slog.WarnContext(ctx, "platform_availability_postpone_failed", "connection_id", st.ID)
		}
	}
	if !alert {
		return
	}
	n, err := q.MarkAvailabilityAlerted(ctx, db.MarkAvailabilityAlertedParams{ConnectionID: st.ID, ExternalID: it.id})
	if err == nil && n > 0 && s.alert != nil {
		s.alert(domain.AvailabilityFailedAlert(s.now(), s.environment, st.PlatformName, st.ID, company, attempts, unknown))
	}
}

// RunPlatformAvailabilityPeriodically corre Pass para cada empresa cada `every`.
//
// ponytail: una empresa tras otra. Una tienda cuya plataforma tarda retrasa a las demás; con muchas
// empresas publicando, una goroutine por empresa.
func RunPlatformAvailabilityPeriodically(ctx context.Context, every time.Duration, svc *PlatformAvailabilityService, companies func(context.Context) ([]int64, error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ids, err := companies(ctx)
			if err != nil {
				slog.WarnContext(ctx, "platform_availability_companies_failed", "error", err.Error())
				continue
			}
			for _, id := range ids {
				if err := svc.Pass(ctx, id); err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "platform_availability_failed", "company_id", id, "error", err.Error())
				}
			}
		}
	}
}

// --- A mano, desde «Se acabó» ---

// PublishedDish es un platillo publicado que se puede agotar a mano. El mismo en dos tiendas es uno solo.
type PublishedDish struct {
	Name   string             `json:"name"`
	Stores []string           `json:"stores"`
	Refs   []PublishedDishRef `json:"refs"`
	Out    bool               `json:"out"`
}

// PublishedDishRef es el platillo en una tienda.
type PublishedDishRef struct {
	ConnectionID int64  `json:"connectionId"`
	ExternalID   string `json:"externalId"`
}

// maxDishRefs: un platillo está en tantas tiendas como tenga la sucursal; más es un error de la pantalla.
const maxDishRefs = 20

// Dishes busca platillos publicados de las tiendas a cargo del POS en la sucursal de la sesión. Sin
// texto, los que están agotados a mano.
func (s *PlatformAvailabilityService) Dishes(ctx context.Context, query string) ([]PublishedDish, error) {
	q := s.store.QC(ctx)
	out := []PublishedDish{}
	index := map[string]int{}
	add := func(connection int64, label, externalID, name string, manual bool) {
		key := domain.FoldName(name)
		i, ok := index[key]
		if !ok || key == "" {
			i = len(out)
			index[key] = i
			out = append(out, PublishedDish{Name: name, Stores: []string{}, Refs: []PublishedDishRef{}, Out: true})
		}
		out[i].Stores = append(out[i].Stores, label)
		out[i].Refs = append(out[i].Refs, PublishedDishRef{ConnectionID: connection, ExternalID: externalID})
		out[i].Out = out[i].Out && manual
	}
	keys := domain.SearchKeys(query)
	if len(keys) == 0 {
		rows, err := q.ListManualOut(ctx)
		if err != nil {
			return nil, fmt.Errorf("agotados a mano: %w", err)
		}
		for _, r := range rows {
			add(r.ConnectionID, r.Label, r.ExternalID, r.Name, true)
		}
		return out, nil
	}
	rows, err := q.SearchPublishedDishes(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("buscar platillos publicados: %w", err)
	}
	for _, r := range rows {
		add(r.ConnectionID, r.Label, r.ExternalID, r.Name, r.IsOut)
	}
	return out, nil
}

// SetDishes agota o reactiva a mano. Solo anota la decisión: el barrido la manda en segundos y reintenta.
// Al reactivar dice si el platillo sigue agotado de todos modos, por un «Se acabó» o porque se agotó en la
// plataforma: la pantalla no debe prometer que vuelve.
func (s *PlatformAvailabilityService) SetDishes(ctx context.Context, refs []PublishedDishRef, out bool, actor int64) (stillOut bool, err error) {
	if len(refs) == 0 || len(refs) > maxDishRefs {
		return false, fmt.Errorf("%w: elige un platillo", domain.ErrValidation)
	}
	if err := s.setDishes(ctx, refs, out, actor); err != nil {
		return false, err
	}
	slog.InfoContext(ctx, "platform_dish_set_by_hand", "user_id", actor, "out", out, "dishes", len(refs))
	if out {
		return true, nil
	}
	return s.anyStillOut(ctx, refs)
}

func (s *PlatformAvailabilityService) anyStillOut(ctx context.Context, refs []PublishedDishRef) (bool, error) {
	q := s.store.QC(ctx)
	stores, err := q.ListStoresToSync(ctx)
	if err != nil {
		return false, fmt.Errorf("tiendas por igualar: %w", err)
	}
	stock, err := loadStockContext(ctx, q)
	if err != nil {
		return false, err
	}
	wanted := map[PublishedDishRef]bool{}
	for _, r := range refs {
		wanted[r] = true
	}
	for _, st := range stores {
		items, err := s.items(ctx, q, st, stock)
		if err != nil {
			return false, err
		}
		for _, it := range items {
			if wanted[PublishedDishRef{ConnectionID: st.ID, ExternalID: it.id}] && (it.state.WantOut() || it.state.AlreadyOut) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (s *PlatformAvailabilityService) setDishes(ctx context.Context, refs []PublishedDishRef, out bool, actor int64) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		for _, r := range refs {
			// La consulta solo encuentra tiendas activas, a cargo del POS y de la sucursal de la sesión.
			name, err := q.PublishedDishName(ctx, db.PublishedDishNameParams{ConnectionID: r.ConnectionID, ExternalID: r.ExternalID})
			missing := errors.Is(err, pgx.ErrNoRows)
			if err != nil && !missing {
				return fmt.Errorf("platillo publicado: %w", err)
			}
			if !out {
				n, err := q.ClearManualOut(ctx, db.ClearManualOutParams{ConnectionID: r.ConnectionID, ExternalID: r.ExternalID})
				if err != nil {
					return fmt.Errorf("reactivar: %w", err)
				}
				if n == 0 && missing {
					return domain.ErrNotFound
				}
				continue
			}
			if missing {
				return domain.ErrNotFound
			}
			if err := q.SetManualOut(ctx, db.SetManualOutParams{ConnectionID: r.ConnectionID, ExternalID: r.ExternalID,
				Name: domain.CleanText(name, 300), UserID: actor}); err != nil {
				return fmt.Errorf("agotar: %w", err)
			}
		}
		return nil
	})
}
