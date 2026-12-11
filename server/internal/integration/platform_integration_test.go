//go:build integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// uberIntegracionFalsa hace de Uber para la integración de la tienda (spec 116) y registra cada
// llamada.
type uberIntegracionFalsa struct {
	mu        sync.Mutex
	stores    []domain.MerchantStore
	config    domain.PlatformIntegration
	writeErr  error
	removeErr error
	onRemove  func() // si no es nil, corre dentro de RemoveIntegration (p. ej. cancelar el request)
	calls     []string
}

func (f *uberIntegracionFalsa) log(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}
func (f *uberIntegracionFalsa) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

func (f *uberIntegracionFalsa) AuthorizeURL(redirect, state, challenge string) string {
	return "https://login.example/authorize?" + url.Values{"redirect_uri": {redirect}, "state": {state}, "code_challenge": {challenge}}.Encode()
}
func (f *uberIntegracionFalsa) ExchangeCode(context.Context, string, string, string) (string, error) {
	f.log("exchange")
	return "USER-TOKEN", nil
}
func (f *uberIntegracionFalsa) MerchantStores(context.Context, string) ([]domain.MerchantStore, error) {
	f.log("stores")
	return f.stores, nil
}
func (f *uberIntegracionFalsa) ActivateIntegration(_ context.Context, tok, store, integrator, brand string) error {
	f.log("activate " + tok + " " + store + " " + integrator + " " + brand)
	return f.writeErr
}
func (f *uberIntegracionFalsa) IntegrationConfig(context.Context, string) (domain.PlatformIntegration, error) {
	f.log("config")
	return f.config, nil
}
func (f *uberIntegracionFalsa) UpdateIntegration(_ context.Context, store string, o, d *bool) error {
	f.log("update " + store)
	if f.writeErr != nil {
		return f.writeErr
	}
	if o != nil {
		f.config.OrdersEnabled = *o
	}
	if d != nil {
		f.config.DeliveryNotices = *d
	}
	return nil
}
func (f *uberIntegracionFalsa) RemoveIntegration(_ context.Context, store string) error {
	f.log("remove " + store)
	if f.onRemove != nil {
		f.onRemove()
	}
	return f.removeErr
}

type integradoresFijos struct{ m app.IntegrationManager }

func (g integradoresFijos) IntegrationManagerFor(context.Context, string) (app.IntegrationManager, error) {
	return g.m, nil
}

type integrationKit struct {
	st, app *store.Store
	fake    *uberIntegracionFalsa
	svc     *app.UberIntegrationService
	admin   int64
}

func newIntegrationKit(t *testing.T, admin string) *integrationKit {
	t.Helper()
	st := newTestStore(t)
	k := &integrationKit{st: st, app: appRoleStore(t), fake: &uberIntegracionFalsa{}}
	k.svc = app.NewUberIntegrationService(k.app, integradoresFijos{k.fake}, "https://app.example", nil)
	k.admin = makeUser(t, st, admin, "admin")
	return k
}

