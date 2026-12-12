package uber

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// uberDePrueba responde como auth.uber.com y la Integration Configuration API con los cuerpos de la
// documentación (2026-12-11) y registra lo que recibió.
type uberDePrueba struct {
	tokenBody  string
	tokenCode  int
	posData    string // lo que devuelve GET pos_data
	posCode    int    // estado de GET/PATCH/DELETE/POST pos_data
	errBody    string
	storePages []string // páginas de GET /v1/eats/stores; si se acaban, repite la última
	got        []string // "MÉTODO ruta?query cuerpo [Authorization]"
	pages      int
}

func (f *uberDePrueba) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.got = append(f.got, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(b)+" ["+r.Header.Get("Authorization")+"]")
		switch {
		case r.URL.Path == "/oauth/v2/token":
			w.WriteHeader(or(f.tokenCode, 200))
			if f.tokenBody != "" {
				_, _ = w.Write([]byte(f.tokenBody))
				return
			}
			if form, _ := url.ParseQuery(string(b)); form.Get("grant_type") == "authorization_code" {
				_, _ = w.Write([]byte(`{"access_token":"USER-TOKEN","expires_in":2592000,"scope":"eats.pos_provisioning"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"APP-TOKEN","expires_in":2592000}`))
		case r.URL.Path == "/v1/eats/stores":
			p := f.storePages[min(f.pages, len(f.storePages)-1)]
			f.pages++
			_, _ = w.Write([]byte(p))
		case strings.HasSuffix(r.URL.Path, "/pos_data"):
			code := or(f.posCode, 200)
			w.WriteHeader(code)
			switch {
			case code >= 300:
				_, _ = w.Write([]byte(or2(f.errBody, `{"code":"not_found","message":"store secret-detail not found"}`)))
			case r.Method == http.MethodGet:
				_, _ = w.Write([]byte(f.posData))
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func or2(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// LA URL A LA QUE VA LA PERSONA: si falta el state o el desafío, la conexión queda abierta a CSRF;
// si el scope es otro, Uber da un token que no sirve para conectar.
func TestAuthorizeURL(t *testing.T) {
	c := &Client{clientID: "app-id", authBase: "https://sandbox-login.uber.com"}
	got, err := url.Parse(c.AuthorizeURL("https://app-dev.example/plataformas/uber/regreso", "STATE", "CHALLENGE"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Scheme+"://"+got.Host+got.Path != "https://sandbox-login.uber.com/oauth/v2/authorize" {
		t.Fatalf("destino %s", got)
	}
	want := map[string]string{
		"client_id": "app-id", "response_type": "code", "scope": "eats.pos_provisioning",
		"redirect_uri": "https://app-dev.example/plataformas/uber/regreso", "state": "STATE",
		"code_challenge": "CHALLENGE", "code_challenge_method": "S256",
	}
	q := got.Query()
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, quiere %q", k, q.Get(k), v)
		}
	}
	if len(q) != len(want) {
		t.Errorf("parámetros de más: %v", q)
	}
}

func TestExchangeCodeSendsTheVerifierToTheAuthHost(t *testing.T) {
	f := &uberDePrueba{}
	c := clienteContra(t, f.server(t))
	tok, err := c.ExchangeCode(context.Background(), "CODE", "https://app/regreso", "VERIFIER")
	if err != nil || tok != "USER-TOKEN" {
		t.Fatalf("token %q, err %v", tok, err)
	}
	form, _ := url.ParseQuery(strings.SplitN(strings.SplitN(f.got[0], " ", 3)[2], " [", 2)[0])
	for k, v := range map[string]string{"grant_type": "authorization_code", "code": "CODE", "redirect_uri": "https://app/regreso",
		"code_verifier": "VERIFIER", "client_id": "id", "client_secret": "secreto"} {
		if form.Get(k) != v {
			t.Errorf("%s = %q, quiere %q", k, form.Get(k), v)
		}
	}
	// El token de la persona NO se queda en el caché del de la app: si se colara ahí, las lecturas de
	// pedidos irían con el acceso de una persona.
	if c.tok.valor != "" {
		t.Fatal("el token de la persona quedó en el caché del token de la app")
	}
}

func TestExchangeCodeRejectedGrant(t *testing.T) {
	f := &uberDePrueba{tokenCode: 400, tokenBody: `{"error":"invalid_grant","error_description":"code SECRET-XYZ expired"}`}
	c := clienteContra(t, f.server(t))
	_, err := c.ExchangeCode(context.Background(), "CODE", "https://app/regreso", "V")
	if !errors.Is(err, ErrGrantRejected) {
		t.Fatalf("err %v", err)
	}
	if strings.Contains(err.Error(), "SECRET-XYZ") {
		t.Fatal("el texto de Uber llegó al error")
	}
}

func TestMerchantStoresFollowsPagesWithTheUserToken(t *testing.T) {
	f := &uberDePrueba{storePages: []string{
		`{"next_key":"Mw==","stores":[{"name":"Sushi","store_id":"s-1","location":{"address":"636 W 28th Street","city":"New York"}}]}`,
		`{"next_key":"","stores":[{"name":"Sushi 2","store_id":"s-2","location":{"address":"1455 Market Street","city":"San Francisco"}}]}`,
	}}
	c := clienteContra(t, f.server(t))
	stores, err := c.MerchantStores(context.Background(), "USER-TOKEN")
	if err != nil {
		t.Fatal(err)
	}
	if len(stores) != 2 || stores[0].ExternalStoreID != "s-1" || stores[0].Address != "636 W 28th Street, New York" || stores[1].Name != "Sushi 2" {
		t.Fatalf("tiendas %+v", stores)
	}
	if !strings.Contains(f.got[1], "start_key=Mw%3D%3D") || !strings.Contains(f.got[0], "[Bearer USER-TOKEN]") {
		t.Fatalf("peticiones %v", f.got)
	}
}

// Una paginación que nunca termina (la plataforma degradada) no deja la pantalla colgada.
func TestMerchantStoresStopsAfterTenPages(t *testing.T) {
	f := &uberDePrueba{storePages: []string{`{"next_key":"otra","stores":[{"name":"x","store_id":"s"}]}`}}
	c := clienteContra(t, f.server(t))
	if _, err := c.MerchantStores(context.Background(), "T"); err != nil {
		t.Fatal(err)
	}
	if f.pages != maxStorePages {
		t.Fatalf("pidió %d páginas", f.pages)
	}
}

func TestActivateIntegrationBody(t *testing.T) {
	f := &uberDePrueba{}
	c := clienteContra(t, f.server(t))
	if err := c.ActivateIntegration(context.Background(), "USER-TOKEN", "store-1", "egb-42", "egb-c2"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.got[0], "POST /v1/eats/stores/store-1/pos_data?") || !strings.HasSuffix(f.got[0], "[Bearer USER-TOKEN]") {
		t.Fatalf("petición %s", f.got[0])
	}
	body := strings.SplitN(strings.SplitN(f.got[0], " ", 3)[2], " [", 2)[0]
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	want := `{"integrator_brand_id":"egb-c2","integrator_store_id":"egb-42","is_order_manager":true,"require_manual_acceptance":false,"webhooks_config":{"delivery_status_webhooks":{"is_enabled":true},"webhooks_version":"1.0.0"}}`
	if b, _ := json.Marshal(got); string(b) != want {
		t.Fatalf("cuerpo\n%s\nquiere\n%s", b, want)
	}
}

func TestIntegrationConfigReadsWhatTheOperatorNeeds(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":true,"is_order_manager":true,"require_manual_acceptance":false,
		"webhooks_config":{"delivery_status_webhooks":{"is_enabled":true},"webhooks_version":"1.0.0"}}`}
	c := clienteContra(t, f.server(t))
	got, err := c.IntegrationConfig(context.Background(), "store-1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.OrdersEnabled || !got.DeliveryNotices || got.ManualAcceptance {
		t.Fatalf("%+v", got)
	}
	if !strings.HasPrefix(f.got[1], "GET /v1/eats/stores/store-1/pos_data") || !strings.HasSuffix(f.got[1], "[Bearer APP-TOKEN]") {
		t.Fatalf("peticiones %v", f.got)
	}
}

// Respuestas viejas traen `pos_integration_enabled` en vez de `integration_enabled`.
func TestIntegrationConfigFallsBackToTheOldField(t *testing.T) {
	f := &uberDePrueba{posData: `{"pos_integration_enabled":true,"webhooks_config":{}}`}
	got, err := clienteContra(t, f.server(t)).IntegrationConfig(context.Background(), "s")
	if err != nil || !got.OrdersEnabled || got.DeliveryNotices {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestPosDataErrors(t *testing.T) {
	cases := []struct {
		code int
		want error
	}{
		{404, ErrStoreNotConnected}, {401, ErrAuth}, {403, ErrAuth}, {500, ErrUnavailable}, {429, ErrUnavailable}, {400, ErrRespuesta},
	}
	for _, tc := range cases {
		f := &uberDePrueba{posCode: tc.code}
		_, err := clienteContra(t, f.server(t)).IntegrationConfig(context.Background(), "s")
		if !errors.Is(err, tc.want) {
			t.Errorf("HTTP %d → %v, quiere %v", tc.code, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret-detail") {
			t.Errorf("HTTP %d: el texto de Uber llegó al error", tc.code)
		}
	}
}

// EL PATCH REEMPLAZA webhooks_config COMPLETO: mandar solo el aviso que cambió apagaría los demás
// (medido por quien orquesta). Lo que no se conoce viaja intacto.
func TestUpdateIntegrationKeepsTheRestOfTheWebhooks(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":true,"webhooks_config":{"webhooks_version":"1.0.0",
		"order_release_webhooks":{"is_enabled":true},"delivery_status_webhooks":{"is_enabled":false,"extra":7},"new_thing":{"x":[1,2]}}}`}
	c := clienteContra(t, f.server(t))
	on := true
	if err := c.UpdateIntegration(context.Background(), "store-1", nil, &on); err != nil {
		t.Fatal(err)
	}
	last := f.got[len(f.got)-1]
	if !strings.HasPrefix(last, "PATCH /v1/eats/stores/store-1/pos_data") {
		t.Fatalf("última petición %s", last)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(strings.SplitN(last, " ", 3)[2], " [", 2)[0]), &got); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	want := `{"integration_enabled":true,"webhooks_config":{"delivery_status_webhooks":{"extra":7,"is_enabled":true},"new_thing":{"x":[1,2]},"order_release_webhooks":{"is_enabled":true},"webhooks_version":"1.0.0"}}`
	if string(b) != want {
		t.Fatalf("cuerpo\n%s\nquiere\n%s", b, want)
	}
}

// Medido en el sandbox (issue #467): tras apagar, Uber devuelve la tienda sin is_order_manager ni
// webhooks_version, y un PATCH con solo integration_enabled responde 204 sin cambiar nada. Al
// encender se manda el objeto completo, sin depender de lo que devuelva el GET.
func TestUpdateIntegrationTurningOnSendsTheWholeObject(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":false,"pos_integration_enabled":false,"webhooks_config":{"delivery_status_webhooks":{"is_enabled":false}}}`}
	on := true
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &on, &on); err != nil {
		t.Fatal(err)
	}
	last := f.got[len(f.got)-1]
	body := strings.SplitN(strings.SplitN(last, " ", 3)[2], " [", 2)[0]
	want := `{"integration_enabled":true,"is_order_manager":true,"require_manual_acceptance":false,"webhooks_config":{"delivery_status_webhooks":{"is_enabled":true},"order_release_webhooks":{"is_enabled":false},"schedule_order_webhooks":{"is_enabled":false},"webhooks_version":"1.0.0"}}`
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if string(b) != want {
		t.Fatalf("cuerpo\n%s\nquiere\n%s", b, want)
	}
}

