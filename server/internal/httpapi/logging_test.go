package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedactBody(t *testing.T) {
	// Secretos redactados incluso anidados y dentro de arreglos; lo no sensible permanece.
	in := []byte(`{"username":"kate","password":"hunter2","nested":{"token":"abc"},"list":[{"pin":"1234"}]}`)
	out := redactBody("application/json", in)
	for _, secret := range []string{"hunter2", "abc", "1234"} {
		if strings.Contains(out, secret) {
			t.Fatalf("secreto %q no redactado: %s", secret, out)
		}
	}
	if !strings.Contains(out, "kate") {
		t.Fatalf("dato no sensible debería permanecer: %s", out)
	}

	// PII de cliente redactada aun en los cuerpos que sí se registran (debug/5xx).
	pii := redactBody("application/json", []byte(`{"customerName":"Ana Pérez","notes":"alérgica, tel 5551234"}`))
	if strings.Contains(pii, "Ana") || strings.Contains(pii, "5551234") {
		t.Fatalf("PII (customerName/notes) no redactada: %s", pii)
	}

	if got := redactBody("text/plain", []byte("hola")); got != "[4 bytes]" {
		t.Fatalf("no-JSON debe reportar bytes, got %q", got)
	}
	if got := redactBody("text/event-stream", []byte("data: x")); got != "[stream]" {
		t.Fatalf("SSE debe ser [stream], got %q", got)
	}
	if got := redactBody("application/json", nil); got != "" {
		t.Fatalf("cuerpo vacío → \"\", got %q", got)
	}
}

func TestTruncate(t *testing.T) {
	long := strings.Repeat("a", maxLogBody+100)
	got := truncate(long)
	if !strings.HasSuffix(got, "…(truncado)") {
		t.Fatalf("debe marcar el truncado")
	}
	if len(got) >= len(long) {
		t.Fatalf("truncado debe acortar (%d ≥ %d)", len(got), len(long))
	}
}

// A09: los cuerpos traen PII (customerName, notas). En operación normal (Info + 2xx) no
// deben registrarse; sí en debug o ante un 5xx (triage).
func TestRequestLogger_OmitsBodiesUnlessDebugOrError(t *testing.T) {
	logLine := func(level slog.Level, status int) map[string]any {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level})))
		defer slog.SetDefault(prev)

		h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"customerName":"Ana"}`))
		}))
		req := httptest.NewRequest(http.MethodPost, "/orders",
			strings.NewReader(`{"customerName":"Ana","notes":"sin azúcar"}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(httptest.NewRecorder(), req)

		var m map[string]any
		for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
			if len(line) > 0 {
				_ = json.Unmarshal(line, &m)
			}
		}
		return m
	}

	if m := logLine(slog.LevelInfo, http.StatusOK); m["req_body"] != nil || m["resp_body"] != nil {
		t.Fatalf("Info/200 no debe volcar cuerpos (PII), got %v", m)
	}
	if m := logLine(slog.LevelInfo, http.StatusInternalServerError); m["req_body"] == nil {
		t.Fatal("Info/500 debe incluir req_body para triage")
	}
	if m := logLine(slog.LevelDebug, http.StatusOK); m["req_body"] == nil {
		t.Fatal("Debug/200 debe incluir cuerpos")
	}
}

// UN AVISO DE PLATAFORMA QUE FALLA NO ESCRIBE SU CUERPO EN EL JOURNAL (spec 106). Responde 5xx a
// propósito, para que la plataforma reintente, y la regla general de «5xx vuelca el cuerpo» metía el
// nombre y la dirección del cliente de DiDi en la bitácora una vez por reintento.
func TestRequestLoggerNeverLogsWebhookBodies(t *testing.T) {
	for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level})))
		h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusBadGateway)
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi",
			strings.NewReader(`{"receive_address":{"first_name":"Ana"}}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(httptest.NewRecorder(), req)
		slog.SetDefault(prev)
		if strings.Contains(buf.String(), "Ana") {
			t.Fatalf("nivel %v: el cuerpo de un aviso de plataforma salió al log: %s", level, buf.String())
		}
	}
}