func (k *integrationKit) tenant(t *testing.T, company int64) context.Context {
	t.Helper()
	ctx, release, err := k.app.AcquireTenant(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return ctx
}

func (k *integrationKit) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := k.st.Pool.QueryRow(context.Background(), `select count(*) from audit_events where action = $1 and actor_user_id = $2`,
		action, k.admin).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// connect recorre el flujo completo: inicio, regreso y activar.
func (k *integrationKit) connect(t *testing.T, ctx context.Context, company int64, storeID string) (app.ConnectedStore, error) {
	t.Helper()
	link, err := k.svc.Start(ctx, company, k.admin)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	ret, err := k.svc.Return(ctx, company, k.admin, u.Query().Get("state"), "CODE", "")
	if err != nil {
		t.Fatal(err)
	}
	return k.svc.Activate(ctx, company, k.admin, ret.Attempt, storeID)
}

func TestConnectingAStoreCreatesItWithItsBranchAndAudit(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_alta")
	k.fake.stores = []domain.MerchantStore{{ExternalStoreID: "uber-116-nueva", Name: "  Tienda   Nueva  ", Address: "Calle 1"}}
	ctx := k.tenant(t, defaultCompanyID)

	got, err := k.connect(t, ctx, defaultCompanyID, "uber-116-nueva")
	if err != nil {
		t.Fatal(err)
	}
	var label string
	var active bool
	var branch int64
	if err := k.st.Pool.QueryRow(context.Background(),
		`select label, is_active, branch_id from platform_connections where id = $1 and company_id = $2`,
		got.ConnectionID, defaultCompanyID).Scan(&label, &active, &branch); err != nil {
		t.Fatal(err)
	}
	if label != "Tienda Nueva" || !active || branch == 0 || got.Reactivated {
		t.Fatalf("conexión %q activa=%v sucursal=%d %+v", label, active, branch, got)
	}
	last := k.fake.calls[len(k.fake.calls)-1]
	if last != "activate USER-TOKEN uber-116-nueva egb-"+itoa(int(got.ConnectionID))+" egb-c1" {
		t.Fatalf("activó con %q", last)
	}
	if k.audits(t, "platform_store.connected") != 1 {
		t.Fatal("no quedó bitácora de la conexión")
	}
}

// Reconectar una tienda desconectada la reactiva con su sucursal y su emparejamiento; un doble toque
// no revienta la llave única.
func TestReconnectingReactivatesAndADoubleTapDoesNotFail(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_re")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-116-re")
	if _, err := k.st.Pool.Exec(context.Background(), `update platform_connections set is_active = false where id = $1`, conn); err != nil {
		t.Fatal(err)
	}
	k.fake.stores = []domain.MerchantStore{{ExternalStoreID: "uber-116-re", Name: "Nombre de hoy"}}
	ctx := k.tenant(t, defaultCompanyID)
	got, err := k.connect(t, ctx, defaultCompanyID, "uber-116-re")
	if err != nil {
		t.Fatal(err)
	}
	if got.ConnectionID != conn || !got.Reactivated || got.Label != "Nombre de hoy" {
		t.Fatalf("reconectar: %+v (conexión %d)", got, conn)
	}
	again, err := k.connect(t, ctx, defaultCompanyID, "uber-116-re")
	if err != nil || again.ConnectionID != conn {
		t.Fatalf("segunda vez: %+v %v", again, err)
	}
}

// Con la misma tienda activa en dos negocios, los avisos de Uber se vuelven ambiguos y dejan de
// entrar en los dos (revisión de arquitectura): se rechaza sin hablar con Uber.
func TestAStoreActiveInAnotherCompanyIsRefused(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_otra")
	otra := makeCompany(t, k.st, "otra-116-tomada")
	tiendaSinLlave(t, k.st, otra, "uber-116-tomada")
	k.fake.stores = []domain.MerchantStore{{ExternalStoreID: "uber-116-tomada", Name: "Tomada"}}
	ctx := k.tenant(t, defaultCompanyID)
	if _, err := k.connect(t, ctx, defaultCompanyID, "uber-116-tomada"); !errors.Is(err, domain.ErrPlatformStoreTaken) {
		t.Fatalf("err %v", err)
	}
	if strings.Contains(strings.Join(k.fake.calls, ","), "activate") {
		t.Fatal("se activó en Uber una tienda de otro negocio")
	}
	var n int
	_ = k.st.Pool.QueryRow(context.Background(), `select count(*) from platform_connections where external_store_id = 'uber-116-tomada'`).Scan(&n)
	if n != 1 {
		t.Fatalf("hay %d conexiones de la tienda", n)
	}
}

// Si Uber no confirma, no queda tienda ni bitácora.
func TestActivationFailureLeavesNothing(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_falla")
	k.fake.stores = []domain.MerchantStore{{ExternalStoreID: "uber-116-falla", Name: "Falla"}}
	k.fake.writeErr = domain.ErrPlatformUnavailable
	ctx := k.tenant(t, defaultCompanyID)
	if _, err := k.connect(t, ctx, defaultCompanyID, "uber-116-falla"); !errors.Is(err, domain.ErrPlatformUnavailable) {
		t.Fatalf("err %v", err)
	}
	var n int
	_ = k.st.Pool.QueryRow(context.Background(), `select count(*) from platform_connections where external_store_id = 'uber-116-falla'`).Scan(&n)
	if n != 0 || k.audits(t, "platform_store.connected") != 0 {
		t.Fatalf("quedaron %d conexiones o bitácora", n)
	}
}

