//go:build integration

package integration

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// El 1-dic una cuenta de servicio que lleva asistencia («Claude (finanzas)») abrió el turno, y el
// cierre quedó esperando su salida, cuyo PIN nadie tenía. cash_session_attendance respondía
// stage: close, ready: false, isSelf: false, y el error de cerrar era un 409 sin salida. Aquí se
// exige que la consulta y el rechazo digan por qué y cómo se destraba, con el camino de la
// herramienta, sin cambiar la regla.
func TestMCPCashAttendanceSaysHowToUnblock(t *testing.T) {
	t.Parallel()
	w := newMCPWorld(t)
	ctx := context.Background()
	enableAttendance(t, w.owner, w.company, true)
	setCloseMode(t, w.owner, w.company, domain.CashCloseBlock)
	person := func(username, role string) int64 {
		t.Helper()
		id := makeUserIn(t, w.owner, w.company, username, role)
		pw, err := auth.HashSecret(tokenPassword)
		if err != nil {
			t.Fatal(err)
		}
		pin, err := auth.HashSecret(testPIN)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.owner.Pool.Exec(ctx, `update users set password_hash = $2, pin_hash = $3, tracks_attendance = true where id = $1`,
			id, pw, pin); err != nil {
			t.Fatal(err)
		}
		return id
	}
	servicio := person("claude-finanzas", "admin")
	caro := person("caro-mcp", "cajero")
	gina := person("gina-mcp", "gerente")

	tenant, release, err := w.app.AcquireTenant(ctx, w.company)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := app.NewAttendanceService(w.app, nil).Clock(tenant, servicio, testPIN, domain.ClockIn); err != nil {
		t.Fatalf("entrada de la cuenta de servicio: %v", err)
	}
	var register int64
	if err := w.owner.Pool.QueryRow(ctx, `select id from cash_registers where company_id = $1 and is_primary`, w.company).Scan(&register); err != nil {
		t.Fatal(err)
	}
	session := openMCPShift(t, w.owner.Pool, w.company, servicio, register)
	reg := map[string]any{"register_id": register}
	read := string(domain.ScopeRead)

	t.Run("quien no puede autorizar sabe qué falta y a quién pedírselo", func(t *testing.T) {
		tok := w.token(t, w.company, caro, read)
		res := callTool(t, w.router, tok, "cash_session_attendance", reg)
		if res.isError {
			t.Fatal(res.text)
		}
		for _, want := range []string{"Test claude-finanzas abrió esta caja y no ha marcado su salida",
			"Test claude-finanzas marca su salida con su PIN", "Pueden cerrar sin su salida", "Test gina-mcp"} {
			if !strings.Contains(res.text, want) {
				t.Fatalf("falta %q en: %s", want, res.text)
			}
		}
		if strings.Contains(res.text, "authorized_close_reason") {
			t.Fatalf("le ofrece un camino que el servidor le va a negar: %s", res.text)
		}
	})

	t.Run("quien puede autorizar lo lee, con la herramienta y el argumento", func(t *testing.T) {
		tok := w.token(t, w.company, gina, read)
		res := callTool(t, w.router, tok, "cash_session_attendance", reg)
		if res.isError || !strings.Contains(res.text, "Puedes cerrar sin su salida") ||
			!strings.Contains(res.text, "cash_session_close") || !strings.Contains(res.text, "authorized_close_reason") {
			t.Fatalf("vista de Gina: %s", res.text)
		}
	})

	t.Run("cerrar sin el motivo: el rechazo dice por qué y el siguiente paso", func(t *testing.T) {
		tok := w.token(t, w.company, gina, "write:cash")
		res := callTool(t, w.router, tok, "cash_session_close", applyArgs(map[string]any{"register_id": register,
			"counted_cash": "1000.00", "manual_reason": "contado a mano", "tips_decision": "quedan_en_caja",
			"declared": allDeclaredZero(t, w)}, "cerrar-sin-salida-1"))
		if !res.isError || !strings.Contains(res.text, "no ha marcado su salida") ||
			!strings.Contains(res.text, "authorized_close_reason") {
			t.Fatalf("rechazo del cierre: %s", res.text)
		}
		if n := scalar(t, w, `select count(*) from register_sessions where id = $1 and status = 'abierta'`, session); n != 1 {
			t.Fatal("el turno se cerró sin la salida ni la autorización")
		}
	})

	t.Run("cerrar autorizado sin el permiso: el rechazo nombra a quién sí", func(t *testing.T) {
		tok := w.token(t, w.company, caro, "write:cash")
		res := callTool(t, w.router, tok, "cash_session_close", applyArgs(map[string]any{"register_id": register,
			"counted_cash": "1000.00", "manual_reason": "contado a mano", "tips_decision": "quedan_en_caja",
			"declared": allDeclaredZero(t, w), "authorized_close_reason": "Se fue sin checar"}, "cerrar-sin-permiso-1"))
		if !res.isError || !strings.Contains(res.text, "Test gina-mcp") {
			t.Fatalf("rechazo sin permiso: %s", res.text)
		}
	})

	t.Run("abrir sin entrada: marcarla en la caja, o apagar «Lleva asistencia» si la cuenta no es de una persona", func(t *testing.T) {
		var other int64
		if err := w.owner.Pool.QueryRow(ctx, `insert into cash_registers (company_id, name) values ($1, 'Caja MCP 2') returning id`,
			w.company).Scan(&other); err != nil {
			t.Fatal(err)
		}
		tok := w.token(t, w.company, caro, "write:cash")
		res := callTool(t, w.router, tok, "cash_session_open", applyArgs(map[string]any{"register_id": other,
			"opening_cash": "500.00", "manual_reason": "contado a mano"}, "abrir-sin-entrada-2"))
		if !res.isError || !strings.Contains(res.text, "Marca tu entrada con tu PIN") || !strings.Contains(res.text, "«Lleva asistencia»") {
			t.Fatalf("rechazo de abrir: %s", res.text)
		}
	})

	// Spec 101: con la empresa en «avisar», la consulta sigue diciendo quién no ha marcado su salida,
	// pero el agente cierra sin authorized_close_reason y la entrada no se toca.
	t.Run("en «avisar» se cierra sin el motivo", func(t *testing.T) {
		setCloseMode(t, w.owner, w.company, domain.CashCloseWarn)
		tok := w.token(t, w.company, caro, read)
		res := callTool(t, w.router, tok, "cash_session_attendance", reg)
		for _, want := range []string{"Test claude-finanzas abrió esta caja y no ha marcado su salida", `"warning":true`,
			"cash_session_close sin authorized_close_reason"} {
			if res.isError || !strings.Contains(res.text, want) {
				t.Fatalf("falta %q en: %s", want, res.text)
			}
		}
		tok = w.token(t, w.company, caro, "write:cash")
		res = callTool(t, w.router, tok, "cash_session_close", applyArgs(map[string]any{"register_id": register,
			"counted_cash": "1000.00", "manual_reason": "contado a mano", "tips_decision": "quedan_en_caja",
			"declared": allDeclaredZero(t, w)}, "cerrar-avisando-1"))
		if res.isError {
			t.Fatalf("en «avisar» el cierre por el MCP tiene que pasar: %s", res.text)
		}
		if n := scalar(t, w, `select count(*) from attendance_entries where user_id = $1 and status = 'open'`, servicio); n != 1 {
			t.Fatal("el cierre tocó la entrada de quien abrió")
		}
		if n := scalar(t, w, `select count(*) from audit_events where action = 'cash.closed_with_opener_clocked_in' and subject_user_id = $1`, servicio); n != 1 {
			t.Fatalf("%d avisos en la bitácora; quiere 1", n)
		}
	})
}

// allDeclaredZero declara en cero cada método fuera del cajón: el cierre del MCP exige cada cifra
// antes de llegar a la regla de asistencia.
func allDeclaredZero(t *testing.T, w mcpWorld) map[string]any {
	t.Helper()
	rows, err := w.owner.Pool.Query(context.Background(),
		`select id from payment_methods where company_id = $1 and not affects_cash_drawer and is_active`, w.company)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[strconv.FormatInt(id, 10)] = "0.00"
	}
	return out
}
