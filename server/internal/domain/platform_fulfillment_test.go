package domain

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestPlatformReadyStatusesAreTheOnesWithNothingLeftToCook(t *testing.T) {
	for estado, quiere := range map[string]bool{
		StatusAbierta: false, StatusLista: true, StatusEntregada: true,
		StatusCancelada: false, StatusReembolsada: false,
	} {
		got := false
		for _, s := range PlatformReadyStatuses {
			got = got || s == estado
		}
		if got != quiere {
			t.Errorf("un pedido %s dispara el aviso de listo = %v; quería %v", estado, got, quiere)
		}
	}
}

func TestNextReadyAttemptBacksOffAndGivesUp(t *testing.T) {
	pedido := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		attempts int // intentos ya hechos, contando el que acaba de fallar
		now      time.Time
		wait     time.Duration
		giveUp   bool
	}{
		{"primer fallo: 15 s", 1, pedido, 15 * time.Second, false},
		{"segundo: 30 s", 2, pedido, 30 * time.Second, false},
		{"tercero: 1 min", 3, pedido, time.Minute, false},
		{"sexto: 10 min", 6, pedido, 10 * time.Minute, false},
		{"séptimo: se queda en 10 min", 7, pedido, 10 * time.Minute, false},
		{"octavo fallo: se rinde", 8, pedido, 0, true},
		{"dos horas después de pedido: se rinde aunque queden intentos", 2, pedido.Add(2 * time.Hour), 0, true},
		{"un segundo antes de las dos horas: todavía reintenta", 2, pedido.Add(2*time.Hour - time.Second), 30 * time.Second, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next, giveUp := NextReadyAttempt(c.attempts, pedido, c.now)
			if giveUp != c.giveUp {
				t.Fatalf("se rinde = %v; quería %v", giveUp, c.giveUp)
			}
			if !giveUp && !next.Equal(c.now.Add(c.wait)) {
				t.Fatalf("siguiente intento en %s; quería %s", next.Sub(c.now), c.wait)
			}
		})
	}
}

func TestReadyExhaustedStopsAPoisonNoticeBeforeCalling(t *testing.T) {
	pedido := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	if ReadyExhausted(8, pedido, pedido) {
		t.Error("el octavo intento todavía se hace")
	}
	if !ReadyExhausted(9, pedido, pedido) {
		t.Error("un noveno reclamo (el octavo murió a media llamada) volvería a llamar")
	}
	if !ReadyExhausted(1, pedido, pedido.Add(2*time.Hour)) {
		t.Error("un aviso de hace dos horas se volvería a intentar")
	}
}

