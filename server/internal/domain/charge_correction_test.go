package domain

import (
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// LA CORRECCIÓN DE LO COBRADO EN UN PEDIDO DE PLATAFORMA (spec 100, data-model «ChargeCorrection»).
// Cada caso nombra el defecto que atrapa: casi todos son una forma de mover dinero que no es de la
// plataforma, o de dejar un corte cerrado diciendo otra cifra que su lista.

var uberID = int16(6)

func dd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// pedidoUber: ramen 119 + papas 129 con descuento 0, cobrado completo con «Uber Eats en línea» en un
// turno cerrado cuya foto del método cuadra.
func pedidoUber() ChargeCorrectionInput {
	sesion := int64(10)
	return ChargeCorrectionInput{
		PlatformID: &uberID, Status: "entregada",
		Lines: []CorrectionLine{
			{ID: 1, Qty: dd("1"), UnitPrice: dd("119"), ModifiersTotal: dd("39"), LineTotal: dd("158")},
			{ID: 2, Qty: dd("1"), UnitPrice: dd("129"), ModifiersTotal: dd("0"), LineTotal: dd("129")},
		},
		Subtotal: dd("287"), Discount: dd("0"), DeliveryFee: dd("0"), Total: dd("287"),
		Payments: []CorrectionPayment{{
			ID: 100, MethodPlatformID: &uberID, Amount: dd("287"), Tip: dd("0"),
			SessionID: &sesion, SessionClosed: true,
			Snapshot: &SessionMethodSnapshot{Expected: dd("1000"), Declared: dd("1000")},
		}},
	}
}

func TestChargeCorrectionDiscountOnAClosedShiftAdjustsThePlatformPayment(t *testing.T) {
	in := pedidoUber()
	in.NewUnitPrices = nil
	in.NewDiscount = decP(dd("50"))
	in.NewAbsorber = strP(DiscountAbsorbedByStore)
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Total.Equal(dd("237")) || !out.Discount.Equal(dd("50")) || out.Absorber == nil || *out.Absorber != "store" {
		t.Fatalf("total %s descuento %s absorbente %v; quiere 237, 50, store", out.Total, out.Discount, orNil(out.Absorber))
	}
	a := out.Adjust
	if a == nil || a.PaymentID != 100 || !a.After.Equal(dd("237")) || a.Void || !a.SessionClosed || !a.Delta.Equal(dd("-50")) {
		t.Fatalf("ajuste %+v; quiere el pago 100 a 237 con Δ -50 en turno cerrado", a)
	}
}

func TestChargeCorrectionLinePriceRecalculatesLineSubtotalAndPayment(t *testing.T) {
	in := pedidoUber()
	in.NewUnitPrices = map[int64]decimal.Decimal{1: dd("110")}
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Lines[0].LineTotal.Equal(dd("149")) || !out.Subtotal.Equal(dd("278")) || !out.Total.Equal(dd("278")) {
		t.Fatalf("renglón %s subtotal %s total %s; quiere 149 (110 + 39 de opciones), 278, 278", out.Lines[0].LineTotal, out.Subtotal, out.Total)
	}
	if !out.Adjust.After.Equal(dd("278")) {
		t.Fatalf("el pago quedó en %s; el pedido quedaría con saldo distinto de cero", out.Adjust.After)
	}
}

func TestChargeCorrectionRejects(t *testing.T) {
	cash := int64(11)
	cases := []struct {
		name  string
		edit  func(*ChargeCorrectionInput)
		want  error
		about string
	}{
		{"pedido de mostrador", func(in *ChargeCorrectionInput) { in.PlatformID = nil }, ErrNotPlatformOrder,
			"corregiría un cobro que no es de plataforma con reglas pensadas para la plataforma"},
		{"pedido cancelado", func(in *ChargeCorrectionInput) { in.Status = "cancelada" }, ErrConflict,
			"reescribiría un pedido cuyo dinero ya se revirtió"},
		{"pedido con devolución", func(in *ChargeCorrectionInput) { in.HasRefund = true }, ErrOrderHasRefund,
			"mezclaría dos correcciones de dinero sobre el mismo cobro"},
		{"pedido que todavía debe", func(in *ChargeCorrectionInput) { in.Payments[0].Amount = dd("200") }, ErrChargeCorrectionNeedsSettled,
			"un pedido no saldado se corrige con el descuento de siempre, no reescribiendo el pago"},
		{"pagado en efectivo de la plataforma (afecta el cajón)", func(in *ChargeCorrectionInput) { in.Payments[0].AffectsCashDrawer = true }, ErrNoPlatformPayment,
			"movería efectivo de un corte ya contado"},
		{"pagado con método de otra plataforma", func(in *ChargeCorrectionInput) { otra := int16(5); in.Payments[0].MethodPlatformID = &otra }, ErrNoPlatformPayment,
			"ajustaría el pago de otra plataforma"},
		{"pago con terminal de tarjeta", func(in *ChargeCorrectionInput) { in.Payments[0].HasTerminal = true }, ErrNoPlatformPayment,
			"descuadraría el conteo por terminal"},
		{"cuenta dividida", func(in *ChargeCorrectionInput) { in.Payments[0].Split = true }, ErrChargeCorrectionSplit,
			"un pago que cubre renglones quedaría cubriendo más de lo que valen"},
		{"turno cerrado con lo declarado distinto de lo esperado", func(in *ChargeCorrectionInput) {
			in.Payments[0].Snapshot.Declared = dd("990")
			in.NewUnitPrices = map[int64]decimal.Decimal{2: dd("100")}
		}, ErrClosedShiftCountedMethod,
			"movería un conteo que alguien tecleó"},
		{"turno cerrado con el método contado en el cajón según la foto", func(in *ChargeCorrectionInput) {
			in.Payments[0].Snapshot.AffectsCashDrawer = true
			in.NewUnitPrices = map[int64]decimal.Decimal{2: dd("100")}
		}, ErrClosedShiftCountedMethod,
			"el catálogo de hoy no dice cómo se contó ese turno; la foto sí"},
		{"turno cerrado sin fila del método en la foto", func(in *ChargeCorrectionInput) {
			in.Payments[0].Snapshot = nil
			in.NewUnitPrices = map[int64]decimal.Decimal{2: dd("100")}
		}, ErrClosedShiftCountedMethod,
			"la lista cambiaría y el resumen no tendría qué mover"},
		{"efectivo de turno cerrado junto al pago de plataforma", func(in *ChargeCorrectionInput) {
			in.Payments[0].Amount = dd("187")
			in.Payments = append(in.Payments, CorrectionPayment{ID: 101, AffectsCashDrawer: true, Amount: dd("100"), Tip: dd("0"), SessionID: &cash, SessionClosed: true})
			in.NewUnitPrices = nil
			in.NewDiscount = decP(dd("200"))
			in.NewAbsorber = strP("store")
		}, ErrChargeCorrectionTooLarge,
			"para no dejar saldo tendría que tocar el efectivo de un turno cerrado"},
		{"el pago quedaría en cero con propina", func(in *ChargeCorrectionInput) {
			in.Payments[0].Tip = dd("10")
			in.NewUnitPrices = nil
			in.NewDiscount = decP(dd("287"))
			in.NewAbsorber = strP("platform")
		}, ErrChargeCorrectionTooLarge, "anularía una propina que sí se pagó"},
		{"descuento mayor que el subtotal", func(in *ChargeCorrectionInput) {
			in.NewUnitPrices = nil
			in.NewDiscount = decP(dd("300"))
			in.NewAbsorber = strP("store")
		}, ErrValidation, "total negativo"},
		{"descuento sin quién lo absorbe", func(in *ChargeCorrectionInput) {
			in.NewUnitPrices = nil
			in.NewDiscount = decP(dd("50"))
		}, ErrValidation,
			"registraría una promoción sin saber quién la pagó, el hecho que esta corrección viene a guardar"},
		{"absorbente desconocido", func(in *ChargeCorrectionInput) {
			in.NewUnitPrices = nil
			in.NewDiscount = decP(dd("50"))
			in.NewAbsorber = strP("nadie")
		}, ErrValidation, "valor fuera de la lista"},
		{"precio negativo", func(in *ChargeCorrectionInput) { in.NewUnitPrices = map[int64]decimal.Decimal{1: dd("-1")} }, ErrValidation,
			"precio absurdo"},
		{"precio de un renglón que no es del pedido", func(in *ChargeCorrectionInput) { in.NewUnitPrices = map[int64]decimal.Decimal{99: dd("10")} }, ErrValidation,
			"cambiaría un renglón ajeno"},
		{"nada que corregir", func(in *ChargeCorrectionInput) { in.NewUnitPrices = nil }, ErrValidation, "una corrección vacía no deja rastro útil"},
		{"un importe que no cabe en la columna", func(in *ChargeCorrectionInput) {
			in.Lines[1].Qty = dd("20")
			in.NewUnitPrices = map[int64]decimal.Decimal{2: dd("9999999")}
		}, ErrValidation, "Postgres respondería 22003 y el cliente vería un 500 en vez de un 400"},
		{"quién absorbe sin descuento que absorber", func(in *ChargeCorrectionInput) { in.NewAbsorber = strP("platform") },
			ErrValidation, "quien lo manda cree que reasignó la promoción y no cambió nada"},
		{"quién absorbe con descuento en cero", func(in *ChargeCorrectionInput) {
			in.NewUnitPrices = nil
			in.NewDiscount = decP(dd("0"))
			in.NewAbsorber = strP("store")
		}, ErrValidation, "una promoción de $0 no existe"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := pedidoUber()
			// Por omisión cada caso pide bajar las papas a 100: así el rechazo es por el caso, no por
			// «nada que corregir». Los que corrigen el descuento lo quitan.
			in.NewUnitPrices = map[int64]decimal.Decimal{2: dd("100")}
			c.edit(&in)
			if _, err := ChargeCorrection(in); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, quiere %v: sin el rechazo %s", err, c.want, c.about)
			}
		})
	}
}

