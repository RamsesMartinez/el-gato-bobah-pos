package uber

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// menuServer responde lo que se le pida y anota «MÉTODO ruta cuerpo».
func menuServer(t *testing.T, code int, body string) (*Client, *[]string) {
	t.Helper()
	got := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/v2/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		*got = append(*got, r.Method+" "+r.URL.Path+" "+string(b))
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return clienteContra(t, srv), got
}

func TestPutMenuSendsTheMenuAsIs(t *testing.T) {
	c, got := menuServer(t, 204, "")
	if err := c.PutMenu(context.Background(), "s1", []byte(publishedMenu)); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || (*got)[0] != "PUT /v2/eats/stores/s1/menus "+publishedMenu {
		t.Fatalf("mandó %q", *got)
	}
}

func TestSetItemOutTouchesOnlyAvailability(t *testing.T) {
	c, got := menuServer(t, 204, "")
	for _, out := range []bool{true, false} {
		if err := c.SetItemOut(context.Background(), "s1", "Crepa (1)", out, editNow); err != nil {
			t.Fatal(err)
		}
	}
	until := strconv.FormatInt(editNow.Add(365*24*time.Hour).Unix(), 10)
	want := []string{
		`POST /v2/eats/stores/s1/menus/items/Crepa (1) {"suspension_info":{"suspension":{"reason":"Out of stock (POS)","suspend_until":` + until + `}}}`,
		`POST /v2/eats/stores/s1/menus/items/Crepa (1) {"suspension_info":{"suspension":{"suspend_until":null}}}`,
	}
	if strings.Join(*got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("mandó\n%s", strings.Join(*got, "\n"))
	}
	for _, bad := range []string{"", "..", "a/b"} {
		if err := c.SetItemOut(context.Background(), "s1", bad, true, editNow); err == nil {
			t.Errorf("aceptó el id %q", bad)
		}
	}
	if len(*got) != 2 {
		t.Fatal("un id inválido llegó a la plataforma")
	}
}

// Cada respuesta con su clase, y el texto de Uber fuera del error. La diferencia entre «no la aceptó»
// y «no se sabe» decide si la subida se cierra o hay que comprobarla.
func TestMenuWriteErrors(t *testing.T) {
	for code, want := range map[int]error{400: ErrMenuRejected, 401: ErrAuth, 403: ErrAuth, 404: ErrMenuRejected,
		409: ErrMenuRejected, 429: ErrMenuRejected, 500: ErrUnavailable, 503: ErrUnavailable} {
		c, _ := menuServer(t, code, `{"code":"x","message":"texto-de-uber"}`)
		err := c.PutMenu(context.Background(), "s1", []byte(`{}`))
		if !errors.Is(err, want) || strings.Contains(err.Error(), "texto-de-uber") {
			t.Errorf("subir con HTTP %d: %v", code, err)
		}
		if unsure := errors.Is(err, ErrUnavailable); unsure == errors.Is(err, ErrMenuRejected) {
			t.Errorf("HTTP %d no dice si se aplicó: %v", code, err)
		}
	}
	c, _ := menuServer(t, 404, "")
	if err := c.SetItemOut(context.Background(), "s1", "a", true, editNow); !errors.Is(err, ErrItemUnknown) {
		t.Fatalf("404 de un artículo: %v", err)
	}
	// Sin nadie del otro lado.
	srv := httptest.NewServer(http.NotFoundHandler())
	c = clienteContra(t, srv)
	c.tok.valor, c.tok.vence = "t", time.Now().Add(time.Hour)
	srv.Close()
	if err := c.PutMenu(context.Background(), "s1", []byte(`{}`)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("sin respuesta: %v", err)
	}
}

// Seguir una redirección convertiría el PUT en un GET que contesta 200 —una subida que nunca llegó— o
// mandaría el menú a otro servidor.
func TestWritesDoNotFollowRedirects(t *testing.T) {
	for _, code := range []int{302, 303, 307, 308} {
		followed := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/oauth/v2/token" {
				_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
				return
			}
			if r.URL.Path == "/v2/eats/stores/otra/menus" {
				followed = true
				return
			}
			http.Redirect(w, r, "/v2/eats/stores/otra/menus", code)
		}))
		// El cliente HTTP de verdad, con las direcciones del servidor de la prueba: nada sale a la red.
		real, err := New("id", "secreto", "sandbox")
		if err != nil {
			t.Fatal(err)
		}
		c := clienteContra(t, srv)
		c.http = real.http
		if err := c.PutMenu(context.Background(), "s1", []byte(`{}`)); !errors.Is(err, ErrUnavailable) || followed {
			t.Errorf("HTTP %d: err %v, siguió la redirección: %v", code, err, followed)
		}
		srv.Close()
	}
}

func TestFetchMenu(t *testing.T) {
	c, _ := menuServer(t, 200, publishedMenu)
	if got, err := c.FetchMenu(context.Background(), "s1"); err != nil || string(got) != publishedMenu {
		t.Fatalf("no lo devolvió tal cual: %v", err)
	}
	c, _ = menuServer(t, 404, `{"code":"not_found"}`)
	if got, err := c.FetchMenu(context.Background(), "s1"); err != nil || !json.Valid(got) {
		t.Fatalf("una tienda sin menú es un menú vacío: %s %v", got, err)
	}
	c, _ = menuServer(t, 200, "<html>portal cautivo</html>")
	if _, err := c.FetchMenu(context.Background(), "s1"); !errors.Is(err, ErrRespuesta) {
		t.Fatalf("lo que no es un menú: %v", err)
	}
	c, _ = menuServer(t, 200, `{"menus":[]}`)
	if _, err := c.FetchMenu(context.Background(), "s1"); !errors.Is(err, ErrRespuesta) {
		t.Fatalf("un menú sin artículos ni categorías no es un menú vacío: %v", err)
	}
	c, _ = menuServer(t, 200, `{"x":"`+strings.Repeat("a", MaxBytesDeMenu)+`"}`)
	if _, err := c.FetchMenu(context.Background(), "s1"); !errors.Is(err, ErrTruncado) {
		t.Fatalf("un menú a medias no se edita: %v", err)
	}
	c, _ = menuServer(t, 403, "")
	if _, err := c.FetchMenu(context.Background(), "s1"); ClaseDeFalloDe(err) != domain.FalloAuthRechazada {
		t.Fatalf("%v", err)
	}
}
