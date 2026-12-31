//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/uber"
)

// fakeMenuUber es Uber para el menú (spec 123): lo guarda por tienda y lo edita con las funciones reales.
type fakeMenuUber struct {
	mu     sync.Mutex
	menus  map[string][]byte
	reads  int
	puts   int
	items  []string // "agotar:id" / "reactivar:id", en orden
	putErr error
	// applyAnyway: el menú sí llegó aunque la llamada falle (la respuesta se perdió).
	applyAnyway bool
	itemErr     error
	itemErrs    map[string]error // solo para ese artículo
	beforePut   func()
	afterFetch  func()
}

const publishedMenuJSON = `{"menus":[{"id":"m","title":{"translations":{"en":"Todo el día"}},"service_availability":[{"day_of_week":"monday","time_periods":[{"start_time":"09:00","end_time":"21:00"}]}],"category_ids":["c1"]}],
"categories":[{"id":"c1","title":{"translations":{"en":"Crepas"}},"entities":[{"id":"dulce","type":"ITEM"},{"id":"salada","type":"ITEM"}]}],
"items":[
{"id":"dulce","title":{"translations":{"en":"Crepa dulce"}},"image_url":"https://x/1.jpg","price_info":{"price":9000,"overrides":[]},"tax_info":{"tax_rate":16},"modifier_group_ids":{"ids":["g1"]}},
{"id":"salada","title":{"translations":{"en":"Crepa salada"}},"price_info":{"price":10000},"tax_info":{"tax_rate":16}},
{"id":"nuez","title":{"translations":{"en":"Nuez"}},"price_info":{"price":1500},"tax_info":{"tax_rate":16}}],
"modifier_groups":[{"id":"g1","title":{"translations":{"en":"Extras"}},"quantity_info":{"quantity":{"max_permitted":2}},"modifier_options":[{"id":"nuez","type":"ITEM"}]}],"display_options":{"disable_item_instructions":true}}`

func (f *fakeMenuUber) menu(s string) []byte {
	if m, ok := f.menus[s]; ok {
		return m
	}
	return []byte(publishedMenuJSON)
}

func (f *fakeMenuUber) FetchMenu(_ context.Context, s string) ([]byte, error) {
	f.mu.Lock()
	f.reads++
	m, after := f.menu(s), f.afterFetch
	f.mu.Unlock()
	if after != nil {
		after()
	}
	return m, nil
}

