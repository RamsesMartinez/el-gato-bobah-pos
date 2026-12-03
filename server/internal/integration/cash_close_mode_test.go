//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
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

// Spec 101: lo que hace el cierre de caja si quien abrió no marcó su salida es un ajuste por
// empresa. En «avisar» (el default que decidió el dueño el 2026-12-02) el cierre pasa, la entrada de
// quien abrió NO se toca y queda un evento propio en la bitácora; en «bloquear», la spec 046 intacta.

func newCashWorldIn(t *testing.T, mode domain.CashCloseMode) *cashWorld {
	t.Helper()
	w := newCashWorld(t)
	setCloseMode(t, w.st, defaultCompanyID, mode)
	return w
}

func (w *cashWorld) warnedEvents(t *testing.T) int {
	t.Helper()
	var n int
	if err := w.st.Pool.QueryRow(context.Background(),
		`select count(*) from audit_events where action = 'cash.closed_with_opener_clocked_in'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// openEntry es la entrada abierta de la persona, tal como la ve checar: sin hora de salida.
func (w *cashWorld) openEntry(t *testing.T, user int64) (id int64, out *time.Time, status string) {
	t.Helper()
	if err := w.st.Pool.QueryRow(context.Background(), `select id, clock_out_at, status from attendance_entries
		where user_id = $1 order by id desc limit 1`, user).Scan(&id, &out, &status); err != nil {
		t.Fatal(err)
	}
	return id, out, status
}

// US1-1, US1-2: B cierra sin motivo ni permiso, la entrada de A sigue abierta y queda el aviso.
func TestWarnModeClosesWithoutTheOpenersClockOut(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	ana := w.person(t, "ana-avisa", "cajero")
	beto := w.person(t, "beto-avisa", "cajero")
	w.clock(t, ana, domain.ClockIn)
	if err := w.openAs(w.ctx, ana); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(8 * time.Hour)

	// El GET dice lo mismo que va a hacer el cierre (B18): listo, con aviso.
	v := w.state(t, w.ctx, beto, domain.PermissionsFor(domain.RoleCajero))
	if !v.Ready || !v.Warning || v.Mode != "warn" || v.CanAuthorize || v.Reason == "" || len(v.NextSteps) == 0 || len(v.Authorizers) != 0 {
		t.Fatalf("estado = %+v; quiere listo con aviso, sin autorizadores", v)
	}
	if err := w.closeAndCheck(t, beto); err != nil {
		t.Fatalf("en «avisar» el cierre tiene que pasar: %v", err)
	}
	entry, out, status := w.openEntry(t, ana)
	if out != nil || status != "open" {
		t.Fatalf("la entrada de Ana quedó %s con salida %v: el cierre no la toca", status, out)
	}
	if n := w.authorizedEvents(t); n != 0 {
		t.Fatalf("%d eventos de cierre autorizado: en «avisar» no se autoriza nada", n)
	}
	var actor, subject int64
	var entryID, mode, stale string
	if err := w.st.Pool.QueryRow(context.Background(), `select actor_user_id, subject_user_id, after->>'entryId',
		after->>'openerClockOutMode', after->>'stale' from audit_events where action = 'cash.closed_with_opener_clocked_in'`).Scan(&actor, &subject, &entryID, &mode, &stale); err != nil {
		t.Fatalf("el cierre con aviso no dejó su evento: %v", err)
	}
	if actor != beto || subject != ana || entryID != strconv.FormatInt(entry, 10) || mode != "warn" || stale != "false" {
		t.Fatalf("evento: actor %d sujeto %d entrada %s modo %s vieja %s", actor, subject, entryID, mode, stale)
	}
}

// Una tableta con el front anterior manda el cierre autorizado: en «avisar» se cierra con aviso, sin
// pedir el permiso, sin «sin salida», y el motivo queda en el evento.
func TestWarnModeKeepsTheReasonAnOldClientSent(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	ana := w.person(t, "ana-viejo", "cajero")
	beto := w.person(t, "beto-viejo", "cajero")
	w.clock(t, ana, domain.ClockIn)
	if err := w.openAs(w.ctx, ana); err != nil {
		t.Fatal(err)
	}
	if err := w.closeAs(w.ctx, beto, domain.PermissionsFor(domain.RoleCajero), reasonOf("  Se fue sin checar ")); err != nil {
		t.Fatalf("cierre con motivo en «avisar»: %v", err)
	}
	if _, out, status := w.openEntry(t, ana); out != nil || status != "open" {
		t.Fatalf("la entrada quedó %s: en «avisar» nunca se marca «sin salida»", status)
	}
	var reason string
	if err := w.st.Pool.QueryRow(context.Background(), `select after->>'reason' from audit_events
		where action = 'cash.closed_with_opener_clocked_in'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason != "Se fue sin checar" || w.authorizedEvents(t) != 0 {
		t.Fatalf("motivo %q, eventos autorizados %d", reason, w.authorizedEvents(t))
	}
}

// FR-011: sin la regla aplicando no hay aviso. Incluye la salida que otra tableta confirmó antes
// del cierre (análisis C1): el cierre la ve y no avisa.
func TestWarnModeWithoutAttendanceLeavesNoEvent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T, w *cashWorld, ana int64)
	}{
		{"asistencia del negocio apagada", func(t *testing.T, w *cashWorld, _ int64) { enableAttendance(t, w.st, defaultCompanyID, false) }},
		{"quien abrió no lleva asistencia", func(t *testing.T, w *cashWorld, ana int64) {
			if _, err := w.st.Pool.Exec(context.Background(), `update users set tracks_attendance = false where id = $1`, ana); err != nil {
				t.Fatal(err)
			}
		}},
		{"marcó su salida en otra tableta antes del cierre", func(t *testing.T, w *cashWorld, ana int64) {
			if _, err := w.att.Clock(w.tenant(t), ana, testPIN, domain.ClockOut); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newCashWorldIn(t, domain.CashCloseWarn)
			ana := w.person(t, "ana-sin", "cajero")
			beto := w.person(t, "beto-sin", "cajero")
			w.clock(t, ana, domain.ClockIn)
			if err := w.openAs(w.ctx, ana); err != nil {
				t.Fatal(err)
			}
			w.now = w.now.Add(time.Hour)
			c.setup(t, w, ana)
			if v := w.state(t, w.ctx, beto, nil); v.Warning {
				t.Fatalf("estado = %+v; sin la regla aplicando no hay aviso", v)
			}
			if err := w.closeAs(w.ctx, beto, domain.PermissionsFor(domain.RoleCajero), nil); err != nil {
				t.Fatal(err)
			}
			if n := w.warnedEvents(t); n != 0 {
				t.Fatalf("%d eventos de aviso sin la regla aplicando", n)
			}
		})
	}
}