func TestUpdateWritesBeforeAndAfter(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_cambio")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-116-cambio")
	k.fake.config = domain.PlatformIntegration{OrdersEnabled: true, DeliveryNotices: true}
	ctx := k.tenant(t, defaultCompanyID)
	off := false
	got, err := k.svc.Update(ctx, conn, &off, nil, k.admin)
	if err != nil || got.OrdersEnabled || !got.DeliveryNotices {
		t.Fatalf("%+v %v", got, err)
	}
	var before, after bool
	if err := k.st.Pool.QueryRow(context.Background(), `select (before->>'ordersEnabled')::boolean, (after->>'ordersEnabled')::boolean
		from audit_events where action = 'platform_store.integration_changed' and entity_id = $1`, conn).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	if !before || after {
		t.Fatalf("bitácora %v → %v", before, after)
	}
	k.fake.writeErr = domain.ErrPlatformUnavailable
	if _, err := k.svc.Update(ctx, conn, nil, &off, k.admin); !errors.Is(err, domain.ErrPlatformUnavailable) {
		t.Fatalf("err %v", err)
	}
	if k.audits(t, "platform_store.integration_changed") != 1 {
		t.Fatal("quedó bitácora de un cambio que Uber no confirmó")
	}
}

func TestDisconnect(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_desc")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-116-desc")
	ctx := k.tenant(t, defaultCompanyID)
	active := func() bool {
		var a bool
		_ = k.st.Pool.QueryRow(context.Background(), `select is_active from platform_connections where id = $1`, conn).Scan(&a)
		return a
	}

	if err := k.svc.Disconnect(ctx, conn, "otra tienda", k.admin); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("nombre equivocado: %v", err)
	}

	// Con un pedido por aceptar no se desconecta, no se habla con Uber y la tienda sigue activa.
	pendiente := pendienteDirecto(t, k.st, defaultCompanyID, conn, "116-pend", time.Now().Add(5*time.Minute))
	err := k.svc.Disconnect(ctx, conn, "sucursal UBER-116-desc", k.admin)
	var pend domain.PendingOrdersError
	if !errors.As(err, &pend) || pend.Count != 1 || !active() || k.fake.n() != 0 {
		t.Fatalf("con pendiente: %v activa=%v llamadas=%v", err, active(), k.fake.calls)
	}
	if _, err := k.st.Pool.Exec(context.Background(), `update platform_incoming_orders set state = 'cancelado', settled_at = now() where id = $1`, pendiente); err != nil {
		t.Fatal(err)
	}

	// Si Uber no confirma, la tienda vuelve a quedar activa y no hay bitácora.
	k.fake.removeErr = domain.ErrPlatformUnavailable
	if err := k.svc.Disconnect(ctx, conn, "Sucursal uber-116-desc", k.admin); !errors.Is(err, domain.ErrPlatformUnavailable) || !active() {
		t.Fatalf("Uber falla: %v activa=%v", err, active())
	}
	if k.audits(t, "platform_store.disconnected") != 0 {
		t.Fatal("bitácora de una desconexión que Uber no confirmó")
	}

	// Uber dice que ya no estaba conectada: el POS la apaga igual.
	k.fake.removeErr = domain.ErrPlatformStoreNotConnected
	if err := k.svc.Disconnect(ctx, conn, "Sucursal uber-116-desc", k.admin); err != nil || active() {
		t.Fatalf("desconectar: %v activa=%v", err, active())
	}
	if k.audits(t, "platform_store.disconnected") != 1 {
		t.Fatal("sin bitácora")
	}
	// Desconectada ya no existe para estas operaciones.
	if _, err := k.svc.Integration(ctx, conn); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("leer una desconectada: %v", err)
	}
}

