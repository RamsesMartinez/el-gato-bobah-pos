//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// incomingSoundVersion es la migración del sonido del aviso (spec 112).
// PROVISIONAL: se mueve al siguiente número libre de develop al fusionar, y esta constante con ella.
const incomingSoundVersion = 146

// LA MIGRACIÓN SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV): toda empresa queda con el
// aviso de hoy (timbre, 2 s, máximo) y toda plataforma «igual que el base»; los rangos no dejan mudo
// el aviso; el Down y el Up de nuevo no pierden nada que el Up no vuelva a poner.
func TestMigrationIncomingSoundOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()

	start := versionDeEsquema(t, st)
	if start < incomingSoundVersion-1 {
		migrarArriba(t, st.Pool)
	}
	migrarAbajoHasta(t, st.Pool, incomingSoundVersion-1)
	t.Cleanup(func() {
		if versionDeEsquema(t, st) < start {
			migrarArriba(t, st.Pool)
		}
	})
	makeCompany(t, st, "mig-sonido-b")
	migrarArriba(t, st.Pool)

	var empresas, distintas int
	if err := st.Pool.QueryRow(ctx, `select count(*), count(*) filter (where incoming_sound <> 'chime'
		or incoming_sound_every_s <> 2 or incoming_sound_volume <> 100) from business_settings`).Scan(&empresas, &distintas); err != nil {
		t.Fatal(err)
	}
	var conEmpresas int
	if err := st.Pool.QueryRow(ctx, `select count(distinct company_id) from delivery_platforms`).Scan(&conEmpresas); err != nil {
		t.Fatal(err)
	}
	if conEmpresas < 2 {
		t.Fatalf("la prueba necesita dos empresas con plataformas; hay %d", conEmpresas)
	}
	if empresas == 0 || distintas != 0 {
		t.Fatalf("%d de %d empresas no quedaron con el aviso de hoy al subir", distintas, empresas)
	}
	var propias int
	if err := st.Pool.QueryRow(ctx, `select count(*) from delivery_platforms where incoming_sound is not null`).Scan(&propias); err != nil {
		t.Fatal(err)
	}
	if propias != 0 {
		t.Fatalf("%d plataformas nacieron con sonido propio; tenían que quedar «igual que el base»", propias)
	}
	for _, malo := range []string{
		`update business_settings set incoming_sound_volume = 0`,
		`update business_settings set incoming_sound_every_s = 1`,
		`update business_settings set incoming_sound_every_s = 60`,
	} {
		tx, err := st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, malo)
		_ = tx.Rollback(ctx)
		if err == nil {
			t.Errorf("la base aceptó %q: el aviso podría quedar mudo o perderse entre repeticiones", malo)
		}
	}
}

