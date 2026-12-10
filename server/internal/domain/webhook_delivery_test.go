package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// El defecto del 2026-12-09: api-dev (sandbox) recibió un aviso FIRMADO cuyo X-Environment no
// decía «sandbox», lo rechazó con 400 y Uber, que no reintenta un 4xx, perdió el pedido.
func TestClassifyEnvironment(t *testing.T) {
	casos := []struct {
		own, received string
		want          EnvDecision
	}{
		{"sandbox", "", EnvMatch},
		{"sandbox", "   ", EnvMatch},
		{"sandbox", "sandbox", EnvMatch},
		{"sandbox", "Sandbox", EnvMatch},
		{"sandbox", " sandbox\t", EnvMatch},
		// Lo que perdió el pedido: en pruebas, un valor distinto NO se rechaza.
		{"sandbox", "production", EnvUnknown},
		{"sandbox", "Sandbox-v2", EnvUnknown},
		{"sandbox", "ѕandbox", EnvUnknown}, // s cirílica: no es «sandbox», pero el aviso ya validó su firma
		{"production", "", EnvMatch},
		{"production", "PRODUCTION", EnvMatch},
		// Producción nunca acepta un aviso que se declara de sandbox.
		{"production", "sandbox", EnvRejected},
		{"production", "  SANDBOX ", EnvRejected},
		{"production", "test", EnvUnknown},
		// Integración apagada: nunca se llega aquí (la puerta responde 404), y si se llegara, cerrado.
		{"", "sandbox", EnvRejected},
		{"", "", EnvMatch},
	}
	for _, c := range casos {
		if got := ClassifyEnvironment(c.own, c.received); got != c.want {
			t.Errorf("ClassifyEnvironment(%q, %q) = %v, se esperaba %v", c.own, c.received, got, c.want)
		}
	}
}

// Un \0 en un identificador hacía fallar el insert (Postgres rechaza NUL en text, 22021) y el aviso
// no dejaba renglón: la sonda perfecta para no quedar registrada.
func TestCleanText(t *testing.T) {
	casos := []struct {
		name, in string
		max      int
		want     string
	}{
		{"normal", "application/json", 256, "application/json"},
		{"NUL", "a\x00b", 10, "a\uFFFDb"},
		{"UTF-8 inválido", "a\xffb", 10, "a\uFFFDb"},
		{"salto de línea", "a\r\nb", 10, "a\uFFFD\uFFFDb"},
		{"invierte el texto", "abc\u202Edef", 10, "abc\uFFFDdef"},
		{"espacio de ancho cero", "a\u200Bb", 10, "a\uFFFDb"},
		{"recorte por runas", "ñandú-ñandú", 5, "ñandú"},
		{"vacío", "", 5, ""},
	}
	for _, c := range casos {
		if got := CleanText(c.in, c.max); got != c.want {
			t.Errorf("%s: CleanText(%q, %d) = %q, se esperaba %q", c.name, c.in, c.max, got, c.want)
		}
	}
}

func TestWebhookOutcomesAndReasonsAreStable(t *testing.T) {
	if len(AllWebhookReasons()) != 6 || len(AllWebhookOutcomes()) != 4 {
		t.Fatalf("cambió la lista de razones o resultados: actualiza el check de la migración y sus pruebas")
	}
	for _, r := range AllWebhookReasons() {
		if strings.ToLower(string(r)) != string(r) {
			t.Errorf("razón %q: se guarda como dato, va en minúsculas", r)
		}
	}
}

// SOLO AVISA LO QUE EXIGE FIRMA VÁLIDA (spec 106, D7). Un rechazo sin autenticar lo fabrica
// cualquiera: con dos peticiones cada 15 minutos por llave saldrían cientos de correos al día por la
// misma cuenta que manda los restablecimientos de contraseña.
func TestWebhookAlertWanted(t *testing.T) {
	for _, r := range AllWebhookReasons() {
		want := r == ReasonWrongEnvironment
		if got := WebhookAlertWanted(r, false); got != want {
			t.Errorf("WebhookAlertWanted(%s) = %v, se esperaba %v", r, got, want)
		}
	}
	if !WebhookAlertWanted("", true) {
		t.Error("un aviso procesado con ambiente desconocido no avisa: no sabríamos el valor real")
	}
	if WebhookAlertWanted("", false) {
		t.Error("un aviso aceptado normal manda correo")
	}
}

