package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrPlatformFeatureUnsupported: la plataforma no ofrece esa operación (hoy, DiDi no avisa «listo»
// ni da seguimiento desde el POS). No es un fallo: el aviso queda como «no aplica» y nadie reintenta.
var ErrPlatformFeatureUnsupported = errors.New("la plataforma no ofrece esa operación")

// PlatformReadyStatuses son los estados del pedido del POS en los que ya no queda nada que cocinar:
// a partir de ahí se le avisa a la plataforma que está listo para recoger (spec 109). Hoy el
// tablero solo usa `entregada` («Entregar todo» o el último producto); `lista` queda por si vuelve
// el paso de cocina.
var PlatformReadyStatuses = []string{StatusLista, StatusEntregada}

// readyBackoff es la espera después de cada intento fallido; del último en adelante se repite.
var readyBackoff = []time.Duration{
	15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
}

const (
	// maxReadyAttempts: ocho intentos son ~30 minutos, de sobra para una caída corta; después
	// seguir golpeando la plataforma no arregla nada y alguien tiene que mirarlo.
	maxReadyAttempts = 8
	// readyGiveUpAfter: pasado esto el repartidor ya se llevó la bolsa o el pedido se canceló; un
	// «listo» tardío ya no le sirve a nadie.
	readyGiveUpAfter = 2 * time.Hour
)

// NextReadyAttempt decide cuándo reintentar un aviso de «listo» que falló, o si ya hay que rendirse
// (y avisarnos). `attempts` cuenta los intentos hechos, incluido el que acaba de fallar.
func NextReadyAttempt(attempts int, requestedAt, now time.Time) (next time.Time, giveUp bool) {
	if attempts >= maxReadyAttempts || !now.Before(requestedAt.Add(readyGiveUpAfter)) {
		return time.Time{}, true
	}
	i := min(max(attempts-1, 0), len(readyBackoff)-1)
	return now.Add(readyBackoff[i]), false
}

// ReadyExhausted dice si un aviso reclamado ya pasó su tope ANTES de llamar: un proceso que muere a
// media llamada vuelve a reclamarlo, y sin esto lo intentaría para siempre. `attempts` incluye el
// reclamo en curso.
func ReadyExhausted(attempts int, requestedAt, now time.Time) bool {
	return attempts > maxReadyAttempts || !now.Before(requestedAt.Add(readyGiveUpAfter))
}

// DeliveryState es el estado de la entrega en el vocabulario del POS, no en el de una plataforma: la
// pantalla no cambia cuando se conecte otra. Vacío = no se sabe.
type DeliveryState string

const (
	DeliveryUnassigned DeliveryState = "unassigned"
	DeliveryToPickup   DeliveryState = "to_pickup"
	DeliveryAtPickup   DeliveryState = "at_pickup"
	DeliveryToDropoff  DeliveryState = "to_dropoff"
	DeliveryDelivered  DeliveryState = "delivered"
	DeliveryFailed     DeliveryState = "failed"
)

// PlatformTracking es lo que se sabe de la entrega de un pedido de plataforma.
type PlatformTracking struct {
	State          DeliveryState
	CourierName    string
	CourierVehicle string
	PickupETA      *time.Time
	// PlatformCancelled: la plataforma dice DENIED o CANCELED. Con el pedido aceptado aquí, es la
	// discrepancia que se nos avisa (spec 109, FR-014); el pedido del POS no se toca.
	PlatformCancelled bool
	// Ended: ya no hay nada que seguir consultando (entregado, fallido, cancelado, o no lo reparte
	// la plataforma).
	Ended bool
}

// Los topes son los checks de la base: lo que mande la plataforma se recorta aquí para que el
// guardado no reviente cada minuto con un nombre de 120 caracteres.
const (
	maxCourierName    = 100
	maxCourierVehicle = 200
)

var uberDeliveryStates = map[string]DeliveryState{
	"SCHEDULED":           DeliveryUnassigned,
	"EN_ROUTE_TO_PICKUP":  DeliveryToPickup,
	"ARRIVED_AT_PICKUP":   DeliveryAtPickup,
	"EN_ROUTE_TO_DROPOFF": DeliveryToDropoff,
	"COMPLETED":           DeliveryDelivered,
	"FAILED":              DeliveryFailed,
}

// UberDeliveryState traduce un estado del repartidor de Uber al vocabulario del POS. Lo comparten
// la consulta del seguimiento (spec 109) y el aviso `delivery.state_changed` (spec 111): con dos
// mapeos, la misma entrega se vería distinta según por dónde llegó. Falso = estado que el POS no
// conoce, y entonces no borra el último que sí conocía.
func UberDeliveryState(status string) (DeliveryState, bool) {
	st, ok := uberDeliveryStates[status]
	return st, ok
}

// DeliveryNoticeTime es el momento del cambio que trae un aviso de entrega (`event_time`, segundos
// Unix). Sin hora, o con una más adelante que la de recepción, vale la de recepción: una hora en el
// futuro haría que ningún cambio posterior pudiera pisarla, y el tablero se quedaría en ese estado.
// Se compara como número ANTES de construir la hora: un valor enorme desborda time.Unix, da una
// fecha que parece pasada y llegaría a Postgres como una que no cabe.
func DeliveryNoticeTime(eventTime float64, received time.Time) time.Time {
	if !(eventTime > 0) || eventTime > float64(received.Unix()) {
		return received
	}
	return time.Unix(int64(eventTime), 0)
}

type uberTrackingDoc struct {
	CurrentState      string `json:"current_state"`
	Type              string `json:"type"`
	EstimatedReadyFor string `json:"estimated_ready_for_pickup_at"`
	Deliveries        []struct {
		CurrentState string `json:"current_state"`
		FirstName    string `json:"first_name"`
		Vehicle      struct {
			Make  string `json:"make"`
			Model string `json:"model"`
			Color string `json:"color"`
		} `json:"vehicle"`
		EstimatedPickup string `json:"estimated_pickup_time"`
	} `json:"deliveries"`
}

// ParseUberTracking interpreta el detalle de un pedido de Uber Eats (GET /v2/eats/order/{id}) como
// seguimiento de la entrega. Toma la ÚLTIMA entrega: si una falló y se reasignó, la vigente es la
// nueva. Ni el teléfono, ni la foto, ni la placa del repartidor salen de aquí.
//
// Esquema según la referencia pública v2; los estados reales del repartidor no se han visto (el
// sandbox no asigna repartidor).
func ParseUberTracking(raw []byte) (PlatformTracking, error) {
	var d uberTrackingDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return PlatformTracking{}, fmt.Errorf("el detalle del pedido no se pudo leer: %w", err)
	}
	var t PlatformTracking
	switch d.CurrentState {
	case "FINISHED":
		t.Ended = true
	case "CANCELED", "DENIED":
		t.Ended, t.PlatformCancelled = true, true
	}
	if d.Type != "" && d.Type != "DELIVERY_BY_UBER" {
		// Lo recoge el cliente o lo reparte la tienda: no hay repartidor de la plataforma. Un tipo
		// ausente no termina nada: es no saber, y dejar de consultar sería para siempre.
		return PlatformTracking{Ended: true, PlatformCancelled: t.PlatformCancelled}, nil
	}
	t.PickupETA = parseTime(d.EstimatedReadyFor)
	if len(d.Deliveries) == 0 {
		t.State = DeliveryUnassigned
		return t, nil
	}
	last := d.Deliveries[len(d.Deliveries)-1]
	t.State, _ = UberDeliveryState(last.CurrentState)
	if t.State == DeliveryDelivered || t.State == DeliveryFailed {
		t.Ended = true
	}
	if eta := parseTime(last.EstimatedPickup); eta != nil {
		t.PickupETA = eta
	}
	t.CourierName = clip(last.FirstName, maxCourierName)
	t.CourierVehicle = clip(strings.Join(strings.Fields(last.Vehicle.Make+" "+last.Vehicle.Model+" "+last.Vehicle.Color), " "), maxCourierVehicle)
	return t, nil
}