// Sin webhooks_config en la lectura (Uber lo borró) también se manda completo al encender.
func TestUpdateIntegrationTurningOnWithoutAnyWebhooksConfig(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":false}`}
	on := true
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &on, nil); err != nil {
		t.Fatal(err)
	}
	last := f.got[len(f.got)-1]
	for _, w := range []string{`"is_order_manager":true`, `"webhooks_version":"1.0.0"`, `"schedule_order_webhooks"`, `"order_release_webhooks"`, `"delivery_status_webhooks"`} {
		if !strings.Contains(last, w) {
			t.Fatalf("falta %s en %s", w, last)
		}
	}
}

// Con la tienda operando, cambiar solo los avisos no pisa la aceptación manual que puso quien administra.
func TestUpdateIntegrationOnARunningStoreKeepsWhatUberHas(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":true,"require_manual_acceptance":true,"webhooks_config":{"webhooks_version":"1.0.0","delivery_status_webhooks":{"is_enabled":false}}}`}
	on := true
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", nil, &on); err != nil {
		t.Fatal(err)
	}
	if last := f.got[len(f.got)-1]; strings.Contains(last, "is_order_manager") || strings.Contains(last, "require_manual_acceptance") {
		t.Fatalf("pisó lo que Uber tenía: %s", last)
	}
}

