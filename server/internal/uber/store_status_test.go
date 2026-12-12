package uber

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// tiendaDePrueba responde como la Store API con los cuerpos de ejemplo de la documentación de Uber
// (2026-12-10) y registra lo que recibió.
type tiendaDePrueba struct {
	statusCode, detailsCode, writeCode int
	statusBody, writeBody              string
	got                                []string // "MÉTODO ruta cuerpo"
}

func (f *tiendaDePrueba) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.got = append(f.got, r.Method+" "+r.URL.Path+" "+string(b))
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/status"):
			w.WriteHeader(or(f.statusCode, 200))
			_, _ = w.Write([]byte(f.statusBody))
		case r.Method == http.MethodGet:
			w.WriteHeader(or(f.detailsCode, 200))
			// La forma MEDIDA en el sandbox (2026-12-11): el detalle viene dentro de `store`, no plano como
			// el ejemplo de la referencia.
			_, _ = w.Write([]byte(`{"store":{"id":"s1","name":"My Store Name","orderability":{"status":"ONLINE"},"prep_times":{"default_value":900,"delay":{"status":{"type":"NORMAL"},"allowed":true}}}}`))
		default:
			w.WriteHeader(or(f.writeCode, 200))
			_, _ = w.Write([]byte(f.writeBody))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func or(v, d int) int {
	if v == 0 {
		return d
	}
	return v
}

func TestStoreStatusReadsStatusAndPrepTime(t *testing.T) {
	f := &tiendaDePrueba{statusBody: `{"status":"OFFLINE","is_offline_until":"2023-06-21T17:08:30+00:00","offline_reason":"PAUSED_BY_API_INTEGRATION","offline_reason_metadata":"UNKNOWN"}`}
	c := clienteContra(t, f.server(t))

	got, err := c.StoreStatus(context.Background(), "bd1ed236-ee79")
	if err != nil {
		t.Fatalf("StoreStatus: %v", err)
	}
	want := time.Date(2023, 6, 21, 17, 8, 30, 0, time.UTC)
	if got.Status != "OFFLINE" || got.OfflineReason != "PAUSED_BY_API_INTEGRATION" || got.OfflineReasonMetadata != "UNKNOWN" ||
		got.OfflineUntil == nil || !got.OfflineUntil.Equal(want) || got.PrepSeconds == nil || *got.PrepSeconds != 900 {
		t.Fatalf("lectura = %+v", got)
	}
	if strings.Join(f.got, "|") != "GET /v1/delivery/store/bd1ed236-ee79/status |GET /v1/delivery/store/bd1ed236-ee79 " {
		t.Fatalf("pidió %q", f.got)
	}
}

// Sin el tiempo de preparación el estado sigue sirviendo: es lo que quien opera necesita en hora
// pico, y que falle la segunda lectura no debe esconderlo.
func TestStoreStatusSurvivesWithoutDetails(t *testing.T) {
	f := &tiendaDePrueba{statusBody: `{"status":"ONLINE"}`, detailsCode: 500}
	got, err := clienteContra(t, f.server(t)).StoreStatus(context.Background(), "s1")
	if err != nil || got.Status != "ONLINE" || got.PrepSeconds != nil {
		t.Fatalf("= %+v, %v", got, err)
	}
}

