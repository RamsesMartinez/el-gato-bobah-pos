//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// deliveryRow es un renglón de platform_webhook_deliveries leído como owner.
type deliveryRow struct {
	outcome, platform                               string
	reason, eventType, storeID, branchName, failure *string
	envHeader, contentType, userAgent               *string
	company, branch, connection                     *int64
	status                                          int
	hasSig, envUnknown, truncated, omitted          bool
	bodyBytes                                       int
	body                                            []byte
	all                                             string
}

func deliveries(t *testing.T, st *store.Store) []deliveryRow {
	t.Helper()
	rows, err := st.Pool.Query(context.Background(), `
		select outcome, platform, reason, event_type, external_store_id, branch_name, failure_kind,
		       environment_header, content_type, user_agent, company_id, branch_id, connection_id,
		       status_code, has_signature, environment_unknown, body_truncated, body_omitted,
		       body_bytes, body, d::text
		  from platform_webhook_deliveries d order by id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []deliveryRow
	for rows.Next() {
		var r deliveryRow
		if err := rows.Scan(&r.outcome, &r.platform, &r.reason, &r.eventType, &r.storeID, &r.branchName, &r.failure,
			&r.envHeader, &r.contentType, &r.userAgent, &r.company, &r.branch, &r.connection,
			&r.status, &r.hasSig, &r.envUnknown, &r.truncated, &r.omitted, &r.bodyBytes, &r.body, &r.all); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func lastDelivery(t *testing.T, st *store.Store) deliveryRow {
	t.Helper()
	all := deliveries(t, st)
	if len(all) == 0 {
		t.Fatal("el aviso no dejó renglón en el registro")
	}
	return all[len(all)-1]
}

// syncBuffer junta la salida de slog de todos los goroutines de la prueba.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TODO AVISO QUE LLEGA QUEDA GUARDADO, con su resultado, su razón y lo que se pudo resolver (spec
// 106, FR-005), Y NADA DE SU CUERPO NI DE SU FIRMA LLEGA AL LOG (FR-009, decisión del dueño).
//
// No es paralela a propósito: captura el log global, y las pruebas paralelas no corren mientras una
// secuencial no termina.
func TestEveryWebhookIsRecorded(t *testing.T) {
	logs := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	owner := newTestStore(t)
	appSt := appRoleStore(t)
	const llave = "llave-del-registro-de-avisos"
	empresa := makeCompany(t, owner, "avisos-registro")
	conexion := tiendaConLlave(t, owner, empresa, "tienda-registro", llave)
	td := connectDiDi(t, owner, empresa, didiSecret)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	audit := app.NewWebhookAuditService(appSt, nil)

	router := func(cfg config.Config, svc *app.PedidosDePlataformaService) http.Handler {
		h := httpapi.NewHandlers(httpapi.Deps{Cfg: cfg, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc, WebhookAudit: audit})
		return httpapi.Router(config.Config{}, jm, h, owner)
	}
	svc := app.NewPedidosDePlataformaService(appSt, fixedClients{deciders: map[string]app.DecisorDePedidos{
		"Uber Eats": &decisorFalso{detalle: []byte(detalleDeUnPedido)}, domain.DiDiPlatformName: &decisorFalso{},
	}}, signingKeyCipher, "sandbox", clock)
	svc.SetAutoAcceptSchedule([]time.Duration{0})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = svc.WaitAutoAccepts(ctx)
	})
	sandbox := router(config.Config{UberEatsEnv: "sandbox", DiDiEnv: "sandbox"}, svc)
	pegar := func(r http.Handler, ruta string, cuerpo []byte, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, ruta, bytes.NewReader(cuerpo))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Uber-Webhooks/prueba")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	uber := func(r http.Handler, cuerpo []byte, firma, amb string) *httptest.ResponseRecorder {
		return pegar(r, "/api/v1/webhooks/uber-eats", cuerpo, map[string]string{"X-Uber-Signature": firma, "X-Environment": amb})
	}
	var firmas []string

	t.Run("aceptado, con empresa, sucursal, conexión y cuerpo completo", func(t *testing.T) {
		cuerpo := avisoDePedido("evt-reg-1", "tienda-registro")
		firma := domain.FirmarParaPrueba(cuerpo, llave)
		firmas = append(firmas, firma)
		if w := uber(sandbox, cuerpo, firma, "sandbox"); w.Code != http.StatusOK {
			t.Fatalf("code = %d", w.Code)
		}
		r := lastDelivery(t, owner)
		if r.outcome != "accepted" || r.reason != nil || r.status != 200 || r.company == nil || *r.company != empresa ||
			r.connection == nil || *r.connection != conexion || r.branch == nil || r.branchName == nil ||
			r.storeID == nil || *r.storeID != "tienda-registro" || !r.hasSig || !bytes.Equal(r.body, cuerpo) ||
			r.envHeader == nil || *r.envHeader != "sandbox" || r.userAgent == nil || r.contentType == nil {
			t.Fatalf("renglón del aceptado incompleto: %+v", r)
		}
	})

	t.Run("un aviso auténtico grande se guarda completo", func(t *testing.T) {
		var m map[string]any
		_ = json.Unmarshal(avisoDePedido("evt-reg-grande", "tienda-registro"), &m)
		m["relleno"] = strings.Repeat("r", 20<<10)
		cuerpo, _ := json.Marshal(m)
		if w := uber(sandbox, cuerpo, domain.FirmarParaPrueba(cuerpo, llave), ""); w.Code != http.StatusOK {
			t.Fatalf("code = %d", w.Code)
		}
		if r := lastDelivery(t, owner); !bytes.Equal(r.body, cuerpo) || r.truncated {
			t.Fatalf("el cuerpo auténtico de %d bytes se guardó con %d (recortado=%v)", len(cuerpo), len(r.body), r.truncated)
		}
	})

	t.Run("repetido", func(t *testing.T) {
		cuerpo := avisoDePedido("evt-reg-1", "tienda-registro")
		uber(sandbox, cuerpo, domain.FirmarParaPrueba(cuerpo, llave), "sandbox")
		if r := lastDelivery(t, owner); r.outcome != "duplicate" || r.company == nil {
			t.Fatalf("el reintento de un aviso procesado no quedó como repetido: %+v", r)
		}
	})

	t.Run("firma inválida: sin empresa, cuerpo recortado y sin la firma", func(t *testing.T) {
		cuerpo := append([]byte(`{"event_id":"x","meta":{"user_id":"tienda-registro"},"relleno":"`), bytes.Repeat([]byte("a"), 20<<10)...)
		cuerpo = append(cuerpo, '"', '}')
		const firma = "f1f2f3f4f5f6f7f8f9fafbfcfdfeff00112233445566778899aabbccddeeff00"
		firmas = append(firmas, firma)
		if w := uber(sandbox, cuerpo, firma, "Sandbox-Raro"); w.Code != http.StatusUnauthorized {
			t.Fatalf("code = %d", w.Code)
		}
		r := lastDelivery(t, owner)
		if r.outcome != "rejected" || r.reason == nil || *r.reason != "unauthenticated" || r.company != nil ||
			len(r.body) != domain.MaxUnauthenticatedBody || !r.truncated || r.bodyBytes != len(cuerpo) ||
			r.envHeader == nil || *r.envHeader != "Sandbox-Raro" {
			t.Fatalf("renglón del no autenticado: outcome=%s reason=%v company=%v body=%d truncated=%v bytes=%d",
				r.outcome, r.reason, r.company, len(r.body), r.truncated, r.bodyBytes)
		}
	})

	t.Run("otro ambiente: rechazado con empresa", func(t *testing.T) {
		prod := router(config.Config{UberEatsEnv: "production"}, app.NewPedidosDePlataformaService(appSt,
			fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleDeUnPedido)}}},
			signingKeyCipher, "production", clock))
		cuerpo := avisoDePedido("evt-reg-amb", "tienda-registro")
		if w := uber(prod, cuerpo, domain.FirmarParaPrueba(cuerpo, llave), "sandbox"); w.Code != http.StatusBadRequest {
			t.Fatalf("code = %d", w.Code)
		}
		if r := lastDelivery(t, owner); r.reason == nil || *r.reason != "wrong_environment" || r.company == nil || *r.company != empresa {
			t.Fatalf("renglón de otro ambiente: %+v", r)
		}
	})

	t.Run("demasiado grande", func(t *testing.T) {
		gordo := bytes.Repeat([]byte("x"), 100<<10)
		if w := uber(sandbox, gordo, "00", ""); w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("code = %d", w.Code)
		}
		if r := lastDelivery(t, owner); r.reason == nil || *r.reason != "too_large" || !r.truncated || len(r.body) > domain.MaxUnauthenticatedBody {
			t.Fatalf("renglón del demasiado grande: reason=%v truncated=%v body=%d", r.reason, r.truncated, len(r.body))
		}
	})

	t.Run("no es JSON", func(t *testing.T) {
		uber(sandbox, []byte("no es json"), "00", "")
		if r := lastDelivery(t, owner); r.reason == nil || *r.reason != "invalid" {
			t.Fatalf("renglón del cuerpo inválido: %+v", r)
		}
	})

	t.Run("fallido, con su clase", func(t *testing.T) {
		roto := router(config.Config{UberEatsEnv: "sandbox"}, app.NewPedidosDePlataformaService(appSt,
			fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{falla: errors.New("caída")}}},
			signingKeyCipher, "sandbox", clock))
		cuerpo := avisoDePedido("evt-reg-roto", "tienda-registro")
		if w := uber(roto, cuerpo, domain.FirmarParaPrueba(cuerpo, llave), "sandbox"); w.Code < 500 {
			t.Fatalf("code = %d", w.Code)
		}
		if r := lastDelivery(t, owner); r.outcome != "failed" || r.failure == nil || r.company == nil {
			t.Fatalf("renglón del fallido: %+v", r)
		}
	})

	t.Run("DiDi apagado: sin cuerpo", func(t *testing.T) {
		off := router(config.Config{UberEatsEnv: "sandbox"}, didiService(appSt, &decisorFalso{}))
		pegar(off, "/api/v1/webhooks/didi", []byte(`{"x":1}`), nil)
		if r := lastDelivery(t, owner); r.reason == nil || *r.reason != "platform_disabled" || r.body != nil || r.platform != domain.DiDiPlatformName {
			t.Fatalf("renglón de DiDi apagado: %+v", r)
		}
	})

	t.Run("DiDi aceptado: cuerpo completo, con el cliente", func(t *testing.T) {
		cuerpo := didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`)
		firma := domain.SignDiDiForTest(cuerpo, didiSecret)
		firmas = append(firmas, firma)
		if w := pegar(sandbox, "/api/v1/webhooks/didi", cuerpo, map[string]string{"didi-header-sign": firma}); w.Code != http.StatusOK {
			t.Fatalf("code = %d %s", w.Code, w.Body.String())
		}
		if r := lastDelivery(t, owner); r.outcome != "accepted" || !bytes.Equal(r.body, cuerpo) || r.company == nil {
			t.Fatalf("renglón de DiDi aceptado: outcome=%s company=%v", r.outcome, r.company)
		}
	})

	// UN NUL EN LA TIENDA NO ES UN «FALLO AL PROCESAR» (revisión de código de la 106): Postgres
	// rechazaba el parámetro, el aviso salía como 502 «processing», contaba como auténtico y se
	// guardaba con 64 KB de cuerpo y sin tope. Es un cuerpo inválido, y no autenticado.
	t.Run("un NUL en la tienda es un cuerpo inválido, con tope", func(t *testing.T) {
		cuerpo := append([]byte(`{"event_id":"x","meta":{"user_id":"a\u0000b"},"pad":"`), bytes.Repeat([]byte("A"), 60<<10)...)
		cuerpo = append(cuerpo, '"', '}')
		if w := uber(sandbox, cuerpo, "00", ""); w.Code != http.StatusBadRequest {
			t.Fatalf("code = %d, se esperaba 400", w.Code)
		}
		r := lastDelivery(t, owner)
		if r.reason == nil || *r.reason != "invalid" || len(r.body) > domain.MaxUnauthenticatedBody ||
			r.storeID == nil || strings.ContainsRune(*r.storeID, 0) {
			t.Fatalf("aviso con NUL: reason=%v body=%d tienda=%v", r.reason, len(r.body), r.storeID)
		}
	})

	t.Run("si el registro falla, la respuesta no cambia", func(t *testing.T) {
		ctx := context.Background()
		if _, err := owner.Pool.Exec(ctx, `alter table platform_webhook_deliveries rename to pwd_apartada`); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := owner.Pool.Exec(ctx, `alter table pwd_apartada rename to platform_webhook_deliveries`); err != nil {
				t.Fatal(err)
			}
		}()
		cuerpo := avisoDePedido("evt-reg-sin-tabla", "tienda-registro")
		if w := uber(sandbox, cuerpo, domain.FirmarParaPrueba(cuerpo, llave), "sandbox"); w.Code != http.StatusOK {
			t.Fatalf("un fallo del registro cambió la respuesta a la plataforma: %d", w.Code)
		}
		if !strings.Contains(logs.String(), "webhook_audit_failed") {
			t.Fatal("el fallo del registro no quedó en el log")
		}
	})

	t.Run("nada del cuerpo ni de la firma en el log", func(t *testing.T) {
		out := logs.String()
		for _, prohibido := range append(firmas, "Ana", "resource_href", "Platillo sin pareja", llave, didiSecret) {
			if strings.Contains(out, prohibido) {
				i := strings.Index(out, prohibido)
				t.Fatalf("el log contiene %q: el cuerpo, la firma o la llave de un aviso salió al journal: …%s…", prohibido, out[max(0, i-200):min(len(out), i+80)])
			}
		}
		for _, r := range deliveries(t, owner) {
			for _, f := range firmas {
				if strings.Contains(r.all, f) {
					t.Fatalf("la firma %q quedó guardada en el registro", f)
				}
			}
		}
	})
}