func (f *fakeMenuUber) PutMenu(_ context.Context, s string, m []byte) error {
	if f.beforePut != nil {
		f.beforePut()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts++
	if f.putErr == nil || f.applyAnyway {
		f.menus[s] = m
	}
	return f.putErr
}

func (f *fakeMenuUber) SetItemOut(_ context.Context, s, id string, out bool, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	verb := "reactivar:"
	if out {
		verb = "agotar:"
	}
	f.items = append(f.items, verb+id)
	if err := f.itemErrs[id]; err != nil {
		return err
	}
	if f.itemErr != nil {
		return f.itemErr
	}
	m, found, err := uber.SuspendInMenu(f.menu(s), id, out, now)
	if err != nil {
		return err
	}
	if !found {
		return domain.ErrPlatformItemUnknown
	}
	f.menus[s] = m
	return nil
}

func (f *fakeMenuUber) EditMenu(b, c []byte, e domain.MenuEdit, n time.Time) ([]byte, []domain.MenuSkip, error) {
	return uber.EditMenu(b, c, e, n)
}
func (f *fakeMenuUber) DiffMenus(b, a []byte) ([]domain.MenuDiff, error) { return uber.DiffMenus(b, a) }
func (f *fakeMenuUber) DescribeMenu(m []byte, n time.Time) ([]domain.PublishedItem, error) {
	return uber.Describe(m, n)
}
func (f *fakeMenuUber) MenuFingerprint(m []byte) (string, error) { return uber.Fingerprint(m) }
func (f *fakeMenuUber) SameMenu(p, s, pub []byte) (bool, error)  { return uber.SameMenu(p, s, pub) }
func (f *fakeMenuUber) ClaseDeFallo(error) domain.ClaseDeFallo   { return domain.FalloRespuestaInvalida }
func (f *fakeMenuUber) MenuPublisherFor(context.Context, string) (app.MenuPublisher, error) {
	return f, nil
}

func (f *fakeMenuUber) LeerMenu(_ context.Context, s string) ([]domain.ItemDePlataforma, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	items, err := uber.Describe(f.menu(s), time.Now())
	out := make([]domain.ItemDePlataforma, 0, len(items))
	for _, i := range items {
		out = append(out, domain.ItemDePlataforma{ID: i.ID, Clase: i.Kind, Nombre: i.Name, Centavos: i.PriceCents, Activo: i.Available})
	}
	return out, err
}

func (f *fakeMenuUber) ListarTiendas(context.Context) ([]domain.TiendaDePlataforma, error) {
	return nil, nil
}

// published es un artículo como lo vería un cliente en la tienda; falso si no está.
func (f *fakeMenuUber) published(t *testing.T, s, id string) (domain.PublishedItem, bool) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	items, err := uber.Describe(f.menu(s), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range items {
		if i.ID == id {
			return i, true
		}
	}
	return domain.PublishedItem{}, false
}

type menuKit struct {
	st, app *store.Store
	e       empresaConTiendas
	uber    *fakeMenuUber
	reader  *app.MenusDePlataformaService
	svc     *app.PlatformMenuService
	avail   *app.PlatformAvailabilityService
	clock   *relojMovil
	ctx     context.Context
	conn    int64
	ext     string
}

func newMenuKit(t *testing.T, slug string) *menuKit {
	t.Helper()
	st := newTestStore(t)
	k := &menuKit{st: st, app: appRoleStore(t), e: seedCompanyWithStores(t, st, slug, 2),
		uber: &fakeMenuUber{menus: map[string][]byte{}}, clock: &relojMovil{t: time.Now()}}
	k.conn, k.ext = k.e.stores[0], slug+"-tienda-a"
	k.reader = app.NewMenusDePlataformaService(k.app, fixedClients{readers: map[string]app.LectorDeMenu{"Uber Eats": k.uber}}, nil)
	k.svc = app.NewPlatformMenuService(k.app, k.uber, k.reader, k.clock.now)
	k.avail = app.NewPlatformAvailabilityService(k.app, k.uber, "prueba", k.clock.now)
	k.ctx = k.tenant(t, k.e.company)
	return k
}

func (k *menuKit) tenant(t *testing.T, company int64) context.Context {
	t.Helper()
	ctx, release, err := k.app.AcquireTenant(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return ctx
}

func (k *menuKit) manage(t *testing.T, manager string) {
	t.Helper()
	if err := k.svc.SetManager(k.ctx, k.conn, manager, k.e.user); err != nil {
		t.Fatal(err)
	}
}

func (k *menuKit) pass(t *testing.T) {
	t.Helper()
	if err := k.avail.Pass(context.Background(), k.e.company); err != nil {
		t.Fatal(err)
	}
}

func (k *menuKit) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := k.st.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (k *menuKit) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := k.st.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (k *menuKit) change(t *testing.T, in app.MenuChangeInput) int64 {
	t.Helper()
	id, err := k.svc.SaveChange(k.ctx, k.conn, in, k.e.user)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (k *menuKit) upload(t *testing.T, restoreFrom *int64) (*app.UploadResult, error) {
	t.Helper()
	r, err := k.svc.Review(k.ctx, k.conn, restoreFrom)
	if err != nil {
		t.Fatal(err)
	}
	return k.svc.Upload(k.ctx, k.conn, r.Fingerprint, restoreFrom, k.e.user)
}

func pesosPtr(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }

// Por omisión manda la plataforma, y entonces nada de esta función le escribe ni prepara cambios.
func TestWithThePlatformInChargeNothingIsWritten(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "menu-plataforma")
	price := app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")}
	_, errView := k.svc.Published(k.ctx, k.conn)
	_, errSave := k.svc.SaveChange(k.ctx, k.conn, price, k.e.user)
	_, errReview := k.svc.Review(k.ctx, k.conn, nil)
	_, errUpload := k.svc.Upload(k.ctx, k.conn, "x", nil, k.e.user)
	errDiscard := k.svc.DiscardChange(k.ctx, k.conn, 1)
	for name, err := range map[string]error{"ver": errView, "guardar": errSave, "revisar": errReview, "subir": errUpload, "descartar": errDiscard} {
		if !errors.Is(err, domain.ErrMenuNotManagedHere) {
			t.Errorf("%s con Uber Eats a cargo: %v", name, err)
		}
	}
	k.pass(t)
	if k.uber.reads+k.uber.puts+len(k.uber.items) != 0 {
		t.Fatalf("con Uber Eats a cargo Uber recibió %d lecturas, %d menús y %v", k.uber.reads, k.uber.puts, k.uber.items)
	}
	if err := k.svc.SetManager(k.ctx, k.conn, "otro", k.e.user); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("responsable inventado: %v", err)
	}
}

func TestReturningTheStoreDiscardsAndReactivates(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "menu-regreso")
	k.manage(t, "pos")
	k.manage(t, "pos") // repetir no deja otro renglón
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	k.exec(t, `insert into platform_item_availability (company_id, connection_id, external_id, name, manual_out, manual_by, manual_at, sent_out)
		values ($1, $2, 'dulce', 'Crepa dulce', true, $3, now(), true), ($1, $2, 'salada', 'Crepa salada', true, $3, now(), false)`, k.e.company, k.conn, k.e.user)

	removed := &uberIntegracionFalsa{}
	disconnect := app.NewUberIntegrationService(k.app, integradoresFijos{removed}, "http://x", nil)
	if err := disconnect.Disconnect(k.ctx, k.conn, "Tienda", k.e.user); !errors.Is(err, domain.ErrMenuStillManagedHere) || removed.n() != 0 {
		t.Errorf("desconectar con el POS a cargo: %v, %d llamadas a Uber", err, removed.n())
	}
	if err := k.reader.BorrarConexion(k.ctx, k.conn); !errors.Is(err, domain.ErrMenuStillManagedHere) {
		t.Errorf("quitar con el POS a cargo: %v", err)
	}

	k.manage(t, "platform")
	if n := k.count(t, `select count(*) from platform_menu_changes where connection_id = $1`, k.conn); n != 0 {
		t.Errorf("quedaron %d cambios por subir", n)
	}
	// Lo ya agotado allá se reactiva; lo que nunca llegó se olvida.
	if n := k.count(t, `select count(*) from platform_item_availability where connection_id = $1 and external_id = 'dulce' and sent_out and not manual_out`, k.conn); n != 1 {
		t.Error("se perdió lo que falta reactivar")
	}
	if err := k.reader.BorrarConexion(k.ctx, k.conn); !errors.Is(err, domain.ErrMenuStillManagedHere) {
		t.Errorf("quitar con un platillo sin reactivar: %v", err)
	}
	k.clock.add(time.Minute)
	k.pass(t)
	if got := strings.Join(k.uber.items, ","); got != "reactivar:dulce" {
		t.Errorf("Uber recibió %q", got)
	}
	k.pass(t) // la fila ya reactivada se olvida en la vuelta siguiente
	if n := k.count(t, `select count(*) from platform_item_availability where connection_id = $1`, k.conn); n != 0 {
		t.Errorf("quedan %d agotados", n)
	}
	if n := k.count(t, `select count(*) from audit_events where action = 'platform_store.menu_manager_changed' and entity_id = $1 and actor_user_id = $2`, k.conn, k.e.user); n != 2 {
		t.Errorf("la bitácora tiene %d cambios de responsable, quiere 2", n)
	}
	// Con un menú guardado, quitar la tienda lo borraría.
	seedMenuUpload(t, k.st, k.e, k.conn, "uploaded")
	if err := k.reader.BorrarConexion(k.ctx, k.conn); !errors.Is(err, domain.ErrStoreHasMenuBackups) {
		t.Errorf("quitar con menús guardados: %v", err)
	}
}

