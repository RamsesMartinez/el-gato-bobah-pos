package uber

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// EL DETALLE SE PIDE SIGUIENDO LA LIGA DEL AVISO, no armando la ruta a mano.
//
// Armarla a mano es exactamente lo que nos dio 404 en siete formas distintas al buscar el detalle
// de un pedido: la plataforma entrega un `resource_href` y ése es el contrato. Si algún día cambia
// la forma de esa URL, seguir la liga sigue funcionando y adivinarla no.
func TestElDetalleSigueLaLigaDelAviso(t *testing.T) {
	var pedida string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		pedida = r.URL.Path
		_, _ = w.Write([]byte(`{"id":"ped-1","display_id":"ABC12","placed_at":"2026-09-17T18:04:00Z"}`))
	}))
	defer srv.Close()

	c := clienteContra(t, srv)
	liga := srv.URL + "/v1/eats/order/ped-1"
	crudo, err := c.TraerDetalleDePedido(context.Background(), liga)
	if err != nil {
		t.Fatalf("traer el detalle: %v", err)
	}
	if pedida != "/v1/eats/order/ped-1" {
		t.Fatalf("pidió %q en vez de seguir la liga del aviso", pedida)
	}
	if !strings.Contains(string(crudo), "ABC12") {
		t.Fatalf("el detalle no llegó entero: %s", crudo)
	}
}

// UNA LIGA QUE APUNTA A OTRO LADO NO SE SIGUE.
//
// El `resource_href` viene DENTRO del cuerpo del aviso, y el cuerpo lo manda quien llama. Seguirlo
// a ciegas convierte nuestro servidor en un cliente que pide lo que le digan: un atacante que
// consiga que se procese un aviso apunta la liga a una dirección interna y usa la API como sonda
// de la red. Se exige que sea del host de la plataforma.
func TestUnaLigaQueApuntaAOtroHostNoSeSigue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
	}))
	defer srv.Close()
	c := clienteContra(t, srv)

	for _, liga := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://localhost:5432/",
		"https://evil.example.com/v1/eats/order/x",
		"file:///etc/passwd",
		"",
	} {
		if _, err := c.TraerDetalleDePedido(context.Background(), liga); err == nil {
			t.Errorf("siguió una liga fuera de la plataforma: %q", liga)
		}
	}
}

// Un detalle enorme no se decodifica entero en memoria: el techo va antes de leer.
func TestElDetalleTieneTecho(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		_, _ = w.Write([]byte(`{"basura":"` + strings.Repeat("x", maxBytesDeDetalle+1024) + `"}`))
	}))
	defer srv.Close()

	c := clienteContra(t, srv)
	crudo, err := c.TraerDetalleDePedido(context.Background(), srv.URL+"/v1/eats/order/ped-1")
	if err == nil && len(crudo) > maxBytesDeDetalle {
		t.Fatalf("se leyeron %d bytes, por encima del techo de %d", len(crudo), maxBytesDeDetalle)
	}
}

// «LISTO» (spec 109): un POST sin cuerpo a la ruta medida en el sandbox, y el rechazo que no se
// arregla reintentando se distingue del que sí.
func TestMarkReadyPostsToTheMeasuredRoute(t *testing.T) {
	var metodo, ruta, cuerpo string
	codigo := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		metodo, ruta = r.Method, r.URL.Path
		b := make([]byte, 64)
		n, _ := r.Body.Read(b)
		cuerpo = string(b[:n])
		w.WriteHeader(codigo)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := clienteContra(t, srv)

	if err := c.MarkReady(context.Background(), "ped-1"); err != nil {
		t.Fatalf("listo: %v", err)
	}
	if metodo != "POST" || ruta != "/v1/delivery/order/ped-1/ready" || cuerpo != "" {
		t.Fatalf("mandó %s %s con cuerpo %q", metodo, ruta, cuerpo)
	}

	for _, c2 := range []struct {
		code int
		want error
	}{
		{http.StatusNotFound, ErrPermanentRejection},
		{http.StatusBadRequest, ErrPermanentRejection},
		{http.StatusUnprocessableEntity, ErrPermanentRejection},
		{http.StatusInternalServerError, ErrRespuesta},
		{http.StatusTooManyRequests, ErrRespuesta},
		{http.StatusUnauthorized, ErrAuth},
	} {
		codigo = c2.code
		err := c.MarkReady(context.Background(), "ped-1")
		if !errors.Is(err, c2.want) {
			t.Errorf("HTTP %d dio %v; quería %v", c2.code, err, c2.want)
		}
		if c2.want != ErrPermanentRejection && errors.Is(err, ErrPermanentRejection) {
			t.Errorf("HTTP %d se trató como definitivo: no se reintentaría", c2.code)
		}
	}
	for _, raro := range []string{" ", ".", "..", "../../v2/eats/stores/x/menus"} {
		metodo = ""
		if err := c.MarkReady(context.Background(), raro); err == nil && metodo != "" {
			t.Errorf("el id %q llegó a la plataforma como %s %s", raro, metodo, ruta)
		}
	}
	codigo = http.StatusConflict
	if err := c.MarkReady(context.Background(), "ped-1"); err != nil {
		t.Errorf("un 409 (ya estaba listo) se trató como fallo: %v", err)
	}
}

