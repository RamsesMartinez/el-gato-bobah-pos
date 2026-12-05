//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"uuid"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// PAGO REBOTADO (spec 102; buzón de finanzas del 2-dic). Una venta entregada se cobró por
// transferencia, su turno cerró, y días después el banco devolvió el dinero. El pago se queda en su
// día y en su turno; el día en que se supo resta lo rebotado y da por perdido lo que falta.

// bounceKit es chargeKit con la transferencia y un día de venta anterior al del rebote.
type bounceKit struct {
	chargeKit
	spei int16
}

func newBounceKit(t *testing.T) bounceKit {
	t.Helper()
	k := bounceKit{chargeKit: newChargeKit(t)}
	k.spei = paymentMethodID(t, k.st, "Transferencia SPEI")
	return k
}

// saleDay es el día de la venta: tres días antes del rebote (el reloj de las pruebas está fijo).
var saleDay = domain.BusinessDate(fixedNow, time.UTC).AddDate(0, 0, -3)

// sellWith vende un ramen de $135 de mostrador con los pagos dados, por método.
func (k bounceKit) sellWith(t *testing.T, pays ...payPart) *app.OrderView {
	t.Helper()
	o, err := k.svc.Create(k.ctx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "mostrador",
		OpenedBy: k.admin, Lines: []domain.OrderLineInput{{ProductID: k.prod, Qty: pesos("1")}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(k.ctx, `update order_lines set unit_price = 135, line_total = 135 where order_id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set subtotal = 135, total = 135 where id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range pays {
		if _, err := k.svc.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: p.method, Amount: pesos(p.amount), Tip: pesos(p.tip), ActorID: k.admin}); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

type payPart struct {
	method int16
	amount string
	tip    string
}

// backdate lleva el pedido y sus pagos al día de la venta, como si se hubieran cobrado entonces.
func (k bounceKit) backdate(t *testing.T, orderID int64) {
	t.Helper()
	for _, q := range []string{
		`update orders set business_date = $2 where id = $1`,
		`update order_payments set business_date = $2 where order_id = $1`,
	} {
		if _, err := k.st.Pool.Exec(k.ctx, q, orderID, saleDay); err != nil {
			t.Fatal(err)
		}
	}
}

func (k bounceKit) bounce(t *testing.T, orderID, paymentID int64) (*app.PaymentBounceView, error) {
	t.Helper()
	cmd := app.PaymentBounceCmd{OrderID: orderID, PaymentID: paymentID, Reason: "el banco devolvió la transferencia", Actor: k.admin}
	prev, err := k.svc.PreviewPaymentBounce(k.ctx, cmd)
	if err != nil {
		return nil, err
	}
	cmd.ExpectedVersion = prev.ExpectedVersion
	return k.svc.BouncePayment(k.ctx, cmd)
}

func (k bounceKit) paymentOf(t *testing.T, orderID int64, method int16) int64 {
	t.Helper()
	var id int64
	if err := k.st.Pool.QueryRow(k.ctx, `select id from order_payments where order_id = $1 and payment_method_id = $2`, orderID, method).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (k bounceKit) summary(t *testing.T, from, to time.Time) *app.SalesSummaryView {
	t.Helper()
	f := domain.SalesFilter{Range: domain.Range{From: from, To: to}, Sort: "fecha", Dir: "desc", Limit: 50}
	v, err := app.NewSalesService(k.st, clock).Summary(k.ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func methodNet(v *app.SalesSummaryView, method int16) decimal.Decimal {
	for _, m := range v.ByMethod {
		if m.MethodID == method {
			return m.Total
		}
	}
	return decimal.Zero
}

func today() time.Time { return domain.BusinessDate(fixedNow, time.UTC) }

// sellBounceable: transferencia completa, turno cerrado, venta tres días antes.
func (k bounceKit) sellBounceable(t *testing.T) (*app.OrderView, int64) {
	t.Helper()
	o := k.sellWith(t, payPart{k.spei, "135", "0"})
	k.close(t, map[int]decimal.Decimal{int(k.spei): pesos("135")})
	k.backdate(t, o.ID)
	return o, k.paymentOf(t, o.ID, k.spei)
}

// Constitución III: un peso rebotado se cuenta UNA vez. En un periodo que cubre la venta y el rebote,
// el cobrado neto de la transferencia es 0 y lo perdido es el monto; cobrado + perdido = total.
func TestUnPagoRebotadoSeCuentaUnaSolaVez(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o, pay := k.sellBounceable(t)
	before := k.summary(t, saleDay, saleDay)

	v, err := k.bounce(t, o.ID, pay)
	if err != nil {
		t.Fatal(err)
	}
	if !v.WriteOff.Amount.Equal(pesos("135")) || v.WriteOff.BusinessDate != today().Format(time.DateOnly) {
		t.Fatalf("se dio por perdido %s el %s; quiere 135 hoy", v.WriteOff.Amount, v.WriteOff.BusinessDate)
	}

	todo := k.summary(t, saleDay, today())
	cobrado := methodNet(todo, k.spei)
	if !cobrado.IsZero() {
		t.Fatalf("en el periodo completo la transferencia rebotada sigue como COBRADO: %s (y además como perdido %s): el peso se contó dos veces",
			cobrado, todo.WrittenOff.Amount)
	}
	if !cobrado.Add(todo.WrittenOff.Amount).Equal(pesos("135")) {
		t.Fatalf("cobrado %s + perdido %s ≠ total 135", cobrado, todo.WrittenOff.Amount)
	}

	t.Run("el día de la venta no cambia", func(t *testing.T) {
		after := k.summary(t, saleDay, saleDay)
		if !after.Total.Equal(before.Total) || !methodNet(after, k.spei).Equal(methodNet(before, k.spei)) || !after.WrittenOff.Amount.Equal(before.WrittenOff.Amount) {
			t.Fatalf("el día de la venta se reescribió: total %s→%s", before.Total, after.Total)
		}
	})
	t.Run("hoy baja lo rebotado y sube lo perdido", func(t *testing.T) {
		hoy := k.summary(t, today(), today())
		if !methodNet(hoy, k.spei).Equal(pesos("-135")) || !hoy.WrittenOff.Amount.Equal(pesos("135")) {
			t.Fatalf("hoy: transferencia %s, perdido %s; quiere -135 y 135", methodNet(hoy, k.spei), hoy.WrittenOff.Amount)
		}
		if !hoy.Bounced.Amount.Equal(pesos("135")) || hoy.Bounced.Count != 1 {
			t.Fatalf("rebotados hoy = %+v", hoy.Bounced)
		}
	})
}

func TestPaymentBounceKeepsTheSaleAndItsShift(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o, pay := k.sellBounceable(t)
	var movs int
	count := func() (int, string, string) {
		var m int
		var e, d decimal.Decimal
		if err := k.st.Pool.QueryRow(k.ctx, `select (select count(*) from stock_movements),
			(select coalesce(sum(expected),0) from register_session_totals), (select coalesce(sum(declared),0) from register_session_totals)`).Scan(&m, &e, &d); err != nil {
			t.Fatal(err)
		}
		return m, e.String(), d.String()
	}
	movs, e0, d0 := count()

	prev, err := k.svc.PreviewPaymentBounce(k.ctx, app.PaymentBounceCmd{OrderID: o.ID, PaymentID: pay, Reason: "rebotó", Actor: k.admin})
	if err != nil {
		t.Fatal(err)
	}
	if !prev.Payment.SessionClosed || !prev.WriteOff.Amount.Equal(pesos("135")) {
		t.Fatalf("vista previa = %+v", prev)
	}
	var marked int
	_ = k.st.Pool.QueryRow(k.ctx, `select count(*) from order_payments where bounced_at is not null`).Scan(&marked)
	if marked != 0 {
		t.Fatal("la vista previa escribió el rebote")
	}

	if _, err := k.bounce(t, o.ID, pay); err != nil {
		t.Fatal(err)
	}
	m1, e1, d1 := count()
	if m1 != movs {
		t.Fatalf("el rebote movió inventario: %d movimientos nuevos", m1-movs)
	}
	if e1 != e0 || d1 != d0 {
		t.Fatalf("la foto del corte cambió: esperado %s→%s, declarado %s→%s", e0, e1, d0, d1)
	}
	if name := k.mismatch(t); name != "" {
		t.Fatalf("la lista de pagos del turno ya no cuadra con su foto en %s", name)
	}
	d, err := k.svc.Detail(k.ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != domain.StatusEntregada || !d.Outstanding.IsZero() || !d.WrittenOff.Equal(pesos("135")) {
		t.Fatalf("pedido: estado %s, debe %s, perdido %s", d.Status, d.Outstanding, d.WrittenOff)
	}
	bounced := false
	for _, p := range d.Payments {
		if p.ID == pay && p.Bounced {
			bounced = true
		}
	}
	if !bounced {
		t.Fatal("el detalle no marca el pago como rebotado")
	}

	var acciones []string
	rows, err := k.st.Pool.Query(k.ctx, `select action from audit_events where entity_type = 'order' and entity_id = $1 order by id`, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		acciones = append(acciones, a)
	}
	rows.Close()
	if !contains(acciones, "payment.bounced") || !contains(acciones, "stock.written_off") {
		t.Fatalf("bitácora = %v; faltan el rebote o el dar por perdido", acciones)
	}

	t.Run("no debe nada: el cierre de caja no lo ve", func(t *testing.T) {
		owing, err := k.st.Q.OwingDeliveredOrders(k.ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range owing {
			if w.ID == o.ID && domain.Owed(w.Total, w.Paid, w.WrittenOffAmount).IsPositive() {
				t.Fatal("el pedido rebotado y dado por perdido aparece debiendo")
			}
		}
	})
	t.Run("segundo rebote del mismo pago: 409", func(t *testing.T) {
		if _, err := k.bounce(t, o.ID, pay); !errors.Is(err, domain.ErrPaymentAlreadyBounced) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("versión distinta a la de la vista previa: 409", func(t *testing.T) {
		o2, pay2 := k.sellBounceable2(t)
		_, err := k.svc.BouncePayment(k.ctx, app.PaymentBounceCmd{OrderID: o2.ID, PaymentID: pay2, Reason: "x", Actor: k.admin, ExpectedVersion: "vieja"})
		if !errors.Is(err, domain.ErrOrderChanged) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("ya no se cancela", func(t *testing.T) {
		err := k.svc.CancelarConDevolucion(k.ctx, app.CancelacionCmd{OrderID: o.ID, Motivo: "se fue", ActorID: k.admin})
		if !errors.Is(err, domain.ErrCancelWrittenOff) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("el pago rebotado no se anula", func(t *testing.T) {
		if _, err := k.svc.VoidPayment(k.ctx, o.ID, pay, k.admin, "error"); !errors.Is(err, domain.ErrPaymentBounced) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no hay cobrado que devolver", func(t *testing.T) {
		err := k.svc.Devolver(k.ctx, app.DevolucionCmd{OrderID: o.ID, Monto: pesos("10"), Motivo: "queja", ActorID: k.admin})
		if !errors.Is(err, domain.ErrSinCobrosQueDevolver) {
			t.Fatalf("devolver dinero que nunca llegó: err = %v", err)
		}
	})
	t.Run("pago de otro pedido: 404", func(t *testing.T) {
		o3, _ := k.sellBounceable2(t)
		if _, err := k.bounce(t, o3.ID, pay); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})
}

// sellBounceable2 es otra venta por transferencia en un turno nuevo (el del kit ya cerró).
func (k bounceKit) sellBounceable2(t *testing.T) (*app.OrderView, int64) {
	t.Helper()
	if _, err := k.back.OpenSession(k.ctx, k.register, app.AperturaCmd{}, k.admin); err != nil && !errors.Is(err, domain.ErrConflict) {
		t.Fatal(err)
	}
	o := k.sellWith(t, payPart{k.spei, "135", "0"})
	entregarPendientes(t, k.st)
	return o, k.paymentOf(t, o.ID, k.spei)
}

func TestPaymentBounceRejections(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	t.Run("efectivo", func(t *testing.T) {
		o := k.sellWith(t, payPart{k.efe, "135", "0"})
		entregarPendientes(t, k.st)
		if _, err := k.bounce(t, o.ID, k.paymentOf(t, o.ID, k.efe)); !errors.Is(err, domain.ErrBounceTouchesDrawer) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("plataforma", func(t *testing.T) {
		o := k.chargeKit.sell(t, k.uberLinea, true)
		entregarPendientes(t, k.st)
		if _, err := k.bounce(t, o.ID, k.paymentOf(t, o.ID, k.uberLinea)); !errors.Is(err, domain.ErrBouncePlatform) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("sin motivo", func(t *testing.T) {
		o := k.sellWith(t, payPart{k.spei, "135", "0"})
		entregarPendientes(t, k.st)
		_, err := k.svc.PreviewPaymentBounce(k.ctx, app.PaymentBounceCmd{OrderID: o.ID, PaymentID: k.paymentOf(t, o.ID, k.spei), Reason: "  ", Actor: k.admin})
		if !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("err = %v", err)
		}
	})
}

// US2: efectivo + transferencia; rebota la transferencia y se pierde solo lo suyo.
func TestPaymentBounceOfOneOfTwoPayments(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o := k.sellWith(t, payPart{k.efe, "35", "0"}, payPart{k.spei, "100", "0"})
	k.close(t, map[int]decimal.Decimal{int(k.efe): pesos("35"), int(k.spei): pesos("100")})
	v, err := k.bounce(t, o.ID, k.paymentOf(t, o.ID, k.spei))
	if err != nil {
		t.Fatal(err)
	}
	if !v.WriteOff.Amount.Equal(pesos("100")) || !v.PaidAfter.Equal(pesos("35")) {
		t.Fatalf("perdido %s, pagado después %s; quiere 100 y 35", v.WriteOff.Amount, v.PaidAfter)
	}
	if name := k.mismatch(t); name != "" {
		t.Fatalf("el corte dejó de cuadrar en %s", name)
	}
}

// Hallazgo 2 del db-architect: con la suma en bruto, el pedido «saldado» escondía deuda real en cuanto
// su otro pago se anulaba. Con una sola noción de pagado vivo, el pedido vuelve a deber y bloquea el cierre.
func TestAVoidAfterABounceLeavesTheOrderOwing(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	// Los dos pagos en el turno abierto: el rebote se permite también ahí, y el efectivo se puede anular.
	o := k.sellWith(t, payPart{k.spei, "100", "0"}, payPart{k.efe, "35", "0"})
	entregarPendientes(t, k.st)
	if _, err := k.bounce(t, o.ID, k.paymentOf(t, o.ID, k.spei)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.svc.VoidPayment(k.ctx, o.ID, k.paymentOf(t, o.ID, k.efe), k.admin, "se cobró de más"); err != nil {
		t.Fatal(err)
	}
	d, err := k.svc.Detail(k.ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Outstanding.Equal(pesos("35")) {
		t.Fatalf("debe %s; quiere 35 (135 − 100 perdido − 0 vivo): el rebote escondió la deuda", d.Outstanding)
	}
	_, err = k.back.CloseSession(k.ctx, k.register, k.admin, cierreDelCajonAMano(t, k.st, map[int]decimal.Decimal{}))
	if !errors.Is(err, domain.ErrUnpaidOrders) {
		t.Fatalf("cerrar con el pedido debiendo: err = %v", err)
	}
}

// Hallazgo 1 del db-architect: la propina de un pago rebotado no se ofrece por entregar.
func TestBouncedTipIsNotOfferedForPayout(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o := k.sellWith(t, payPart{k.spei, "135", "15"})
	entregarPendientes(t, k.st)
	session := openSessionID(t, k.st, k.register)
	before, err := k.st.Q.TipPaymentsForSession(k.ctx, session)
	if err != nil || len(before) == 0 {
		t.Fatalf("la propina debía estar por entregar antes del rebote: %v, %d", err, len(before))
	}
	if _, err := k.bounce(t, o.ID, k.paymentOf(t, o.ID, k.spei)); err != nil {
		t.Fatal(err)
	}
	after, err := k.st.Q.TipPaymentsForSession(k.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("la propina rebotada sigue ofrecida por entregar: %d", len(after))
	}
}

func openSessionID(t *testing.T, st *store.Store, register int64) int64 {
	t.Helper()
	var id int64
	if err := st.Pool.QueryRow(context.Background(), `select id from register_sessions where register_id = $1 and status = 'abierta'`, register).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPaymentBounceIsolation(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o := k.sellWith(t, payPart{k.spei, "135", "0"})
	entregarPendientes(t, k.st)
	pay := k.paymentOf(t, o.ID, k.spei)
	other := makeCompany(t, k.st, "otra-rebote-102")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewOrdersService(st, clock)
		cmd := app.PaymentBounceCmd{OrderID: o.ID, PaymentID: pay, Reason: "ajeno", Actor: k.admin}
		// NotFound y no cualquier error: un 42501 o un error de escaneo también «fallaría» y dejaría de
		// probar el aislamiento (revisión de seguridad). El candado del pedido va antes que la versión.
		if _, err := svc.PreviewPaymentBounce(ctx, cmd); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("vista previa de un pago ajeno: err = %v; quiere ErrNotFound", err)
		}
		cmd.ExpectedVersion = "x"
		if _, err := svc.BouncePayment(ctx, cmd); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("rebote de un pago ajeno: err = %v; quiere ErrNotFound", err)
		}
	})
	var marked int
	_ = k.st.Pool.QueryRow(k.ctx, `select count(*) from order_payments where id = $1 and bounced_at is not null`, pay).Scan(&marked)
	if marked != 0 {
		t.Fatal("el pago quedó rebotado desde otra empresa")
	}
}

// La ruta: el permiso de corregir lo cobrado también en la vista previa; motivo vacío y campos
// desconocidos como 400; aplicar dos veces, 409.
func TestPaymentBounceHTTPGateAndBoundary(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o := k.sellWith(t, payPart{k.spei, "135", "0"})
	entregarPendientes(t, k.st)
	pay := k.paymentOf(t, o.ID, k.spei)
	r, token := ordersAPI(t, k.st, nil)
	_, cajeroTok := token("cajero_rebote_102", "cajero")
	_, adminTok := token("admin_rebote_102", "admin")
	path := "/api/v1/orders/" + strconv.FormatInt(o.ID, 10) + "/payments/" + strconv.FormatInt(pay, 10) + "/bounce"
	body := `{"reason": "el banco devolvió la transferencia"}`

	for _, p := range []string{path + "/preview", path} {
		if w := do(t, r, http.MethodPost, p, cajeroTok, []byte(body), "application/json"); w.Code != http.StatusForbidden {
			t.Fatalf("un cajero en %s = %d; quiere 403", p, w.Code)
		}
	}
	for name, bad := range map[string]string{
		"motivo vacío":      `{"reason": " "}`,
		"campo desconocido": `{"reason": "x", "amount": 1}`,
	} {
		if w := do(t, r, http.MethodPost, path+"/preview", adminTok, []byte(bad), "application/json"); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s; quiere 400", name, w.Code, w.Body.String())
		}
	}
	w := do(t, r, http.MethodPost, path+"/preview", adminTok, []byte(body), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("vista previa = %d %s", w.Code, w.Body.String())
	}
	var prev struct {
		ExpectedVersion string `json:"expectedVersion"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &prev); err != nil {
		t.Fatal(err)
	}
	apply := `{"reason": "el banco devolvió la transferencia", "expectedVersion": "` + prev.ExpectedVersion + `"}`
	if w := do(t, r, http.MethodPost, path, adminTok, []byte(body), "application/json"); w.Code != http.StatusConflict {
		t.Fatalf("aplicar sin expectedVersion = %d; quiere 409 (no se aplica sin la vista previa)", w.Code)
	}
	if w := do(t, r, http.MethodPost, path, adminTok, []byte(apply), "application/json"); w.Code != http.StatusOK {
		t.Fatalf("aplicar = %d %s", w.Code, w.Body.String())
	}
	if w := do(t, r, http.MethodPost, path, adminTok, []byte(apply), "application/json"); w.Code != http.StatusConflict {
		t.Fatalf("aplicar dos veces = %d; quiere 409", w.Code)
	}
}

// Revisión de código (bloqueante): la propina de un pago rebotado nunca llegó. El renglón de Ventas
// (por pedido) no la cuenta y los reportes de reparto no la ofrecen a nadie.
func TestBouncedTipLeavesTheSaleRowAndTheTipReports(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	o := k.sellWith(t, payPart{k.spei, "135", "15"})
	entregarPendientes(t, k.st)
	if _, err := k.bounce(t, o.ID, k.paymentOf(t, o.ID, k.spei)); err != nil {
		t.Fatal(err)
	}
	f := domain.SalesFilter{Range: domain.Range{From: today(), To: today()}, Sort: "fecha", Dir: "desc", Limit: 50}
	page, err := app.NewSalesService(k.st, clock).List(k.ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Items {
		if r.ID == o.ID && !r.Tips.IsZero() {
			t.Fatalf("el renglón de Ventas cuenta %s de propina rebotada", r.Tips)
		}
	}
	emp, err := k.back.TipsByEmployee(k.ctx, today(), today())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range emp {
		if e.Tips.IsPositive() {
			t.Fatalf("el reparto por empleado ofrece %s de una propina que nunca llegó", e.Tips)
		}
	}
	days, err := k.back.TipsByDay(k.ctx, today(), today())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range days {
		if d.Tips.IsPositive() {
			t.Fatalf("las propinas por día cuentan %s rebotados", d.Tips)
		}
	}
}

// Revisión de seguridad: la pantalla no ofrece cambiar la terminal de un pago rebotado, y el servidor
// tampoco lo permite (movería en el corte un cobro que nunca llegó).
func TestABouncedCardPaymentDoesNotChangeTerminal(t *testing.T) {
	t.Parallel()
	k := newBounceKit(t)
	debito := paymentMethodID(t, k.st, "Tarjeta débito")
	o := k.sellWith(t, payPart{debito, "135", "0"})
	entregarPendientes(t, k.st)
	pay := k.paymentOf(t, o.ID, debito)
	if _, err := k.bounce(t, o.ID, pay); err != nil {
		t.Fatal(err)
	}
	_, err := k.svc.ChangePaymentTerminal(k.ctx, app.ChangeTerminalCmd{OrderID: o.ID, PaymentID: pay, ActorID: k.admin, TerminalID: 1, Reason: "otra"})
	if !errors.Is(err, domain.ErrPaymentBounced) {
		t.Fatalf("err = %v; quiere ErrPaymentBounced", err)
	}
}