func parseTime(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

func clip(s string, limit int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > limit {
		r = r[:limit]
	}
	return strings.TrimSpace(string(r))
}

// ErrPlatformRejectedPermanently: la plataforma rechazó el aviso de «listo» de un modo que
// reintentar no arregla (el pedido no existe o ya no lo admite). Se deja de intentar y se nos avisa.
var ErrPlatformRejectedPermanently = errors.New("la plataforma rechazó el aviso y reintentar no lo arregla")

// ReadyAlertInput es lo que el correo de un aviso de «listo» que no entró puede decir. Sin datos
// personales: ni nombre del cliente ni del repartidor; el número corto es el que el pedido ya trae
// en el ticket.
type ReadyAlertInput struct {
	At          time.Time
	Environment string
	Platform    string
	DisplayID   string
	IncomingID  int64
	CompanyID   int64
	Attempts    int
	// Permanent: la plataforma lo rechazó; si no, se agotaron los intentos.
	Permanent bool
	Failure   ClaseDeFallo
}

// ReadyFailedAlert arma el correo para nosotros cuando un aviso de «listo» se da por perdido. Quien
// opera no ve nada: no hay nada que pueda hacer desde la tableta.
func ReadyFailedAlert(in ReadyAlertInput) ServerAlert {
	why := fmt.Sprintf("se agotaron los intentos (%d)", in.Attempts)
	if in.Permanent {
		why = "la plataforma lo rechazó"
	}
	msg := fmt.Sprintf("Plataforma: %s. Pedido %s (entrante %d). No se le pudo avisar que estaba listo: %s. Clase del fallo: %s.",
		in.Platform, CleanText(in.DisplayID, 32), in.IncomingID, why, in.Failure)
	return ServerAlert{
		At: in.At, Environment: in.Environment, Method: "WORKER", Route: "platform_ready",
		CompanyID: in.CompanyID, Kind: "platform_ready:" + string(in.Failure),
		Title: "Aviso de pedido listo que no llegó a la plataforma", Message: SanitizeAlertText(msg),
	}
}

// PlatformCancelledAlert arma el correo para nosotros cuando la consulta encuentra cancelado o
// rechazado en la plataforma un pedido que aquí está aceptado (FR-014). Medido en la tienda de
// prueba sin aviso de por medio; no se sabe todavía si en producción pasa igual. Sin datos
// personales.
func PlatformCancelledAlert(at time.Time, environment, platform, displayID string, incomingID, companyID int64) ServerAlert {
	msg := fmt.Sprintf("Plataforma: %s. Pedido %s (entrante %d): la plataforma lo tiene cancelado o rechazado y en el POS está aceptado. El POS no lo cambió: revisa el cobro y si se entregó.",
		platform, CleanText(displayID, 32), incomingID)
	return ServerAlert{
		At: at, Environment: environment, Method: "WORKER", Route: "platform_tracking",
		CompanyID: companyID, Kind: "platform_order_cancelled_upstream",
		Title: "Pedido aceptado que la plataforma tiene cancelado", Message: SanitizeAlertText(msg),
	}
}