func TestParseUberTrackingWithoutTypeDoesNotStopTracking(t *testing.T) {
	got, err := ParseUberTracking([]byte(`{"current_state":"ACCEPTED","deliveries":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Ended {
		t.Error("un detalle sin tipo dejó de consultarse para siempre")
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/uber_tracking_" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseUberTracking(t *testing.T) {
	eta := time.Date(2026, 12, 10, 14, 32, 0, 0, time.FixedZone("", -6*3600))
	listo := time.Date(2026, 12, 10, 14, 20, 0, 0, time.FixedZone("", -6*3600))
	cases := []struct {
		fixture string
		want    PlatformTracking
	}{
		{"sin_repartidor", PlatformTracking{State: DeliveryUnassigned, PickupETA: &listo}},
		{"sin_entregas", PlatformTracking{State: DeliveryUnassigned, PickupETA: &listo}},
		{"en_camino_al_local", PlatformTracking{State: DeliveryToPickup, CourierName: "Repartidor",
			CourierVehicle: "Marca Modelo rojo", PickupETA: &eta}},
		// La última entrega manda: la primera falló y la reasignada se completó.
		{"entregado", PlatformTracking{State: DeliveryDelivered, CourierName: "Repartidor",
			CourierVehicle: "Marca Bicicleta", PickupETA: &listo, Ended: true}},
		// Lo recoge el cliente: no hay repartidor de la plataforma que seguir.
		{"recoge_el_cliente", PlatformTracking{Ended: true}},
		// Un estado que no conocemos no se traduce a uno inventado.
		{"estado_desconocido", PlatformTracking{PickupETA: &listo}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			got, err := ParseUberTracking(fixture(t, c.fixture))
			if err != nil {
				t.Fatal(err)
			}
			if got.State != c.want.State || got.CourierName != c.want.CourierName ||
				got.CourierVehicle != c.want.CourierVehicle || got.Ended != c.want.Ended {
				t.Fatalf("got %+v; quería %+v", got, c.want)
			}
			if (got.PickupETA == nil) != (c.want.PickupETA == nil) ||
				(got.PickupETA != nil && !got.PickupETA.Equal(*c.want.PickupETA)) {
				t.Fatalf("hora estimada %v; quería %v", got.PickupETA, c.want.PickupETA)
			}
		})
	}
}

func TestParseUberTrackingEndsOnTerminalOrderStates(t *testing.T) {
	for _, estado := range []string{"FINISHED", "CANCELED", "DENIED"} {
		got, err := ParseUberTracking([]byte(`{"current_state":"` + estado + `","type":"DELIVERY_BY_UBER","deliveries":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.Ended {
			t.Errorf("un pedido %s se seguiría consultando cada minuto hasta las tres horas", estado)
		}
	}
	got, _ := ParseUberTracking([]byte(`{"current_state":"ACCEPTED","type":"DELIVERY_BY_UBER","deliveries":[{"current_state":"FAILED"}]}`))
	if got.State != DeliveryFailed || !got.Ended {
		t.Errorf("una entrega fallida: %+v", got)
	}
}

// Lo que manda un tercero no puede tumbar el guardado: la base rechaza un nombre vacío o de más de
// 100 caracteres, y el update del seguimiento reventaría cada minuto.
func TestParseUberTrackingFlagsAnOrderThePlatformCancelled(t *testing.T) {
	for estado, quiere := range map[string]bool{"DENIED": true, "CANCELED": true, "FINISHED": false, "ACCEPTED": false} {
		for _, tipo := range []string{"DELIVERY_BY_UBER", "PICK_UP"} {
			got, err := ParseUberTracking([]byte(`{"current_state":"` + estado + `","type":"` + tipo + `","deliveries":[]}`))
			if err != nil {
				t.Fatal(err)
			}
			if got.PlatformCancelled != quiere {
				t.Errorf("%s/%s: cancelado en la plataforma = %v; quería %v", estado, tipo, got.PlatformCancelled, quiere)
			}
		}
	}
}

func TestParseUberTrackingTrimsWhatTheDatabaseWouldReject(t *testing.T) {
	largo := strings.Repeat("ñ", 300)
	got, err := ParseUberTracking([]byte(`{"current_state":"ACCEPTED","type":"DELIVERY_BY_UBER","deliveries":[
		{"current_state":"EN_ROUTE_TO_PICKUP","first_name":"  ","vehicle":{"make":"` + largo + `"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.CourierName != "" {
		t.Errorf("un nombre en blanco se guardaría como %q y la base lo rechaza", got.CourierName)
	}
	if n := len([]rune(got.CourierVehicle)); n == 0 || n > 200 {
		t.Errorf("el vehículo quedó de %d caracteres; tope 200", n)
	}
	got, _ = ParseUberTracking([]byte(`{"current_state":"ACCEPTED","type":"DELIVERY_BY_UBER","deliveries":[
		{"current_state":"EN_ROUTE_TO_PICKUP","first_name":"` + largo + `"}]}`))
	if n := len([]rune(got.CourierName)); n == 0 || n > 100 {
		t.Errorf("el nombre quedó de %d caracteres; tope 100", n)
	}
}

func TestParseUberTrackingRejectsBrokenJSON(t *testing.T) {
	if _, err := ParseUberTracking([]byte(`{"current_state":`)); err == nil {
		t.Fatal("un JSON roto se interpretó como un pedido sin repartidor")
	}
}

func TestReadyFailedAlertSaysWhyWithoutPersonalData(t *testing.T) {
	a := ReadyFailedAlert(ReadyAlertInput{Platform: "Uber Eats", DisplayID: "AC537", IncomingID: 9,
		CompanyID: 2, Attempts: 8, Failure: FalloTiempoAgotado})
	if a.Title == "" || !strings.Contains(a.Message, "AC537") || !strings.Contains(a.Message, "intentos (8)") {
		t.Fatalf("el correo no dice qué pedido ni por qué: %+v", a)
	}
	p := ReadyFailedAlert(ReadyAlertInput{Platform: "Uber Eats", DisplayID: "AC537", Permanent: true, Failure: FalloRespuestaInvalida})
	if !strings.Contains(p.Message, "rechazó") {
		t.Fatalf("un rechazo definitivo se reporta como intentos agotados: %s", p.Message)
	}
	if AlertKey(a) == AlertKey(ReadyFailedAlert(ReadyAlertInput{Platform: "Uber Eats", Failure: FalloAuthRechazada})) {
		t.Fatal("un token rechazado y una plataforma caída se agrupan como el mismo error")
	}
}

// El aviso y la consulta hablan el mismo vocabulario: si el aviso tuviera su propio mapeo, la misma
// entrega se pintaría distinta según por dónde llegó.
func TestUberDeliveryStateIsTheSameMapAsTracking(t *testing.T) {
	cases := []struct {
		status string
		want   DeliveryState
		ok     bool
	}{
		{"SCHEDULED", DeliveryUnassigned, true},
		{"EN_ROUTE_TO_PICKUP", DeliveryToPickup, true},
		{"ARRIVED_AT_PICKUP", DeliveryAtPickup, true},
		{"EN_ROUTE_TO_DROPOFF", DeliveryToDropoff, true},
		{"COMPLETED", DeliveryDelivered, true},
		{"FAILED", DeliveryFailed, true},
		{"ARRIVED_AT_DROPOFF", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := UberDeliveryState(c.status)
		if got != c.want || ok != c.ok {
			t.Errorf("UberDeliveryState(%q) = %q, %v; se esperaba %q, %v", c.status, got, ok, c.want, c.ok)
		}
		raw := `{"type":"DELIVERY_BY_UBER","deliveries":[{"current_state":"` + c.status + `"}]}`
		tr, err := ParseUberTracking([]byte(raw))
		if err != nil || tr.State != c.want {
			t.Errorf("la consulta tradujo %q a %q y el aviso a %q: dos mapeos distintos", c.status, tr.State, got)
		}
	}
}

// Una hora del aviso en el futuro bloquearía todos los cambios posteriores: el tablero se quedaría
// con ese estado hasta que la hora llegara.
func TestDeliveryNoticeTime(t *testing.T) {
	received := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		eventTime float64
		want      time.Time
	}{
		{"enorme (desborda time.Unix)", 9223372036854774784, received},
		{"con decimales", float64(received.Unix()) - 30.5, received.Add(-31 * time.Second)},
		{"sin hora", 0, received},
		{"negativa", -5, received},
		{"en el pasado", float64(received.Unix() - 30), received.Add(-30 * time.Second)},
		{"en el futuro", float64(received.Unix() + 3600), received},
	}
	for _, c := range cases {
		if got := DeliveryNoticeTime(c.eventTime, received); !got.Equal(c.want) {
			t.Errorf("%s: %v, se esperaba %v", c.name, got, c.want)
		}
	}
}
