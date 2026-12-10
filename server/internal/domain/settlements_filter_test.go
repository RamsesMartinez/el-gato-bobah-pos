package domain

import (
	"errors"
	"testing"
	"time"
)

func TestSettlementsFilterValidate(t *testing.T) {
	r := Range{From: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)}
	cases := []struct {
		name string
		f    SettlementsFilter
		list bool
		ok   bool
	}{
		{"lista con plataforma", SettlementsFilter{Range: r, PlatformID: 3, Limit: 50}, true, true},
		{"lista con tienda", SettlementsFilter{Range: r, PlatformID: 3, ConnectionID: 9, Limit: 50}, true, true},
		{"la lista exige plataforma: sin ella mezclaría las apps en una sola tabla", SettlementsFilter{Range: r, Limit: 50}, true, false},
		{"el resumen sin plataforma es el de Ventas", SettlementsFilter{Range: r}, false, true},
		{"una tienda sin su plataforma no se adivina", SettlementsFilter{Range: r, ConnectionID: 9}, false, false},
		{"plataforma negativa", SettlementsFilter{Range: r, PlatformID: -1, Limit: 50}, true, false},
		{"tienda negativa", SettlementsFilter{Range: r, PlatformID: 3, ConnectionID: -2, Limit: 50}, true, false},
		{"rango al revés", SettlementsFilter{Range: Range{From: r.To, To: r.From}, PlatformID: 3, Limit: 50}, true, false},
		{"página sin tamaño", SettlementsFilter{Range: r, PlatformID: 3}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.f.Validate(c.list)
			if c.ok && err != nil {
				t.Fatalf("esperaba válido: %v", err)
			}
			if !c.ok && !errors.Is(err, ErrValidation) {
				t.Fatalf("esperaba ErrValidation, fue %v", err)
			}
		})
	}
}
