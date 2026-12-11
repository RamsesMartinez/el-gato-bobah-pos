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

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// tiendaUberFalsa hace de Uber para el estado de la tienda (spec 115): responde lo que se le pida y
// registra cada lectura y cada escritura, por tienda.
type tiendaUberFalsa struct {
	mu       sync.Mutex
	reading  domain.PlatformStoreReading
	readErr  error
	writeErr error
	reads    int
	gate     chan struct{} // si no es nil, cada lectura espera a que se cierre
	pauses   []*time.Time
	stores   []string
	prep     []int
}

func (f *tiendaUberFalsa) StoreStatus(_ context.Context, store string) (domain.PlatformStoreReading, error) {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	f.stores = append(f.stores, store)
	return f.reading, f.readErr
}

func (f *tiendaUberFalsa) SetStoreStatus(_ context.Context, store string, until *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	f.pauses = append(f.pauses, until)
	return nil
}

func (f *tiendaUberFalsa) SetPrepTime(_ context.Context, _ string, seconds int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	f.prep = append(f.prep, seconds)
	return nil
}

func (f *tiendaUberFalsa) count() (reads, writes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads, len(f.pauses) + len(f.prep)
}

// gestoresFijos entrega la MISMA tienda falsa a toda empresa: aquí se prueba qué hace el servicio,
// no de dónde sale el cliente.
type gestoresFijos struct{ m app.StoreStatusManager }

func (g gestoresFijos) StoreStatusManagerFor(context.Context, string) (app.StoreStatusManager, error) {
	if g.m == nil {
		return nil, domain.ErrPlataformaSinCredenciales
	}
	return g.m, nil
}

type relojMovil struct {
	mu sync.Mutex
	t  time.Time
}

func (r *relojMovil) now() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *relojMovil) add(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.t = r.t.Add(d)
}

// 14:00 en Ciudad de México.
var storeStatusNow = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)

type storeStatusKit struct {
	st, app *store.Store
	fake    *tiendaUberFalsa
	clock   *relojMovil
	svc     *app.PlatformStoreStatusService
}

func newStoreStatusKit(t *testing.T) *storeStatusKit {
	t.Helper()
	st := newTestStore(t)
	k := &storeStatusKit{st: st, app: appRoleStore(t), clock: &relojMovil{t: storeStatusNow},
		fake: &tiendaUberFalsa{reading: domain.PlatformStoreReading{Status: "ONLINE", PrepSeconds: new(900)}}}
	k.svc = app.NewPlatformStoreStatusService(k.app, gestoresFijos{k.fake}, k.clock.now)
	return k
}