func TestMenuChangesAreCheckedAgainstWhatIsPublished(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "menu-cambios")
	k.manage(t, "pos")
	linked := storePriceProduct(t, k.st, k.e.company, "Ya publicada")
	storePriceLink(t, k.st, k.e.company, k.conn, "dulce", linked)
	fresh := storePriceProduct(t, k.st, k.e.company, "Nueva")
	inactive := storePriceProduct(t, k.st, k.e.company, "Inactiva")
	k.exec(t, `update products set is_active = false where id = $1`, inactive)
	platformPriceRow(t, k.st, k.e.company, fresh, k.e.platform, "99", "manual")
	other := storePriceProduct(t, k.st, makeCompany(t, k.st, "menu-cambios-otra"), "Ajena")

	for name, c := range map[string]struct {
		in   app.MenuChangeInput
		want error
	}{
		"precio cero":           {app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("0")}, domain.ErrValidation},
		"precio negativo":       {app.MenuChangeInput{Action: "price", ExternalID: "nuez", Price: pesosPtr("-1")}, domain.ErrValidation},
		"precio ausente":        {app.MenuChangeInput{Action: "price", ExternalID: "dulce"}, domain.ErrValidation},
		"quitar un extra":       {app.MenuChangeInput{Action: "remove", ExternalID: "nuez"}, domain.ErrValidation},
		"acción inventada":      {app.MenuChangeInput{Action: "rename", ExternalID: "dulce"}, domain.ErrValidation},
		"artículo inexistente":  {app.MenuChangeInput{Action: "price", ExternalID: "nada", Price: pesosPtr("5")}, domain.ErrNotFound},
		"producto inactivo":     {app.MenuChangeInput{Action: "add", ProductID: inactive}, domain.ErrValidation},
		"producto ya publicado": {app.MenuChangeInput{Action: "add", ProductID: linked}, domain.ErrMenuItemAlreadyPublished},
		"de otra empresa":       {app.MenuChangeInput{Action: "add", ProductID: other}, domain.ErrNotFound},
	} {
		if _, err := k.svc.SaveChange(k.ctx, k.conn, c.in, k.e.user); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, quiere %v", name, err, c.want)
		}
	}

	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("96")})
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "nuez", Price: pesosPtr("0")}) // un extra gratis sí
	add := k.change(t, app.MenuChangeInput{Action: "add", ProductID: fresh})
	v, err := k.svc.Published(k.ctx, k.conn)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range v.Changes {
		got[c.Name] = c.Action + " " + c.Price.StringFixed(2)
	}
	if len(v.Changes) != 3 || got["Crepa dulce"] != "price 96.00" || got["Nuez"] != "price 0.00" || got["Nueva"] != "add 99.00" {
		t.Errorf("cambios por subir = %v", got)
	}
	for _, it := range v.Items {
		if it.ExternalID == "dulce" && (it.LinkedProductID == nil || *it.LinkedProductID != linked || it.CounterPrice == nil || !it.CounterPrice.Equal(*pesosPtr("80"))) {
			t.Errorf("la pareja no trae su precio de mostrador: %+v", it)
		}
	}
	// Volver al precio publicado es no tener cambio.
	if id := k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("90")}); id != 0 {
		t.Errorf("el precio publicado quedó como cambio %d", id)
	}
	if err := k.svc.DiscardChange(k.ctx, k.conn, add); err != nil {
		t.Error(err)
	}
	if err := k.svc.DiscardChange(k.ctx, k.conn, add); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("descartar dos veces: %v", err)
	}
	if k.uber.puts != 0 {
		t.Error("preparar cambios escribió en Uber")
	}
}