// soundCompany: una empresa con su fila de ajustes, Uber Eats con una tienda conectada y un admin.
func soundCompany(t *testing.T, st *store.Store, slug string) empresaConTiendas {
	t.Helper()
	e := seedCompanyWithStores(t, st, slug, 1)
	if err := st.WithTenant(context.Background(), e.company, func(q *db.Queries) error {
		return q.SeedBusinessSettings(context.Background(), slug)
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

func soundCtx(t *testing.T, st *store.Store, company int64) context.Context {
	t.Helper()
	ctx, soltar, err := st.AcquireTenant(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(soltar)
	return ctx
}

// GUARDAR Y LEER EL AVISO: sin configurar es el de hoy y solo ofrece las plataformas con tienda; lo
// guardado queda en la bitácora; lo que no está en la lista se rechaza sin tocar lo guardado.
func TestIncomingSoundSettingsSaveAndReject(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ast := appRoleStore(t)
	e := soundCompany(t, st, "sonido-a")
	otra := soundCompany(t, st, "sonido-otra")
	svc := app.NewIncomingSoundService(ast)
	ctx := soundCtx(t, ast, e.company)

	got, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sound != "chime" || got.EverySeconds != 2 || got.Volume != 100 {
		t.Fatalf("sin configurar el aviso no es el de hoy: %+v", got)
	}
	if len(got.Platforms) != 1 || got.Platforms[0].Name != "Uber Eats" || got.Platforms[0].Sound != nil {
		t.Fatalf("solo Uber Eats tiene tienda conectada; se ofrecen %+v", got.Platforms)
	}

	want := domain.IncomingSoundSettings{Sound: "bell", EverySeconds: 5, Volume: 50,
		Platforms: []domain.PlatformSound{{PlatformID: int64(e.platform), Sound: new("siren")}}}
	saved, err := svc.SetSettings(ctx, e.user, want)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Sound != "bell" || saved.EverySeconds != 5 || saved.Volume != 50 || *saved.Platforms[0].Sound != "siren" {
		t.Fatalf("lo guardado no es lo que se pidió: %+v", saved)
	}
	var auditados int
	if err := st.Pool.QueryRow(context.Background(), `select count(*) from audit_events
		where action = 'settings.incoming_sound' and actor_user_id = $1`, e.user).Scan(&auditados); err != nil {
		t.Fatal(err)
	}
	if auditados != 1 {
		t.Fatalf("el cambio dejó %d renglones en la bitácora; quiere 1", auditados)
	}

	malos := map[string]domain.IncomingSoundSettings{
		"volumen 0":              {Sound: "chime", EverySeconds: 2, Volume: 0},
		"cada 1 s":               {Sound: "chime", EverySeconds: 1, Volume: 100},
		"sonido inventado":       {Sound: "uber", EverySeconds: 2, Volume: 100},
		"plataforma ajena":       {Sound: "chime", EverySeconds: 2, Volume: 100, Platforms: []domain.PlatformSound{{PlatformID: int64(otra.platform)}}},
		"id fuera de smallint":   {Sound: "chime", EverySeconds: 2, Volume: 100, Platforms: []domain.PlatformSound{{PlatformID: 40000}}},
		"plataforma inexistente": {Sound: "chime", EverySeconds: 2, Volume: 100, Platforms: []domain.PlatformSound{{PlatformID: 32000}}},
	}
	for nombre, v := range malos {
		if _, err := svc.SetSettings(ctx, e.user, v); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: dio %v; quiere ErrValidation", nombre, err)
		}
	}
	after, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Sound != "bell" || after.Volume != 50 || *after.Platforms[0].Sound != "siren" {
		t.Fatalf("un cambio rechazado dejó algo a medias: %+v", after)
	}
	// Una plataforma que no viene en el cambio conserva su sonido.
	kept, err := svc.SetSettings(ctx, e.user, domain.IncomingSoundSettings{Sound: "low", EverySeconds: 2, Volume: 100})
	if err != nil {
		t.Fatal(err)
	}
	if kept.Sound != "low" || kept.Platforms[0].Sound == nil || *kept.Platforms[0].Sound != "siren" {
		t.Fatalf("omitir una plataforma le borró su sonido: %+v", kept)
	}
}

// UNA EMPRESA SIN FILA DE AJUSTES no responde «guardado» sin guardar nada.
func TestIncomingSoundWithoutBusinessRowIsRejected(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ast := appRoleStore(t)
	sin := makeCompany(t, st, "sonido-sin-fila")
	user := makeUserIn(t, st, sin, "sonido-sin-fila-admin", "admin")
	ctx := soundCtx(t, ast, sin)
	if _, err := app.NewIncomingSoundService(ast).SetSettings(ctx, user,
		domain.IncomingSoundSettings{Sound: "bell", EverySeconds: 2, Volume: 100}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("sin fila de ajustes dio %v; quiere ErrValidation", err)
	}
}

// AISLAMIENTO EN LOS TRES CASOS DONDE RLS YA FALLÓ: otra empresa, conexión reciclada y sin empresa no
// ven el aviso ni las plataformas de la owner, y no pueden cambiarlos.
func TestIncomingSoundIsIsolated(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ast := appRoleStore(t)
	owner := soundCompany(t, st, "sonido-duena")
	otra := soundCompany(t, st, "sonido-ajena")
	if _, err := app.NewIncomingSoundService(ast).SetSettings(soundCtx(t, ast, owner.company), owner.user,
		domain.IncomingSoundSettings{Sound: "marimba", EverySeconds: 10, Volume: 25,
			Platforms: []domain.PlatformSound{{PlatformID: int64(owner.platform), Sound: new("low")}}}); err != nil {
		t.Fatal(err)
	}

	inTheThreeCases(t, owner.company, otra.company, func(t *testing.T, ast *store.Store, actx context.Context) {
		svc := app.NewIncomingSoundService(ast)
		v, err := svc.Settings(actx)
		if err != nil {
			t.Fatal(err)
		}
		if v.Sound == "marimba" || v.Volume == 25 {
			t.Fatalf("ve el aviso de otra empresa: %+v", v)
		}
		for _, p := range v.Platforms {
			if p.PlatformID == int64(owner.platform) {
				t.Fatalf("ve la plataforma %d de otra empresa", p.PlatformID)
			}
		}
		_, err = svc.SetSettings(actx, otra.user, domain.IncomingSoundSettings{Sound: "chime", EverySeconds: 2, Volume: 100,
			Platforms: []domain.PlatformSound{{PlatformID: int64(owner.platform)}}})
		if !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("cambiar la plataforma de otra empresa dio %v; quiere ErrValidation", err)
		}
	})
	v, err := app.NewIncomingSoundService(ast).Settings(soundCtx(t, ast, owner.company))
	if err != nil {
		t.Fatal(err)
	}
	if v.Sound != "marimba" || v.Volume != 25 || v.Platforms[0].Sound == nil || *v.Platforms[0].Sound != "low" {
		t.Fatalf("el aviso de la owner cambió desde otra sesión: %+v", v)
	}
}

// EL PENDIENTE TRAE EL SONIDO DE SU PLATAFORMA, y lo omite cuando es «igual que el base».
func TestPendingIncomingOrderCarriesItsPlatformSound(t *testing.T) {
	t.Parallel()
	e := nuevoEscenario(t, "sonido", fixedNow)
	pendienteDirecto(t, e.st, e.empresa, e.conexion, "S-1", fixedNow.Add(5*time.Minute))
	svc := app.NewIncomingOrdersService(e.svc)
	ctx := e.tenant(t)
	p, err := svc.Pending(ctx)
	if err != nil || len(p) != 1 {
		t.Fatalf("pendientes %d: %v", len(p), err)
	}
	if p[0].Sound != nil {
		t.Fatalf("sin sonido propio el pendiente trae %q; tenía que omitirlo", *p[0].Sound)
	}
	if _, err := e.st.Pool.Exec(context.Background(),
		`update delivery_platforms set incoming_sound = 'triple' where company_id = $1 and name = 'Uber Eats'`, e.empresa); err != nil {
		t.Fatal(err)
	}
	p, err = svc.Pending(ctx)
	if err != nil || len(p) != 1 || p[0].Sound == nil || *p[0].Sound != "triple" {
		t.Fatalf("el pendiente no trae el sonido de su plataforma: %+v %v", p, err)
	}
}

// LAS RUTAS: leer con aceptar pedidos o configurar el negocio; cambiar, solo configurando el negocio.
// La lista de plataformas sale como arreglo aunque esté vacía.
func TestIncomingSoundRoutesAreGatedByPermission(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ast := appRoleStore(t)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	perms := func(r domain.Role) []domain.Permission {
		switch r {
		case "admin":
			return []domain.Permission{domain.PermBusinessConfigure}
		case "cajero":
			return []domain.Permission{domain.PermOrdersAcceptIncoming}
		}
		return nil
	}
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, IncomingSound: app.NewIncomingSoundService(ast),
		Broker: realtime.NewBroker(), Permissions: porRol(perms)})
	r := httpapi.Router(config.Config{}, jm, h, ast)
	tok := func(role string) string {
		id := makeUser(t, st, "u_sonido_"+role, role)
		s, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: role, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	admin, cajero, mesero := tok("admin"), tok("cajero"), tok("mesero")
	const path = "/api/v1/orders/incoming/sound"
	body := []byte(`{"sound":"bell","everySeconds":3,"volume":75,"platforms":[]}`)

	if w := do(t, r, http.MethodGet, path, mesero, nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("sin ningún permiso leyó el aviso: %d", w.Code)
	}
	if w := do(t, r, http.MethodPut, path, cajero, body, "application/json"); w.Code != http.StatusForbidden {
		t.Fatalf("quien solo acepta pedidos cambió el aviso: %d", w.Code)
	}
	w := do(t, r, http.MethodGet, path, cajero, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("quien acepta pedidos no pudo leer el aviso: %d %s", w.Code, w.Body)
	}
	if m := rawJSON(t, w.Body.Bytes()); m["platforms"] == nil {
		t.Fatalf("platforms salió null: la pantalla hace .map() — %s", w.Body)
	}
	if w := do(t, r, http.MethodPut, path, admin, []byte(`{"sound":"bell","everySeconds":3,"volume":0,"platforms":[]}`), "application/json"); w.Code != http.StatusBadRequest {
		t.Fatalf("volumen 0 = %d; quiere 400", w.Code)
	}
	if w := do(t, r, http.MethodPut, path, admin, body, "application/json"); w.Code != http.StatusOK {
		t.Fatalf("quien configura el negocio no pudo guardar: %d %s", w.Code, w.Body)
	} else if !strings.Contains(w.Body.String(), `"sound":"bell"`) {
		t.Fatalf("la respuesta no trae lo guardado: %s", w.Body)
	}
}
