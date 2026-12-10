//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// COBRAR SIN ABRIR CAJA (spec 110): un ajuste de la empresa. Encendido, se cobra sin turno, ninguna
// caja abre turno y lo hecho sin caja no entra nunca a un corte, tampoco después de apagarlo.

func newNoRegisterKit(t *testing.T) *shiftlessKit {
	t.Helper()
	k := newShiftlessKit(t)
	k.setOff(t, true)
	return k
}

func (k *shiftlessKit) setOff(t *testing.T, on bool) {
	t.Helper()
	if err := k.back.SetChargeWithoutRegister(k.ctx, k.user, on); err != nil {
		t.Fatalf("cambiar «Cobrar sin abrir caja» a %v: %v", on, err)
	}
}

func (k *shiftlessKit) charge(t *testing.T, orderID int64, method string, amount, tip string, terminal *int64) app.ChargeResult {
	t.Helper()
	r, err := k.orders.Charge(k.ctx, app.ChargeCmd{OrderID: orderID, MethodID: paymentMethodID(t, k.st, method),
		Amount: pesos(amount), Tip: pesos(tip), ActorID: k.user, TerminalID: terminal})
	if err != nil {
		t.Fatalf("cobrar %s %s: %v", amount, method, err)
	}
	return *r
}

func (k *shiftlessKit) marked(t *testing.T, orderID int64) bool {
	t.Helper()
	var m bool
	if err := k.st.Pool.QueryRow(k.ctx, `select without_register from orders where id = $1`, orderID).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTheSettingIsRefusedWithAnOpenRegisterAndBlocksOpening(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	k.open(t)
	err := k.back.SetChargeWithoutRegister(k.ctx, k.user, true)
	if !errors.Is(err, domain.ErrRegisterOpenForSetting) || !strings.Contains(err.Error(), "Caja principal") {
		t.Fatalf("con la caja abierta encender debe negarse nombrándola, fue %v", err)
	}
	if _, err := k.back.CloseSession(k.ctx, k.reg, k.user, cierreDelCajonAMano(t, k.st, nil)); err != nil {
		t.Fatal(err)
	}
	k.setOff(t, true)
	if _, err := k.back.OpenSession(k.ctx, k.reg, app.AperturaCmd{}, k.user); !errors.Is(err, domain.ErrChargesWithoutRegister) {
		t.Fatalf("con el ajuste encendido abrir caja debe negarse diciendo por qué, fue %v", err)
	}
	var n int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) from audit_events where action = 'settings.charge_without_register'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("encender el ajuste debe quedar en la bitácora una vez, hay %d (%v)", n, err)
	}
	k.setOff(t, false)
	k.open(t)
}

