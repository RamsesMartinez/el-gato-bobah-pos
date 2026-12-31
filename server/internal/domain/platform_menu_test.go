package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestValidMenuPrice(t *testing.T) {
	for _, c := range []struct {
		price  string
		option bool
		ok     bool
	}{
		{"95", false, true}, {"95.5", false, true}, {"95.50", false, true}, {"0.01", false, true},
		{"0", false, false}, {"0", true, true}, {"-1", true, false}, {"9.999", false, false},
		{"100000000", false, false}, {"1e400", false, false}, {"1e-400", true, false},
	} {
		err := ValidMenuPrice(decimal.RequireFromString(c.price), c.option)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrValidation)) {
			t.Errorf("precio %s (extra=%v): %v", c.price, c.option, err)
		}
	}
}

func TestCentsRoundTrip(t *testing.T) {
	for _, p := range []string{"0", "0.01", "95.5", "1234.56"} {
		d := decimal.RequireFromString(p)
		if !Pesos(Cents(d)).Equal(d) {
			t.Errorf("%s se volvió %s", p, Pesos(Cents(d)))
		}
	}
}

func TestAvailabilityState(t *testing.T) {
	for name, c := range map[string]struct {
		s          AvailabilityState
		want, send bool
		forget     bool
	}{
		"sin causa":                                {AvailabilityState{Managed: true}, false, false, true},
		"se acabó":                                 {AvailabilityState{Managed: true, Auto: true}, true, true, false},
		"se acabó y ya llegó a la plataforma":      {AvailabilityState{Managed: true, Auto: true, SentOut: true}, true, false, false},
		"volvió a haber":                           {AvailabilityState{Managed: true, SentOut: true}, false, true, false},
		"a mano":                                   {AvailabilityState{Managed: true, ManualOut: true}, true, true, false},
		"a mano reactivado pero sigue sin haber":   {AvailabilityState{Managed: true, Auto: true, SentOut: true}, true, false, false},
		"la plataforma ya lo tenía agotado":        {AvailabilityState{Managed: true, Auto: true, AlreadyOut: true}, false, false, false},
		"agotado allá y sin causa aquí: se suelta": {AvailabilityState{Managed: true, AlreadyOut: true}, false, false, true},
		"tienda de la plataforma":                  {AvailabilityState{Auto: true}, false, false, true},
		"tienda regresada con algo por reactivar":  {AvailabilityState{Auto: true, SentOut: true}, false, true, false},
	} {
		if c.s.WantOut() != c.want || c.s.NeedsSend() != c.send || c.s.Forgettable() != c.forget {
			t.Errorf("%s: agotar=%v mandar=%v soltar=%v", name, c.s.WantOut(), c.s.NeedsSend(), c.s.Forgettable())
		}
	}
}

// Reactivar nunca se rinde: un platillo que se quedó agotado es venta perdida.
func TestAvailabilityRetry(t *testing.T) {
	last := time.Duration(0)
	for n := 1; n <= 40; n++ {
		wait, alert := AvailabilityRetry(n, false)
		if wait < last || wait <= 0 || wait > 20*time.Minute {
			t.Fatalf("intento %d: espera %v", n, wait)
		}
		if alert != (n >= 6) {
			t.Fatalf("intento %d: aviso=%v", n, alert)
		}
		last = wait
	}
	if wait, alert := AvailabilityRetry(1, true); wait != time.Hour || alert {
		t.Fatalf("artículo desconocido: %v %v", wait, alert)
	}
	if first, _ := AvailabilityRetry(1, false); first != 30*time.Second {
		t.Fatalf("primer reintento a %v", first)
	}
}
