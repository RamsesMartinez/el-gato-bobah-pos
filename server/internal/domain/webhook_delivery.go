package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// EnvDecision es lo que se hace con un aviso YA AUTENTICADO según el ambiente que declara.
type EnvDecision int

const (
	// EnvMatch: sin encabezado o el de este sistema. Se procesa como siempre.
	EnvMatch EnvDecision = iota
	// EnvUnknown: un valor que no es el de este sistema ni el que se rechaza. Se procesa y se avisa:
	// la firma y la tienda ya lo atan a una tienda conectada en ESTA base (spec 106, R1).
	EnvUnknown
	// EnvRejected: producción recibió un aviso que se declara de sandbox.
	EnvRejected
)

// ClassifyEnvironment decides what to do with an authenticated notice given this system's Uber
// environment (`own`, from UBER_EATS_ENV) and the X-Environment it declared.
//
// NO ES UN CONTROL CONTRA ATACANTES: el encabezado no va firmado. Protege de un mal enrutamiento
// (un aviso de sandbox en producción). Rechazar en pruebas todo lo que no dijera «sandbox» perdió el
// primer pedido de prueba el 2026-12-09: Uber no reintenta un 4xx.
func ClassifyEnvironment(own, received string) EnvDecision {
	r := strings.ToLower(strings.TrimSpace(received))
	switch {
	case r == "" || r == own:
		return EnvMatch
	case own == "production" && r == "sandbox":
		return EnvRejected
	case own == "":
		// La integración apagada responde 404 antes de llegar aquí; si llegara, cerrado.
		return EnvRejected
	default:
		return EnvUnknown
	}
}

// WebhookOutcome es el resultado de un aviso, tal como se guarda en platform_webhook_deliveries.
type WebhookOutcome string

const (
	OutcomeAccepted  WebhookOutcome = "accepted"
	OutcomeDuplicate WebhookOutcome = "duplicate"
	OutcomeRejected  WebhookOutcome = "rejected"
	OutcomeFailed    WebhookOutcome = "failed"
)

// AllWebhookOutcomes lists every outcome; the migration's check must accept each one.
func AllWebhookOutcomes() []WebhookOutcome {
	return []WebhookOutcome{OutcomeAccepted, OutcomeDuplicate, OutcomeRejected, OutcomeFailed}
}

// WebhookReason dice por qué se rechazó o falló un aviso.
type WebhookReason string

const (
	ReasonUnauthenticated  WebhookReason = "unauthenticated"
	ReasonWrongEnvironment WebhookReason = "wrong_environment"
	ReasonInvalid          WebhookReason = "invalid"
	ReasonTooLarge         WebhookReason = "too_large"
	ReasonPlatformDisabled WebhookReason = "platform_disabled"
	ReasonProcessing       WebhookReason = "processing"
)

// AllWebhookReasons lists every reason; the migration's check must accept each one.
func AllWebhookReasons() []WebhookReason {
	return []WebhookReason{ReasonUnauthenticated, ReasonWrongEnvironment, ReasonInvalid,
		ReasonTooLarge, ReasonPlatformDisabled, ReasonProcessing}
}

const (
	// MaxAuthenticatedBody es el tope del handler: lo auténtico se guarda completo.
	MaxAuthenticatedBody = 64 << 10
	// MaxUnauthenticatedBody: de lo que cualquiera fabrica basta la cabeza para ver el formato.
	MaxUnauthenticatedBody = 8 << 10
)