// SC-004: la apertura retenida a media transacción (caja y ajuste tomados, turno escrito sin
// confirmar) hace esperar al encendido, que al final ve el turno y se niega.
func TestEnablingWaitsForAnOpeningInFlight(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	tx, err := k.st.Pool.Begin(k.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(k.ctx) }()
	if _, err := tx.Exec(k.ctx, `select id from cash_registers where id = $1 for update`, k.reg); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(k.ctx, `select charge_without_register from business_settings for share`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id)
		values ($1, 0, $2, $3)`, fixedNow, k.user, k.reg); err != nil {
		t.Fatal(err)
	}
	listo := make(chan error, 1)
	go func() { listo <- k.back.SetChargeWithoutRegister(context.Background(), k.user, true) }()
	select {
	case err := <-listo:
		t.Fatalf("el encendido no esperó a la apertura en curso (%v): quedarían el ajuste y un turno abiertos", err)
	case <-time.After(400 * time.Millisecond):
	}
	if err := tx.Commit(k.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-listo; !errors.Is(err, domain.ErrRegisterOpenForSetting) {
		t.Fatalf("tras la apertura, encender debe negarse, fue %v", err)
	}
}

// La otra dirección: el encendido retenido hace esperar a la apertura, que al final se niega.
func TestOpeningWaitsForAnEnablingInFlight(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	tx, err := k.st.Pool.Begin(k.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(k.ctx) }()
	if _, err := tx.Exec(k.ctx, `update business_settings set charge_without_register = true`); err != nil {
		t.Fatal(err)
	}
	listo := make(chan error, 1)
	go func() {
		_, err := k.back.OpenSession(context.Background(), k.reg, app.AperturaCmd{}, k.user)
		listo <- err
	}()
	select {
	case err := <-listo:
		t.Fatalf("la apertura no esperó al encendido en curso (%v)", err)
	case <-time.After(400 * time.Millisecond):
	}
	if err := tx.Commit(k.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-listo; !errors.Is(err, domain.ErrChargesWithoutRegister) {
		t.Fatalf("con el ajuste ya encendido la apertura debe negarse, fue %v", err)
	}
}

// SC-003, constitución III: el cobro sin caja sale una vez en Ventas del día (por método y propinas)
// y en ningún corte.
func TestUnCobroSinCajaSeCuentaUnaSolaVez(t *testing.T) {
	t.Parallel()
	k := newNoRegisterKit(t)
	prod := makeProduct(t, k.st, "Té sin arqueo", pesos("50"), false)
	efectivo := k.order(t, prod)
	k.charge(t, efectivo.ID, "Efectivo", "50", "5", nil)
	partes := k.order(t, prod)
	k.charge(t, partes.ID, "Efectivo", "20", "0", nil)
	if r := k.charge(t, partes.ID, "Efectivo", "30", "0", nil); !r.Paid {
		t.Fatal("el pedido cobrado en dos partes sin caja debe quedar saldado")
	}
	tarjeta := k.order(t, prod)
	term, err := app.NewTerminalsService(k.st).Create(k.ctx, branchOfPrincipal(t, k.st), "Terminal única")
	if err != nil {
		t.Fatal(err)
	}
	k.charge(t, tarjeta.ID, "Tarjeta débito", "50", "0", &term.ID)

	var sinTurno, conTerminal int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) filter (where register_session_id is null),
		count(*) filter (where card_terminal_id = $1) from order_payments`, term.ID).Scan(&sinTurno, &conTerminal); err != nil {
		t.Fatal(err)
	}
	if sinTurno != 4 || conTerminal != 1 {
		t.Fatalf("los 4 cobros deben quedar sin turno (%d) y el de tarjeta con su terminal (%d)", sinTurno, conTerminal)
	}
	for _, o := range []int64{efectivo.ID, partes.ID, tarjeta.ID} {
		if !k.marked(t, o) {
			t.Fatalf("el pedido %d cobrado sin caja debe quedar marcado: si no, una apertura lo reclamaría", o)
		}
	}
	dia := pgtype.Date{Time: fixedNow, Valid: true}
	q := db.New(k.st.Pool)
	rows, err := q.SalesTotalsByMethod(k.ctx, db.SalesTotalsByMethodParams{Desde: dia, Hasta: dia})
	if err != nil {
		t.Fatal(err)
	}
	porMetodo := map[string]decimal.Decimal{}
	propinas := decimal.Zero
	for _, r := range rows {
		porMetodo[r.Method] = r.Total
		propinas = propinas.Add(r.Propinas)
	}
	if !porMetodo["Efectivo"].Equal(pesos("100")) || !porMetodo["Tarjeta débito"].Equal(pesos("50")) {
		t.Fatalf("Ventas por método debe contar cada cobro sin caja una vez (efectivo 100, tarjeta 50): %v", porMetodo)
	}
	if !propinas.Equal(pesos("5")) {
		t.Fatalf("la propina cobrada sin caja debe contarse una vez en Ventas, fue %s", propinas)
	}
	porDia, err := q.TipsByDay(k.ctx, db.TipsByDayParams{BusinessDate: dia, BusinessDate_2: dia})
	if err != nil || len(porDia) != 1 || !porDia[0].Tips.Equal(pesos("5")) {
		t.Fatalf("la propina sin caja debe salir una vez en propinas por día: %v (%v)", porDia, err)
	}
	var turnos int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) from register_sessions`).Scan(&turnos); err != nil || turnos != 0 {
		t.Fatalf("cobrar sin caja no debe abrir ningún turno, hay %d", turnos)
	}
}

func TestRefundsAndVoidsWithoutRegister(t *testing.T) {
	t.Parallel()
	k := newNoRegisterKit(t)
	prod := makeProduct(t, k.st, "Crepa sin arqueo", pesos("80"), false)
	o := k.order(t, prod)
	k.charge(t, o.ID, "Efectivo", "80", "0", nil)
	if err := k.orders.Devolver(k.ctx, app.DevolucionCmd{OrderID: o.ID, Monto: pesos("20"), Motivo: "Cliente inconforme", ActorID: k.user}); err != nil {
		t.Fatalf("con el ajuste, devolver efectivo sin turno debe poderse: %v", err)
	}
	var marcada bool
	var mov *int64
	if err := k.st.Pool.QueryRow(k.ctx, `select without_register, cash_movement_id from order_refunds where order_id = $1`, o.ID).Scan(&marcada, &mov); err != nil {
		t.Fatal(err)
	}
	if !marcada || mov != nil {
		t.Fatalf("la devolución sin caja va marcada y sin salida de caja (marcada=%v, salida=%v)", marcada, mov)
	}

	// Devolver un pago mal cobrado: hoy sí; uno de ayer no.
	hoy := k.order(t, prod)
	r := k.charge(t, hoy.ID, "Efectivo", "80", "0", nil)
	if _, err := k.orders.VoidPayment(k.ctx, hoy.ID, r.PaymentID, k.user, "Método equivocado"); err != nil {
		t.Fatalf("un pago sin caja de hoy se devuelve como en un turno abierto: %v", err)
	}
	ayer := k.order(t, prod)
	r2 := k.charge(t, ayer.ID, "Efectivo", "80", "0", nil)
	if _, err := k.st.Pool.Exec(k.ctx, `update order_payments set business_date = business_date - 1 where id = $1`, r2.PaymentID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.orders.VoidPayment(k.ctx, ayer.ID, r2.PaymentID, k.user, "Método equivocado"); !errors.Is(err, domain.ErrPaymentFromClosedShift) {
		t.Fatalf("un pago sin caja de ayer ya está en las Ventas de ayer: no se devuelve así, fue %v", err)
	}

	// Apagado, devolver efectivo de un pedido sin turno vuelve a pedir caja.
	k.setOff(t, false)
	if err := k.orders.Devolver(k.ctx, app.DevolucionCmd{OrderID: o.ID, Monto: pesos("10"), Motivo: "Cliente inconforme", ActorID: k.user}); !errors.Is(err, domain.ErrCashRefundNeedsOpenRegister) {
		t.Fatalf("sin el ajuste, devolver efectivo sin turno sigue pidiendo caja, fue %v", err)
	}
}

// FR-012: al apagar el ajuste y abrir caja, nada de lo hecho sin caja entra al turno; lo tomado sin
// turno antes de encenderlo y sin cobrar sí (108).
func TestApagarElAjusteNoMeteAlTurnoLoYaCobrado(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Bobah apagado", pesos("60"), false)
	antes := k.order(t, prod) // sin turno, antes del ajuste, sin cobrar
	k.setOff(t, true)
	cobrado := k.order(t, prod)
	k.charge(t, cobrado.ID, "Efectivo", "60", "0", nil)
	if err := k.orders.Devolver(k.ctx, app.DevolucionCmd{OrderID: cobrado.ID, Monto: pesos("15"), Motivo: "Cliente inconforme", ActorID: k.user}); err != nil {
		t.Fatal(err)
	}
	pendiente := k.order(t, prod) // tomado sin caja, sin cobrar
	medio := k.order(t, prod)
	k.charge(t, medio.ID, "Efectivo", "20", "0", nil)
	k.setOff(t, false)

	s := k.open(t)
	if got := k.sessionOf(t, antes.ID); got == nil || *got != s {
		t.Fatalf("lo tomado sin turno antes del ajuste debe entrar al turno (108), quedó en %v", got)
	}
	for nombre, id := range map[string]int64{"cobrado": cobrado.ID, "pendiente": pendiente.ID, "medio": medio.ID} {
		if got := k.sessionOf(t, id); got != nil {
			t.Fatalf("el pedido %s hecho sin caja entró al turno %d: su dinero no está en ese cajón", nombre, *got)
		}
	}
	var devEnTurno int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) from order_refunds where register_session_id is not null`).Scan(&devEnTurno); err != nil || devEnTurno != 0 {
		t.Fatalf("la devolución hecha sin caja restaría de un esperado al que su cobro nunca entró (%d en turno)", devEnTurno)
	}
	// El resto del pedido a medio cobrar se cobra con caja: ese dinero sí entra al corte; la venta no.
	k.charge(t, medio.ID, "Efectivo", "40", "0", nil)
	var pagosEnTurno int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) from order_payments where order_id = $1 and register_session_id = $2`, medio.ID, s).Scan(&pagosEnTurno); err != nil || pagosEnTurno != 1 {
		t.Fatalf("el segundo pago del pedido a medio cobrar debe entrar al corte (%d)", pagosEnTurno)
	}
	if got := k.sessionOf(t, medio.ID); got != nil {
		t.Fatalf("el pedido a medio cobrar sin caja no debe entrar al turno al terminar de cobrarlo (quedó en %d)", *got)
	}
}

// Revisión de código: una deuda de un turno ya cerrado, cobrada con el ajuste encendido. La venta se
// queda en su corte (ya firmado) y el cobro en ninguno, como una deuda cobrada en otro turno cuenta en
// el turno del pago; el pedido no se mueve de turno.
func TestADebtFromAClosedShiftChargedWithoutRegisterStaysInItsCut(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	s := k.open(t)
	o := k.order(t, makeProduct(t, k.st, "Deuda vieja", pesos("40"), false))
	if err := k.orders.DeliverAll(k.ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	// El cierre de hoy no deja deudas: este es un turno anterior a esa regla, cerrado por SQL.
	if _, err := k.st.Pool.Exec(k.ctx, `update register_sessions set status = 'cerrada', closed_at = now(), closed_by = opened_by where id = $1`, s); err != nil {
		t.Fatal(err)
	}
	k.setOff(t, true)
	k.charge(t, o.ID, "Efectivo", "40", "0", nil)
	if got := k.sessionOf(t, o.ID); got == nil || *got != s {
		t.Fatalf("la venta de la deuda debe seguir en su corte (%d), quedó en %v", s, got)
	}
	var pago *int64
	if err := k.st.Pool.QueryRow(k.ctx, `select register_session_id from order_payments where order_id = $1`, o.ID).Scan(&pago); err != nil || pago != nil {
		t.Fatalf("el cobro sin caja no entra a ningún corte, cayó en %v (%v)", pago, err)
	}
}

func TestShiftlessNamesRepeatOnlyAcrossDaysWithTheSetting(t *testing.T) {
	t.Parallel()
	k := newNoRegisterKit(t)
	prod := makeProduct(t, k.st, "Nombres sin caja", pesos("10"), false)
	a, b := k.order(t, prod), k.order(t, prod)
	if k.folioOf(t, a.ID) == k.folioOf(t, b.ID) {
		t.Fatalf("dos pedidos sin caja del mismo día salieron con el mismo nombre %q", k.folioOf(t, a.ID))
	}
	ayer := pgtype.Date{Time: fixedNow.AddDate(0, 0, -1), Valid: true}
	if names, err := db.New(k.st.Pool).FolioNamesUsedOnBusinessDay(k.ctx, ayer); err != nil || len(names) != 0 {
		t.Fatalf("los nombres de hoy no cuentan para otro día: %v (%v)", names, err)
	}
}

func TestCashExpensesStayOutOfAnyCountWithTheSetting(t *testing.T) {
	t.Parallel()
	g := nuevoArqueoPorHora(t)
	if err := g.back.SetChargeWithoutRegister(context.Background(), g.admin, true); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Sin casilla (tableta vieja) y con la casilla marcada: los dos quedan fuera sin preguntar.
	for _, inc := range []*bool{nil, incluir(true)} {
		id, err := g.back.CreateExpense(ctx, g.gasto(g.primar, hoyDelNegocio(), inc, false, "70"))
		if err != nil {
			t.Fatalf("con el ajuste, el gasto en efectivo no pregunta por el arqueo: %v", err)
		}
		p := g.pago(t, id)
		if p.session != nil || p.include {
			t.Fatalf("el pago queda fuera de todo corte y sin esperar uno (turno=%v, pendiente=%v)", p.session, p.include)
		}
		if err := g.back.SetPaymentInCount(ctx, id, p.id, true, g.admin); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("con el ajuste ningún pago entra al arqueo, fue %v", err)
		}
	}
	regs, err := g.back.CashRegisters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range regs {
		if r.CountsCash {
			t.Fatalf("con el ajuste ninguna caja se lista como contada (%s)", r.Name)
		}
	}
}

func TestDeliveredListResetsAtMidnightWithTheSetting(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Entregado viejo", pesos("10"), false))
	if err := k.orders.DeliverAll(k.ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	// Un cierre de hace 10 días y el entregado de hace 2: con «al cerrar la caja» se sigue viendo.
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set completed_at = $2 where id = $1`, o.ID, fixedNow.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	// Un turno cerrado que vendió (con un pedido): es lo que mira «al cerrar la caja».
	var viejo int64
	if err := k.st.Pool.QueryRow(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id, status, closed_at, closed_by)
		values ($1, 0, $2, $3, 'cerrada', $4, $2) returning id`, fixedNow.AddDate(0, 0, -10), k.user, k.reg, fixedNow.AddDate(0, 0, -10)).Scan(&viejo); err != nil {
		t.Fatal(err)
	}
	otro := k.order(t, makeProduct(t, k.st, "Del turno viejo", pesos("10"), false))
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set register_session_id = $2 where id = $1`, otro.ID, viejo); err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(k.ctx, `update business_settings set corte_de_vista = 'cierre_de_caja'`); err != nil {
		t.Fatal(err)
	}
	ve := func() bool {
		lista, err := k.orders.DeliveredToday(k.ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range lista {
			if x.ID == o.ID {
				return true
			}
		}
		return false
	}
	if !ve() {
		t.Fatal("sin el ajuste, «al cerrar la caja» muestra lo entregado desde el último cierre")
	}
	k.setOff(t, true)
	if ve() {
		t.Fatal("cobrando sin abrir caja no hay cierre: la lista debe limpiarse a medianoche")
	}
}

