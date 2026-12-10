//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// TOMAR PEDIDOS CON LA CAJA CERRADA (spec 108): «tomar pedidos sí, cobrar no». El pedido nace sin
// turno y entra al turno que se abre después (o al del cobro, si la apertura no lo alcanzó).

type shiftlessKit struct {
	st     *store.Store
	orders *app.OrdersService
	back   *app.BackofficeService
	ctx    context.Context
	user   int64
	reg    int64
}

func newShiftlessKit(t *testing.T) *shiftlessKit {
	t.Helper()
	st := newTestStore(t)
	return &shiftlessKit{
		st: st, orders: app.NewOrdersService(st, clock), back: app.NewBackofficeService(st, clock),
		ctx: context.Background(), user: makeUser(t, st, "cajero_sin_caja", "cajero"),
		reg: registerID(t, st, "Caja principal"),
	}
}

func (k *shiftlessKit) order(t *testing.T, product int64) *app.OrderView {
	t.Helper()
	o, err := k.orders.Create(k.ctx, app.CreateOrderCmd{
		ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: k.user,
		Lines: []domain.OrderLineInput{{ProductID: product, Qty: pesos("1")}},
	})
	if err != nil {
		t.Fatalf("crear el pedido con la caja cerrada: %v", err)
	}
	return o
}

func (k *shiftlessKit) open(t *testing.T) int64 {
	t.Helper()
	v, err := k.back.OpenSession(k.ctx, k.reg, app.AperturaCmd{}, k.user)
	if err != nil {
		t.Fatalf("abrir caja: %v", err)
	}
	return v.ID
}

func (k *shiftlessKit) sessionOf(t *testing.T, orderID int64) *int64 {
	t.Helper()
	var s *int64
	if err := k.st.Pool.QueryRow(k.ctx, `select register_session_id from orders where id = $1`, orderID).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (k *shiftlessKit) folioOf(t *testing.T, orderID int64) string {
	t.Helper()
	var f *string
	if err := k.st.Pool.QueryRow(k.ctx, `select folio_name from orders where id = $1`, orderID).Scan(&f); err != nil {
		t.Fatal(err)
	}
	if f == nil {
		return ""
	}
	return *f
}

func TestAnOrderTakenWithTheRegisterClosedHasNoShiftButHasNameStockAndCost(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Té sin caja", pesos("60"), true)
	o := k.order(t, prod)
	if s := k.sessionOf(t, o.ID); s != nil {
		t.Fatalf("con la caja cerrada el pedido debe nacer sin turno, quedó en el %d", *s)
	}
	if k.folioOf(t, o.ID) == "" {
		t.Fatal("el pedido sin turno debe llevar nombre para cantarlo")
	}
	if n := countOrderMovements(t, k.st, o.ID); n == 0 {
		t.Fatal("tomar el pedido sin caja debe descontar inventario como con caja")
	}
	var costo *string
	if err := k.st.Pool.QueryRow(k.ctx, `select unit_cost::text from order_lines where order_id = $1`, o.ID).Scan(&costo); err != nil || costo == nil {
		t.Fatalf("el renglón debe guardar su costo (err=%v)", err)
	}

	// FR-008: cancelar y entregar un pedido sin turno funcionan como en el turno abierto.
	otro := k.order(t, prod)
	if err := k.orders.Cancel(k.ctx, otro.ID, k.user, "se fue el cliente"); err != nil {
		t.Fatalf("cancelar un pedido sin turno: %v", err)
	}
	// Quitar un producto sin pagar de un pedido sin turno: antes «sin turno» se leía como «turno cerrado».
	cuarto := k.order(t, prod)
	if _, err := k.orders.CancelarRenglon(k.ctx, cuarto.ID, cuarto.Lines[0].ID, k.user, "se equivocó"); err != nil {
		t.Fatalf("quitar un producto de un pedido sin turno: %v", err)
	}
	tercero := k.order(t, prod)
	if err := k.orders.DeliverAll(k.ctx, tercero.ID); err != nil {
		t.Fatalf("entregar un pedido sin turno: %v", err)
	}
}

func TestShiftlessOrdersDoNotRepeatNamesAndAResendReturnsTheSameOrder(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Café sin caja", pesos("40"), false)
	a, b := k.order(t, prod), k.order(t, prod)
	if k.folioOf(t, a.ID) == k.folioOf(t, b.ID) {
		t.Fatalf("dos pedidos sin turno salieron con el mismo nombre %q: al reclamarlos chocarían", k.folioOf(t, a.ID))
	}

	cmd := app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: k.user,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: pesos("1")}}}
	primero, err := k.orders.Create(k.ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	k.open(t)
	reenvio, err := k.orders.Create(k.ctx, cmd)
	if err != nil || reenvio.ID != primero.ID {
		t.Fatalf("el reenvío con la caja ya abierta debe devolver el mismo pedido %d, dio %v (%v)", primero.ID, reenvio, err)
	}
}

