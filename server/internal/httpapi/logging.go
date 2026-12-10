package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"uuid"
)

const RequestIDHeader = "X-Request-Id"
const maxLogBody = 2048 // bytes que se registran del cuerpo (redactado); acota tokens

type reqIDKey struct{}

// traceInfo lo llena RequireAuth (downstream) y lo lee RequestLogger (al terminar),
// vía un puntero compartido en el contexto → sabemos QUIÉN hizo cada request.
type traceInfo struct {
	userID    int64
	role      string
	userName  string // para el aviso de un 500 (spec 070); no va a la bitácora
	companyID int64
}
type traceKey struct{}

func traceFrom(ctx context.Context) *traceInfo {
	if t, ok := ctx.Value(traceKey{}).(*traceInfo); ok {
		return t
	}
	return nil
}

// validRequestID es la forma de un id que se acepta del cliente (el front manda un UUID). Lo demás se
// reemplaza: el id viaja a la bitácora y al correo de aviso de un 500 (spec 070), y un texto libre
// ahí es un mensaje del atacante dentro de un correo legítimo.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// RequestID toma el X-Request-Id del front o genera uno, lo pone en la respuesta y
// en el contexto para trazar el request de inicio a fin.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get(RequestIDHeader))
		if !validRequestID.MatchString(id) {
			id = uuid.New().String()
		}
		w.Header().Set(RequestIDHeader, id)
		ctx := context.WithValue(r.Context(), reqIDKey{}, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(reqIDKey{}).(string); ok {
		return v
	}
	return ""
}

// webhookPathPrefix es la puerta pública de las plataformas de reparto.
const webhookPathPrefix = "/api/v1/webhooks/"

// RequestLogger registra cada request y su respuesta (método, ruta, estado, duración,
// request_id, y cuerpos redactados). Sirve en todos los ambientes.
func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		var reqBody []byte
		if r.Body != nil {
			reqBody, _ = io.ReadAll(io.LimitReader(r.Body, maxLogBody+1))
			r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(reqBody), r.Body))
		}

		// holder que RequireAuth rellenará con el usuario autenticado; si reportServerErrors ya lo
		// creó, es el mismo, para que el aviso de un 500 también sepa quién fue.
		ti := traceFrom(r.Context())
		if ti == nil {
			ti = &traceInfo{}
			r = r.WithContext(context.WithValue(r.Context(), traceKey{}, ti))
		}

		cw := &captureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(cw, r)

		attrs := []any{
			"request_id", requestIDFrom(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", cw.status,
			"dur_ms", time.Since(start).Milliseconds(),
			"ip", clientIP(r),
		}
		if ti.userID != 0 {
			attrs = append(attrs, "user_id", ti.userID, "role", ti.role)
		}
		// A09: los cuerpos traen PII (customerName, notas). En operación normal no se
		// registran; solo cuando el operador pidió verbosidad (debug) o hubo un 5xx que
		// hay que triagear. Los secretos siguen redactados por si aparecen aquí.
		//
		// Los avisos de plataformas NUNCA (spec 106): su cuerpo trae nombre y dirección del cliente, ya
		// queda completo en platform_webhook_deliveries, y un aviso que falla responde 5xx a propósito
		// para que la plataforma reintente — cada reintento lo habría escrito otra vez en el journal.
		if !strings.HasPrefix(r.URL.Path, webhookPathPrefix) &&
			(cw.status >= 500 || slog.Default().Enabled(r.Context(), slog.LevelDebug)) {
			attrs = append(attrs,
				"req_body", redactBody(r.Header.Get("Content-Type"), reqBody),
				"resp_body", redactBody(cw.Header().Get("Content-Type"), cw.body.Bytes()),
			)
		}
		slog.Info("http", attrs...)
	})
}

// clientIP es la IP que va a la bitácora y a los eventos de seguridad.
//
// Toma la ÚLTIMA entrada del X-Forwarded-For, igual que `rateKeyIP`, y por la misma razón: Caddy
// AGREGA el peer real al final, así que con un solo proxy de confianza esa es la única entrada que
// el cliente no puede falsear — lo que él mande queda a su izquierda. Con la primera,
// `curl -H 'X-Forwarded-For: 8.8.8.8'` dejaba cada intento fallido registrado con la IP que el
// atacante eligiera; el limitador nunca se pudo evadir por ahí, pero la bitácora sí mentía, y en un
// subdominio público es lo único que queda de un intento.
//
// ponytail: asume exactamente un proxy de confianza (Caddy), igual que rateKeyIP. Con un salto más
// hay que pasar a una lista de proxies confiables, y los dos lugares se mueven juntos.
func clientIP(r *http.Request) string {
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		last := xf
		if _, after, found := strings.CutLast(xf, ","); found {
			last = after
		}
		if ip := strings.TrimSpace(last); ip != "" {
			return ip
		}
	}
	return r.RemoteAddr
}

// captureWriter guarda el estado y hasta maxLogBody bytes del cuerpo de respuesta.
// Implementa Flusher para no romper SSE.
type captureWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
	wrote  bool
	stream bool
}

func (c *captureWriter) WriteHeader(code int) {
	c.status = code
	if strings.Contains(c.Header().Get("Content-Type"), "event-stream") {
		c.stream = true
	}
	c.wrote = true
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureWriter) Write(b []byte) (int, error) {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	if !c.stream && c.body.Len() < maxLogBody {
		c.body.Write(b[:min(len(b), maxLogBody-c.body.Len())])
	}
	return c.ResponseWriter.Write(b)
}

// Unwrap deja que Error() llegue al serverErrorWriter de afuera.
func (c *captureWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *captureWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// --- redacción de datos sensibles ---

// Claves redactadas (comparadas en minúsculas). Dos grupos: secretos (nunca deben verse) y
// PII de cliente (customerName, notes) — se enmascara también aquí para que no aparezca ni
// en los cuerpos que sí se registran (debug o 5xx de triage), no solo fuera de los logs Info.
var sensitiveKeys = map[string]bool{
	"password": true, "pin": true, "token": true, "accesstoken": true,
	"refreshtoken": true, "secret": true, "authorization": true, "jwt": true,
	"pin_hash": true, "password_hash": true,
	"customername": true, "notes": true,
}

func redactBody(contentType string, body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if strings.Contains(contentType, "event-stream") {
		return "[stream]"
	}
	if strings.Contains(contentType, "application/json") {
		var v any
		if json.Unmarshal(body, &v) == nil {
			redact(v)
			if b, err := json.Marshal(v); err == nil {
				return truncate(string(b))
			}
		}
	}
	// cuerpos no-JSON: no se registra el contenido crudo (puede traer binario/secretos)
	return fmt.Sprintf("[%d bytes]", len(body))
}

func redact(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if sensitiveKeys[strings.ToLower(k)] {
				t[k] = "***"
				continue
			}
			redact(val)
		}
	case []any:
		for _, item := range t {
			redact(item)
		}
	}
}

func truncate(s string) string {
	if len(s) > maxLogBody {
		return s[:maxLogBody] + "…(truncado)"
	}
	return s
}
