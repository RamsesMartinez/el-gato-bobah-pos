package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// ChargeCorrectionCmd corrige lo cobrado en un pedido de plataforma (spec 100). ExpectedVersion es la
// que devolvió la vista previa; PaymentID y AmountBefore, el pago que ella dijo que se ajustaría.
type ChargeCorrectionCmd struct {
	OrderID         int64
	LinePrices      map[int64]decimal.Decimal
	Discount        *decimal.Decimal
	AbsorbedBy      *string
	Reason          string
	Actor           int64
	ExpectedVersion string
	PaymentID       *int64
	AmountBefore    *decimal.Decimal
}

// ChargeCorrectionLine es un renglón antes y después.
type ChargeCorrectionLine struct {
	ID              int64           `json:"id"`
	UnitPriceBefore decimal.Decimal `json:"unitPriceBefore"`
	UnitPrice       decimal.Decimal `json:"unitPrice"`
	LineTotalBefore decimal.Decimal `json:"lineTotalBefore"`
	LineTotal       decimal.Decimal `json:"lineTotal"`
}

// ChargeCorrectionMoney es el dinero del pedido en un momento.
type ChargeCorrectionMoney struct {
	Subtotal   decimal.Decimal `json:"subtotal"`
	Discount   decimal.Decimal `json:"discount"`
	AbsorbedBy *string         `json:"discountAbsorbedBy"`
	Total      decimal.Decimal `json:"total"`
}

// ChargeCorrectionPayment es el pago que se ajusta.
type ChargeCorrectionPayment struct {
	ID            int64           `json:"id"`
	Method        string          `json:"method"`
	AmountBefore  decimal.Decimal `json:"amountBefore"`
	AmountAfter   decimal.Decimal `json:"amountAfter"`
	Voided        bool            `json:"voided"`
	SessionClosed bool            `json:"sessionClosed"`
}

// ChargeCorrectionSettlement es lo que dijo el documento de pago de la plataforma, si ya se capturó.
// No se toca: si difiere del total nuevo, esa diferencia es la señal.
type ChargeCorrectionSettlement struct {
	ReportedGross    decimal.Decimal `json:"reportedGross"`
	DiscountPlatform decimal.Decimal `json:"discountPlatform"`
}

// ChargeCorrectionView es la vista previa (y lo aplicado).
type ChargeCorrectionView struct {
	OrderID         int64                       `json:"orderId"`
	BusinessDate    string                      `json:"businessDate"`
	Lines           []ChargeCorrectionLine      `json:"lines"`
	Before          ChargeCorrectionMoney       `json:"before"`
	After           ChargeCorrectionMoney       `json:"after"`
	Payment         *ChargeCorrectionPayment    `json:"payment"`
	Settlement      *ChargeCorrectionSettlement `json:"settlement"`
	ExpectedVersion string                      `json:"expectedVersion"`
}

// PreviewChargeCorrection corre la corrección y la revierte.
func (s *OrdersService) PreviewChargeCorrection(ctx context.Context, cmd ChargeCorrectionCmd) (*ChargeCorrectionView, error) {
	var view *ChargeCorrectionView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		v, err := s.correctCharge(ctx, q, cmd, true)
		if err != nil {
			return err
		}
		view = v
		return errPreviewRollback
	})
	if errors.Is(err, errPreviewRollback) {
		return view, nil
	}
	return nil, err
}

// CorrectCharge corrige lo cobrado en un pedido de plataforma: precio de renglones y descuento con quién
// lo absorbe. Ajusta solo el pago en línea de su plataforma y, si su turno ya cerró, la foto del corte
// de ese método por la misma diferencia (research R3).
func (s *OrdersService) CorrectCharge(ctx context.Context, cmd ChargeCorrectionCmd) (*ChargeCorrectionView, error) {
	var view *ChargeCorrectionView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		v, err := s.correctCharge(ctx, q, cmd, false)
		view = v
		return err
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}