// Entrada de más de 16 h y persona dada de baja: en «avisar» pasan, con su aviso, y la entrada
// sigue como estaba.
func TestWarnModeWithAStaleEntryOrADeactivatedOpener(t *testing.T) {
	t.Parallel()
	for _, deactivate := range []bool{false, true} {
		t.Run(map[bool]string{false: "más de 16 h", true: "dada de baja"}[deactivate], func(t *testing.T) {
			w := newCashWorldIn(t, domain.CashCloseWarn)
			ana := w.person(t, "ana-vieja", "cajero")
			beto := w.person(t, "beto-vieja", "cajero")
			w.clock(t, ana, domain.ClockIn)
			if err := w.openAs(w.ctx, ana); err != nil {
				t.Fatal(err)
			}
			if deactivate {
				if _, err := w.st.Pool.Exec(context.Background(), `update users set is_active = false where id = $1`, ana); err != nil {
					t.Fatal(err)
				}
			} else {
				w.now = w.now.Add(domain.StaleOpenAfter + time.Hour)
			}
			v := w.state(t, w.ctx, beto, nil)
			if !v.Ready || !v.Warning || v.Stale == deactivate {
				t.Fatalf("estado = %+v", v)
			}
			if err := w.closeAs(w.ctx, beto, nil, nil); err != nil {
				t.Fatal(err)
			}
			if _, out, status := w.openEntry(t, ana); out != nil || status != "open" || w.warnedEvents(t) != 1 {
				t.Fatalf("entrada %s, avisos %d", status, w.warnedEvents(t))
			}
		})
	}
}

// US1-3: quien abrió marca su salida después del cierre y queda con su hora real.
func TestWarnModeOpenerClocksOutAfterwardsWithTheRealTime(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	ana := w.person(t, "ana-despues", "cajero")
	beto := w.person(t, "beto-despues", "cajero")
	w.clock(t, ana, domain.ClockIn)
	if err := w.openAs(w.ctx, ana); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(6 * time.Hour)
	if err := w.closeAs(w.ctx, beto, nil, nil); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(40 * time.Minute)
	salida := w.now
	if _, err := w.att.Clock(w.ctx, ana, testPIN, domain.ClockOut); err != nil {
		t.Fatalf("marcar la salida después del cierre: %v", err)
	}
	_, out, status := w.openEntry(t, ana)
	if out == nil || !out.Equal(salida) || status == "missing_out" {
		t.Fatalf("salida %v (%s); quiere la hora real %v", out, status, salida)
	}
}

