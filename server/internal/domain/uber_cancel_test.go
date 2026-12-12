package domain

import (
	"errors"
	"strings"
	"testing"
)

// Los seis motivos de cancelación que admite Uber (Cancel Order, v1), y nada más: un código fuera de
// la lista lo rechaza Uber o, peor, el cliente recibe una explicación que nadie eligió.
func TestParseUberCancelReason(t *testing.T) {
	cases := []struct {
		key, details string
		code, saved  string
		wantErr      bool
	}{
		{"out_of_items", "", "OUT_OF_ITEMS", "Se acabó un producto", false},
		{"kitchen_closed", "", "KITCHEN_CLOSED", "La cocina ya cerró", false},
		{"customer_asked", "", "CUSTOMER_CALLED_TO_CANCEL", "El cliente pidió cancelar", false},
		{"too_busy", "", "RESTAURANT_TOO_BUSY", "Hay demasiados pedidos", false},
		{"cannot_meet_note", "", "CANNOT_COMPLETE_CUSTOMER_NOTE", "No se puede cumplir lo que pidió el cliente", false},
		{"other", "  El cliente no contesta  ", "OTHER", "Otro motivo: El cliente no contesta", false},
		// El detalle sobra fuera de «otro»: no viaja a Uber ni se guarda.
		{"out_of_items", "lo que sea", "OUT_OF_ITEMS", "Se acabó un producto", false},
		{"", "", "", "", true},
		{"OUT_OF_ITEMS", "", "", "", true}, // el código de Uber no es la llave del POS
		{"closed", "", "", "", true},
		{"other", "", "", "", true},
		{"other", "  a ", "", "", true},
		{"other", strings.Repeat("x", 181), "", "", true},
	}
	for _, c := range cases {
		r, err := ParseUberCancelReason(c.key, c.details)
		if c.wantErr {
			if !errors.Is(err, ErrValidation) {
				t.Errorf("(%q, %q): se esperaba ErrValidation, fue %v", c.key, c.details, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("(%q, %q): %v", c.key, c.details, err)
		}
		if r.PlatformCode() != c.code || r.Saved() != c.saved {
			t.Errorf("(%q): código %q texto %q; se esperaba %q %q", c.key, r.PlatformCode(), r.Saved(), c.code, c.saved)
		}
		if c.code == "OTHER" && r.Details() != "El cliente no contesta" {
			t.Errorf("el detalle de «otro» viaja limpio a Uber: %q", r.Details())
		}
		if c.code != "OTHER" && r.Details() != "" {
			t.Errorf("%s no lleva detalle hacia Uber: %q", c.code, r.Details())
		}
	}
}

// El texto guardado pasa por MotivoValido: si no cupiera, la cancelación se rechazaría DESPUÉS de
// hablar con Uber.
func TestUberCancelReasonFitsTheSavedReason(t *testing.T) {
	r, err := ParseUberCancelReason("other", strings.Repeat("x", 180))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MotivoValido(r.Saved()); err != nil {
		t.Fatalf("el motivo más largo no cabe en el pedido: %v", err)
	}
}