func (k *storeStatusKit) tenant(t *testing.T, company int64) context.Context {
	t.Helper()
	ctx, release, err := k.app.AcquireTenant(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return ctx
}

func (k *storeStatusKit) auditCount(t *testing.T, action string, conn int64) int {
	t.Helper()
	var n int
	if err := k.st.Pool.QueryRow(context.Background(),
		`select count(*) from audit_events where action = $1 and entity_type = 'platform_connection' and entity_id = $2`,
		action, conn).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestStoreStatusListsOnlyActiveUberStores(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	activa, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-activa")
	inactiva, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-inactiva")
	if _, err := k.st.Pool.Exec(context.Background(), `update platform_connections set is_active = false where id = $1`, inactiva); err != nil {
		t.Fatal(err)
	}

	got, err := k.svc.List(k.tenant(t, defaultCompanyID))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ConnectionID != activa || got[0].Label != "Sucursal uber-activa" ||
		got[0].State != domain.StoreOpen || got[0].PrepTimeMinutes == nil || *got[0].PrepTimeMinutes != 15 ||
		!got[0].CheckedAt.Equal(storeStatusNow) {
		t.Fatalf("lista = %+v", got)
	}
	if k.fake.stores[0] != "uber-activa" {
		t.Fatalf("preguntó por la tienda %q", k.fake.stores[0])
	}

	// Una empresa sin tiendas recibe un arreglo, no null: la pantalla lo recorre.
	otra := makeCompany(t, k.st, "sin-tiendas-115")
	vacia, err := k.svc.List(k.tenant(t, otra))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(vacia); string(b) != "[]" {
		t.Fatalf("sin tiendas = %s", b)
	}
}

// Un fallo de Uber en una tienda no tumba la lista ni inventa un estado: va en `problem`.
func TestStoreStatusProblemsAreNamedNotGuessed(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	tiendaSinLlave(t, k.st, defaultCompanyID, "uber-falla")
	for _, c := range []struct {
		err  error
		want domain.StoreProblem
	}{
		{domain.ErrPlatformUnavailable, domain.StoreProblemUnavailable},
		{domain.ErrCredentialsMissingScopes, domain.StoreProblemMissingPermission},
		{domain.ErrCredentialsRejected, domain.StoreProblemCredentialsRejected},
		{domain.ErrCredentialsUnreadable, domain.StoreProblemNeedsRecapture},
		{domain.ErrPlataformaSinCredenciales, domain.StoreProblemNotConnected},
		{errors.New("cualquier otra cosa"), domain.StoreProblemUnavailable},
	} {
		k.fake.readErr = c.err
		k.svc.Forget(0)
		got, err := k.svc.List(k.tenant(t, defaultCompanyID))
		if err != nil {
			t.Fatalf("%v tumbó la lista: %v", c.err, err)
		}
		if len(got) != 1 || got[0].Problem != c.want || got[0].State != "" || got[0].Reason != "" {
			t.Errorf("%v → %+v; want problem %s sin estado", c.err, got, c.want)
		}
	}
}

// Varias tabletas en Pedidos no multiplican las consultas a Uber: 15 s de caché por tienda, que se
// borra al escribir y con el aviso.
func TestStoreStatusCachesFifteenSeconds(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-cache")
	ctx := k.tenant(t, defaultCompanyID)
	list := func() {
		t.Helper()
		if _, err := k.svc.List(ctx); err != nil {
			t.Fatal(err)
		}
	}
	list()
	list()
	if r, _ := k.fake.count(); r != 1 {
		t.Fatalf("dos consultas seguidas leyeron %d veces de Uber", r)
	}
	k.clock.add(16 * time.Second)
	list()
	if r, _ := k.fake.count(); r != 2 {
		t.Fatalf("pasados 16 s se leyó %d veces", r)
	}
	k.svc.Forget(conn)
	list()
	if r, _ := k.fake.count(); r != 3 {
		t.Fatalf("tras el aviso se leyó %d veces", r)
	}
	// Un fallo no se guarda: el reintento tiene que volver a preguntar.
	k.svc.Forget(conn)
	k.fake.readErr = domain.ErrPlatformUnavailable
	list()
	list()
	if r, _ := k.fake.count(); r != 5 {
		t.Fatalf("un fallo quedó en caché: %d lecturas", r)
	}
}

// El aviso de cambio llega a todas las tabletas a la vez: preguntan juntas y Uber recibe una sola
// lectura por tienda (revisión de código de la 115).
func TestSimultaneousReadsOfAStoreReachUberOnce(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	tiendaSinLlave(t, k.st, defaultCompanyID, "uber-juntas")
	k.fake.gate = make(chan struct{})
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, release, err := k.app.AcquireTenant(context.Background(), defaultCompanyID)
			if err != nil {
				t.Error(err)
				return
			}
			defer release()
			if _, err := k.svc.List(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(200 * time.Millisecond)
	close(k.fake.gate)
	wg.Wait()
	if r, _ := k.fake.count(); r != 1 {
		t.Fatalf("cinco tabletas a la vez leyeron %d veces de Uber", r)
	}
}

func TestPauseSendsTheReturnTimeAndLeavesTheAudit(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-pausa")
	cajero := makeUser(t, k.st, "cajero_pausa_115", "cajero")
	ctx := k.tenant(t, defaultCompanyID)

	if _, err := k.svc.Pause(ctx, conn, "45m", cajero); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("duración inventada: %v", err)
	}
	if _, w := k.fake.count(); w != 0 {
		t.Fatal("una duración inválida llegó a Uber")
	}

	k.fake.reading = domain.PlatformStoreReading{Status: "OFFLINE", OfflineReason: "PAUSED_BY_API_INTEGRATION"}
	got, err := k.svc.Pause(ctx, conn, "30m", cajero)
	if err != nil {
		t.Fatal(err)
	}
	if len(k.fake.pauses) != 1 || k.fake.pauses[0] == nil || !k.fake.pauses[0].Equal(storeStatusNow.Add(30*time.Minute)) {
		t.Fatalf("pausa mandada: %v", k.fake.pauses)
	}
	if got.State != domain.StoreClosed || got.Reason != domain.StoreReasonPausedByPOS {
		t.Fatalf("devolvió %+v en vez del estado releído", got)
	}
	var actor int64
	var store, duration, until string
	if err := k.st.Pool.QueryRow(context.Background(), `
		select actor_user_id, after->>'store', after->>'duration', after->>'until' from audit_events
		 where action = 'platform_store.paused' and entity_id = $1`, conn).Scan(&actor, &store, &duration, &until); err != nil {
		t.Fatal(err)
	}
	if actor != cajero || store != "Sucursal uber-pausa" || duration != "30m" || !strings.HasPrefix(until, "2026-12-10T20:30:00") {
		t.Fatalf("bitácora: %d %q %q %q", actor, store, duration, until)
	}

	// Pausar otra vez solo mueve la hora: no es un error.
	if _, err := k.svc.Pause(ctx, conn, "1h", cajero); err != nil || len(k.fake.pauses) != 2 {
		t.Fatalf("segunda pausa: %v %v", err, k.fake.pauses)
	}

	// «Resto del día» es a las 23:59 del negocio (05:59 UTC del día siguiente).
	if _, err := k.svc.Pause(ctx, conn, "rest_of_day", cajero); err != nil {
		t.Fatal(err)
	}
	if last := k.fake.pauses[2]; !last.Equal(time.Date(2026, 12, 11, 5, 59, 0, 0, time.UTC)) {
		t.Fatalf("resto del día = %v", last)
	}

	// Si Uber no confirma, no queda renglón: la bitácora diría que se pausó una tienda abierta.
	before := k.auditCount(t, "platform_store.paused", conn)
	k.fake.writeErr = domain.ErrPlatformUnavailable
	if _, err := k.svc.Pause(ctx, conn, "15m", cajero); !errors.Is(err, domain.ErrPlatformUnavailable) {
		t.Fatalf("fallo de Uber: %v", err)
	}
	if after := k.auditCount(t, "platform_store.paused", conn); after != before {
		t.Fatalf("quedó bitácora de una pausa que Uber no confirmó: %d → %d", before, after)
	}
}

func TestReopenAndPrepTime(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-reabre")
	gerente := makeUser(t, k.st, "gerente_reabre_115", "gerente")
	ctx := k.tenant(t, defaultCompanyID)

	if _, err := k.svc.Reopen(ctx, conn, gerente); err != nil {
		t.Fatal(err)
	}
	if len(k.fake.pauses) != 1 || k.fake.pauses[0] != nil {
		t.Fatalf("reabrir mandó %v", k.fake.pauses)
	}
	if n := k.auditCount(t, "platform_store.reopened", conn); n != 1 {
		t.Fatalf("bitácora de reabrir: %d", n)
	}

	for _, bad := range []int{0, 4, 7, 185} {
		if _, err := k.svc.SetPrepTime(ctx, conn, bad, gerente); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%d min: %v", bad, err)
		}
	}
	if len(k.fake.prep) != 0 {
		t.Fatal("un tiempo inválido llegó a Uber")
	}
	// El «antes» sale de la última lectura (15 min).
	if _, err := k.svc.List(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := k.svc.SetPrepTime(ctx, conn, 20, gerente); err != nil {
		t.Fatal(err)
	}
	if len(k.fake.prep) != 1 || k.fake.prep[0] != 1200 {
		t.Fatalf("mandó %v", k.fake.prep)
	}
	var antes, despues int
	if err := k.st.Pool.QueryRow(context.Background(), `
		select (before->>'minutes')::int, (after->>'minutes')::int from audit_events
		 where action = 'platform_store.prep_time_changed' and entity_id = $1`, conn).Scan(&antes, &despues); err != nil {
		t.Fatal(err)
	}
	if antes != 15 || despues != 20 {
		t.Fatalf("bitácora %d → %d", antes, despues)
	}
}

// La conexión se lee bajo RLS: la de otra empresa, con una conexión reciclada o sin empresa no se
// lista ni se pausa, y Uber nunca se entera.
func TestStoreStatusIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-ajena")
	otra := makeCompany(t, k.st, "otra-115")
	inTheThreeCases(t, defaultCompanyID, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewPlatformStoreStatusService(st, gestoresFijos{k.fake}, k.clock.now)
		list, err := svc.List(ctx)
		if err == nil && len(list) != 0 {
			t.Fatalf("listó tiendas ajenas: %+v", list)
		}
		_, w0 := k.fake.count()
		if _, err := svc.Pause(ctx, conn, "15m", 0); err == nil {
			t.Fatal("pausó la tienda de otra empresa")
		}
		if _, err := svc.Reopen(ctx, conn, 0); err == nil {
			t.Fatal("reabrió la tienda de otra empresa")
		}
		if _, err := svc.SetPrepTime(ctx, conn, 20, 0); err == nil {
			t.Fatal("cambió el tiempo de otra empresa")
		}
		if _, w := k.fake.count(); w != w0 {
			t.Fatal("una escritura sobre una tienda ajena llegó a Uber")
		}
	})
}