func TestChargeCorrectionPaymentToZeroIsVoided(t *testing.T) {
	in := pedidoUber()
	in.NewUnitPrices = nil
	in.NewDiscount = decP(dd("287"))
	in.NewAbsorber = strP("platform")
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Total.IsZero() || out.Adjust == nil || !out.Adjust.Void {
		t.Fatalf("total %s ajuste %+v; un pago de $0 no existe: se anula", out.Total, out.Adjust)
	}
}

// Un descuento de plataforma anterior a la 0131 no dice quién lo pagó: se etiqueta sin volver a
// mandar su monto.
func TestChargeCorrectionLabelsTheAbsorberOfAnExistingDiscount(t *testing.T) {
	in := pedidoUber()
	in.Discount, in.Total, in.Payments[0].Amount = dd("50"), dd("237"), dd("237")
	in.NewAbsorber = strP("platform")
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Adjust != nil || out.Absorber == nil || *out.Absorber != "platform" || !out.Discount.Equal(dd("50")) {
		t.Fatalf("absorbente %v descuento %s ajuste %+v; quiere platform, 50 y sin ajuste", orNil(out.Absorber), out.Discount, out.Adjust)
	}
}

func TestChargeCorrectionOnlyAbsorberChangesNoPayment(t *testing.T) {
	in := pedidoUber()
	in.Discount, in.Total, in.Payments[0].Amount = dd("50"), dd("237"), dd("237")
	in.CurrentAbsorber = strP("store")
	in.NewUnitPrices = nil
	in.NewDiscount = decP(dd("50"))
	in.NewAbsorber = strP("platform")
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Adjust != nil || *out.Absorber != "platform" {
		t.Fatalf("ajuste %+v absorbente %v; cambiar quién la pagó no mueve dinero", out.Adjust, orNil(out.Absorber))
	}
}