// Nada de esto se ve ni se toca desde otra empresa, con la conexión reciclada ni sin empresa.
func TestPlatformMenuInTheThreeCases(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "menu-aislado")
	k.manage(t, "pos")
	up := seedMenuUpload(t, k.st, k.e, k.conn, "uploaded")
	other := makeCompany(t, k.st, "menu-aislado-otra")
	// Algo pendiente de agotar: el barrido de otra empresa no lo puede mandar.
	k.exec(t, `insert into platform_item_availability (company_id, connection_id, external_id, name, manual_out, manual_by, manual_at)
		values ($1, $2, 'dulce', 'Crepa dulce', true, $3, now())`, k.e.company, k.conn, k.e.user)
	inTheThreeCases(t, k.e.company, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewPlatformMenuService(st, k.uber, k.reader, nil)
		avail := app.NewPlatformAvailabilityService(st, k.uber, "prueba", nil)
		_, e1 := svc.Published(ctx, k.conn)
		_, e2 := svc.SaveChange(ctx, k.conn, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("1")}, k.e.user)
		_, e3 := svc.Review(ctx, k.conn, &up)
		_, e4 := svc.Upload(ctx, k.conn, "x", nil, k.e.user)
		_, e5 := svc.Check(ctx, k.conn, up)
		_, e6 := svc.Uploads(ctx, k.conn)
		e7 := svc.SetManager(ctx, k.conn, "platform", k.e.user)
		e8 := svc.DiscardChange(ctx, k.conn, 1)
		for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8} {
			if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("operación %d: %v, quiere «no existe»", i+1, err)
			}
		}
		if _, err := avail.SetDishes(ctx, []app.PublishedDishRef{{ConnectionID: k.conn, ExternalID: "dulce"}}, true, k.e.user); err == nil {
			t.Error("agotó un platillo ajeno")
		}
		if got, err := avail.Dishes(ctx, "crepa"); err == nil && len(got) != 0 {
			t.Errorf("vio platillos ajenos: %+v", got)
		}
		if err := avail.Pass(ctx, other); err != nil {
			t.Errorf("barrido de la otra empresa: %v", err)
		}
	})
	if k.uber.puts != 0 || len(k.uber.items) != 0 {
		t.Fatal("una empresa ajena escribió en Uber")
	}
}

