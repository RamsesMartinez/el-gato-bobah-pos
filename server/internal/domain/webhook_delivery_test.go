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