// En desarrollo, con la simulación encendida, el estado vive en memoria para probar la pantalla.
func TestSimulatedStoreStatus(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-simulada")
	svc := app.NewPlatformStoreStatusService(k.app, gestoresFijos{}, k.clock.now)
	svc.Simulate()
	ctx := k.tenant(t, defaultCompanyID)

	got, err := svc.List(ctx)
	if err != nil || len(got) != 1 || got[0].State != domain.StoreOpen || got[0].PrepTimeMinutes == nil || *got[0].PrepTimeMinutes != 15 {
		t.Fatalf("simulada al empezar: %+v %v", got, err)
	}
	p, err := svc.Pause(ctx, conn, "30m", 0)
	if err != nil || p.State != domain.StoreClosed || p.Reason != domain.StoreReasonPausedByPOS || !p.Reopenable ||
		p.PausedUntil == nil || !p.PausedUntil.Equal(storeStatusNow.Add(30*time.Minute)) {
		t.Fatalf("simulada pausada: %+v %v", p, err)
	}
	if r, err := svc.Reopen(ctx, conn, 0); err != nil || r.State != domain.StoreOpen {
		t.Fatalf("simulada reabierta: %+v %v", r, err)
	}
	if r, err := svc.SetPrepTime(ctx, conn, 25, 0); err != nil || *r.PrepTimeMinutes != 25 {
		t.Fatalf("simulada con 25 min: %+v %v", r, err)
	}
}

