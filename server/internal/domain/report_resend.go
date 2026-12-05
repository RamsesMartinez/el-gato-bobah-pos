package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ReportKind es un reporte que se puede reenviar por correo (spec 103).
type ReportKind string

const (
	ReportDailyClose  ReportKind = "daily_close"
	ReportMorning     ReportKind = "morning"
	ReportStockAlerts ReportKind = "stock_alerts"
)

// MaxResendDaysBack es lo más atrás que se reenvía: la misma cota que el rango de ventas.
const MaxResendDaysBack = MaxSalesRangeDays

var (
	// ErrNoCloseThatDay y ErrNoAlertsThatDay: el día no tiene datos para el reporte. No sale un
	// correo vacío.
	ErrNoCloseThatDay  = errors.New("ese día no tiene cierre")
	ErrNoAlertsThatDay = errors.New("ese día no tuvo avisos")
	// ErrNoMorningAlerts: a la hora del resumen de la mañana no había avisos abiertos. Distinto de
	// ErrNoAlertsThatDay: el día pudo tener avisos que se abrieron después de esa hora.
	ErrNoMorningAlerts = errors.New("esa mañana no había avisos abiertos, así que no hubo resumen")
	// ErrNoResendRecipients: «a los de siempre» y el reporte no tiene destinatarios configurados.
	ErrNoResendRecipients = errors.New("no hay destinatarios configurados para este reporte")
	// ErrResendTooSoon: el mismo reporte, del mismo día y al mismo destino, se acaba de mandar.
	ErrResendTooSoon = errors.New("ya se mandó hace un momento")
	// ErrMailRejected: el servidor de correo rechazó a todos los destinatarios.
	ErrMailRejected = errors.New("no se pudo mandar el correo; intenta de nuevo")
)

// ResendRequest es un reenvío ya validado. To vacío = los destinatarios configurados.
type ResendRequest struct {
	Report ReportKind
	Date   time.Time
	To     string
}

// ValidateResend valida lo que llega de la pantalla. `today` es el día de NEGOCIO (medianoche): no
// se reenvía un día que no ha llegado ni uno de hace más de un año. Todo valor presente y malformado
// se rechaza; nada cae a un default.
func ValidateResend(report, date, to string, today time.Time) (ResendRequest, error) {
	var r ResendRequest
	switch k := ReportKind(report); k {
	case ReportDailyClose, ReportMorning, ReportStockAlerts:
		r.Report = k
	default:
		return r, fmt.Errorf("%w: ese reporte no existe", ErrValidation)
	}
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return r, fmt.Errorf("%w: el día va como AAAA-MM-DD", ErrValidation)
	}
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if d.After(today) {
		return r, fmt.Errorf("%w: ese día todavía no llega", ErrValidation)
	}
	if d.Before(today.AddDate(0, 0, -MaxResendDaysBack)) {
		return r, fmt.Errorf("%w: solo se reenvían reportes de hasta %d días atrás", ErrValidation, MaxResendDaysBack)
	}
	r.Date = d
	switch strings.TrimSpace(to) {
	case "configured":
		return r, nil
	case "":
		return r, fmt.Errorf("%w: falta a quién mandarlo", ErrValidation)
	}
	if strings.ContainsAny(to, ",;") {
		return r, fmt.Errorf("%w: escribe un solo correo", ErrValidation)
	}
	clean, err := NormalizeSummaryEmails([]string{to})
	if err != nil {
		return r, err
	}
	r.To = clean[0]
	return r, nil
}

// ResendLockKey es la llave del candado contra el toque doble: por empresa, reporte, día y destino.
func ResendLockKey(company int64, r ResendRequest) string {
	to := r.To
	if to == "" {
		to = "configured"
	}
	return fmt.Sprintf("%d:%s:%s:%s", company, r.Report, r.Date.Format("2006-01-02"), to)
}