// EL SEGUIMIENTO lee el pedido por su id, con GET (sin aviso de por medio no hay liga que seguir).
func TestFetchOrderReadsTheOrderByID(t *testing.T) {
	var metodo, ruta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		metodo, ruta = r.Method, r.URL.EscapedPath()
		_, _ = w.Write([]byte(`{"id":"ped-1","current_state":"ACCEPTED"}`))
	}))
	defer srv.Close()
	crudo, err := clienteContra(t, srv).FetchOrder(context.Background(), "ped/1")
	if err != nil {
		t.Fatal(err)
	}
	if metodo != http.MethodGet || ruta != "/v2/eats/order/ped%2F1" {
		t.Fatalf("pidió %s %s", metodo, ruta)
	}
	if !strings.Contains(string(crudo), "ACCEPTED") {
		t.Fatalf("respuesta: %s", crudo)
	}
}

// CANCELAR (spec 114): la cuarta escritura. Ruta y cuerpo de Cancel Order (v1); `details` solo con
// OTHER, como dice la referencia.
func TestCancelOrderPostsTheDocumentedBody(t *testing.T) {
	var metodo, ruta, cuerpo string
	codigo := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		metodo, ruta = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		cuerpo = string(b)
		w.WriteHeader(codigo)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := clienteContra(t, srv)

	if err := c.CancelOrder(context.Background(), "ped-1", "OUT_OF_ITEMS", ""); err != nil {
		t.Fatalf("cancelar: %v", err)
	}
	if metodo != "POST" || ruta != "/v1/eats/orders/ped-1/cancel" || cuerpo != `{"reason":"OUT_OF_ITEMS"}` {
		t.Fatalf("mandó %s %s con %s", metodo, ruta, cuerpo)
	}
	if err := c.CancelOrder(context.Background(), "ped-1", "OTHER", "no contesta"); err != nil {
		t.Fatal(err)
	}
	if cuerpo != `{"details":"no contesta","reason":"OTHER"}` {
		t.Fatalf("OTHER mandó %s", cuerpo)
	}

	for _, c2 := range []struct {
		code int
		want error
	}{
		{http.StatusNotFound, ErrPermanentRejection},
		{http.StatusInternalServerError, ErrRespuesta},
		{http.StatusBadRequest, ErrRespuesta},
		{http.StatusUnauthorized, ErrAuth},
	} {
		codigo = c2.code
		err := c.CancelOrder(context.Background(), "ped-1", "OUT_OF_ITEMS", "")
		if !errors.Is(err, c2.want) {
			t.Errorf("HTTP %d dio %v; quería %v", c2.code, err, c2.want)
		}
		if c2.code != http.StatusNotFound && errors.Is(err, ErrPermanentRejection) {
			t.Errorf("HTTP %d se leyó como «ya no se puede cancelar»", c2.code)
		}
	}
	codigo = http.StatusOK
	for _, raro := range []string{" ", ".", ".."} {
		metodo = ""
		if err := c.CancelOrder(context.Background(), raro, "OUT_OF_ITEMS", ""); err == nil || metodo != "" {
			t.Errorf("el id %q llegó a la plataforma (%v)", raro, err)
		}
	}
	if err := c.CancelOrder(context.Background(), "ped-1", "CLOSED", ""); err == nil {
		t.Error("un código fuera de la lista de Uber salió hacia la plataforma")
	}
}