// Dos tabletas cierran a la vez en «avisar»: una cierra, la otra ve la caja cerrada, un solo aviso.
func TestTwoWarnedClosesAtOnceLeaveOneEvent(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	ana := w.person(t, "ana-dos", "cajero")
	beto := w.person(t, "beto-dos", "cajero")
	gina := w.person(t, "gina-dos", "gerente")
	w.clock(t, ana, domain.ClockIn)
	if err := w.openAs(w.ctx, ana); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, who := range []int64{beto, gina} {
		ctx := w.tenant(t)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = w.closeAs(ctx, who, nil, nil)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, domain.ErrNotFound):
			t.Fatalf("el segundo cierre = %v; quiere que vea la caja cerrada", err)
		}
	}
	if ok != 1 || w.warnedEvents(t) != 1 {
		t.Fatalf("cierres %d, avisos %d; quiere 1 y 1", ok, w.warnedEvents(t))
	}
}

// El aviso va en la transacción del cierre: si el cierre falla después de la puerta, no queda.
func TestAFailedWarnedCloseLeavesNoEvent(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	ana := w.person(t, "ana-falla", "cajero")
	beto := w.person(t, "beto-falla", "cajero")
	w.clock(t, ana, domain.ClockIn)
	if err := w.openAs(w.ctx, ana); err != nil {
		t.Fatal(err)
	}
	// Un total negativo lo rechaza el cierre después de revisar la asistencia.
	neg := dec("-1")
	_, err := w.back.CloseSession(w.ctx, w.reg, beto, app.CierreCmd{Total: &neg, Motivo: "x"})
	if err == nil {
		t.Fatal("un cierre con total negativo pasó")
	}
	if w.warnedEvents(t) != 0 || w.openSessions(t) != 1 {
		t.Fatalf("un cierre fallido dejó %d avisos y %d turnos abiertos", w.warnedEvents(t), w.openSessions(t))
	}
}

// --- El ajuste (US2) ---

// Cambiar el ajuste con el turno abierto: rige el valor al cerrar. A «bloquear», la regla de la 046
// completa (409 y cierre autorizado).
func TestBlockModeBehavesLikeBefore(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	ana := w.person(t, "ana-bloq", "cajero")
	beto := w.person(t, "beto-bloq", "cajero")
	gina := w.person(t, "gina-bloq", "gerente")
	w.clock(t, ana, domain.ClockIn)
	if err := w.openAs(w.ctx, ana); err != nil {
		t.Fatal(err)
	}
	mode := "block"
	if err := w.back.SetCashCloseOpenerMode(w.ctx, gina, &mode); err != nil {
		t.Fatal(err)
	}
	if err := w.closeAndCheck(t, beto); !errors.Is(err, domain.ErrCashOpenerClockedIn) {
		t.Fatalf("en «bloquear» = %v; quiere el 409 de la 046", err)
	}
	if err := w.closeAs(w.ctx, gina, domain.PermissionsFor(domain.RoleGerente), reasonOf("Se fue sin checar")); err != nil {
		t.Fatalf("cierre autorizado en «bloquear»: %v", err)
	}
	if got := w.entryStatus(t, ana); len(got) != 1 || got[0] != "missing_out" || w.authorizedEvents(t) != 1 || w.warnedEvents(t) != 0 {
		t.Fatalf("entradas %v, autorizados %d, avisos %d", got, w.authorizedEvents(t), w.warnedEvents(t))
	}
}