// Uber cancela solo el pedido que nadie aceptó y no avisa (issue #468): la fila sigue `pendiente`
// días después. Vencido su plazo ya no es «por aceptar» y no debe impedir desconectar.
func TestAnExpiredPendingOrderDoesNotBlockDisconnecting(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_118_venc")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-118-venc")
	ctx := k.tenant(t, defaultCompanyID)

	pendienteDirecto(t, k.st, defaultCompanyID, conn, "118-vencido", time.Now().Add(-48*time.Hour))
	viva := pendienteDirecto(t, k.st, defaultCompanyID, conn, "118-vivo", time.Now().Add(5*time.Minute))
	err := k.svc.Disconnect(ctx, conn, "Sucursal uber-118-venc", k.admin)
	var pend domain.PendingOrdersError
	if !errors.As(err, &pend) || pend.Count != 1 {
		t.Fatalf("el vencido contó como por aceptar (debía contar solo el vivo): %v", err)
	}
	if _, err := k.st.Pool.Exec(context.Background(), `update platform_incoming_orders set state = 'cancelado', settled_at = now() where id = $1`, viva); err != nil {
		t.Fatal(err)
	}
	if err := k.svc.Disconnect(ctx, conn, "Sucursal uber-118-venc", k.admin); err != nil {
		t.Fatalf("un pedido vencido bloqueó la desconexión: %v", err)
	}
}

// La tienda de otra empresa no se lee, no se cambia ni se desconecta, y Uber nunca se entera; y una
// tienda tomada no se ve desde una conexión sin empresa.
func TestIntegrationIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_rls")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-116-ajena")
	otra := makeCompany(t, k.st, "otra-116-rls")
	inTheThreeCases(t, defaultCompanyID, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewUberIntegrationService(st, integradoresFijos{k.fake}, "https://app.example", nil)
		before := k.fake.n()
		if _, err := svc.Integration(ctx, conn); err == nil {
			t.Fatal("leyó la tienda de otra empresa")
		}
		on := true
		if _, err := svc.Update(ctx, conn, &on, nil, 0); err == nil {
			t.Fatal("cambió la tienda de otra empresa")
		}
		if err := svc.Disconnect(ctx, conn, "Sucursal uber-116-ajena", 0); err == nil {
			t.Fatal("desconectó la tienda de otra empresa")
		}
		if k.fake.n() != before {
			t.Fatal("una operación sobre una tienda ajena llegó a Uber")
		}
	})
	var active bool
	_ = k.st.Pool.QueryRow(context.Background(), `select is_active from platform_connections where id = $1`, conn).Scan(&active)
	if !active {
		t.Fatal("la tienda ajena quedó apagada")
	}
}

// Quitar del POS una tienda de Uber que sigue conectada dejaría a Uber mandando pedidos a nadie.
func TestAnActiveUberStoreCannotBeRemoved(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_quitar")
	otra := makeCompany(t, k.st, "con-acceso-116")
	conn, plat := tiendaSinLlave(t, k.st, otra, "uber-116-quitar")
	if _, err := k.st.Pool.Exec(context.Background(), `insert into platform_credentials (company_id, delivery_platform_id, client_id, client_secret_encrypted, updated_by)
		values ($1, $2, 'client-id-de-prueba-116', decode(repeat('ab', 64), 'hex'), $3)`, otra, plat, makeUserIn(t, k.st, otra, "admin_116_q", "admin")); err != nil {
		t.Fatal(err)
	}
	svc := app.NewMenusDePlataformaService(k.app, nil, nil)
	ctx := k.tenant(t, otra)
	if err := svc.BorrarConexion(ctx, conn); !errors.Is(err, domain.ErrPlatformStoreStillConnected) {
		t.Fatalf("quitar activa: %v", err)
	}
	if _, err := k.st.Pool.Exec(context.Background(), `update platform_connections set is_active = false where id = $1`, conn); err != nil {
		t.Fatal(err)
	}
	if err := svc.BorrarConexion(ctx, conn); err != nil {
		t.Fatalf("quitar desconectada: %v", err)
	}
}

