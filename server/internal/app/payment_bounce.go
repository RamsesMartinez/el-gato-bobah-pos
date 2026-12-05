package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// PaymentBounceCmd registra que un pago nunca llegó (spec 102). ExpectedVersion es la que devolvió la
// vista previa; sin ella no se aplica.
type PaymentBounceCmd struct {
	OrderID         int64
	PaymentID       int64
	Reason          string
	Actor           int64
	ExpectedVersion string
}

// PaymentBounceView es la vista previa y lo aplicado.
type PaymentBounceView struct {
	OrderID         int64              `json:"orderId"`
	Payment         BouncedPaymentView `json:"payment"`
	WriteOff        BounceWriteOffView `json:"writeOff"`
	Total           decimal.Decimal    `json:"total"`
	PaidAfter       decimal.Decimal    `json:"paidAfter"`
	ExpectedVersion string             `json:"expectedVersion"`
}

// BouncedPaymentView es el pago que rebota. TipPaidOut: lo que de su propina ya se entregó al
// personal; la entrega ocurrió y no se reescribe, pero finanzas tiene que verla.
type BouncedPaymentView struct {
	ID               int64           `json:"id"`
	Method           string          `json:"method"`
	Amount           decimal.Decimal `json:"amount"`
	Tip              decimal.Decimal `json:"tip"`
	TipPaidOut       decimal.Decimal `json:"tipPaidOut"`
	PaidBusinessDate string          `json:"paidBusinessDate"`
	SessionClosed    bool            `json:"sessionClosed"`
}

// BounceWriteOffView es lo que se da por perdido y en qué fecha de negocio cae: la de hoy.
type BounceWriteOffView struct {
	Amount       decimal.Decimal `json:"amount"`
	BusinessDate string          `json:"businessDate"`
}

// PreviewPaymentBounce corre el rebote y lo revierte.
func (s *OrdersService) PreviewPaymentBounce(ctx context.Context, cmd PaymentBounceCmd) (*PaymentBounceView, error) {
	var view *PaymentBounceView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		v, err := s.bouncePayment(ctx, q, cmd, true)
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

// BouncePayment marca el pago como rebotado y da por perdido lo que el pedido queda debiendo, en una
// transacción: separados, el pedido entregado quedaría debiendo y bloquearía el cierre de caja.
func (s *OrdersService) BouncePayment(ctx context.Context, cmd PaymentBounceCmd) (*PaymentBounceView, error) {
	var view *PaymentBounceView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		v, err := s.bouncePayment(ctx, q, cmd, false)
		view = v
		return err
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}

func (s *OrdersService) bouncePayment(ctx context.Context, q *db.Queries, cmd PaymentBounceCmd, preview bool) (*PaymentBounceView, error) {
	why, err := domain.MotivoValido(cmd.Reason)
	if err != nil {
		return nil, err
	}
	// El pedido primero (el candado de Charge y VoidPayment), después el pago.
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
	p, err := q.GetOrderPaymentForBounce(ctx, cmd.PaymentID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && p.OrderID != cmd.OrderID {
		return nil, fmt.Errorf("%w: Ese pago no es de este pedido", domain.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	// Lo vivo, sin rebotados: el pago, si sigue vivo, está adentro.
	entradas, err := s.cobradoPorMetodo(ctx, q, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	in := domain.BounceInput{
		Status: o.Status, Platform: o.DeliveryPlatformID != nil, Total: o.Total, WrittenOff: o.WrittenOffAmount,
		Amount: p.Amount, TouchesDrawer: p.AffectsCashDrawer, AlreadyBounced: p.BouncedAt.Valid,
	}
	for _, e := range entradas {
		in.PaidLive = in.PaidLive.Add(e.Monto)
		if e.MetodoID == p.PaymentMethodID {
			in.MethodPaid, in.MethodRefunded = e.Monto, e.Refunded
		}
	}
	writeOff, err := domain.PaymentBounce(in)
	if err != nil {
		return nil, err
	}

	today := domain.BusinessDate(s.now(), s.location(ctx))
	bd := pgtype.Date{Time: today, Valid: true}
	n, err := q.BounceOrderPayment(ctx, db.BounceOrderPaymentParams{ID: p.ID, Actor: &cmd.Actor, Reason: &why, BusinessDate: bd})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, domain.ErrPaymentAlreadyBounced
	}
	paidDate := ""
	if p.BusinessDate.Valid {
		paidDate = p.BusinessDate.Time.Format(time.DateOnly)
	}
	if err := auditOrder(ctx, q, "payment.bounced", cmd.OrderID, &cmd.Actor,
		map[string]any{"paymentId": p.ID, "methodId": p.PaymentMethodID, "method": p.MethodName, "amount": p.Amount,
			"tip": p.TipAmount, "paidBusinessDate": paidDate},
		map[string]any{"reason": why, "businessDate": today.Format(time.DateOnly), "tipPaidOut": p.TipPaidOut}); err != nil {
		return nil, err
	}
	if writeOff.IsPositive() {
		// orders_write_off_complete no acepta un perdido en cero: si no queda nada que perder, no se escribe.
		n, err := q.WriteOffOrder(ctx, db.WriteOffOrderParams{ID: cmd.OrderID, Amount: writeOff, Reason: &why, Actor: &cmd.Actor, BusinessDate: bd})
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, domain.ErrBounceAlreadyWrittenOff
		}
		if err := auditOrder(ctx, q, "stock.written_off", cmd.OrderID, &cmd.Actor, nil,
			map[string]any{"amount": writeOff, "reason": why, "bouncedPaymentId": p.ID}); err != nil {
			return nil, err
		}
	}
	return &PaymentBounceView{
		OrderID: cmd.OrderID,
		Payment: BouncedPaymentView{ID: p.ID, Method: p.MethodName, Amount: p.Amount, Tip: p.TipAmount, TipPaidOut: p.TipPaidOut,
			PaidBusinessDate: paidDate, SessionClosed: p.SessionStatus == string(db.SessionStatusCerrada)},
		WriteOff:        BounceWriteOffView{Amount: writeOff, BusinessDate: today.Format(time.DateOnly)},
		Total:           o.Total,
		PaidAfter:       domain.Round2(in.PaidLive.Sub(p.Amount)),
		ExpectedVersion: version,
	}, nil
}
