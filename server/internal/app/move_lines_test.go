package app

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// Pasar productos entre pedidos tomados con la caja cerrada (spec 108): los dos esperan al mismo
// turno, así que se puede; entre uno sin turno y uno del turno abierto no, porque entrarían a cortes
// distintos. Antes, «sin turno» se leía como «turno cerrado» y ninguno de los dos casos pasaba.
func TestMoveLinesBetweenShiftlessOrders(t *testing.T) {
	sesion := int64(7)
	hoy := pgtype.Date{Valid: true}
	sinTurno := db.GetOrderForMoveRow{Status: db.OrderStatusAbierta, BusinessDate: hoy, Total: decimal.NewFromInt(50)}
	conTurno := db.GetOrderForMoveRow{Status: db.OrderStatusAbierta, BusinessDate: hoy, Total: decimal.NewFromInt(50),
		RegisterSessionID: &sesion, SessionStatus: "abierta"}

	if err := canGiveLines(sinTurno); err != nil {
		t.Fatalf("un pedido sin turno que se atiende debe poder dar productos: %v", err)
	}
	if err := canReceiveLines(sinTurno, sinTurno, decimal.Zero); err != nil {
		t.Fatalf("entre dos pedidos sin turno se puede pasar: %v", err)
	}
	if err := canReceiveLines(sinTurno, conTurno, decimal.Zero); !errors.Is(err, domain.ErrMoveTargetOtherShift) {
		t.Fatalf("de un pedido sin turno a uno del turno abierto = %v, quiere ErrMoveTargetOtherShift", err)
	}
	if err := canReceiveLines(conTurno, sinTurno, decimal.Zero); !errors.Is(err, domain.ErrMoveTargetOtherShift) {
		t.Fatalf("de uno del turno abierto a uno sin turno = %v, quiere ErrMoveTargetOtherShift", err)
	}
	entregado := sinTurno
	entregado.Status = db.OrderStatusEntregada
	if err := canGiveLines(entregado); !errors.Is(err, domain.ErrOrderFromClosedShiftToMove) {
		t.Fatalf("un pedido sin turno ya entregado es historia: %v", err)
	}
}