func TestSetCashCloseOpenerModeAuditsBeforeAndAfter(t *testing.T) {
	t.Parallel()
	w := newCashWorldIn(t, domain.CashCloseWarn)
	gina := w.person(t, "gina-ajusta", "gerente")
	for _, bad := range []*string{nil, reasonOf(""), reasonOf("avisar")} {
		if err := w.back.SetCashCloseOpenerMode(w.ctx, gina, bad); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("modo %v = %v; quiere 400", bad, err)
		}
	}
	mode := "block"
	if err := w.back.SetCashCloseOpenerMode(w.ctx, gina, &mode); err != nil {
		t.Fatal(err)
	}
	got, err := w.back.CashCloseOpenerMode(w.ctx)
	if err != nil || got != domain.CashCloseBlock {
		t.Fatalf("modo leído = %q, %v", got, err)
	}
	var before, after string
	var actor int64
	if err := w.st.Pool.QueryRow(context.Background(), `select before->>'openerClockOutMode', after->>'openerClockOutMode', actor_user_id from audit_events
		where action = 'settings.cash_close_opener_mode'`).Scan(&before, &after, &actor); err != nil {
		t.Fatalf("cambiar el ajuste no dejó evento: %v", err)
	}
	if before != "warn" || after != "block" || actor != gina {
		t.Fatalf("evento: %s → %s por %d", before, after, actor)
	}
	// Guardar el valor que ya tiene no es un cambio: no deja otro evento.
	if err := w.back.SetCashCloseOpenerMode(w.ctx, gina, &mode); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := w.st.Pool.QueryRow(context.Background(), `select count(*) from audit_events
		where action = 'settings.cash_close_opener_mode'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d eventos de cambio de ajuste; guardar lo mismo no es un cambio", n)
	}
}

// Leer y cambiar el ajuste en los tres casos donde RLS ya falló: nunca se ve ni se cambia el de
// otra empresa.
func TestCashCloseOpenerModeIsIsolated(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	other := makeCompany(t, st, "modo-cierre-otra")
	enableAttendance(t, st, defaultCompanyID, true)
	enableAttendance(t, st, other, true)
	setCloseMode(t, st, defaultCompanyID, domain.CashCloseBlock)
	actor := makeUser(t, st, "gina-aislada", "gerente")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, s *store.Store, ctx context.Context) {
		svc := app.NewBackofficeService(s, nil)
		if m, err := svc.CashCloseOpenerMode(ctx); err == nil && m == domain.CashCloseBlock {
			t.Fatal("se leyó el «bloquear» de otra empresa")
		}
		warn := "warn"
		_ = svc.SetCashCloseOpenerMode(ctx, actor, &warn)
		var m string
		if err := st.Pool.QueryRow(context.Background(), `select close_opener_clock_out_mode from business_settings
			where company_id = $1`, defaultCompanyID).Scan(&m); err != nil {
			t.Fatal(err)
		}
		if m != "block" {
			t.Fatalf("otra sesión cambió el ajuste de la empresa a %q", m)
		}
	})
}

// HTTP: leer con operar o configurar, cambiar solo con configurar, y el valor se valida; el GET de
// asistencia trae `mode` y `warning`, y los arreglos nunca como null.
func TestCashCloseOpenerModeHTTP(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	enableAttendance(t, st, defaultCompanyID, true)
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, Backoffice: app.NewBackofficeService(st, nil),
		MenuCache: cache.NewMenuCache(""), Broker: realtime.NewBroker()})
	r := httpapi.Router(config.Config{}, jm, h, st)
	token := func(username, role string) (int64, string) {
		id := makeUser(t, st, username, role)
		tok, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: username, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return id, tok
	}
	_, cajeroTok := token("beto-http-modo", "cajero")
	_, gerenteTok := token("gina-http-modo", "gerente")
	const path = "/api/v1/settings/cash-close/opener-clock-out"

	if w := do(t, r, http.MethodPut, path, cajeroTok, jsonOf(t, map[string]any{"mode": "block"}), "application/json"); w.Code != http.StatusForbidden {
		t.Fatalf("sin configurar la caja = %d; quiere 403", w.Code)
	}
	for _, body := range []map[string]any{{}, {"mode": "avisar"}, {"mode": nil}} {
		if w := do(t, r, http.MethodPut, path, gerenteTok, jsonOf(t, body), "application/json"); w.Code != http.StatusBadRequest {
			t.Fatalf("%v = %d; quiere 400", body, w.Code)
		}
	}
	w := do(t, r, http.MethodGet, "/api/v1/settings/cash-close", cajeroTok, nil, "")
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || got["openerClockOutMode"] != "warn" {
		t.Fatalf("GET = %d %s; quiere «warn» por omisión", w.Code, w.Body.String())
	}
	if w := do(t, r, http.MethodPut, path, gerenteTok, jsonOf(t, map[string]any{"mode": "block"}), "application/json"); w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body.String())
	}
	w = do(t, r, http.MethodGet, "/api/v1/settings/cash-close", gerenteTok, nil, "")
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got["openerClockOutMode"] != "block" {
		t.Fatalf("después de guardar = %s", w.Body.String())
	}

	reg := registerID(t, st, "Caja principal")
	w = do(t, r, http.MethodGet, "/api/v1/cash-sessions/attendance?registerId="+strconv.FormatInt(reg, 10), cajeroTok, nil, "")
	var v map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	for _, k := range []string{"mode", "warning"} {
		if _, ok := v[k]; !ok {
			t.Fatalf("el GET de asistencia no trae %q: %s", k, w.Body.String())
		}
	}
	for _, k := range []string{"nextSteps", "authorizers"} {
		if string(v[k]) == "null" {
			t.Fatalf("%s viaja como null: %s", k, w.Body.String())
		}
	}
}

func jsonOf(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
