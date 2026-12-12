package domain

import (
	"errors"
	"fmt"
	"time"
)

// StoreState dice si una tienda de plataforma recibe pedidos (spec 115). El estado vive en la
// plataforma y se le pregunta: el POS no guarda uno propio que la contradiga.
type StoreState string

const (
	StoreOpen   StoreState = "open"
	StoreClosed StoreState = "closed"
)

// StoreClosedReason es el motivo de un cierre en palabras del negocio. Es dato del contrato con la
// pantalla: el código crudo de la plataforma nunca sale de aquí.
type StoreClosedReason string

const (
	StoreReasonPausedByStore    StoreClosedReason = "paused_by_store"
	StoreReasonPausedByPOS      StoreClosedReason = "paused_by_pos"
	StoreReasonOutOfHours       StoreClosedReason = "out_of_hours"
	StoreReasonPausedByPlatform StoreClosedReason = "paused_by_platform"
	StoreReasonHidden           StoreClosedReason = "hidden"
	StoreReasonUnknown          StoreClosedReason = "unknown"
)

// StoreProblem dice por qué no se pudo consultar una tienda; la pantalla lo traduce.
type StoreProblem string

const (
	StoreProblemUnavailable         StoreProblem = "unavailable"
	StoreProblemMissingPermission   StoreProblem = "missing_permission"
	StoreProblemCredentialsRejected StoreProblem = "credentials_rejected"
	StoreProblemNeedsRecapture      StoreProblem = "needs_recapture"
	StoreProblemNotConnected        StoreProblem = "not_connected"
)

// ErrPlatformStoreReopenBlocked: la plataforma detectó una falla en el sistema que recibe sus
// pedidos y no deja reabrir la tienda hasta que pase. No es culpa de quien opera ni se arregla
// reintentando de inmediato.
var ErrPlatformStoreReopenBlocked = errors.New("la plataforma no permite reabrir la tienda por ahora: detectó una falla al recibir pedidos")

// PlatformStoreReading es lo que la plataforma dice de una tienda, ya sin su formato de transporte.
type PlatformStoreReading struct {
	Status                string
	OfflineReason         string
	OfflineReasonMetadata string
	OfflineUntil          *time.Time
	PrepSeconds           *int
}

// PlatformStoreStatus es lo que la pantalla sabe de una tienda. Con Problem, lo demás va vacío: un
// estado inventado haría creer que la tienda recibe pedidos.
type PlatformStoreStatus struct {
	ConnectionID    int64             `json:"connectionId"`
	Label           string            `json:"label"`
	State           StoreState        `json:"state,omitempty"`
	Reason          StoreClosedReason `json:"reason,omitempty"`
	Reopenable      bool              `json:"reopenable"`
	PausedUntil     *time.Time        `json:"pausedUntil,omitempty"`
	PrepTimeMinutes *int              `json:"prepTimeMinutes,omitempty"`
	CheckedAt       time.Time         `json:"checkedAt"`
	Problem         StoreProblem      `json:"problem,omitempty"`
}

// incidentMetadata: Uber detectó una falla en el sistema de pedidos y rechaza reabrir mientras dure
// (changelog de Uber, 2024-05-27).
const incidentMetadata = "INCIDENT_DETECTED_ON_ORDER_MANAGEMENT_APPLICATION"

var closedReasons = map[string]StoreClosedReason{
	"PAUSED_BY_RESTAURANT":      StoreReasonPausedByStore,
	"PAUSED_BY_API_INTEGRATION": StoreReasonPausedByPOS,
	"OUT_OF_MENU_HOURS":         StoreReasonOutOfHours,
	"PAUSED_BY_UBER":            StoreReasonPausedByPlatform,
	"INVISIBLE":                 StoreReasonHidden,
}

// StoreStatusFrom traduce la lectura de la plataforma. Solo una pausa de la tienda o del POS se
// puede reabrir desde aquí: el horario del menú, Uber y su soporte deciden las demás, y un botón que
// siempre falla enseña a ignorar el estado.
func StoreStatusFrom(r PlatformStoreReading) PlatformStoreStatus {
	var s PlatformStoreStatus
	if r.PrepSeconds != nil && *r.PrepSeconds > 0 {
		m := (*r.PrepSeconds + 59) / 60
		s.PrepTimeMinutes = &m
	}
	if r.Status == "ONLINE" {
		s.State = StoreOpen
		return s
	}
	s.State, s.PausedUntil = StoreClosed, r.OfflineUntil
	reason, ok := closedReasons[r.OfflineReason]
	if !ok {
		reason = StoreReasonUnknown
	}
	s.Reason = reason
	s.Reopenable = (reason == StoreReasonPausedByStore || reason == StoreReasonPausedByPOS) &&
		r.OfflineReasonMetadata != incidentMetadata
	return s
}

// PauseDuration es una de las duraciones que quien opera puede elegir. Lista cerrada: la plataforma
// exige hora de regreso en cada pausa y teclear una hora es donde nace la pausa hasta la fecha
// equivocada.
type PauseDuration string

const (
	Pause15m       PauseDuration = "15m"
	Pause30m       PauseDuration = "30m"
	Pause1h        PauseDuration = "1h"
	Pause2h        PauseDuration = "2h"
	PauseRestOfDay PauseDuration = "rest_of_day"
)

var pauseLengths = map[PauseDuration]time.Duration{
	Pause15m: 15 * time.Minute, Pause30m: 30 * time.Minute, Pause1h: time.Hour, Pause2h: 2 * time.Hour,
}

// minPause es el piso de «resto del día»: después de las 23:44 llegaría a la plataforma una pausa
// de segundos o en el pasado, y la tienda seguiría abierta sin que nadie lo note.
const minPause = 15 * time.Minute

// ParsePauseDuration rechaza lo que no esté en la lista; nunca cae a un default.
func ParsePauseDuration(s string) (PauseDuration, error) {
	d := PauseDuration(s)
	if _, ok := pauseLengths[d]; ok || d == PauseRestOfDay {
		return d, nil
	}
	return "", fmt.Errorf("%w: duración de pausa %q", ErrValidation, s)
}

// PauseUntil es la hora de regreso. «Resto del día» es a las 23:59 de la zona del negocio.
func PauseUntil(now time.Time, loc *time.Location, d PauseDuration) time.Time {
	if l, ok := pauseLengths[d]; ok {
		return now.Add(l)
	}
	if loc == nil {
		loc = time.UTC
	}
	n := now.In(loc)
	end := time.Date(n.Year(), n.Month(), n.Day(), 23, 59, 0, 0, loc)
	if end.Sub(now) < minPause {
		return now.Add(minPause)
	}
	return end
}

// MinPrepMinutes y MaxPrepMinutes acotan el tiempo de preparación. El techo es el de la plataforma
// (10,800 s); el piso y el paso de 5 son los del selector, para que nadie mande 7 por un dedazo.
const (
	MinPrepMinutes = 5
	MaxPrepMinutes = 180
)

// ValidPrepMinutes dice si un tiempo de preparación se puede mandar.
func ValidPrepMinutes(m int) bool {
	return m >= MinPrepMinutes && m <= MaxPrepMinutes && m%5 == 0
}

// UberPlatformName es el nombre de Uber Eats en el catálogo de plataformas de cada empresa.
const UberPlatformName = "Uber Eats"