func TestPlatformMenuRoutes(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "menu-rutas")
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, MenuCache: cache.NewMenuCache(""), Broker: realtime.NewBroker(),
		Permissions: porRol(domain.PermissionsFor), PlatformMenu: k.svc, PlatformAvailability: k.avail, MenusPlataforma: k.reader})
	r := httpapi.Router(config.Config{}, jm, h, k.app)
	session := func(role string) string {
		id := makeUserIn(t, k.st, k.e.company, role+"_123", role)
		tok, err := jm.Issue(domain.User{ID: id, CompanyID: k.e.company, Name: role, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	admin, mesero := session("admin"), session("mesero")
	call := func(method, path, tok, body string) (int, string) {
		rec := do(t, r, method, "/api/v1"+path, tok, []byte(body), "application/json")
		return rec.Code, rec.Body.String()
	}
	base := "/admin/platform-menus/connections/" + itoa(int(k.conn))
	expect := func(method, path, tok, body string, code int, contains string) {
		t.Helper()
		if c, b := call(method, path, tok, body); c != code || !strings.Contains(b, contains) {
			t.Errorf("%s %s = %d %s; quiere %d con %q", method, path, c, b, code, contains)
		}
	}
	for _, x := range [][3]string{{"PUT", "/menu-manager", `{"manager":"pos"}`}, {"GET", "/published-menu", ""}, {"PUT", "/menu-changes", `{}`},
		{"DELETE", "/menu-changes/1", ""}, {"POST", "/menu-review", `{}`}, {"POST", "/menu-uploads", `{}`}, {"GET", "/menu-uploads", ""}, {"POST", "/menu-uploads/1/check", ""}} {
		expect(x[0], base+x[1], mesero, x[2], http.StatusForbidden, "")
	}
	expect("POST", base+"/menu-review", admin, `{}`, 409, "MENU_NOT_MANAGED_HERE")
	expect("PUT", base+"/menu-manager", admin, `{"manager":"pos"}`, 204, "")
	expect("GET", base+"/published-menu", admin, "", 200, `"changes":[]`)
	expect("GET", base+"/menu-uploads", admin, "", 200, `"uploads":[]`)
	expect("POST", base+"/menu-review", admin, `{}`, 200, `"changes":[],"skipped":[]`)
	expect("PUT", base+"/menu-changes", admin, `{"action":"price","externalId":"dulce","price":"95","manager":"pos"}`, 400, "")
	expect("PUT", base+"/menu-changes", admin, `{"action":"`+strings.Repeat("x", 20<<10)+`"}`, 400, "")
	expect("PUT", base+"/menu-changes", admin, `{"action":"price","externalId":"dulce","price":"95"}`, 200, `"id":`)
	expect("POST", base+"/menu-uploads", admin, `{"fingerprint":"vieja"}`, 409, "MENU_REVIEW_STALE")
	k.uber.putErr = domain.ErrPlatformMenuRejected
	_, body := call("POST", base+"/menu-review", admin, `{}`)
	var review app.MenuReview
	if err := json.Unmarshal([]byte(body), &review); err != nil {
		t.Fatal(err)
	}
	expect("POST", base+"/menu-uploads", admin, `{"fingerprint":"`+review.Fingerprint+`"}`, 502, "PLATFORM_MENU_REJECTED")
	// Agotar es de quien vende: con el permiso de «Se acabó», sin el de configurar.
	expect("GET", "/stock/platform-items", mesero, "", 200, `"items":[]`)
	expect("PUT", "/stock/platform-items", mesero, `{"refs":[]}`, 400, "")
	expect("PUT", "/stock/platform-items", mesero, `{"refs":[],"out":true}`, 400, "")
	// El límite de frecuencia: cada revisión baja el menú completo de la plataforma.
	limited := false
	for range 130 {
		if c, _ := call("POST", base+"/menu-review", admin, `{}`); c == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Error("revisar no tiene límite de frecuencia")
	}
}