// LA PLATAFORMA NO ESPERA AL REGISTRO (spec 106, FR-008). Con la tabla bloqueada, la inserción se
// queda esperando hasta su plazo; la respuesta tiene que haber salido antes. DiDi corta a los 6 s.
func TestTheWebhookAnswerDoesNotWaitForTheAudit(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	appSt := appRoleStore(t)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{Cfg: uberSandboxConfig, JWT: jm, Broker: realtime.NewBroker(),
		PedidosPlataforma: servicioDePedidos(appSt), WebhookAudit: app.NewWebhookAuditService(appSt, nil)})
	srv := httptest.NewServer(httpapi.Router(config.Config{}, jm, h, owner))
	defer srv.Close()

	ctx := context.Background()
	tx, err := owner.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `lock table platform_webhook_deliveries in access exclusive mode`); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	resp, err := http.Post(srv.URL+"/api/v1/webhooks/uber-eats", "application/json", strings.NewReader(`{"event_id":"x","meta":{"user_id":"t"}}`))
	if err != nil {
		t.Fatal(err)
	}
	// La respuesta COMPLETA, no solo los encabezados: la plataforma da el aviso por contestado
	// cuando termina de leer el cuerpo.
	_, _ = io.ReadAll(resp.Body)
	completa := time.Since(start)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("code = %d", resp.StatusCode)
	}
	if completa > time.Second {
		t.Fatalf("la respuesta completa tardó %v: esperó a la inserción del registro", completa)
	}
}