// Apagar no manda el objeto de encendido.
func TestUpdateIntegrationTurningOffDoesNotSendTheOnObject(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":true,"webhooks_config":{"webhooks_version":"1.0.0","delivery_status_webhooks":{"is_enabled":true}}}`}
	off := false
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &off, nil); err != nil {
		t.Fatal(err)
	}
	if last := f.got[len(f.got)-1]; strings.Contains(last, "is_order_manager") || !strings.Contains(last, `"integration_enabled":false`) {
		t.Fatalf("%s", last)
	}
}

func TestUpdateIntegrationWithoutWebhooksConfig(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":true}`}
	off := false
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &off, nil); err != nil {
		t.Fatal(err)
	}
	last := f.got[len(f.got)-1]
	if !strings.Contains(last, `"integration_enabled":false`) || strings.Contains(last, "webhooks_config") {
		t.Fatalf("%s", last)
	}
}

func TestRemoveIntegration(t *testing.T) {
	f := &uberDePrueba{}
	if err := clienteContra(t, f.server(t)).RemoveIntegration(context.Background(), "store-1"); err != nil {
		t.Fatal(err)
	}
	last := f.got[len(f.got)-1]
	if !strings.HasPrefix(last, "DELETE /v1/eats/stores/store-1/pos_data") || !strings.HasSuffix(last, "[Bearer APP-TOKEN]") {
		t.Fatalf("%s", last)
	}
	f = &uberDePrueba{posCode: 404}
	if err := clienteContra(t, f.server(t)).RemoveIntegration(context.Background(), "s"); !errors.Is(err, ErrStoreNotConnected) {
		t.Fatalf("404 → %v", err)
	}
}