// Por el router real: conectar, cambiar y desconectar piden las credenciales; ver, configurar.
func TestIntegrationHTTPPermissions(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_http")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-116-http")
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	h := httpapi.NewHandlers(httpapi.Deps{
		JWT: jm, MenuCache: cache.NewMenuCache(""), Broker: realtime.NewBroker(),
		Permissions:     porRol(domain.PermissionsFor),
		UberIntegration: k.svc,
	})
	r := httpapi.Router(config.Config{}, jm, h, k.app)
	token := func(id int64, username, role string) string {
		tok, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: username, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	gerente := token(makeUser(t, k.st, "gerente_116", "gerente"), "gerente_116", "gerente")
	admin := token(k.admin, "admin_116_http", "admin")
	do := func(tok, method, path, body string) int {
		req := httptest.NewRequest(method, "/api/v1/admin/platform-menus"+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	id := itoa(int(conn))
	for _, c := range []struct {
		tok, method, path, body string
		want                    int
	}{
		{gerente, "GET", "/connections/" + id + "/integration", "", 200},
		{gerente, "PATCH", "/connections/" + id + "/integration", `{"ordersEnabled":false}`, 403},
		{gerente, "DELETE", "/connections/" + id + "/integration", `{"confirm":"x"}`, 403},
		{gerente, "POST", "/uber/connect/start", "", 403},
		{gerente, "POST", "/uber/connect/return", `{"state":"x","code":"y"}`, 403},
		{admin, "POST", "/uber/connect/start", "", 200},
		{admin, "POST", "/uber/connect/return", `{"state":"inventado","code":"y"}`, 400},
		{admin, "PATCH", "/connections/" + id + "/integration", `{}`, 400},
	} {
		if got := do(c.tok, c.method, c.path, c.body); got != c.want {
			t.Errorf("%s %s → %d, quiere %d", c.method, c.path, got, c.want)
		}
	}
	if k.fake.n() != 1 { // solo la lectura del gerente
		t.Fatalf("llamadas a Uber: %v", k.fake.calls)
	}
}

// El regreso está limitado por IP además de por usuario: es la ruta que recibe lo que trae una URL.
func TestUberReturnIsRateLimited(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_limite")
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	h := httpapi.NewHandlers(httpapi.Deps{
		JWT: jm, MenuCache: cache.NewMenuCache(""), Broker: realtime.NewBroker(),
		Permissions: porRol(domain.PermissionsFor), UberIntegration: k.svc,
	})
	r := httpapi.Router(config.Config{}, jm, h, k.app)
	tok, _ := jm.Issue(domain.User{ID: k.admin, CompanyID: defaultCompanyID, Name: "a", Role: "admin"})
	var last int
	for range 31 {
		req := httptest.NewRequest("POST", "/api/v1/admin/platform-menus/uber/connect/return", strings.NewReader(`{"state":"x","code":"y"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		last = w.Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("el regreso 31 respondió %d", last)
	}
}

// Si el request se corta mientras Uber responde, la tienda vuelve a quedar activa: el rollback no
// puede depender del contexto que se acaba de cancelar (revisión de código).
func TestDisconnectRollsBackEvenIfTheRequestWasCanceled(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_corte")
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-116-corte")
	base := k.tenant(t, defaultCompanyID)
	ctx, cancel := context.WithCancel(base)
	k.fake.onRemove = cancel
	k.fake.removeErr = context.Canceled
	if err := k.svc.Disconnect(ctx, conn, "Sucursal uber-116-corte", k.admin); err == nil {
		t.Fatal("desconectó sin respuesta de Uber")
	}
	var active bool
	_ = k.st.Pool.QueryRow(context.Background(), `select is_active from platform_connections where id = $1`, conn).Scan(&active)
	if !active {
		t.Fatal("la tienda quedó apagada en el POS y conectada en Uber")
	}
}

// Una tienda de Uber sin acceso a la app capturado no se puede desconectar desde aquí (no hay con
// qué hablarle a Uber), así que sí se puede quitar.
func TestAnActiveUberStoreWithoutCredentialsCanBeRemoved(t *testing.T) {
	t.Parallel()
	k := newIntegrationKit(t, "admin_116_sinacceso")
	otra := makeCompany(t, k.st, "sin-acceso-116")
	conn, _ := tiendaSinLlave(t, k.st, otra, "uber-116-sinacceso")
	svc := app.NewMenusDePlataformaService(k.app, nil, nil)
	if err := svc.BorrarConexion(k.tenant(t, otra), conn); err != nil {
		t.Fatalf("quitar sin acceso: %v", err)
	}
}