func TestChargeWithoutRegisterQueriesAreIsolated(t *testing.T) {
	t.Parallel()
	k := newNoRegisterKit(t)
	k.order(t, makeProduct(t, k.st, "Aislado 110", pesos("10"), false))
	otra := makeCompany(t, k.st, "otra-110")
	dia := pgtype.Date{Time: fixedNow, Valid: true}
	inTheThreeCases(t, defaultCompanyID, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		q := st.QC(ctx)
		if on, err := q.GetChargeWithoutRegister(ctx); err == nil && on {
			t.Fatal("vio encendido el ajuste de otra empresa")
		}
		if names, err := q.FolioNamesUsedOnBusinessDay(ctx, dia); err == nil && len(names) > 0 {
			t.Fatalf("vio %d nombres de pedidos de otra empresa", len(names))
		}
		if n, err := q.SetChargeWithoutRegister(ctx, db.SetChargeWithoutRegisterParams{Enabled: false}); err == nil && n > 0 {
			t.Fatal("apagó el ajuste de otra empresa")
		}
	})
	var on bool
	if err := k.st.Pool.QueryRow(k.ctx, `select charge_without_register from business_settings where company_id = $1`, defaultCompanyID).Scan(&on); err != nil || !on {
		t.Fatalf("el ajuste de la dueña debe seguir encendido (%v, %v)", on, err)
	}

}

