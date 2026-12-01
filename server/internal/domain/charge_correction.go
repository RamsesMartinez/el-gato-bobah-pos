package domain

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// Corregir lo cobrado en un pedido de plataforma (spec 100). Cada uno envuelve al sentinel base que
// decide el status; el texto es el que lee quien corrige.
var (
	ErrNotPlatformOrder             = fmt.Errorf("%w: Solo se corrige así un pedido de plataforma", ErrConflict)
	ErrOrderHasRefund               = fmt.Errorf("%w: El pedido tiene una devolución; no se corrige su cobro", ErrConflict)
	ErrChargeCorrectionNeedsSettled = fmt.Errorf("%w: El pedido no está saldado: corrígelo con el descuento de siempre", ErrConflict)
	ErrNoPlatformPayment            = fmt.Errorf("%w: El pedido no tiene un pago en línea de su plataforma que se pueda ajustar (el efectivo y la tarjeta no se tocan)", ErrConflict)
	ErrChargeCorrectionSplit        = fmt.Errorf("%w: El pedido se cobró dividido; no se corrige así", ErrConflict)
	ErrChargeCorrectionTooLarge     = fmt.Errorf("%w: El pago de la plataforma no alcanza a absorber la corrección", ErrConflict)
	ErrClosedShiftCountedMethod     = fmt.Errorf("%w: En el corte cerrado ese método se contó a mano; no se mueve", ErrConflict)
	ErrOrderChanged                 = fmt.Errorf("%w: El pedido cambió desde la vista previa; vuelve a pedirla", ErrConflict)
)

// CorrectionLine es un renglón vivo del pedido. ModifiersTotal es por unidad.
type CorrectionLine struct {
	ID                        int64
	Qty, UnitPrice            decimal.Decimal
	ModifiersTotal, LineTotal decimal.Decimal
}

// SessionMethodSnapshot es la fila de la foto del corte (register_session_totals) del método del pago,
// tal como quedó al cerrar. Decide si se puede mover: el catálogo de hoy no dice cómo se contó ese turno.
type SessionMethodSnapshot struct {
	Expected, Declared decimal.Decimal
	AffectsCashDrawer  bool
}

// CorrectionPayment es un pago vivo del pedido.
type CorrectionPayment struct {
	ID int64
	// MethodPlatformID: la plataforma del método (nil si no es de plataforma).
	MethodPlatformID  *int16
	AffectsCashDrawer bool
	HasTerminal       bool
	// Split: cubre renglones o es parte de una cuenta repartida.
	Split         bool
	Amount, Tip   decimal.Decimal
	SessionID     *int64
	SessionClosed bool
	// Snapshot: la fila del método en la foto del turno cerrado; nil si no la hay.
	Snapshot *SessionMethodSnapshot
}

// ChargeCorrectionInput es el pedido como está y lo que se quiere cambiar.
type ChargeCorrectionInput struct {
	PlatformID                             *int16
	Status                                 string
	HasRefund                              bool
	Lines                                  []CorrectionLine
	Subtotal, Discount, DeliveryFee, Total decimal.Decimal
	CurrentAbsorber                        *string
	Payments                               []CorrectionPayment

	// NewUnitPrices: precio unitario base nuevo por renglón (sin opciones).
	NewUnitPrices map[int64]decimal.Decimal
	// NewDiscount: el descuento de la orden en pesos; nil = no se cambia.
	NewDiscount *decimal.Decimal
	NewAbsorber *string
}

// CorrectedLine es un renglón con su precio antes y después.
type CorrectedLine struct {
	ID                      int64
	OldUnitPrice, UnitPrice decimal.Decimal
	OldLineTotal, LineTotal decimal.Decimal
	Changed                 bool
}

// PaymentAdjust es el único pago que se mueve, y por cuánto.
type PaymentAdjust struct {
	PaymentID            int64
	Before, After, Delta decimal.Decimal
	// Void: el pago queda en cero y se anula (un pago de $0 no existe).
	Void          bool
	SessionID     *int64
	SessionClosed bool
}

// ChargeCorrectionResult es el pedido después de la corrección.
type ChargeCorrectionResult struct {
	Lines                     []CorrectedLine
	Subtotal, Discount, Total decimal.Decimal
	Absorber                  *string
	// Adjust es nil si el total no cambia.
	Adjust *PaymentAdjust
}

