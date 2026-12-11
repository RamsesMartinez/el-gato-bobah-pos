package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// CancelPOSOrder cancela un pedido del POS desde una tableta. Si el pedido entró por la API de una
// plataforma que cancela en línea (Uber, spec 114), exige el motivo de su lista y le avisa a la
// plataforma AL FINAL de la misma transacción: si la plataforma no confirma, nada cambió. Cualquier
// otro pedido se cancela como siempre y el motivo de plataforma se ignora.
//
// El aviso de cancelación que la plataforma manda después encuentra el pedido ya cancelado y no hace
// nada (cancelPlatformOrder): no hay segunda devolución.
//
// ponytail: si la plataforma confirma y el commit falla, el pedido queda vivo aquí hasta que llega
// el aviso de cancelación de la plataforma, que lo cancela con el camino de siempre.
func (s *PedidosDePlataformaService) CancelPOSOrder(ctx context.Context, cmd CancelacionCmd) error {
	if s.cancelOrder == nil {
		return errors.New("sin cancelación de pedidos conectada")
	}
	orderID := cmd.OrderID
	ent, err := s.store.QC(ctx).GetAcceptedIncomingByOrder(ctx, &orderID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return s.cancelOrder(ctx, cmd)
	case err != nil:
		return fmt.Errorf("leer el pedido de plataforma: %w", err)
	case !domain.PlatformCancelsOnline(ent.PlatformName):
		return s.cancelOrder(ctx, cmd)
	}
	if cmd.PlatformReason == "" {
		return fmt.Errorf("%w: este pedido es de %s; cancélalo desde Pedidos para elegir el motivo", domain.ErrValidation, ent.PlatformName)
	}
	reason, err := domain.ParseUberCancelReason(cmd.PlatformReason, cmd.PlatformReasonDetails)
	if err != nil {
		return err
	}
	dec, err := s.orderDeciderFor(ctx, ent.PlatformName)
	if err != nil {
		return err
	}
	cmd.Motivo = reason.Saved()
	cmd.BeforeCommit = func(ctx context.Context) error {
		err := dec.CancelOrder(ctx, ent.ExternalStoreID, ent.ExternalOrderID, reason.PlatformCode(), reason.Details())
		if err == nil {
			return nil
		}
		slog.WarnContext(ctx, "platform_decision_failed", "action", "cancel", "platform", ent.PlatformName,
			"order_id", cmd.OrderID, "failure", dec.ClaseDeFallo(err))
		if errors.Is(err, domain.ErrPlatformCancelRefused) || errors.Is(err, domain.ErrPlatformDidNotConfirm) {
			return err
		}
		return fmt.Errorf("%w: %s no confirmó la cancelación", domain.ErrPlatformDidNotConfirm, ent.PlatformName)
	}
	return s.cancelOrder(ctx, cmd)
}
