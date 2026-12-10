package app

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// PlatformOrderNotDelivered es un pedido de plataforma que no llegó al cliente: lo que quien opera
// necesita para cruzarlo con la aplicación de la plataforma (su número) y saber por qué.
type PlatformOrderNotDelivered struct {
	IncomingID   int64           `json:"incomingId"`
	OrderID      *int64          `json:"orderId,omitempty"`
	Platform     string          `json:"platform"`
	DisplayID    string          `json:"displayId"`
	CustomerName string          `json:"customerName,omitempty"`
	Total        decimal.Decimal `json:"total"`
	Outcome      string          `json:"outcome"`
	// Reason: el motivo del rechazo como lo eligió quien opera, o el de la cancelación del pedido.
	Reason   string    `json:"reason,omitempty"`
	ClosedAt time.Time `json:"closedAt"`
}

// PlatformOrdersNotDelivered lista, con la misma ventana que los entregados, lo que entró de una
// plataforma y no se entregó. El arreglo vacío sale como `[]`, nunca `null`.
func (s *OrdersService) PlatformOrdersNotDelivered(ctx context.Context) ([]PlatformOrderNotDelivered, error) {
	desde, err := s.desdeCuandoSeVenLosEntregados(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.QC(ctx).ListPlatformOrdersNotDelivered(ctx, db.ListPlatformOrdersNotDeliveredParams{
		Now: s.now(), Since: desde,
	})
	if err != nil {
		return nil, err
	}
	out := make([]PlatformOrderNotDelivered, 0, len(rows))
	for _, r := range rows {
		p := PlatformOrderNotDelivered{
			IncomingID: r.ID, OrderID: r.OrderID, Platform: r.PlatformName,
			DisplayID: derefStr(r.DisplayID), CustomerName: derefStr(r.CustomerName),
			Total: domain.Round2(valor(r.Total)), Outcome: r.Outcome, ClosedAt: r.ClosedAt,
		}
		if p.DisplayID == "" {
			p.DisplayID = r.ExternalOrderID
		}
		switch r.Outcome {
		case domain.IncomingOutcomeRejected:
			if r.DenyReason != nil {
				if razon, err := domain.ParseIncomingRejectReason(*r.DenyReason); err == nil {
					p.Reason = razon.Label()
				}
			}
		case domain.IncomingOutcomeCancelledAfterAccept:
			p.Reason = r.OrderCancelReason
		}
		out = append(out, p)
	}
	return out, nil
}