// ChargeCorrection recalcula un pedido de plataforma ya cobrado con precios o descuento nuevos y dice
// qué pago se ajusta.
//
// Mueve solo el pago «en línea» de la plataforma del pedido: es dinero que la plataforma cobró y no
// pasa por el cajón. El efectivo —también el «efectivo» de una plataforma— y la tarjeta están en un
// conteo que alguien hizo, y moverlos reescribiría un corte firmado. Por eso la corrección que no cabe
// en ese pago se rechaza en vez de repartirse: el pedido nunca queda con saldo distinto de cero.
func ChargeCorrection(in ChargeCorrectionInput) (ChargeCorrectionResult, error) {
	var out ChargeCorrectionResult
	if in.PlatformID == nil {
		return out, ErrNotPlatformOrder
	}
	if in.Status == "cancelada" || in.Status == "reembolsada" {
		return out, fmt.Errorf("%w: el pedido está %s y su dinero ya se revirtió", ErrConflict, in.Status)
	}
	if in.HasRefund {
		return out, ErrOrderHasRefund
	}
	if len(in.NewUnitPrices) == 0 && in.NewDiscount == nil && in.NewAbsorber == nil {
		return out, fmt.Errorf("%w: no hay nada que corregir: manda precios de renglón o el descuento", ErrValidation)
	}

	byID := map[int64]bool{}
	for _, l := range in.Lines {
		byID[l.ID] = true
	}
	for id, p := range in.NewUnitPrices {
		if !byID[id] {
			return out, fmt.Errorf("%w: el renglón %d no es de este pedido", ErrValidation, id)
		}
		if !ValidMoney(p, true) {
			return out, fmt.Errorf("%w: precio inválido para el renglón %d", ErrValidation, id)
		}
	}

	subtotal := decimal.Zero
	for _, l := range in.Lines {
		c := CorrectedLine{ID: l.ID, OldUnitPrice: l.UnitPrice, UnitPrice: l.UnitPrice, OldLineTotal: l.LineTotal, LineTotal: l.LineTotal}
		if p, ok := in.NewUnitPrices[l.ID]; ok {
			c.UnitPrice = Round2(p)
			c.LineTotal = Round2(c.UnitPrice.Add(l.ModifiersTotal).Mul(l.Qty))
			c.Changed = !c.UnitPrice.Equal(l.UnitPrice)
			// El importe, no solo el precio: un precio válido por una cantidad grande no cabe en
			// numeric(10,2), y Postgres respondería 22003 (un 500) en vez de un 400.
			if !ValidMoney(c.LineTotal, true) {
				return out, fmt.Errorf("%w: el importe del renglón %d no es un monto válido", ErrValidation, l.ID)
			}
		}
		subtotal = subtotal.Add(c.LineTotal)
		out.Lines = append(out.Lines, c)
	}
	out.Subtotal = Round2(subtotal)

	out.Discount, out.Absorber = in.Discount, in.CurrentAbsorber
	// Quién absorbe sin descuento nuevo etiqueta el que ya hay (uno de plataforma anterior a la 0131
	// que no lo registró); sin descuento que absorber, se rechaza: quien lo manda creería que cambió algo.
	if in.NewDiscount == nil && in.NewAbsorber != nil {
		if !in.Discount.IsPositive() || !ValidDiscountAbsorber(*in.NewAbsorber) {
			return out, fmt.Errorf("%w: quién absorbe va con un descuento: store o platform", ErrValidation)
		}
		a := *in.NewAbsorber
		out.Absorber = &a
	}
	if in.NewDiscount != nil {
		disc := Round2(*in.NewDiscount)
		if !ValidMoney(disc, true) {
			return out, fmt.Errorf("%w: descuento inválido", ErrValidation)
		}
		out.Discount = disc
		out.Absorber = nil
		if !disc.IsPositive() && in.NewAbsorber != nil {
			return out, fmt.Errorf("%w: una promoción de $0 no tiene quién la absorba", ErrValidation)
		}
		if disc.IsPositive() {
			if in.NewAbsorber == nil || !ValidDiscountAbsorber(*in.NewAbsorber) {
				return out, fmt.Errorf("%w: di quién absorbe el descuento: store o platform", ErrValidation)
			}
			a := *in.NewAbsorber
			out.Absorber = &a
		}
	}
	if out.Discount.GreaterThan(out.Subtotal) {
		return out, fmt.Errorf("%w: el descuento no puede pasar del subtotal (%s)", ErrValidation, out.Subtotal.StringFixed(2))
	}
	out.Total = Round2(out.Subtotal.Sub(out.Discount).Add(in.DeliveryFee))
	if !ValidMoney(out.Subtotal, true) || !ValidMoney(out.Total, true) {
		return out, fmt.Errorf("%w: el total corregido no es un monto válido", ErrValidation)
	}

	paid := decimal.Zero
	for _, p := range in.Payments {
		paid = paid.Add(p.Amount)
	}
	if !paid.Equal(in.Total) {
		return out, ErrChargeCorrectionNeedsSettled
	}
	for _, p := range in.Payments {
		if p.Split {
			return out, ErrChargeCorrectionSplit
		}
	}
	delta := out.Total.Sub(in.Total)
	if delta.IsZero() {
		return out, nil
	}

	var target *CorrectionPayment
	for i := range in.Payments {
		p := &in.Payments[i]
		if p.MethodPlatformID == nil || *p.MethodPlatformID != *in.PlatformID || p.AffectsCashDrawer || p.HasTerminal {
			continue
		}
		if target == nil || p.Amount.GreaterThan(target.Amount) {
			target = p
		}
	}
	if target == nil {
		return out, ErrNoPlatformPayment
	}
	after := target.Amount.Add(delta)
	if after.IsNegative() || (after.IsZero() && target.Tip.IsPositive()) {
		return out, ErrChargeCorrectionTooLarge
	}
	if target.SessionClosed {
		s := target.Snapshot
		if s == nil || s.AffectsCashDrawer || !s.Declared.Equal(s.Expected) {
			return out, ErrClosedShiftCountedMethod
		}
	}
	out.Adjust = &PaymentAdjust{
		PaymentID: target.ID, Before: target.Amount, After: after, Delta: delta, Void: after.IsZero(),
		SessionID: target.SessionID, SessionClosed: target.SessionClosed,
	}
	return out, nil
}

// ErrModifiersChangePriceWithPayments: cambiar las opciones de un renglón ya cobrado movería su
// precio, y el pedido quedaría con saldo. Ese cambio va por la corrección de lo cobrado.
var ErrModifiersChangePriceWithPayments = fmt.Errorf("%w: El cambio mueve el precio de un pedido ya cobrado: corrígelo con la corrección de lo cobrado", ErrConflict)
