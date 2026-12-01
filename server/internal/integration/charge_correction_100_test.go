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

	"github.com/shopspring/decimal"

	"uuid"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// CORREGIR LO COBRADO EN UN PEDIDO DE PLATAFORMA (spec 100, US1). El caso de noviembre: un pedido de
// Uber se cobró sin la promoción que absorbe la tienda, y su turno ya cerró. La corrección baja el
// total y el pago en línea de Uber, y la foto del corte de ese método por la misma diferencia.
type chargeKit struct {
	st                       *store.Store
	ctx                      context.Context
	svc                      *app.OrdersService
	back                     *app.BackofficeService
	admin                    int64
	prod                     int64
	register                 int64
	uber                     int16
	uberLinea, uberEfec, efe int16
}

func newChargeKit(t *testing.T) chargeKit {
	t.Helper()
	st := newTestStore(t)
	k := chargeKit{st: st, ctx: context.Background(), svc: app.NewOrdersService(st, clock), back: app.NewBackofficeService(st, clock)}
	k.admin = makeUser(t, st, "admin_cobro_100", "admin")
	k.prod = makeProduct(t, st, "Ramen corrección", pesos("135"), false)
	k.register = registerID(t, st, "Caja principal")
	k.uber = platformID(t, st, defaultCompanyID, "Uber Eats")
	k.uberLinea = paymentMethodID(t, st, "Uber Eats en línea")
	k.uberEfec = paymentMethodID(t, st, "Uber Eats efectivo")
	k.efe = paymentMethodID(t, st, "Efectivo")
	if _, err := k.back.OpenSession(k.ctx, k.register, app.AperturaCmd{}, k.admin); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k chargeKit) sell(t *testing.T, method int16, platform bool) *app.OrderView {
	t.Helper()
	tipo, plat := "mostrador", (*int16)(nil)
	if platform {
		tipo, plat = "domicilio", &k.uber
	}
	o, err := k.svc.Create(k.ctx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: tipo, DeliveryPlatformID: plat,
		OpenedBy: k.admin, Lines: []domain.OrderLineInput{{ProductID: k.prod, Qty: pesos("1")}}})
	if err != nil {
		t.Fatal(err)
	}
	// El precio de plataforma lleva su margen: se fija a 135 para que las cuentas del caso se lean.
	if _, err := k.st.Pool.Exec(k.ctx, `update order_lines set unit_price = 135, line_total = 135 where order_id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set subtotal = 135, total = 135 + delivery_fee where id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.svc.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: method, Amount: pesos("135"), ActorID: k.admin}); err != nil {
		t.Fatal(err)
	}
	o, err = k.svc.Detail(k.ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// close cierra el turno declarando lo que se cobró por método.
func (k chargeKit) close(t *testing.T, declared map[int]decimal.Decimal) {
	t.Helper()
	entregarPendientes(t, k.st)
	if _, err := k.back.CloseSession(k.ctx, k.register, k.admin, cierreDelCajonAMano(t, k.st, declared)); err != nil {
		t.Fatal(err)
	}
}

// mismatch compara, método por método, la suma de pagos vivos de cada turno con su foto del corte, y
// devuelve el primero que difiere: es lo que leería un corte cuya lista dice una cifra y su resumen otra.
func (k chargeKit) mismatch(t *testing.T) string {
	t.Helper()
	var name string
	err := k.st.Pool.QueryRow(k.ctx, `
		select pm.name from register_session_totals t
		  join payment_methods pm on pm.id = t.payment_method_id
		  join register_sessions rs on rs.id = t.session_id and rs.status = 'cerrada'
		 where t.expected <> coalesce((select sum(p.amount) from order_payments p
		                                where p.register_session_id = t.session_id and p.payment_method_id = t.payment_method_id), 0)
		 limit 1`).Scan(&name)
	if err != nil {
		return ""
	}
	return name
}

func (k chargeKit) correct(t *testing.T, cmd app.ChargeCorrectionCmd) (*app.ChargeCorrectionView, error) {
	t.Helper()
	prev, err := k.svc.PreviewChargeCorrection(k.ctx, cmd)
	if err != nil {
		return nil, err
	}
	cmd.ExpectedVersion = prev.ExpectedVersion
	if prev.Payment != nil {
		id, before := prev.Payment.ID, prev.Payment.AmountBefore
		cmd.PaymentID, cmd.AmountBefore = &id, &before
	}
	return k.svc.CorrectCharge(k.ctx, cmd)
}

func promo(order int64, amount string, by string, actor int64) app.ChargeCorrectionCmd {
	d := pesos(amount)
	return app.ChargeCorrectionCmd{OrderID: order, Discount: &d, AbsorbedBy: &by, Reason: "promoción del portal", Actor: actor}
}

func TestChargeCorrectionKeepsClosedShiftSummary(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	k.sell(t, k.efe, false)
	k.close(t, map[int]decimal.Decimal{int(k.uberLinea): pesos("135"), int(k.efe): pesos("135")})

	v, err := k.correct(t, promo(o.ID, "35", domain.DiscountAbsorbedByStore, k.admin))
	if err != nil {
		t.Fatal(err)
	}
	if v.Payment == nil || !v.Payment.SessionClosed || !v.Payment.AmountAfter.Equal(pesos("100")) {
		t.Fatalf("pago %+v; quiere el de Uber en línea a 100 en turno cerrado", v.Payment)
	}
	if m := k.mismatch(t); m != "" {
		t.Fatalf("tras corregir, la lista de pagos del turno y su foto difieren en «%s»", m)
	}
	d, err := k.svc.Detail(k.ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Total.Equal(pesos("100")) || !d.Outstanding.IsZero() || d.DiscountAbsorbedBy == nil || *d.DiscountAbsorbedBy != "store" {
		t.Fatalf("pedido total %s, saldo %s, absorbente %v; quiere 100, 0, store", d.Total, d.Outstanding, d.DiscountAbsorbedBy)
	}
	var declared, expected decimal.Decimal
	if err := k.st.Pool.QueryRow(k.ctx, `select declared, expected from register_session_totals where payment_method_id = $1`, k.uberLinea).
		Scan(&declared, &expected); err != nil || !declared.Equal(expected) || !expected.Equal(pesos("100")) {
		t.Fatalf("foto de Uber en línea declarado %s esperado %s (%v); quiere 100 y 100: la diferencia del método no cambia", declared, expected, err)
	}
	var n int
	if err := k.st.Pool.QueryRow(k.ctx, `select count(*) from audit_events where action = 'order.charge_corrected' and order_id = $1
		and after->>'reason' = 'promoción del portal' and after ? 'businessDate'`, o.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d eventos de bitácora con motivo y fecha (%v); quiere 1", n, err)
	}
}

func TestChargeCorrectionLinePriceOnAnOpenShift(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	cmd := app.ChargeCorrectionCmd{OrderID: o.ID, LinePrices: map[int64]decimal.Decimal{o.Lines[0].ID: pesos("120")},
		Reason: "precio viejo en la lista", Actor: k.admin}
	v, err := k.correct(t, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if v.Payment.SessionClosed || !v.After.Total.Equal(pesos("120")) {
		t.Fatalf("vista %+v; quiere total 120 en turno abierto", v)
	}
	d, _ := k.svc.Detail(k.ctx, o.ID)
	if !d.Lines[0].LineTotal.Equal(pesos("120")) || !d.Outstanding.IsZero() {
		t.Fatalf("renglón %s saldo %s; quiere 120 y 0", d.Lines[0].LineTotal, d.Outstanding)
	}
}

func TestChargeCorrectionPreviewWritesNothing(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	if _, err := k.svc.PreviewChargeCorrection(k.ctx, promo(o.ID, "35", "store", k.admin)); err != nil {
		t.Fatal(err)
	}
	d, _ := k.svc.Detail(k.ctx, o.ID)
	var n int
	_ = k.st.Pool.QueryRow(k.ctx, `select count(*) from audit_events where action = 'order.charge_corrected'`).Scan(&n)
	if !d.Total.Equal(pesos("135")) || !d.Discount.IsZero() || n != 0 {
		t.Fatalf("la vista previa escribió: total %s, descuento %s, %d eventos", d.Total, d.Discount, n)
	}
}

func TestChargeCorrectionRejectsWhenPaymentsChangedSinceThePreview(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	cmd := promo(o.ID, "35", "store", k.admin)
	prev, err := k.svc.PreviewChargeCorrection(k.ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	// Otro usuario devuelve el pago y vuelve a cobrar: orders.updated_at no se mueve, los pagos sí.
	if _, err := k.svc.VoidPayment(k.ctx, o.ID, o.Payments[0].ID, k.admin, "se cobró con el método equivocado"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.svc.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: k.uberLinea, Amount: pesos("135"), ActorID: k.admin}); err != nil {
		t.Fatal(err)
	}
	cmd.ExpectedVersion = prev.ExpectedVersion
	if _, err := k.svc.CorrectCharge(k.ctx, cmd); !errors.Is(err, domain.ErrOrderChanged) {
		t.Fatalf("aplicar sobre pagos que la vista previa no mostró = %v; quiere ORDER_CHANGED", err)
	}
}

func TestChargeCorrectionNeverTouchesClosedShiftCash(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberEfec, true)
	k.close(t, map[int]decimal.Decimal{int(k.uberEfec): pesos("135")})
	if _, err := k.svc.PreviewChargeCorrection(k.ctx, promo(o.ID, "35", "store", k.admin)); !errors.Is(err, domain.ErrNoPlatformPayment) {
		t.Fatalf("corregir un pedido cobrado en efectivo de Uber en turno cerrado = %v; quiere NO_PLATFORM_PAYMENT", err)
	}
	d, _ := k.svc.Detail(k.ctx, o.ID)
	if !d.Total.Equal(pesos("135")) || k.mismatch(t) != "" {
		t.Fatalf("algo cambió: total %s, foto %q", d.Total, k.mismatch(t))
	}
}

func TestChargeCorrectionToZeroVoidsThePlatformPayment(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	k.close(t, map[int]decimal.Decimal{int(k.uberLinea): pesos("135")})
	v, err := k.correct(t, promo(o.ID, "135", domain.DiscountAbsorbedByPlatform, k.admin))
	if err != nil {
		t.Fatal(err)
	}
	var live, voids int
	_ = k.st.Pool.QueryRow(k.ctx, `select (select count(*) from order_payments where order_id = $1), (select count(*) from order_payment_voids where order_id = $1)`, o.ID).Scan(&live, &voids)
	if !v.Payment.Voided || live != 0 || voids != 1 || k.mismatch(t) != "" {
		t.Fatalf("anulado %v, pagos vivos %d, anulaciones %d, foto %q; quiere anulado con su registro y la foto cuadrando", v.Payment.Voided, live, voids, k.mismatch(t))
	}
}

func TestChargeCorrectionShowsTheSettlementAndLeavesIt(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	if _, err := k.st.Pool.Exec(k.ctx, `insert into platform_settlements (order_id, reported_gross, commission_amount, net_amount, discount_total, discount_platform, captured_by)
		values ($1, 135, 40, 95, 0, 0, $2)`, o.ID, k.admin); err != nil {
		t.Fatal(err)
	}
	v, err := k.correct(t, promo(o.ID, "35", "store", k.admin))
	if err != nil {
		t.Fatal(err)
	}
	var gross decimal.Decimal
	_ = k.st.Pool.QueryRow(k.ctx, `select reported_gross from platform_settlements where order_id = $1`, o.ID).Scan(&gross)
	if v.Settlement == nil || !v.Settlement.ReportedGross.Equal(pesos("135")) || !gross.Equal(pesos("135")) {
		t.Fatalf("liquidación en la vista %+v y en la base %s; se muestra y no se toca", v.Settlement, gross)
	}
}

// Un cierre de turno que corre a la vez que la corrección: termine primero el que termine, la foto y
// la lista del turno dicen lo mismo.
func TestChargeCorrectionRacingTheCloseKeepsTheSummary(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	entregarPendientes(t, k.st)
	prev, err := k.svc.PreviewChargeCorrection(k.ctx, promo(o.ID, "35", "store", k.admin))
	if err != nil {
		t.Fatal(err)
	}
	cmd := promo(o.ID, "35", "store", k.admin)
	cmd.ExpectedVersion = prev.ExpectedVersion
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = k.svc.CorrectCharge(k.ctx, cmd)
	}()
	go func() {
		defer wg.Done()
		_, _ = k.back.CloseSession(k.ctx, k.register, k.admin, cierreDelCajonAMano(t, k.st, map[int]decimal.Decimal{int(k.uberLinea): pesos("135")}))
	}()
	wg.Wait()
	if m := k.mismatch(t); m != "" {
		t.Fatalf("corrección y cierre a la vez dejaron la foto distinta de la lista en «%s»", m)
	}
}

func TestChargeCorrectionIsolation(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	other := makeCompany(t, k.st, "otra-cobro-100")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewOrdersService(st, clock)
		if _, err := svc.PreviewChargeCorrection(ctx, promo(o.ID, "35", "store", k.admin)); err == nil {
			t.Fatal("se previsualizó la corrección de un pedido ajeno")
		}
		if _, err := svc.CorrectCharge(ctx, promo(o.ID, "35", "store", k.admin)); err == nil {
			t.Fatal("se corrigió el cobro de un pedido ajeno")
		}
	})
	d, _ := k.svc.Detail(k.ctx, o.ID)
	if !d.Total.Equal(pesos("135")) {
		t.Fatalf("el pedido cambió desde otra empresa: total %s", d.Total)
	}
}

// La ruta: permiso propio en la vista previa y al aplicar, y argumentos absurdos como 400.
func TestChargeCorrectionHTTPGateAndBoundary(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	r, token := ordersAPI(t, k.st, nil)
	_, cajeroTok := token("cajero_cobro_100", "cajero")
	_, adminTok := token("admin_http_100", "admin")
	path := "/api/v1/orders/" + strconv.FormatInt(o.ID, 10) + "/charge-correction"
	body := `{"discount": 35, "discountAbsorbedBy": "store", "reason": "promoción del portal"}`

	for _, p := range []string{path + "/preview", path} {
		if w := do(t, r, http.MethodPost, p, cajeroTok, []byte(body), "application/json"); w.Code != http.StatusForbidden {
			t.Fatalf("un cajero (que sí corrige precios por plataforma) en %s = %d; quiere 403", p, w.Code)
		}
	}
	for name, bad := range map[string]string{
		"motivo vacío":         `{"discount": 35, "discountAbsorbedBy": "store", "reason": " "}`,
		"absorbente que no es": `{"discount": 35, "discountAbsorbedBy": "nadie", "reason": "x"}`,
		"precio negativo":      `{"linePrices": [{"lineId": 1, "unitPrice": -5}], "reason": "x"}`,
		"campo desconocido":    `{"discount": 35, "discountAbsorbedBy": "store", "reason": "x", "total": 1}`,
	} {
		if w := do(t, r, http.MethodPost, path+"/preview", adminTok, []byte(bad), "application/json"); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s; quiere 400", name, w.Code, w.Body.String())
		}
	}
	w := do(t, r, http.MethodPost, path+"/preview", adminTok, []byte(body), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("vista previa del admin = %d %s", w.Code, w.Body.String())
	}
	var prev struct {
		ExpectedVersion string `json:"expectedVersion"`
		Payment         struct {
			ID           int64   `json:"id"`
			AmountBefore float64 `json:"amountBefore,string"`
		} `json:"payment"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &prev); err != nil {
		t.Fatal(err)
	}
	apply := `{"discount": 35, "discountAbsorbedBy": "store", "reason": "promoción del portal", "expectedVersion": "` + prev.ExpectedVersion +
		`", "paymentId": ` + strconv.FormatInt(prev.Payment.ID, 10) + `, "amountBefore": 135}`
	if w := do(t, r, http.MethodPost, path, adminTok, []byte(apply), "application/json"); w.Code != http.StatusOK {
		t.Fatalf("aplicar = %d %s", w.Code, w.Body.String())
	}
	if w := do(t, r, http.MethodPost, path, adminTok, []byte(apply), "application/json"); w.Code != http.StatusConflict {
		t.Fatalf("aplicar dos veces con la misma versión = %d; quiere 409 ORDER_CHANGED", w.Code)
	}
}

// Revisión de código (medio): corregir solo un precio no reescribe quién puso el descuento ni cuándo.
func TestChargeCorrectionKeepsWhoSetAnUnchangedDiscount(t *testing.T) {
	t.Parallel()
	k := newChargeKit(t)
	o := k.sell(t, k.uberLinea, true)
	if _, err := k.correct(t, promo(o.ID, "35", "store", k.admin)); err != nil {
		t.Fatal(err)
	}
	var before, after int64
	_ = k.st.Pool.QueryRow(k.ctx, `select discount_set_by from orders where id = $1`, o.ID).Scan(&before)
	otro := makeUser(t, k.st, "admin_otro_100", "admin")
	if _, err := k.correct(t, app.ChargeCorrectionCmd{OrderID: o.ID, LinePrices: map[int64]decimal.Decimal{o.Lines[0].ID: pesos("120")},
		Reason: "precio viejo", Actor: otro}); err != nil {
		t.Fatal(err)
	}
	_ = k.st.Pool.QueryRow(k.ctx, `select discount_set_by from orders where id = $1`, o.ID).Scan(&after)
	if before != after {
		t.Fatalf("corregir un precio cambió quién puso el descuento de %d a %d", before, after)
	}
}
