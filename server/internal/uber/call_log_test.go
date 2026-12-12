package uber

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Un rechazo de Uber dejaba solo «422 PLATFORM_CREDENTIALS_REJECTED» y nada de lo que respondió:
// sin su code/message no hay forma de diagnosticar (app-dev, 2026-12-11).
func TestCallLogsUberErrorWithoutSecrets(t *testing.T) {
	const tok = "secreto-del-token"
	long := strings.Repeat("x", 500)
	for _, c := range []struct {
		name, body string
		status     int
		want       []string
		notWant    []string
	}{
		{"403 con code y message", `{"code":"forbidden_x","message":"sin permiso"}`, 403,
			[]string{"platform_call_failed", "status=403", "forbidden_x", "sin permiso", "method=GET"}, nil},
		{"500 sin cuerpo JSON", `<html>boom</html>`, 500, []string{"status=500"}, []string{"boom"}},
		{"message acotado", `{"code":"c","message":"` + long + `"}`, 400, []string{"status=400"}, []string{long}},
		{"404 no es falla", `{"code":"nf"}`, 404, nil, []string{"platform_call_failed"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			_, _ = clienteContra(t, srv).call(context.Background(), http.MethodGet, srv.URL+"/v1/eats/stores", tok, nil)
			out := buf.String()
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("el log no trae %q: %s", w, out)
				}
			}
			for _, w := range append(c.notWant, tok) {
				if strings.Contains(out, w) {
					t.Errorf("el log no debía traer %q: %s", w, out)
				}
			}
		})
	}
}

func TestTokenRejectionLogsErrorCodeOnly(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"texto-de-tercero"}`))
	}))
	defer srv.Close()
	_ = clienteContra(t, srv).Verify(context.Background())
	out := buf.String()
	if !strings.Contains(out, "invalid_client") || !strings.Contains(out, "status=401") || strings.Contains(out, "texto-de-tercero") {
		t.Errorf("log inesperado: %s", out)
	}
}
