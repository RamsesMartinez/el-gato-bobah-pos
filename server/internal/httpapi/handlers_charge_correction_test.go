package httpapi

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// La forma del cuerpo de la corrección (spec 100): lo absurdo es 400 antes de tocar el pedido.
func TestChargeCorrectionBody(t *testing.T) {
	cases := []struct {
		name, body string
		ok         bool
	}{
		{"descuento con absorbente", `{"discount": 35, "discountAbsorbedBy": "store", "reason": "promoción del portal"}`, true},
		{"precio de renglón", `{"linePrices": [{"lineId": 3, "unitPrice": 110}], "reason": "precio viejo"}`, true},
		{"motivo vacío", `{"discount": 35, "discountAbsorbedBy": "store", "reason": "  "}`, false},
		{"motivo de 201 letras", `{"discount": 35, "discountAbsorbedBy": "store", "reason": "` + string(make([]byte, 0)) + repeat("a", 201) + `"}`, false},
		{"absorbente desconocido", `{"discount": 35, "discountAbsorbedBy": "nadie", "reason": "x"}`, false},
		{"precio negativo", `{"linePrices": [{"lineId": 3, "unitPrice": -1}], "reason": "x"}`, false},
		{"renglón repetido", `{"linePrices": [{"lineId": 3, "unitPrice": 1}, {"lineId": 3, "unitPrice": 2}], "reason": "x"}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var b chargeCorrectionBody
			if err := json.Unmarshal([]byte(c.body), &b); err != nil {
				t.Fatal(err)
			}
			_, err := b.cmd(1, 1)
			if c.ok != (err == nil) || (!c.ok && !errors.Is(err, domain.ErrValidation)) {
				t.Fatalf("err = %v, quiere ok=%v", err, c.ok)
			}
		})
	}
}

func repeat(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}
