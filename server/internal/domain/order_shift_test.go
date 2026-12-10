package domain

import "testing"

// Un pedido tomado con la caja cerrada no tiene turno todavía; mientras espera se atiende como uno
// del turno abierto. Antes, «sin turno» se leía siempre como «turno cerrado» (cierto solo para los
// pedidos de antes de la 0007), y un pedido de esta noche no dejaba quitar un producto ni pasarlo.
func TestOrderShiftLive(t *testing.T) {
	cases := []struct {
		name          string
		hasSession    bool
		sessionStatus string
		orderStatus   string
		want          bool
	}{
		{"turno abierto", true, "abierta", StatusAbierta, true},
		{"turno abierto, entregado", true, "abierta", StatusEntregada, true},
		{"turno cerrado", true, "cerrada", StatusAbierta, false},
		{"sin turno y abierto: espera al siguiente", false, "", StatusAbierta, true},
		{"sin turno y listo", false, "", StatusLista, true},
		{"sin turno y entregado: es historia", false, "", StatusEntregada, false},
		{"sin turno y cancelado", false, "", StatusCancelada, false},
		{"sin turno y reembolsado", false, "", StatusReembolsada, false},
	}
	for _, c := range cases {
		if got := OrderShiftLive(c.hasSession, c.sessionStatus, c.orderStatus); got != c.want {
			t.Errorf("%s: OrderShiftLive = %v, quería %v", c.name, got, c.want)
		}
	}
}