func TestChargingWithTheRegisterClosedIsRejectedAndRecordsNothing(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Agua sin caja", pesos("20"), false))
	_, err := k.orders.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: paymentMethodID(t, k.st, "Efectivo"),
		Amount: pesos("20"), ActorID: k.user})
	if !errors.Is(err, domain.ErrNoOpenRegister) {
		t.Fatalf("cobrar sin caja debe rechazarse con ErrNoOpenRegister, fue %v", err)
	}
	var n int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) from order_payments where order_id = $1`, o.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("no debe quedar ningún pago con la caja cerrada, hay %d", n)
	}
}

// salesShifts dice en qué turnos aparece el pedido entre las ventas del corte.
func salesShifts(t *testing.T, k *shiftlessKit, orderID int64, shifts ...int64) []int64 {
	t.Helper()
	var en []int64
	for _, s := range shifts {
		rows, err := db.New(k.st.Pool).SessionSales(k.ctx, db.SessionSalesParams{RegisterSessionID: &s, Lim: 500})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.ID == orderID {
				en = append(en, s)
			}
		}
	}
	return en
}

func TestAnOrderTakenWithoutTheRegisterCountsInExactlyOneCut(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Crepa sin caja", pesos("85"), false))
	s1 := k.open(t)
	efectivo := paymentMethodID(t, k.st, "Efectivo")
	if _, err := k.orders.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: efectivo, Amount: pesos("85"), ActorID: k.user}); err != nil {
		t.Fatal(err)
	}
	if err := k.orders.DeliverAll(k.ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.back.CloseSession(k.ctx, k.reg, k.user, cierreDelCajonAMano(t, k.st, map[int]decimal.Decimal{int(efectivo): pesos("85")})); err != nil {
		t.Fatalf("cerrar: %v", err)
	}
	// El turno siguiente (sin pasar por el conteo de apertura: lo que se mira es si el pedido sale ahí).
	var s2 int64
	if err := k.st.Pool.QueryRow(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id)
		values ($1, 0, $2, $3) returning id`, fixedNow, k.user, k.reg).Scan(&s2); err != nil {
		t.Fatal(err)
	}
	if en := salesShifts(t, k, o.ID, s1, s2); len(en) != 1 || en[0] != s1 {
		t.Fatalf("el pedido tomado sin caja salió en las ventas de los turnos %v; debe salir solo en el que lo reclamó (%d)", en, s1)
	}
	var pago *int64
	if err := k.st.Pool.QueryRow(k.ctx, `select register_session_id from order_payments where order_id = $1`, o.ID).Scan(&pago); err != nil || pago == nil || *pago != s1 {
		t.Fatalf("el dinero del pedido tomado sin caja debe caer en el mismo turno que su venta (%d), cayó en %v", s1, pago)
	}
}

