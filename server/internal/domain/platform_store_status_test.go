package domain

import (
	"errors"
	"testing"
	"time"
)

func TestPauseUntil(t *testing.T) {
	mx, _ := time.LoadLocation("America/Mexico_City")
	at := func(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, mx) }
	cases := []struct {
		name string
		in   string
		now  time.Time
		want time.Time
	}{
		{"15 min", "15m", at(14, 0), at(14, 15)},
		{"30 min", "30m", at(14, 0), at(14, 30)},
		{"1 h", "1h", at(14, 0), at(15, 0)},
		{"2 h", "2h", at(14, 0), at(16, 0)},
		{"resto del día a media tarde llega a las 23:59 del negocio", "rest_of_day", at(14, 0), at(23, 59)},
		// Después de las 23:44 «resto del día» duraría menos de 15 min, o caería en el pasado: Uber
		// recibiría una pausa que ya terminó y la tienda seguiría abierta sin que nadie lo note.
		{"resto del día a las 23:50 dura al menos 15 min", "rest_of_day", at(23, 50), at(23, 50).Add(15 * time.Minute)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := ParsePauseDuration(c.in)
			if err != nil {
				t.Fatalf("ParsePauseDuration(%q): %v", c.in, err)
			}
			if got := PauseUntil(c.now, mx, d); !got.Equal(c.want) {
				t.Fatalf("PauseUntil(%s, %s) = %s; want %s", c.now, c.in, got, c.want)
			}
		})
	}
}

// Una duración desconocida se RECHAZA: caer a un default pausaría la tienda por un tiempo que nadie
// eligió (constitución V).
func TestParsePauseDurationRejectsUnknown(t *testing.T) {
	for _, in := range []string{"", "45m", "1d", "rest-of-day", "15"} {
		if _, err := ParsePauseDuration(in); !errors.Is(err, ErrValidation) {
			t.Errorf("ParsePauseDuration(%q) = %v; want ErrValidation", in, err)
		}
	}
}

func TestValidPrepMinutes(t *testing.T) {
	for _, c := range []struct {
		m  int
		ok bool
	}{{4, false}, {0, false}, {5, true}, {7, false}, {20, true}, {180, true}, {185, false}} {
		if got := ValidPrepMinutes(c.m); got != c.ok {
			t.Errorf("ValidPrepMinutes(%d) = %v; want %v", c.m, got, c.ok)
		}
	}
}

func TestStoreStatusFrom(t *testing.T) {
	until := time.Date(2026, 12, 10, 21, 30, 0, 0, time.UTC)
	cases := []struct {
		name       string
		in         PlatformStoreReading
		state      StoreState
		reason     StoreClosedReason
		reopenable bool
	}{
		{"abierta no lleva motivo", PlatformStoreReading{Status: "ONLINE", OfflineReason: "PAUSED_BY_RESTAURANT"}, StoreOpen, "", false},
		{"pausada en la tableta de Uber se reabre", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "PAUSED_BY_RESTAURANT"}, StoreClosed, StoreReasonPausedByStore, true},
		{"pausada desde el POS se reabre", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "PAUSED_BY_API_INTEGRATION"}, StoreClosed, StoreReasonPausedByPOS, true},
		{"fuera de horario no se reabre", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "OUT_OF_MENU_HOURS"}, StoreClosed, StoreReasonOutOfHours, false},
		{"pausada por Uber no se reabre", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "PAUSED_BY_UBER"}, StoreClosed, StoreReasonPausedByPlatform, false},
		{"oculta por soporte no se reabre", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "INVISIBLE"}, StoreClosed, StoreReasonHidden, false},
		{"motivo desconocido no muestra el código", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "SOMETHING_NEW"}, StoreClosed, StoreReasonUnknown, false},
		// Uber no deja reabrir mientras detecta una falla en el sistema de pedidos: ofrecer el botón
		// enseña a quien opera que el estado de la pantalla miente.
		{"falla detectada no ofrece reabrir", PlatformStoreReading{Status: "OFFLINE", OfflineReason: "PAUSED_BY_API_INTEGRATION",
			OfflineReasonMetadata: "INCIDENT_DETECTED_ON_ORDER_MANAGEMENT_APPLICATION"}, StoreClosed, StoreReasonPausedByPOS, false},
		{"estado vacío cuenta como cerrada", PlatformStoreReading{}, StoreClosed, StoreReasonUnknown, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.in.OfflineUntil = &until
			got := StoreStatusFrom(c.in)
			if got.State != c.state || got.Reason != c.reason || got.Reopenable != c.reopenable {
				t.Fatalf("= %+v; want state %s reason %q reopenable %v", got, c.state, c.reason, c.reopenable)
			}
			if c.state == StoreOpen && got.PausedUntil != nil {
				t.Fatalf("una tienda abierta no tiene hora de regreso: %v", got.PausedUntil)
			}
			if c.state == StoreClosed && (got.PausedUntil == nil || !got.PausedUntil.Equal(until)) {
				t.Fatalf("pausedUntil = %v; want %v", got.PausedUntil, until)
			}
		})
	}
}

// El tiempo de preparación llega en segundos; la pantalla habla en minutos y nunca promete menos
// de lo que Uber tiene (redondeo hacia arriba).
func TestStoreStatusFromPrepTime(t *testing.T) {
	for _, c := range []struct {
		sec  *int
		want *int
	}{{nil, nil}, {new(900), new(15)}, {new(901), new(16)}, {new(0), nil}} {
		got := StoreStatusFrom(PlatformStoreReading{Status: "ONLINE", PrepSeconds: c.sec}).PrepTimeMinutes
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("prep %v → %v; want %v", c.sec, got, c.want)
		}
	}
}
