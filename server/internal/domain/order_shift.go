package domain

// OrderShiftLive dice si el turno de un pedido sigue vivo: su turno está abierto, o todavía no tiene
// turno y el pedido se atiende (abierto o listo). Un pedido tomado con la caja cerrada (spec 108)
// espera al turno que se abra; uno sin turno ya entregado o cancelado es de antes de la 0007 y cuenta
// como de turno cerrado.
func OrderShiftLive(hasSession bool, sessionStatus, orderStatus string) bool {
	if hasSession {
		return sessionStatus == "abierta"
	}
	return orderStatus == StatusAbierta || orderStatus == StatusLista
}
