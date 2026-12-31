package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

// ReadDeliverySchedule lee el rango en que la plataforma le prometió la entrega al cliente, de un
// pedido en la forma v1 de Uber (GET /v1/delivery/order/{id}). Horas cero = pedido normal.
//
// Una hora presente que no se entiende es error y no «pedido normal»: quien llama lo deja en el log.
func ReadDeliverySchedule(raw []byte) (from, to time.Time, _ error) {
	var d struct {
		Order *struct {
			Range struct {
				Start *time.Time `json:"start_time"`
				End   *time.Time `json:"end_time"`
			} `json:"scheduled_order_target_delivery_time_range"`
		} `json:"order"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return from, to, fmt.Errorf("%w: hora programada: %v", ErrPedidoIlegible, err)
	}
	if d.Order == nil {
		return from, to, fmt.Errorf("%w: hora programada sin pedido", ErrPedidoIlegible)
	}
	start, end := d.Order.Range.Start, d.Order.Range.End
	switch {
	case start == nil && end == nil:
		return from, to, nil
	case start == nil:
		return from, to, fmt.Errorf("%w: hora programada sin inicio", ErrPedidoIlegible)
	case end == nil || end.Before(*start):
		return *start, *start, nil
	}
	return *start, *end, nil
}