// HTTP: cambiarlo pide configurar la caja, `enabled` ausente es 400, y el 409 dice qué caja cerrar sin
// la cadena de errores por delante.
func TestChargeWithoutRegisterHTTP(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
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
	_, cajeroTok := token("beto-110", "cajero")
	gerente, gerenteTok := token("gina-110", "gerente")
	const path = "/api/v1/settings/charge-without-register"
	if w := do(t, r, http.MethodPut, path, cajeroTok, jsonOf(t, map[string]any{"enabled": true}), "application/json"); w.Code != http.StatusForbidden {
		t.Fatalf("sin configurar la caja = %d; quiere 403", w.Code)
	}
	for _, body := range []map[string]any{{}, {"enabled": nil}, {"enabled": "sí"}} {
		if w := do(t, r, http.MethodPut, path, gerenteTok, jsonOf(t, body), "application/json"); w.Code != http.StatusBadRequest {
			t.Fatalf("%v = %d; quiere 400", body, w.Code)
		}
	}
	abrirCajaPrincipal(t, st, gerente)
	w := do(t, r, http.MethodPut, path, gerenteTok, jsonOf(t, map[string]any{"enabled": true}), "application/json")
	var got struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusConflict || got.Error.Code != "CASH_SESSION_OPEN" || !strings.HasPrefix(got.Error.Message, "Cierra Caja principal") {
		t.Fatalf("con caja abierta = %d %s; quiere 409 CASH_SESSION_OPEN que empiece con «Cierra Caja principal»", w.Code, w.Body.String())
	}
}