// Un id de tienda que no es un id no llega a armar una ruta.
func TestPosDataRejectsBadStoreIDs(t *testing.T) {
	f := &uberDePrueba{}
	c := clienteContra(t, f.server(t))
	for _, id := range []string{"", "..", "a/b"} {
		if _, err := c.IntegrationConfig(context.Background(), id); err == nil {
			t.Errorf("%q pasó", id)
		}
	}
	if n := len(f.got); n != 0 {
		t.Fatalf("%d peticiones llegaron: %v", n, fmt.Sprint(f.got))
	}
}

// Si Uber contesta comprimido, el cliente lo descomprime solo, siempre que nadie ponga
// Accept-Encoding a mano (revisión de código: con el encabezado puesto, net/http ya no descomprime
// y la configuración llegaba como bytes ilegibles).
func TestPosDataReadsAGzippedAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"APP-TOKEN","expires_in":3600}`))
			return
		}
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			_, _ = w.Write([]byte(`{"integration_enabled":true}`))
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte(`{"integration_enabled":true}`))
		_ = gz.Close()
	}))
	t.Cleanup(srv.Close)
	got, err := clienteContra(t, srv).IntegrationConfig(context.Background(), "s")
	if err != nil || !got.OrdersEnabled {
		t.Fatalf("%+v %v", got, err)
	}
}

// Un 404 de la lista de tiendas no es «la tienda ya no está conectada»: eso solo lo dice pos_data.
func TestA404OfTheStoreListIsNotNotConnected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	t.Cleanup(srv.Close)
	_, err := clienteContra(t, srv).MerchantStores(context.Background(), "T")
	if err == nil || errors.Is(err, ErrStoreNotConnected) {
		t.Fatalf("err %v", err)
	}
}

// Medido en el sandbox (issue #471): al apagar, Uber deja delivery_status_webhooks en false y el GET
// ya no recuerda el valor de antes. Encender sin pedir los avisos tiene que pedirlos encendidos, o
// la tienda vuelve a recibir pedidos sin que el POS sepa dónde va el repartidor.
func TestUpdateIntegrationTurningOnAgainAsksForDeliveryNotices(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":false,"webhooks_config":{"delivery_status_webhooks":{"is_enabled":false,"extra":7}}}`}
	on := true
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &on, nil); err != nil {
		t.Fatal(err)
	}
	last := f.got[len(f.got)-1]
	if !strings.Contains(last, `"delivery_status_webhooks":{"extra":7,"is_enabled":true}`) {
		t.Fatalf("al encender, los avisos de entrega siguieron apagados: %s", last)
	}
}