func TestOpeningClaimsYesterdaysOrderKeepsItsDateAndLeavesStockAlone(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Bobah de ayer", pesos("70"), true))
	ayer := fixedNow.AddDate(0, 0, -1).Format("2006-01-02")
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set business_date = $2, opened_at = now() - interval '20 hours' where id = $1`, o.ID, ayer); err != nil {
		t.Fatal(err)
	}
	antes := countOrderMovements(t, k.st, o.ID)
	s := k.open(t)
	if got := k.sessionOf(t, o.ID); got == nil || *got != s {
		t.Fatalf("el pedido de ayer tomado sin caja debe entrar al turno que se abre (%d), quedó en %v", s, got)
	}
	var fecha time.Time
	if err := k.st.Pool.QueryRow(k.ctx, `select business_date from orders where id = $1`, o.ID).Scan(&fecha); err != nil || fecha.Format("2006-01-02") != ayer {
		t.Fatalf("el pedido reclamado debe conservar su fecha de venta %s, tiene %v", ayer, fecha)
	}
	if d := countOrderMovements(t, k.st, o.ID); d != antes {
		t.Fatalf("reclamar no debe mover inventario: %d movimientos antes, %d después", antes, d)
	}
}

func TestTwoOrphansWithTheSameNameDoNotBreakTheOpening(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Alitas sin caja", pesos("120"), false)
	a, b := k.order(t, prod), k.order(t, prod)
	// Como los dejaría la API anterior o un camino que no toma el candado de nombres.
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set folio_name = 'Tigre' where id = any($1)`, []int64{a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	k.open(t)
	if fa, fb := k.folioOf(t, a.ID), k.folioOf(t, b.ID); fa == fb {
		t.Fatalf("los dos huérfanos entraron al turno con el mismo nombre %q", fa)
	}
}

func TestAnotherBranchDoesNotClaimTheOrphan(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Frappé sin caja", pesos("75"), false))
	var otra int64
	if err := k.st.Pool.QueryRow(k.ctx, `with b as (insert into branches (company_id, branch_number, code, name)
		values ($1, 2, 'SU2', 'Sucursal 2') returning id)
		insert into cash_registers (company_id, name, is_primary, branch_id) select $1, 'Caja sucursal 2', true, id from b returning id`,
		defaultCompanyID).Scan(&otra); err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id, company_id)
		values ($1, 0, $2, $3, $4)`, fixedNow, k.user, otra, defaultCompanyID); err != nil {
		t.Fatal(err)
	}
	var sesion int64
	if err := k.st.Pool.QueryRow(k.ctx, `select id from register_sessions where register_id = $1`, otra).Scan(&sesion); err != nil {
		t.Fatal(err)
	}
	if err := app.ReclaimOrphanOrders(k.ctx, db.New(k.st.Pool), sesion, pgtype.Date{Time: fixedNow, Valid: true}); err != nil {
		t.Fatal(err)
	}
	if s := k.sessionOf(t, o.ID); s != nil {
		t.Fatalf("el turno de otra sucursal se quedó con el pedido (turno %d)", *s)
	}
}

func TestChargingAnOrphanOutsideTheClaimWindowBringsItIntoTheShift(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Malteada vieja", pesos("90"), false))
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set opened_at = now() - interval '3 days' where id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	s := k.open(t)
	if got := k.sessionOf(t, o.ID); got != nil {
		t.Fatalf("un huérfano de hace 3 días sin cierre previo queda fuera del periodo; lo reclamó el %d", *got)
	}
	if _, err := k.orders.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: paymentMethodID(t, k.st, "Efectivo"),
		Amount: pesos("90"), ActorID: k.user}); err != nil {
		t.Fatal(err)
	}
	if got := k.sessionOf(t, o.ID); got == nil || *got != s {
		t.Fatalf("cobrar el huérfano debe traerlo al turno del pago (%d), quedó en %v: el dinero en un corte y la venta en ninguno", s, got)
	}
}

func TestAnOrderCreatedWhileAnotherTabletOpensTheRegisterLandsInThatShift(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Limonada carrera", pesos("35"), false)
	// La apertura de la otra tableta, retenida a media transacción: la caja tomada `for update` y el
	// turno escrito pero sin confirmar.
	tx, err := k.st.Pool.Begin(k.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(k.ctx) }()
	if _, err := tx.Exec(k.ctx, `select id from cash_registers where id = $1 for update`, k.reg); err != nil {
		t.Fatal(err)
	}
	var sesion int64
	if err := tx.QueryRow(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id)
		values ($1, 0, $2, $3) returning id`, fixedNow, k.user, k.reg).Scan(&sesion); err != nil {
		t.Fatal(err)
	}
	listo := make(chan *app.OrderView, 1)
	go func() {
		o, err := k.orders.Create(context.Background(), app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "mostrador",
			OpenedBy: k.user, Lines: []domain.OrderLineInput{{ProductID: prod, Qty: pesos("1")}}})
		if err != nil {
			t.Errorf("crear durante la apertura: %v", err)
		}
		listo <- o
	}()
	select {
	case <-listo:
		t.Fatal("el pedido no esperó a la apertura en curso: pudo quedar fuera del turno que se abría")
	case <-time.After(400 * time.Millisecond):
	}
	if err := tx.Commit(k.ctx); err != nil {
		t.Fatal(err)
	}
	o := <-listo
	if o == nil {
		return
	}
	if got := k.sessionOf(t, o.ID); got == nil || *got != sesion {
		t.Fatalf("el pedido creado mientras se abría la caja debe quedar en ese turno (%d), quedó en %v", sesion, got)
	}
}

