//go:build integration

package integration

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/alerts"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
)

// EL CORREO SALE SOLO POR LO AUTÉNTICO (spec 106, US4): cien firmas inválidas no mandan nada; un
// aviso firmado de otro ambiente manda uno, sin el cuerpo.
func TestOnlyAuthenticatedRejectionsSendEmail(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	appSt := appRoleStore(t)
	const llave = "llave-del-correo-de-avisos"
	empresa := makeCompany(t, owner, "avisos-correo")
	tiendaConLlave(t, owner, empresa, "tienda-correo", llave)

	var mu sync.Mutex
	var sent []mailtpl.Message
	n := alerts.New(alerts.Options{To: "dev@example.com", Window: time.Hour, Send: func(_ string, m mailtpl.Message) error {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, m)
		return nil
	}})
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	prod := app.NewPedidosDePlataformaService(appSt,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleDeUnPedido)}}},
		signingKeyCipher, "production", clock)
	h := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{UberEatsEnv: "production"}, JWT: jm, Broker: realtime.NewBroker(),
		PedidosPlataforma: prod, Alerts: n, WebhookAudit: app.NewWebhookAuditService(appSt, nil)})
	r := httpapi.Router(config.Config{}, jm, h, owner)
	pegar := func(cuerpo []byte, firma, amb string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/uber-eats", bytes.NewReader(cuerpo))
		req.Header.Set("X-Uber-Signature", firma)
		req.Header.Set("X-Environment", amb)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	for range 100 {
		pegar(avisoDePedido("evt-falso", "tienda-correo"), "00ff", "sandbox")
	}
	cuerpo := avisoDePedido("evt-otro-ambiente", "tienda-correo")
	if code := pegar(cuerpo, domain.FirmarParaPrueba(cuerpo, llave), "sandbox"); code != http.StatusBadRequest {
		t.Fatalf("code = %d", code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := n.Close(ctx); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("salieron %d correos; se esperaba 1 (el rechazo auténtico) y ninguno por las firmas inválidas", len(sent))
	}
	text := sent[0].Subject() + sent[0].Text()
	if !strings.Contains(text, "Aviso de plataforma rechazado") || !strings.Contains(text, "tienda-correo") {
		t.Fatalf("el correo no dice qué pasó: %s", text)
	}
	if strings.Contains(text, "resource_href") || strings.Contains(text, "evt-otro-ambiente") {
		t.Fatalf("el correo trae el cuerpo del aviso: %s", text)
	}
}