func TestWebhookAlertCarriesNoCustomerDataAndGroupsByPlatformAndReason(t *testing.T) {
	in := WebhookAlertInput{
		Platform: "Uber Eats", Reason: ReasonWrongEnvironment, CompanyID: 2, StoreID: "tienda-1",
		EnvironmentHeader: "Sandbox\r\nBcc: x@y \u202Etoken=abc123secretXYZ",
	}
	a := WebhookAlert(in)
	if a.Title == "" || a.Method != "POST" || a.Route != "/api/v1/webhooks/{plataforma}" || a.CompanyID != 2 {
		t.Fatalf("alerta mal armada: %+v", a)
	}
	if a.Kind != "webhook:uber-eats:wrong_environment" {
		t.Fatalf("Kind = %q: solo valores de lista cerrada, nunca texto del cliente", a.Kind)
	}
	if strings.ContainsAny(a.Message, "\r\n\u202E") || strings.Contains(a.Message, "abc123secretXYZ") {
		t.Fatalf("el valor del encabezado llegó sin sanear al correo: %q", a.Message)
	}
	if !strings.Contains(a.Message, "tienda-1") || !strings.Contains(a.Message, "Sandbox") {
		t.Fatalf("el correo no dice la tienda ni el ambiente recibido: %q", a.Message)
	}
	b := WebhookAlert(WebhookAlertInput{Platform: "Uber Eats", Reason: ReasonWrongEnvironment, EnvironmentHeader: "otro"})
	if AlertKey(a) != AlertKey(b) {
		t.Fatal("dos rechazos por ambiente de la misma plataforma no se agrupan")
	}
	u := WebhookAlert(WebhookAlertInput{Platform: "Didi", EnvironmentUnknown: true})
	if u.Kind != "webhook:didi:unknown_environment" || u.Title == a.Title {
		t.Fatalf("ambiente desconocido: Kind %q, título %q", u.Kind, u.Title)
	}
	if c := AlertEmail(a, AlertSummary{}); !strings.Contains(c.Subject, a.Title) || strings.Contains(c.What, "500") {
		t.Fatalf("el correo de un aviso dice que fue un 500: %+v", c)
	}
}

// UN FILTRO PRESENTE Y MAL ESCRITO SE RECHAZA, nunca cae a un valor por omisión (constitución V).
func TestParseWebhookDeliveryFilter(t *testing.T) {
	hoy := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	f, err := ParseWebhookDeliveryFilter(WebhookDeliveryQuery{}, hoy)
	if err != nil || f.From.Format("2006-01-02") != "2026-12-03" || f.To.Format("2006-01-02") != "2026-12-09" || f.Page != 1 {
		t.Fatalf("sin parámetros: los últimos 7 días, página 1; got %+v %v", f, err)
	}
	f, err = ParseWebhookDeliveryFilter(WebhookDeliveryQuery{Platform: "didi", Company: "none", Outcome: "rejected", From: "2026-12-01", To: "2026-12-02", Page: "3"}, hoy)
	if err != nil || f.Platform != DiDiPlatformName || !f.NoCompany || f.Outcome != OutcomeRejected || f.Page != 3 {
		t.Fatalf("filtro completo: %+v %v", f, err)
	}
	f, err = ParseWebhookDeliveryFilter(WebhookDeliveryQuery{Platform: "uber-eats", Company: "2", Branch: "5"}, hoy)
	if err != nil || f.Platform != "Uber Eats" || f.CompanyID != 2 || f.BranchID != 5 {
		t.Fatalf("empresa y sucursal: %+v %v", f, err)
	}
	malos := map[string]WebhookDeliveryQuery{
		"plataforma desconocida": {Platform: "rappi"},
		"empresa no numérica":    {Company: "dos"},
		"empresa cero":           {Company: "0"},
		"sucursal sin empresa":   {Branch: "5"},
		"sucursal con none":      {Company: "none", Branch: "5"},
		"resultado desconocido":  {Outcome: "maybe"},
		"fecha mal escrita":      {From: "2026-13-01"},
		"hasta antes de desde":   {From: "2026-12-05", To: "2026-12-01"},
		"rango de más de un año": {From: "2025-01-01", To: "2026-12-09"},
		"página cero":            {Page: "0"},
		"página absurda":         {Page: "1000000"},
	}
	for nombre, q := range malos {
		if _, err := ParseWebhookDeliveryFilter(q, hoy); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: se esperaba ErrValidation, got %v", nombre, err)
		}
	}
}

func TestWebhookDeliveryFilterWindowUsesTheBusinessDay(t *testing.T) {
	loc := LoadBusinessLocation(DefaultTimezone)
	f, _ := ParseWebhookDeliveryFilter(WebhookDeliveryQuery{From: "2026-12-09", To: "2026-12-09"}, time.Now())
	from, to := f.Window(loc)
	if from.In(loc).Format("2006-01-02 15:04") != "2026-12-09 00:00" || to.Sub(from) != 24*time.Hour {
		t.Fatalf("ventana = %v → %v", from.In(loc), to.In(loc))
	}
}

func TestValidExternalStoreID(t *testing.T) {
	for _, ok := range []string{"tienda-1", "a1f3c9e0-77b2-4c1e-9d0a-1b2c3d4e5f60", "88213"} {
		if !ValidExternalStoreID(ok) {
			t.Errorf("%q debería ser válido", ok)
		}
	}
	for _, bad := range []string{"", "a\x00b", "a\xffb", "a\nb", "a\u202Eb", strings.Repeat("x", 129)} {
		if ValidExternalStoreID(bad) {
			t.Errorf("%q no debería ser válido: llegaría a Postgres y el error saldría como «no se pudo procesar»", bad)
		}
	}
}