func TestChargeCorrectionAdjustsTheLargestPlatformPaymentAndLeavesOpenShiftsWithoutSnapshot(t *testing.T) {
	in := pedidoUber()
	abierto := int64(20)
	in.Payments = []CorrectionPayment{
		{ID: 1, MethodPlatformID: &uberID, Amount: dd("87"), Tip: dd("0"), SessionID: &abierto},
		{ID: 2, MethodPlatformID: &uberID, Amount: dd("200"), Tip: dd("0"), SessionID: &abierto},
	}
	in.NewUnitPrices = nil
	in.NewDiscount = decP(dd("10"))
	in.NewAbsorber = strP("store")
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Adjust.PaymentID != 2 || !out.Adjust.After.Equal(dd("190")) || out.Adjust.SessionClosed {
		t.Fatalf("ajuste %+v; quiere el pago 2 (el mayor) a 190 en turno abierto", out.Adjust)
	}
}

func TestChargeCorrectionPaymentWithoutShiftHasNoSnapshotToMove(t *testing.T) {
	in := pedidoUber()
	in.Payments[0].SessionID, in.Payments[0].SessionClosed, in.Payments[0].Snapshot = nil, false, nil
	in.NewUnitPrices = map[int64]decimal.Decimal{2: dd("100")}
	out, err := ChargeCorrection(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Adjust.SessionClosed {
		t.Fatal("un pago de plataforma sin turno no tiene foto que mover")
	}
}

func decP(v decimal.Decimal) *decimal.Decimal { return &v }
func strP(v string) *string                   { return &v }

// Issue #408: cobrar un pedido de plataforma con «todo lo que falta» respondía «Los pedidos de
// plataforma no se dividen», que no dice qué hacer.
func TestPlatformChargeByAmountSaysWhatToDo(t *testing.T) {
	if !errors.Is(ErrPlatformChargeByAmount, ErrConflict) {
		t.Fatal("dejó de ser un conflicto")
	}
	if !strings.Contains(ErrPlatformChargeByAmount.Error(), "completo") {
		t.Fatalf("%q no dice que se cobra completo", ErrPlatformChargeByAmount.Error())
	}
}
