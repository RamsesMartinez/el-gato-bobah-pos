package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEffectiveCountsCash(t *testing.T) {
	cases := []struct {
		counts, off, want bool
	}{
		{true, false, true},
		// El ajuste de la empresa manda sobre «lleva arqueo» de la caja: si no, abrir turno seguiría
		// ofreciéndose y un gasto en efectivo pediría entrar a un corte que no existirá.
		{true, true, false},
		{false, false, false},
		{false, true, false},
	}
	for _, c := range cases {
		if got := EffectiveCountsCash(c.counts, c.off); got != c.want {
			t.Errorf("EffectiveCountsCash(%v, %v) = %v, quiero %v", c.counts, c.off, got, c.want)
		}
	}
}

func TestCanEnableChargeWithoutRegisterNamesTheOpenRegister(t *testing.T) {
	if err := CanEnableChargeWithoutRegister(nil); err != nil {
		t.Fatalf("sin cajas abiertas se puede encender, dio %v", err)
	}
	err := CanEnableChargeWithoutRegister([]string{"Caja principal"})
	if !errors.Is(err, ErrRegisterOpenForSetting) {
		t.Fatalf("con una caja abierta encender debe negarse con ErrRegisterOpenForSetting, fue %v", err)
	}
	// Sin el nombre, quien configura no sabe cuál cerrar.
	if !strings.Contains(err.Error(), "Caja principal") {
		t.Fatalf("el rechazo debe nombrar la caja abierta: %q", err)
	}
}

func TestPaymentVoidableWithoutShift(t *testing.T) {
	hoy := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	ayer := hoy.AddDate(0, 0, -1)
	cases := []struct {
		name string
		on   bool
		day  time.Time
		want bool
	}{
		{"mismo día con el ajuste", true, hoy, true},
		// Un pago de ayer ya está en las Ventas de ayer: borrarlo reescribe un día cerrado.
		{"de ayer con el ajuste", true, ayer, false},
		// Sin el ajuste un pago sin turno es de plataforma esperando turno (108): no se toca aquí.
		{"mismo día sin el ajuste", false, hoy, false},
	}
	for _, c := range cases {
		if got := PaymentVoidableWithoutShift(c.on, c.day, hoy); got != c.want {
			t.Errorf("%s: %v, quiero %v", c.name, got, c.want)
		}
	}
}