func (s *OrdersService) correctCharge(ctx context.Context, q *db.Queries, cmd ChargeCorrectionCmd, preview bool) (*ChargeCorrectionView, error) {
	why := domain.MotivoLimpio(cmd.Reason)
	if why == "" || len([]rune(why)) > 200 {
		return nil, fmt.Errorf("%w: el motivo va de 1 a 200 letras", domain.ErrValidation)
	}
	o, err := q.LockOrderForChargeCorrection(ctx, cmd.OrderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: Ese pedido no existe", domain.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	version, err := chargeVersion(ctx, q, cmd.OrderID, o.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if !preview && cmd.ExpectedVersion != version {
		return nil, domain.ErrOrderChanged
	}
	lines, err := q.ListLinesForChargeCorrection(ctx, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	pays, err := q.ListPaymentsForChargeCorrection(ctx, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	in := domain.ChargeCorrectionInput{
		PlatformID: o.DeliveryPlatformID, Status: o.Status, HasRefund: o.RefundAmount.IsPositive(),
		Subtotal: o.Subtotal, Discount: o.DiscountTotal, DeliveryFee: o.DeliveryFee, Total: o.Total,
		CurrentAbsorber: domain.DiscountAbsorber(o.DiscountAbsorbedBy, o.DiscountTotal),
		NewUnitPrices:   cmd.LinePrices, NewDiscount: cmd.Discount, NewAbsorber: cmd.AbsorbedBy,
	}
	for _, l := range lines {
		in.Lines = append(in.Lines, domain.CorrectionLine{ID: l.ID, Qty: l.Quantity, UnitPrice: l.UnitPrice,
			ModifiersTotal: l.ModifiersTotal, LineTotal: l.LineTotal})
	}
	for _, p := range pays {
		cp := domain.CorrectionPayment{ID: p.ID, MethodPlatformID: p.MethodPlatformID, AffectsCashDrawer: p.AffectsCashDrawer,
			HasTerminal: p.HasTerminal, Split: p.Split, Amount: p.Amount, Tip: p.TipAmount, SessionID: p.RegisterSessionID}
		if p.RegisterSessionID != nil {
			// Candado compartido del turno DESPUÉS del pedido, el orden de VoidPayment: un cierre que
			// corre a la vez termina antes (y aquí se ve cerrado, con su foto) o espera a que esto acabe.
			status, err := q.LockSessionStatusForShare(ctx, *p.RegisterSessionID)
			if err != nil {
				return nil, err
			}
			if status != string(db.SessionStatusAbierta) {
				cp.SessionClosed = true
				snap, err := q.LockSessionMethodTotal(ctx, db.LockSessionMethodTotalParams{
					SessionID: *p.RegisterSessionID, PaymentMethodID: p.PaymentMethodID})
				if err == nil {
					cp.Snapshot = &domain.SessionMethodSnapshot{Expected: snap.Expected, Declared: snap.Declared,
						AffectsCashDrawer: snap.AffectsCashDrawer}
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return nil, err
				}
			}
		}
		in.Payments = append(in.Payments, cp)
	}
	res, err := domain.ChargeCorrection(in)
	if err != nil {
		return nil, err
	}
	if !preview && res.Adjust != nil && cmd.PaymentID != nil &&
		(*cmd.PaymentID != res.Adjust.PaymentID || cmd.AmountBefore == nil || !cmd.AmountBefore.Equal(res.Adjust.Before)) {
		return nil, domain.ErrOrderChanged
	}

	view := &ChargeCorrectionView{
		OrderID: cmd.OrderID, BusinessDate: o.BusinessDate.Time.Format("2006-01-02"), ExpectedVersion: version,
		Before: ChargeCorrectionMoney{Subtotal: o.Subtotal, Discount: o.DiscountTotal, AbsorbedBy: in.CurrentAbsorber, Total: o.Total},
		After:  ChargeCorrectionMoney{Subtotal: res.Subtotal, Discount: res.Discount, AbsorbedBy: res.Absorber, Total: res.Total},
		Lines:  []ChargeCorrectionLine{},
	}
	for _, l := range res.Lines {
		if !l.Changed {
			continue
		}
		view.Lines = append(view.Lines, ChargeCorrectionLine{ID: l.ID, UnitPriceBefore: l.OldUnitPrice, UnitPrice: l.UnitPrice,
			LineTotalBefore: l.OldLineTotal, LineTotal: l.LineTotal})
		if err := q.UpdateOrderLinePrice(ctx, db.UpdateOrderLinePriceParams{ID: l.ID, OrderID: cmd.OrderID,
			UnitPrice: l.UnitPrice, LineTotal: l.LineTotal}); err != nil {
			return nil, err
		}
	}
	if err := q.SetOrderDiscountCorrected(ctx, db.SetOrderDiscountCorrectedParams{ID: cmd.OrderID, Discount: res.Discount,
		AbsorbedBy: res.Absorber, Actor: cmd.Actor}); err != nil {
		return nil, err
	}
	if err := q.RecalcOrderTotals(ctx, cmd.OrderID); err != nil {
		return nil, err
	}

	var voidedID *int64
	if a := res.Adjust; a != nil {
		var pay db.ListPaymentsForChargeCorrectionRow
		for _, p := range pays {
			if p.ID == a.PaymentID {
				pay = p
			}
		}
		view.Payment = &ChargeCorrectionPayment{ID: a.PaymentID, Method: pay.MethodName, AmountBefore: a.Before,
			AmountAfter: a.After, Voided: a.Void, SessionClosed: a.SessionClosed}
		if a.SessionClosed {
			n, err := q.MoveSessionMethodTotal(ctx, db.MoveSessionMethodTotalParams{Delta: a.Delta,
				SessionID: *a.SessionID, PaymentMethodID: pay.PaymentMethodID})
			if err != nil {
				return nil, err
			}
			if n != 1 {
				return nil, domain.ErrClosedShiftCountedMethod
			}
		}
		if a.Void {
			if err := voidPaymentForCorrection(ctx, q, cmd, pay, why); err != nil {
				return nil, err
			}
			voidedID = &pay.ID
		} else if err := q.UpdateOrderPaymentAmount(ctx, db.UpdateOrderPaymentAmountParams{ID: a.PaymentID, Amount: a.After}); err != nil {
			return nil, err
		}
	}

	if st, err := q.GetSettlement(ctx, cmd.OrderID); err == nil {
		view.Settlement = &ChargeCorrectionSettlement{ReportedGross: st.ReportedGross, DiscountPlatform: st.DiscountPlatform}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	before := map[string]any{"subtotal": o.Subtotal, "discount": o.DiscountTotal, "discountAbsorbedBy": in.CurrentAbsorber, "total": o.Total}
	after := map[string]any{"subtotal": res.Subtotal, "discount": res.Discount, "discountAbsorbedBy": res.Absorber,
		"total": res.Total, "lines": view.Lines, "reason": why, "businessDate": view.BusinessDate}
	if view.Payment != nil {
		before["payment"] = map[string]any{"id": view.Payment.ID, "amount": view.Payment.AmountBefore}
		after["payment"] = map[string]any{"id": view.Payment.ID, "amount": view.Payment.AmountAfter, "sessionClosed": view.Payment.SessionClosed}
		if voidedID != nil {
			after["voidedPaymentId"] = *voidedID
		}
	}
	if err := auditOrder(ctx, q, "order.charge_corrected", cmd.OrderID, &cmd.Actor, before, after); err != nil {
		return nil, err
	}
	return view, nil
}

// voidPaymentForCorrection anula el pago que la corrección dejó en cero, con el mismo registro que
// VoidPayment. No pasa por su regla de «turno cerrado»: esa protege el efectivo y la tarjeta, y aquí
// el pago es de plataforma en línea y la foto ya se movió.
func voidPaymentForCorrection(ctx context.Context, q *db.Queries, cmd ChargeCorrectionCmd, p db.ListPaymentsForChargeCorrectionRow, why string) error {
	number := deref16(p.PaymentNumber)
	if number == 0 {
		views, err := paymentsOf(ctx, q, cmd.OrderID)
		if err != nil {
			return err
		}
		for _, v := range views {
			if v.ID == p.ID && !v.Voided {
				number = int16(v.Number)
			}
		}
	}
	sessionID := int64(0)
	if p.RegisterSessionID != nil {
		sessionID = *p.RegisterSessionID
	}
	if err := q.CreateOrderPaymentVoid(ctx, db.CreateOrderPaymentVoidParams{
		OrderID: cmd.OrderID, OriginalPaymentID: p.ID, PaymentNumber: number, PaymentMethodID: p.PaymentMethodID,
		Amount: p.Amount, TipAmount: p.TipAmount, Reference: p.Reference, RegisterSessionID: sessionID,
		ReceivedBy: p.ReceivedBy, PaidAt: p.CreatedAt, ClientUuid: p.ClientUuid, Covered: []byte("[]"),
		VoidedBy: cmd.Actor, Reason: why,
	}); err != nil {
		return err
	}
	return q.DeleteOrderPayment(ctx, p.ID)
}

// chargeVersion resume el pedido y sus pagos vivos. Lo devuelve la vista previa y lo exige aplicar.
func chargeVersion(ctx context.Context, q *db.Queries, orderID int64, updatedAt time.Time) (string, error) {
	v, err := q.OrderPaymentsVersion(ctx, orderID)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s|%d|%d|%s", updatedAt.UTC().Format(time.RFC3339Nano), v.N, v.LastID, v.Total.StringFixed(2)), nil
}
