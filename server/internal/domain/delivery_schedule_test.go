package domain

import (
	"testing"
	"time"
)

// EL PEDIDO PROGRAMADO DICE PARA CUÁNDO ES. El 2026-12-30 uno para las 5:15 llegó a las 4:34 y el POS
// lo mostró como uno normal: cocina lo habría preparado 40 minutos antes.
func TestReadDeliverySchedule(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	from, to := at("2026-12-30T05:15:00-06:00"), at("2026-12-30T05:45:00-06:00")
	cases := []struct {
		name, raw string
		from, to  time.Time
		wantErr   bool
	}{
		{name: "programado", from: from, to: to,
			raw: `{"order":{"id":"p","scheduled_order_target_delivery_time_range":{"start_time":"2026-12-30T05:15:00-06:00","end_time":"2026-12-30T05:45:00-06:00"}}}`},
		{name: "normal: sin el campo", raw: `{"order":{"id":"p"}}`},
		{name: "normal: el campo en null", raw: `{"order":{"id":"p","scheduled_order_target_delivery_time_range":null}}`},
		{name: "normal: el rango vacío", raw: `{"order":{"id":"p","scheduled_order_target_delivery_time_range":{}}}`},
		{name: "sin fin: vale el inicio", from: from, to: from,
			raw: `{"order":{"scheduled_order_target_delivery_time_range":{"start_time":"2026-12-30T05:15:00-06:00"}}}`},
		{name: "fin antes del inicio: vale el inicio", from: from, to: from,
			raw: `{"order":{"scheduled_order_target_delivery_time_range":{"start_time":"2026-12-30T05:15:00-06:00","end_time":"2026-12-30T04:00:00-06:00"}}}`},
		{name: "hora ilegible no pasa por pedido normal", wantErr: true,
			raw: `{"order":{"scheduled_order_target_delivery_time_range":{"start_time":"mañana"}}}`},
		{name: "solo el fin no pasa por pedido normal", wantErr: true,
			raw: `{"order":{"scheduled_order_target_delivery_time_range":{"end_time":"2026-12-30T05:45:00-06:00"}}}`},
		{name: "sin pedido adentro", raw: `{"error":"x"}`, wantErr: true},
		{name: "no es JSON", raw: `<html>`, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, e, err := ReadDeliverySchedule([]byte(c.raw))
			if (err != nil) != c.wantErr || !f.Equal(c.from) || !e.Equal(c.to) {
				t.Fatalf("ReadDeliverySchedule = %v, %v, %v; quería %v, %v (error: %v)", f, e, err, c.from, c.to, c.wantErr)
			}
		})
	}
}