func TestStoreStatusErrors(t *testing.T) {
	for _, c := range []struct {
		code int
		want error
	}{
		{401, ErrAuth}, {403, ErrAuth}, {500, ErrUnavailable}, {503, ErrUnavailable}, {404, ErrRespuesta}, {429, ErrUnavailable},
	} {
		f := &tiendaDePrueba{statusCode: c.code, statusBody: `{"message":"texto de uber con datos"}`}
		_, err := clienteContra(t, f.server(t)).StoreStatus(context.Background(), "s1")
		if !errors.Is(err, c.want) {
			t.Errorf("HTTP %d dio %v; quería %v", c.code, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "texto de uber") {
			t.Errorf("HTTP %d: el texto de Uber llegó al error: %v", c.code, err)
		}
	}
	// Una respuesta que no es JSON no se interpreta como «cerrada»: es un error.
	f := &tiendaDePrueba{statusBody: `<html>`}
	if _, err := clienteContra(t, f.server(t)).StoreStatus(context.Background(), "s1"); !errors.Is(err, ErrRespuesta) {
		t.Errorf("cuerpo inválido dio %v", err)
	}
}

// Un id que convertiría la ruta en otra no sale a la red.
func TestStoreCallsRejectIDsThatChangeTheRoute(t *testing.T) {
	f := &tiendaDePrueba{statusBody: `{"status":"ONLINE"}`}
	c := clienteContra(t, f.server(t))
	for _, id := range []string{"", " ", ".", ".."} {
		if _, err := c.StoreStatus(context.Background(), id); err == nil {
			t.Errorf("StoreStatus(%q) no falló", id)
		}
		if err := c.SetStoreStatus(context.Background(), id, nil); err == nil {
			t.Errorf("SetStoreStatus(%q) no falló", id)
		}
		if err := c.SetPrepTime(context.Background(), id, 900); err == nil {
			t.Errorf("SetPrepTime(%q) no falló", id)
		}
	}
	if len(f.got) != 0 {
		t.Fatalf("llegó a la red: %q", f.got)
	}
}

func TestSetStoreStatusSendsTheDocumentedBody(t *testing.T) {
	until := time.Date(2026, 12, 10, 21, 30, 0, 0, time.FixedZone("CST", -6*3600))
	f := &tiendaDePrueba{writeBody: `{"status":"OFFLINE","previous_status":"ONLINE"}`}
	c := clienteContra(t, f.server(t))

	if err := c.SetStoreStatus(context.Background(), "s1", &until); err != nil {
		t.Fatalf("pausar: %v", err)
	}
	if err := c.SetStoreStatus(context.Background(), "s1", nil); err != nil {
		t.Fatalf("reabrir: %v", err)
	}
	if len(f.got) != 2 {
		t.Fatalf("pidió %q", f.got)
	}
	var pausa, reabre map[string]any
	ruta, cuerpo, _ := strings.Cut(f.got[0], " /")
	_ = ruta
	r, b, _ := strings.Cut(cuerpo, " ")
	if f.got[0][:5] != "POST " || r != "v1/delivery/store/s1/update-store-status" {
		t.Fatalf("pausa a %q", f.got[0])
	}
	if err := json.Unmarshal([]byte(b), &pausa); err != nil {
		t.Fatal(err)
	}
	// Uber: «When setting OFFLINE, always include is_offline_until». En UTC, que la referencia acepta.
	if pausa["status"] != "OFFLINE" || pausa["is_offline_until"] != "2026-12-11T03:30:00Z" || pausa["reason"] == "" {
		t.Fatalf("cuerpo de la pausa %v", pausa)
	}
	_, b2, _ := strings.Cut(strings.TrimPrefix(f.got[1], "POST /v1/delivery/store/s1/update-store-status"), " ")
	if err := json.Unmarshal([]byte(b2), &reabre); err != nil {
		t.Fatal(err)
	}
	if len(reabre) != 1 || reabre["status"] != "ONLINE" {
		t.Fatalf("cuerpo de reabrir %v", reabre)
	}

	f.writeCode = 204
	if err := c.SetStoreStatus(context.Background(), "s1", nil); err != nil {
		t.Fatalf("204 es éxito: %v", err)
	}
}

func TestSetStoreStatusErrors(t *testing.T) {
	for _, c := range []struct {
		code int
		body string
		want error
	}{
		// Changelog de Uber 2024-05-27: no deja reabrir durante una falla que detectó.
		{400, `{"message":"Uber has detected your order fulfillment application is experiencing an outage. Store status cannot be updated at this time."}`, ErrReopenBlocked},
		{400, `{"message":"bad request"}`, ErrRespuesta},
		{401, ``, ErrMissingScopes},
		{403, ``, ErrMissingScopes},
		{500, ``, ErrUnavailable},
		{404, ``, ErrRespuesta},
	} {
		f := &tiendaDePrueba{writeCode: c.code, writeBody: c.body}
		err := clienteContra(t, f.server(t)).SetStoreStatus(context.Background(), "s1", nil)
		if !errors.Is(err, c.want) {
			t.Errorf("HTTP %d %q dio %v; quería %v", c.code, c.body, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "outage") {
			t.Errorf("el texto de Uber llegó al error: %v", err)
		}
	}
}

func TestSetPrepTimeSendsSeconds(t *testing.T) {
	f := &tiendaDePrueba{writeBody: `{"prep_times":{"default_value":1200,"delay":{}}}`}
	c := clienteContra(t, f.server(t))
	if err := c.SetPrepTime(context.Background(), "s1", 1200); err != nil {
		t.Fatalf("SetPrepTime: %v", err)
	}
	if len(f.got) != 1 || f.got[0] != `POST /v1/delivery/store/s1/update-store-prep-time {"default_prep_time":1200}` {
		t.Fatalf("pidió %q", f.got)
	}
	// El techo de la plataforma: 3 horas. Fuera de rango no sale.
	for _, s := range []int{0, -60, 10_801} {
		if err := c.SetPrepTime(context.Background(), "s1", s); err == nil {
			t.Errorf("SetPrepTime(%d) no falló", s)
		}
	}
	if len(f.got) != 1 {
		t.Fatalf("un valor fuera de rango llegó a la red: %q", f.got)
	}
	f.writeCode = 403
	if err := c.SetPrepTime(context.Background(), "s1", 900); !errors.Is(err, ErrMissingScopes) {
		t.Errorf("403 dio %v", err)
	}
}

// La referencia publica el detalle plano; el sandbox lo entrega dentro de `store`. Se leen las dos.
func TestStoreDetailsPrepTimeInEitherShape(t *testing.T) {
	for _, body := range []string{
		`{"store":{"prep_times":{"default_value":1200}}}`,
		`{"id":"s1","prep_times":{"default_value":1200,"delay":{}}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/oauth/v2/token":
				_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			case strings.HasSuffix(r.URL.Path, "/status"):
				_, _ = w.Write([]byte(`{"status":"ONLINE"}`))
			default:
				_, _ = w.Write([]byte(body))
			}
		}))
		got, err := clienteContra(t, srv).StoreStatus(context.Background(), "s1")
		srv.Close()
		if err != nil || got.PrepSeconds == nil || *got.PrepSeconds != 1200 {
			t.Errorf("%s → %+v %v; quería 1200 s", body, got.PrepSeconds, err)
		}
	}
}

// Que falle la lectura del tiempo de preparación no esconde el estado, pero tampoco se calla: el
// control de preparación desaparecía sin dejar rastro (app-dev, 2026-12-11).
func TestStoreDetailsFailureIsLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	for _, c := range []struct {
		code int
		body string
	}{{500, `{}`}, {200, `{"store":{"prep_times":{}}}`}} {
		buf.Reset()
		f := &tiendaDePrueba{statusBody: `{"status":"ONLINE"}`, detailsCode: c.code}
		srv := f.server(t)
		if c.code == 200 {
			srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/oauth/v2/token":
					_, _ = w.Write([]byte(`{"access_token":"secreto-del-token","expires_in":3600}`))
				case strings.HasSuffix(r.URL.Path, "/status"):
					_, _ = w.Write([]byte(`{"status":"ONLINE"}`))
				default:
					_, _ = w.Write([]byte(c.body))
				}
			})
		}
		got, err := clienteContra(t, srv).StoreStatus(context.Background(), "s1")
		if err != nil || got.Status != "ONLINE" {
			t.Fatalf("HTTP %d: el estado se perdió: %+v %v", c.code, got, err)
		}
		if !strings.Contains(buf.String(), "platform_store_prep_time_unavailable") {
			t.Errorf("HTTP %d %s: no quedó en el log: %q", c.code, c.body, buf.String())
		}
		if strings.Contains(buf.String(), "secreto-del-token") || strings.Contains(buf.String(), "Bearer") {
			t.Errorf("el log trae el token: %q", buf.String())
		}
	}
}

// tokenesPorScope es un endpoint de token que entrega un token distinto por scope pedido, y puede
// negarse a uno (invalid_scope), como Uber con una app a la que le falta el permiso.
type tokenesPorScope struct {
	mu      sync.Mutex
	pedidos []string // scopes pedidos
	niega   string   // si un scope pedido lo contiene, invalid_scope
	usados  []string // "MÉTODO ruta token"
}

func (f *tokenesPorScope) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/oauth/v2/token" {
			_ = r.ParseForm()
			scope := r.PostForm.Get("scope")
			f.pedidos = append(f.pedidos, scope)
			if f.niega != "" && strings.Contains(scope, f.niega) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_scope"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"tok:` + url.QueryEscape(scope) + `","expires_in":3600}`))
			return
		}
		f.usados = append(f.usados, r.Method+" "+r.URL.Path+" "+strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if strings.HasSuffix(r.URL.Path, "/status") && r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"status":"ONLINE"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// LAS ESCRITURAS DE TIENDA VAN CON SU PROPIO TOKEN (app-dev, 2026-12-11): Uber rechazó pausar con
// el token de lectura («eats.store eats.order eats.report»), y agregar eats.store.status.write a
// ese token haría que una app sin ese permiso se quedara también sin pedidos ni menú.
func TestStoreWritesUseTheirOwnTokenAndScope(t *testing.T) {
	f := &tokenesPorScope{}
	c := clienteContra(t, f.server(t))
	ctx := context.Background()
	if _, err := c.StoreStatus(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour)
	if err := c.SetStoreStatus(ctx, "s1", &until); err != nil {
		t.Fatal(err)
	}
	if err := c.SetPrepTime(ctx, "s1", 900); err != nil {
		t.Fatal(err)
	}
	if err := c.SetStoreStatus(ctx, "s1", nil); err != nil {
		t.Fatal(err)
	}
	if len(f.pedidos) != 2 || f.pedidos[0] != scopeDeLectura || !strings.Contains(f.pedidos[1], "eats.store.status.write") ||
		strings.Contains(f.pedidos[0], "status.write") {
		t.Fatalf("scopes pedidos %q; quería uno de lectura y uno de escritura, cada uno una vez", f.pedidos)
	}
	for _, u := range f.usados {
		escritura := strings.HasPrefix(u, "POST ")
		if escritura != strings.Contains(u, "status.write") {
			t.Errorf("%s usó el token equivocado", u)
		}
	}
}

func TestAMissingWriteScopeOnlyBreaksStoreWrites(t *testing.T) {
	f := &tokenesPorScope{niega: "eats.store.status.write"}
	c := clienteContra(t, f.server(t))
	ctx := context.Background()
	if err := c.SetStoreStatus(ctx, "s1", nil); !errors.Is(err, ErrMissingScopes) {
		t.Fatalf("pausar sin el permiso: %v; quería ErrMissingScopes", err)
	}
	if err := c.SetPrepTime(ctx, "s1", 900); !errors.Is(err, ErrMissingScopes) {
		t.Fatalf("tiempo sin el permiso: %v", err)
	}
	// La lectura (y con ella pedidos y menú, que usan el mismo token) sigue viva.
	if r, err := c.StoreStatus(ctx, "s1"); err != nil || r.Status != "ONLINE" {
		t.Fatalf("la lectura cayó por el permiso de escritura: %+v %v", r, err)
	}
	if err := c.Verify(ctx); err != nil {
		t.Fatalf("Verify (al guardar credenciales) cayó por el permiso de escritura: %v", err)
	}
}
