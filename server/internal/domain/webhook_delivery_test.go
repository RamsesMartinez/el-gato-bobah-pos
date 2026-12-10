package domain

import (
	"strings"
	"testing"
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

func TestWebhookReasonAuthenticated(t *testing.T) {
	for _, r := range AllWebhookReasons() {
		want := r == ReasonWrongEnvironment || r == ReasonProcessing
		if got := r.Authenticated(); got != want {
			t.Errorf("%s.Authenticated() = %v, se esperaba %v: lo no autenticado lo fabrica cualquiera y va con topes", r, got, want)
		}
	}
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