func TestAClaimedUnpaidOrderBlocksTheCloseLikeAnyOther(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	k.order(t, makeProduct(t, k.st, "Waffle pendiente", pesos("95"), false))
	k.open(t)
	_, err := k.back.CloseSession(k.ctx, k.reg, k.user, cierreDelCajonAMano(t, k.st, nil))
	if !errors.Is(err, domain.ErrOpenOrders) {
		t.Fatalf("el pedido reclamado sin entregar debe frenar el cierre como cualquier pendiente del turno, fue %v", err)
	}
}

// Las consultas nuevas leen pedidos y cajas de una empresa: en los tres casos donde RLS ya falló, no
// alcanzan nada de la dueña.
func TestShiftlessQueriesAreIsolated(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Aislado", pesos("10"), false))
	_ = o
	otra := makeCompany(t, k.st, "otra-sin-caja")
	var sesion int64
	if err := k.st.Pool.QueryRow(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id)
		values ($1, 0, $2, $3) returning id`, fixedNow, k.user, k.reg).Scan(&sesion); err != nil {
		t.Fatal(err)
	}
	inTheThreeCases(t, defaultCompanyID, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		q := st.QC(ctx)
		if names, err := q.FolioNamesUsedWithoutShift(ctx); err == nil && len(names) > 0 {
			t.Fatalf("vio %d nombres de pedidos sin turno de otra empresa", len(names))
		}
		if rows, err := q.ListOrphanCounterOrders(ctx, sesion); err == nil && len(rows) > 0 {
			t.Fatalf("vio %d pedidos sin turno de otra empresa para reclamar", len(rows))
		}
		if id, err := q.LockPrimaryRegisterForShare(ctx); err == nil && id == k.reg {
			t.Fatal("tomó la caja principal de otra empresa")
		}
	})
}

// La otra dirección de la carrera: un pedido sin turno a media transacción (con la caja tomada
// `for share`) y otra tableta abriendo. La apertura espera y lo reclama.
func TestAnOpeningWaitsForAnOrderInFlightAndClaimsIt(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Horchata carrera", pesos("35"), false)
	plantilla := k.order(t, prod)
	tx, err := k.st.Pool.Begin(k.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(k.ctx) }()
	if _, err := tx.Exec(k.ctx, `select id from cash_registers where id = $1 for share`, k.reg); err != nil {
		t.Fatal(err)
	}
	var enVuelo int64
	if err := tx.QueryRow(k.ctx, `insert into orders (client_uuid, business_date, daily_number, service_type, opened_by,
		subtotal, total, status, folio_name, branch_id, company_id, reference)
		select gen_random_uuid(), business_date, 0, service_type, opened_by, 0, 0, 'abierta', 'Ocelote', branch_id, company_id,
		       left(reference, 12) || 'ZZZZZZ'
		  from orders where id = $1 returning id`, plantilla.ID).Scan(&enVuelo); err != nil {
		t.Fatal(err)
	}
	abierta := make(chan int64, 1)
	go func() {
		v, err := k.back.OpenSession(context.Background(), k.reg, app.AperturaCmd{}, k.user)
		if err != nil {
			t.Errorf("abrir durante un pedido en vuelo: %v", err)
			abierta <- 0
			return
		}
		abierta <- v.ID
	}()
	select {
	case <-abierta:
		t.Fatal("la apertura no esperó al pedido en vuelo: lo habría dejado fuera de su reclamo")
	case <-time.After(400 * time.Millisecond):
	}
	if err := tx.Commit(k.ctx); err != nil {
		t.Fatal(err)
	}
	s := <-abierta
	if got := k.sessionOf(t, enVuelo); s == 0 || got == nil || *got != s {
		t.Fatalf("el pedido que confirmó mientras se abría debe entrar al turno (%d), quedó en %v", s, got)
	}
}

// «Pasar» desde un pedido sin turno crea otro sin turno con el primero bloqueado. La apertura que corre
// a la vez reclama el primero cuando «Pasar» confirma, y tiene que volver a listar para ver el nuevo.
func TestAMoveDuringTheOpeningLeavesNoOrphanBehind(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Café pasado", pesos("40"), false)
	origen := k.order(t, prod)
	tx, err := k.st.Pool.Begin(k.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(k.ctx) }()
	if _, err := tx.Exec(k.ctx, `select id from orders where id = $1 for update`, origen.ID); err != nil {
		t.Fatal(err)
	}
	var nuevo int64
	if err := tx.QueryRow(k.ctx, `insert into orders (client_uuid, business_date, daily_number, service_type, opened_by,
		subtotal, total, status, folio_name, branch_id, company_id, reference)
		select gen_random_uuid(), business_date, 0, service_type, opened_by, 0, 0, 'abierta', 'Lince', branch_id, company_id,
		       left(reference, 12) || 'YYYYYY'
		  from orders where id = $1 returning id`, origen.ID).Scan(&nuevo); err != nil {
		t.Fatal(err)
	}
	abierta := make(chan int64, 1)
	go func() {
		v, err := k.back.OpenSession(context.Background(), k.reg, app.AperturaCmd{}, k.user)
		if err != nil {
			t.Errorf("abrir: %v", err)
			abierta <- 0
			return
		}
		abierta <- v.ID
	}()
	time.Sleep(300 * time.Millisecond)
	if err := tx.Commit(k.ctx); err != nil {
		t.Fatal(err)
	}
	s := <-abierta
	if got := k.sessionOf(t, nuevo); s == 0 || got == nil || *got != s {
		t.Fatalf("el pedido creado por «Pasar» durante la apertura quedó sin turno (%v), fuera de todo corte", got)
	}
}

// Un pedido cuya transacción empezó antes de que un cierre confirmara nace sin turno con una hora
// anterior al cierre: el periodo del reclamo lo tiene que alcanzar igual.
func TestAnOrderStartedJustBeforeACloseIsStillClaimed(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	prod := makeProduct(t, k.st, "Té al cierre", pesos("30"), false)
	k.open(t)
	if _, err := k.back.CloseSession(k.ctx, k.reg, k.user, cierreDelCajonAMano(t, k.st, nil)); err != nil {
		t.Fatal(err)
	}
	o := k.order(t, prod)
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set opened_at = (select max(closed_at) from register_sessions) - interval '1 second' where id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	var s int64
	if err := k.st.Pool.QueryRow(k.ctx, `insert into register_sessions (business_date, opening_cash, opened_by, register_id)
		values ($1, 0, $2, $3) returning id`, fixedNow, k.user, k.reg).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if err := app.ReclaimOrphanOrders(k.ctx, db.New(k.st.Pool), s, pgtype.Date{Time: fixedNow, Valid: true}); err != nil {
		t.Fatal(err)
	}
	if got := k.sessionOf(t, o.ID); got == nil || *got != s {
		t.Fatalf("el pedido que empezó un segundo antes del cierre quedó fuera del reclamo (%v)", got)
	}
}

// /quote y /pay con la misma regla: un pedido de mostrador sin turno, entregado y fuera del periodo
// del reclamo, el cobro lo reclama; la cotización no puede decir que es «de un turno cerrado».
func TestQuoteAndChargeAgreeOnAShiftlessOrder(t *testing.T) {
	t.Parallel()
	k := newShiftlessKit(t)
	o := k.order(t, makeProduct(t, k.st, "Pay viejo", pesos("50"), false))
	if err := k.orders.DeliverAll(k.ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set opened_at = now() - interval '3 days' where id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	k.open(t)
	if _, err := k.orders.Quote(k.ctx, app.QuoteCmd{OrderID: o.ID,
		Lines: []domain.SelectedPieces{{LineID: o.Lines[0].ID, Qty: pesos("1")}}}); err != nil {
		t.Fatalf("la cotización rechazó lo que el cobro sí cobra: %v", err)
	}
}