// ValidExternalStoreID reports whether a store id from a notice can be looked up: UTF-8 válido,
// 1 a 128 caracteres, sin \0 ni caracteres de control o de formato. Sin esto, un \0 llegaba a
// Postgres, el error salía como «no se pudo procesar» y el aviso se guardaba como si fuera auténtico.
func ValidExternalStoreID(s string) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > 128 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// CleanText leaves s as valid UTF-8 without NUL, control or format characters, cut to max runes.
//
// Un \0 hace fallar el insert (22021) y el aviso no deja renglón; un U+202E invierte lo que se ve
// en la consola y en un correo. Se reemplazan por U+FFFD para que se note que había algo.
func CleanText(s string, max int) string {
	s = strings.ToValidUTF8(s, "�")
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			break
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			r = '�'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// WebhookAlertWanted reports whether a notice deserves an email: only what passed signature
// verification. Lo no autenticado lo fabrica cualquiera; con correo, dos peticiones cada 15 minutos
// por llave agotarían la cuota de la cuenta que también manda los restablecimientos de contraseña.
func WebhookAlertWanted(reason WebhookReason, environmentUnknown bool) bool {
	return reason == ReasonWrongEnvironment || (reason == "" && environmentUnknown)
}

// WebhookAlertInput es lo que el correo de un aviso puede decir: nada del cuerpo.
type WebhookAlertInput struct {
	At                 time.Time
	Environment        string
	Platform           string
	Reason             WebhookReason
	EnvironmentUnknown bool
	CompanyID          int64
	StoreID            string
	EnvironmentHeader  string
}

// WebhookAlert builds the email alert of a notice. La llave de agrupamiento (método, ruta, Kind) es
// plataforma + razón, con valores de lista cerrada: nada de lo que manda el cliente entra al Kind, así
// que un barrido no abre una ventana de correo por cada valor que invente.
func WebhookAlert(in WebhookAlertInput) ServerAlert {
	slug := "uber-eats"
	if in.Platform == DiDiPlatformName {
		slug = "didi"
	}
	kind, title := string(in.Reason), "Aviso de plataforma rechazado"
	if in.Reason == "" && in.EnvironmentUnknown {
		kind, title = "unknown_environment", "Aviso con ambiente desconocido"
	}
	msg := fmt.Sprintf("Plataforma: %s. Razón: %s. X-Environment recibido: %q. Tienda: %s.",
		in.Platform, kind, CleanText(in.EnvironmentHeader, 128), CleanText(in.StoreID, 128))
	return ServerAlert{
		At: in.At, Environment: in.Environment, Method: "POST", Route: "/api/v1/webhooks/{plataforma}",
		CompanyID: in.CompanyID, Kind: "webhook:" + slug + ":" + kind, Title: title,
		Message: SanitizeAlertText(msg),
	}
}

// WebhookDeliveryQuery son los parámetros de la consola tal como llegan, sin interpretar.
type WebhookDeliveryQuery struct {
	Platform, Company, Branch, Outcome, From, To, Page string
}

// WebhookDeliveryFilter es la lista de avisos que pide la consola, ya validada.
type WebhookDeliveryFilter struct {
	Platform  string // nombre de la plataforma; vacío = todas
	CompanyID int64
	NoCompany bool
	BranchID  int64
	Outcome   WebhookOutcome
	From, To  time.Time // días de negocio, inclusive
	Page      int
}

// WebhookDeliveryPageSize es el tamaño de página de la consola.
const WebhookDeliveryPageSize = 50

const (
	maxWebhookDeliveryRangeDays = 366
	maxWebhookDeliveryPage      = 10000
)

// ParseWebhookDeliveryFilter validates the console's query. Un valor presente y mal escrito es
// ErrValidation: caer en silencio a «los últimos 7 días» mostraría una lista que nadie pidió. El
// default es solo para lo ausente.
func ParseWebhookDeliveryFilter(q WebhookDeliveryQuery, today time.Time) (WebhookDeliveryFilter, error) {
	f := WebhookDeliveryFilter{Page: 1}
	switch q.Platform {
	case "":
	case "uber-eats":
		f.Platform = "Uber Eats"
	case "didi":
		f.Platform = DiDiPlatformName
	default:
		return f, fmt.Errorf("%w: plataforma desconocida", ErrValidation)
	}
	switch q.Company {
	case "":
	case "none":
		f.NoCompany = true
	default:
		id, err := positiveInt(q.Company, 1<<62)
		if err != nil {
			return f, fmt.Errorf("%w: empresa inválida", ErrValidation)
		}
		f.CompanyID = int64(id)
	}
	if q.Branch != "" {
		id, err := positiveInt(q.Branch, 1<<62)
		if err != nil || f.CompanyID == 0 {
			return f, fmt.Errorf("%w: la sucursal exige una empresa", ErrValidation)
		}
		f.BranchID = int64(id)
	}
	if q.Outcome != "" {
		o := WebhookOutcome(q.Outcome)
		valid := false
		for _, x := range AllWebhookOutcomes() {
			valid = valid || x == o
		}
		if !valid {
			return f, fmt.Errorf("%w: resultado desconocido", ErrValidation)
		}
		f.Outcome = o
	}
	y, m, d := today.Date()
	f.To = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	f.From = f.To.AddDate(0, 0, -6)
	var err error
	if q.To != "" {
		if f.To, err = time.Parse("2006-01-02", q.To); err != nil {
			return f, fmt.Errorf("%w: fecha final inválida", ErrValidation)
		}
		if q.From == "" {
			f.From = f.To.AddDate(0, 0, -6)
		}
	}
	if q.From != "" {
		if f.From, err = time.Parse("2006-01-02", q.From); err != nil {
			return f, fmt.Errorf("%w: fecha inicial inválida", ErrValidation)
		}
	}
	if f.To.Before(f.From) || f.To.Sub(f.From) > maxWebhookDeliveryRangeDays*24*time.Hour {
		return f, fmt.Errorf("%w: rango de fechas inválido", ErrValidation)
	}
	if q.Page != "" {
		p, err := positiveInt(q.Page, maxWebhookDeliveryPage)
		if err != nil {
			return f, fmt.Errorf("%w: página inválida", ErrValidation)
		}
		f.Page = p
	}
	return f, nil
}

// Window returns [from 00:00, to+1 00:00) in the business location.
func (f WebhookDeliveryFilter) Window(loc *time.Location) (time.Time, time.Time) {
	from := time.Date(f.From.Year(), f.From.Month(), f.From.Day(), 0, 0, 0, 0, loc)
	to := time.Date(f.To.Year(), f.To.Month(), f.To.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	return from, to
}

func positiveInt(s string, max int) (int, error) {
	if s == "" || len(s) > 19 {
		return 0, ErrValidation
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, ErrValidation
		}
		n = n*10 + int(r-'0')
		if n > max {
			return 0, ErrValidation
		}
	}
	if n < 1 {
		return 0, ErrValidation
	}
	return n, nil
}