// Encender pidiendo los avisos apagados: gana lo pedido.
func TestUpdateIntegrationTurningOnWithNoticesOffKeepsThemOff(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":false,"webhooks_config":{"delivery_status_webhooks":{"is_enabled":false}}}`}
	on, off := true, false
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &on, &off); err != nil {
		t.Fatal(err)
	}
	if last := f.got[len(f.got)-1]; !strings.Contains(last, `"delivery_status_webhooks":{"is_enabled":false}`) {
		t.Fatalf("se encendieron avisos que no se pidieron: %s", last)
	}
}

// Una tienda que YA recibe pedidos, con los avisos apagados a propósito y sin webhooks_version,
// no se los enciende nadie: solo se fuerzan al encender desde apagado.
func TestUpdateIntegrationOnARunningStoreDoesNotTurnNoticesOn(t *testing.T) {
	f := &uberDePrueba{posData: `{"integration_enabled":true,"webhooks_config":{"delivery_status_webhooks":{"is_enabled":false}}}`}
	on := true
	if err := clienteContra(t, f.server(t)).UpdateIntegration(context.Background(), "s", &on, nil); err != nil {
		t.Fatal(err)
	}
	if last := f.got[len(f.got)-1]; !strings.Contains(last, `"delivery_status_webhooks":{"is_enabled":false}`) {
		t.Fatalf("se encendieron los avisos de una tienda que ya operaba: %s", last)
	}
}

// Uber contesta 403 user_not_allowed cuando quien conecta no administra la tienda; eso no es un
// rechazo de las credenciales de la app y se distingue de cualquier otro 403.
func TestActivateIntegrationDistinguishesStoreRoleRequired(t *testing.T) {
	for _, c := range []struct {
		name, body string
		code       int
		roleErr    bool
	}{
		{"user_not_allowed", `{"code":"user_not_allowed","message":"User must be a store admin or manager"}`, 403, true},
		{"otro 403", `{"code":"forbidden","message":"x"}`, 403, false},
		{"403 sin JSON", `nope`, 403, false},
		{"401 con el mismo code", `{"code":"user_not_allowed"}`, 401, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &uberDePrueba{posCode: c.code, errBody: c.body}
			err := clienteContra(t, f.server(t)).ActivateIntegration(context.Background(), "T", "store-1", "egb-1", "egb-c1")
			if got := errors.Is(err, ErrStoreRoleRequired); got != c.roleErr {
				t.Fatalf("ErrStoreRoleRequired=%v quiere %v (%v)", got, c.roleErr, err)
			}
			if !errors.Is(err, ErrAuth) {
				t.Fatalf("debe seguir siendo ErrAuth: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "administrator") {
				t.Fatalf("el texto de Uber no sale del paquete: %v", err)
			}
		})
	}
}