// RECHAZAR (spec 114): cada motivo que ofrece el POS, más el automático por alergias, sale con un
// código de la tabla «Allowed Reason Codes» de Deny Order y con su explicación.
func TestEveryRejectReasonSendsADocumentedCode(t *testing.T) {
	var cuerpo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		cuerpo = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := clienteContra(t, srv)
	documentados := map[string]bool{"STORE_CLOSED": true, "POS_NOT_READY": true, "POS_OFFLINE": true,
		"ITEM_AVAILABILITY": true, "MISSING_ITEM": true, "MISSING_INFO": true, "PRICING": true,
		"CAPACITY": true, "ADDRESS": true, "SPECIAL_INSTRUCTIONS": true, "OTHER": true}
	for _, llave := range append(domain.IncomingRejectReasonKeys(), string(domain.RejectSpecialInstructions)) {
		r, err := domain.ParseIncomingRejectReason(llave)
		if err != nil {
			t.Fatalf("%s: %v", llave, err)
		}
		if !documentados[r.PlatformCode()] {
			t.Errorf("%s manda %s, que no está en la lista de Deny Order", llave, r.PlatformCode())
		}
		if err := c.RechazarPedido(context.Background(), "ped-1", r.PlatformCode(), r.Label()); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Reason struct{ Code, Explanation string } `json:"reason"`
		}
		if err := json.Unmarshal([]byte(cuerpo), &got); err != nil || got.Reason.Code != r.PlatformCode() || got.Reason.Explanation == "" {
			t.Errorf("%s mandó %s", llave, cuerpo)
		}
	}
}

// CON webhooks_version 1.0.0 la liga del aviso apunta a /v1/delivery/order/{id}, cuya forma no es la
// que el POS interpreta. Se pide el mismo pedido por la ruta v2 que ya funciona (research R10).
func TestTheV1OrderLinkIsReadThroughV2(t *testing.T) {
	var rutas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		rutas = append(rutas, r.URL.EscapedPath())
		_, _ = w.Write([]byte(`{"id":"ped-1"}`))
	}))
	defer srv.Close()
	c := clienteContra(t, srv)
	for _, cs := range []struct{ liga, want string }{
		{srv.URL + "/v1/delivery/order/ped-1", "/v2/eats/order/ped-1"},
		{srv.URL + "/v2/eats/order/ped-1", "/v2/eats/order/ped-1"},
		// Lo que no es exactamente un pedido v1 se sigue tal cual, como hasta hoy.
		{srv.URL + "/v1/delivery/order/ped-1/extra", "/v1/delivery/order/ped-1/extra"},
	} {
		rutas = nil
		if _, err := c.TraerDetalleDePedido(context.Background(), cs.liga); err != nil {
			t.Fatalf("%s: %v", cs.liga, err)
		}
		if len(rutas) != 1 || rutas[0] != cs.want {
			t.Errorf("%s pidió %v; quería %s", cs.liga, rutas, cs.want)
		}
	}
	if _, err := c.TraerDetalleDePedido(context.Background(), "https://evil.example/v1/delivery/order/ped-1"); err == nil {
		t.Error("una liga v1 de otro host se siguió")
	}
	for _, rara := range []string{"/v1/delivery/order/..", "/v1/delivery/order/."} {
		rutas = nil
		_, _ = c.TraerDetalleDePedido(context.Background(), srv.URL+rara)
		for _, r := range rutas {
			if strings.HasPrefix(r, "/v2/") {
				t.Errorf("%s se tradujo a %s", rara, r)
			}
		}
	}
}

// Todo motivo de cancelación del dominio sale por la última frontera: si se agrega uno en domain y no
// aquí, la cancelación fallaría en producción con un error de validación.
func TestEveryCancelReasonPassesTheClientList(t *testing.T) {
	for _, k := range domain.UberCancelReasonKeys() {
		r, err := domain.ParseUberCancelReason(k, "detalle suficiente")
		if err != nil {
			t.Fatal(err)
		}
		if !cancelCodes[r.PlatformCode()] {
			t.Errorf("%s (%s) no está en cancelCodes", k, r.PlatformCode())
		}
	}
}
