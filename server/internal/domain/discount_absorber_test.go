package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

// Quién absorbió el descuento solo vale mientras hay descuento (spec 100). La API anterior puede bajar
// el descuento a cero sin conocer la columna y dejarla puesta: leída así, un pedido sin descuento
// diría «promoción que pagó la tienda».
func TestDiscountAbsorberOnlyWithADiscount(t *testing.T) {
	store, platform, otro := "store", "platform", "nadie"
	cases := []struct {
		name     string
		absorber *string
		discount string
		want     *string
	}{
		{"promoción de la tienda", &store, "50", &store},
		{"promoción de la plataforma", &platform, "50", &platform},
		{"absorbente sin descuento (lo dejó la API anterior)", &store, "0", nil},
		{"descuento sin absorbente: de mostrador o no registrado", nil, "50", nil},
		{"valor desconocido no se inventa", &otro, "50", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := DiscountAbsorber(c.absorber, decimal.RequireFromString(c.discount))
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Fatalf("DiscountAbsorber = %v, quiere %v", orNil(got), orNil(c.want))
			}
		})
	}
}

func orNil(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