// Por el router real: quién puede ver, pausar y cambiar el tiempo.
func TestStoreStatusHTTP(t *testing.T) {
	t.Parallel()
	k := newStoreStatusKit(t)
	conn, _ := tiendaSinLlave(t, k.st, defaultCompanyID, "uber-http")
	otra := makeCompany(t, k.st, "otra-http-115")
	ajena, _ := tiendaSinLlave(t, k.st, otra, "uber-http-ajena")

	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	broker := realtime.NewBroker()
	h := httpapi.NewHandlers(httpapi.Deps{
		JWT: jm, MenuCache: cache.NewMenuCache(""), Broker: broker,
		Permissions:         porRol(domain.PermissionsFor),
		PlatformStoreStatus: k.svc,
	})
	// Con el rol de la app, como en producción: con el owner, RLS no aplica y la tienda ajena
	// «existiría».
	r := httpapi.Router(config.Config{}, jm, h, k.app)
	token := func(username, role string) string {
		id := makeUser(t, k.st, username, role)
		tok, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: username, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	mesero, cajero, gerente := token("mesero_115", "mesero"), token("cajero_115", "cajero"), token("gerente_115", "gerente")
	call := func(method, path, tok, body string) int {
		return do(t, r, method, "/api/v1"+path, tok, []byte(body), "application/json").Code
	}
	base := "/platform-stores/" + itoa(int(conn))

	rec := do(t, r, http.MethodGet, "/api/v1/platform-stores/status", mesero, nil, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connectionId":`+itoa(int(conn))) {
		t.Fatalf("mesero no ve el estado: %d %s", rec.Code, rec.Body)
	}
	if c := call(http.MethodPost, base+"/pause", mesero, `{"duration":"30m"}`); c != http.StatusForbidden {
		t.Fatalf("mesero pausó: %d", c)
	}
	if c := call(http.MethodPost, base+"/pause", cajero, `{"duration":"30m"}`); c != http.StatusOK {
		t.Fatalf("cajero no pudo pausar: %d", c)
	}
	if c := call(http.MethodPost, base+"/pause", cajero, `{"duration":"forever"}`); c != http.StatusBadRequest {
		t.Fatalf("duración inválida: %d", c)
	}
	if c := call(http.MethodPost, "/platform-stores/"+itoa(int(ajena))+"/pause", cajero, `{"duration":"30m"}`); c != http.StatusNotFound {
		t.Fatalf("tienda de otra empresa: %d", c)
	}
	if c := call(http.MethodPost, base+"/reopen", cajero, ``); c != http.StatusOK {
		t.Fatalf("cajero no pudo reabrir: %d", c)
	}
	if c := call(http.MethodPut, base+"/prep-time", cajero, `{"minutes":20}`); c != http.StatusForbidden {
		t.Fatalf("cajero cambió el tiempo: %d", c)
	}
	if c := call(http.MethodPut, base+"/prep-time", gerente, `{"minutes":20}`); c != http.StatusOK {
		t.Fatalf("gerente no pudo cambiar el tiempo: %d", c)
	}
	k.fake.writeErr = domain.ErrPlatformStoreReopenBlocked
	if c := call(http.MethodPost, base+"/reopen", cajero, ``); c != http.StatusConflict {
		t.Fatalf("reabrir bloqueado por Uber: %d", c)
	}
}
