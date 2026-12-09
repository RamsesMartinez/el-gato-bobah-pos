package didi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

const (
	testApp    = "5764607636157235207"
	testSecret = "s3cr3t-de-la-app-de-prueba-0123"
)

// fakeDiDi responde como la API de DiDi según la ruta. Cuenta las llamadas por ruta.
type fakeDiDi struct {
	mu    sync.Mutex
	calls map[string]int
	// tokenErrno: errno de Get Authtoken (0 = da token).
	tokenErrno int
	// tokenExpires: vencimiento que reporta Get Authtoken.
	tokenExpires time.Time
	token        string
	// confirmErrnos: errno de cada confirmación sucesiva.
	confirmErrnos []int
	lastBody      map[string]json.RawMessage
	lastQuery     string
}

func (f *fakeDiDi) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.calls == nil {
			f.calls = map[string]int{}
		}
		f.calls[r.URL.Path]++
		f.lastQuery = r.URL.RawQuery
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			f.lastBody = map[string]json.RawMessage{}
			_ = json.Unmarshal(b, &f.lastBody)
		}
		reply := func(errno int, data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"errno": errno, "errmsg": "x", "data": data})
		}
		switch r.URL.Path {
		case "/v1/auth/authtoken/get":
			if f.tokenErrno != 0 {
				reply(f.tokenErrno, nil)
				return
			}
			reply(0, map[string]any{"auth_token": f.token, "token_expiration_time": f.tokenExpires.Unix()})
		case "/v1/auth/authtoken/refresh":
			f.tokenErrno, f.token = 0, "renovado"
			reply(0, true)
		case "/v1/auth/authorizationpage/getUrl":
			reply(0, map[string]any{"url": "https://didi-food.com/es-MX/store/ui-sdk/authorization?appShopId=x"})
		case "/v1/order/order/confirm", "/v1/order/order/cancel":
			n := f.calls[r.URL.Path] - 1
			errno := 0
			if n < len(f.confirmErrnos) {
				errno = f.confirmErrnos[n]
			}
			reply(errno, true)
		case "/v3/item/item/list":
			reply(0, map[string]any{
				"items": []map[string]any{
					{"app_item_id": "crepa-1", "item_name": "Crepa", "price": 9000, "status": 1, "is_sold_separately": true},
					{"app_item_id": "plt", "item_name": "Plátano", "price": 2000, "status": 2, "is_sold_separately": false},
				},
				"modifier_groups": []map[string]any{{"app_modifier_group_id": "fruta", "modifier_group_name": "Fruta"}},
			})
		default:
			t.Errorf("ruta inesperada %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
}

func newTestClient(t *testing.T, f *fakeDiDi) (*Client, *time.Time) {
	t.Helper()
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	c, err := newClient(testApp, testSecret, srv.URL, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return now }
	return c, &now
}

func TestNewRejectsNonNumericAppID(t *testing.T) {
	if _, err := New("abc", testSecret); err == nil {
		t.Fatal("un App ID que no es entero no es de DiDi")
	}
}

func TestVerifyCredentials(t *testing.T) {
	for errno, want := range map[int]error{10101: nil, 10100: nil, 0: nil, 14105: ErrCredentialsRejected, 14106: ErrCredentialsRejected, 14103: ErrCredentialsRejected} {
		f := &fakeDiDi{tokenErrno: errno, token: "t", tokenExpires: time.Now().Add(time.Hour)}
		c, _ := newTestClient(t, f)
		err := c.Verify(context.Background())
		ok := errors.Is(err, want) || (want == nil && err == nil)
		if !ok {
			t.Errorf("errno %d: %v, quería %v", errno, err, want)
		}
	}
}

func TestTokenIsCachedUntilNearExpiry(t *testing.T) {
	f := &fakeDiDi{token: "tok-1"}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(48 * time.Hour)
	for range 3 {
		tok, exp, err := c.Token(context.Background(), "egb1")
		if err != nil || tok != "tok-1" || !exp.Equal(f.tokenExpires.Truncate(time.Second)) {
			t.Fatalf("token %q %v %v", tok, exp, err)
		}
	}
	if f.calls["/v1/auth/authtoken/get"] != 1 {
		t.Fatalf("pidió el token %d veces; DiDi limita a una cada 30 s", f.calls["/v1/auth/authtoken/get"])
	}
	// A 5 minutos de vencer se vuelve a pedir (y pasaron más de 30 s).
	*now = f.tokenExpires.Add(-5 * time.Minute)
	if _, _, err := c.Token(context.Background(), "egb1"); err != nil {
		t.Fatal(err)
	}
	if f.calls["/v1/auth/authtoken/get"] != 2 {
		t.Fatal("cerca del vencimiento debió volver a pedir el token")
	}
}

func TestExpiredTokenIsRefreshed(t *testing.T) {
	f := &fakeDiDi{tokenErrno: 10102}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(30 * 24 * time.Hour)
	tok, _, err := c.Token(context.Background(), "egb1")
	if err != nil || tok != "renovado" {
		t.Fatalf("token vencido: %q %v", tok, err)
	}
	if f.calls["/v1/auth/authtoken/refresh"] != 1 {
		t.Fatal("no renovó el token vencido")
	}
}

func TestNotAuthorizedShop(t *testing.T) {
	f := &fakeDiDi{tokenErrno: 10101}
	c, _ := newTestClient(t, f)
	if _, _, err := c.Token(context.Background(), "egb1"); !errors.Is(err, ErrShopNotAuthorized) {
		t.Fatalf("una tienda sin token es «sin autorizar», salió %v", err)
	}
}

// N pedidos simultáneos tras un reinicio no hacen N peticiones de token: el límite es 1 cada 30 s.
func TestConcurrentTokenRequestsShareOneCall(t *testing.T) {
	f := &fakeDiDi{token: "tok"}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(time.Hour)
	var wg sync.WaitGroup
	var fails atomic.Int32
	for range 10 {
		wg.Go(func() {
			if _, _, err := c.Token(context.Background(), "egb1"); err != nil {
				fails.Add(1)
			}
		})
	}
	wg.Wait()
	if fails.Load() != 0 || f.calls["/v1/auth/authtoken/get"] != 1 {
		t.Fatalf("fallos %d, peticiones de token %d", fails.Load(), f.calls["/v1/auth/authtoken/get"])
	}
}

func TestTokenCooldown(t *testing.T) {
	f := &fakeDiDi{tokenErrno: 10101}
	c, now := newTestClient(t, f)
	_, _, _ = c.Token(context.Background(), "egb1")
	_, _, err := c.Token(context.Background(), "egb1")
	if !errors.Is(err, ErrShopNotAuthorized) && !errors.Is(err, ErrTokenCooldown) {
		t.Fatalf("segundo intento inmediato: %v", err)
	}
	if f.calls["/v1/auth/authtoken/get"] != 1 {
		t.Fatal("volvió a pedir el token antes de 30 s")
	}
	*now = now.Add(31 * time.Second)
	_, _, _ = c.Token(context.Background(), "egb1")
	if f.calls["/v1/auth/authtoken/get"] != 2 {
		t.Fatal("pasados 30 s debió poder pedirlo otra vez")
	}
}

func TestConfirmSendsExactOrderIDAndRetriesOnStaleToken(t *testing.T) {
	f := &fakeDiDi{token: "tok", confirmErrnos: []int{10102, 0}}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(time.Hour)
	if err := c.Confirm(context.Background(), "egb1", "5764607801871631353"); err != nil {
		t.Fatal(err)
	}
	if string(f.lastBody["order_id"]) != "5764607801871631353" {
		t.Fatalf("el order_id debe ir como entero exacto, fue %s", f.lastBody["order_id"])
	}
	if f.calls["/v1/order/order/confirm"] != 2 {
		t.Fatal("con token vencido debió renovar y reintentar una vez")
	}
}

func TestConfirmRejected(t *testing.T) {
	f := &fakeDiDi{token: "tok", confirmErrnos: []int{12007, 12007}}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(time.Hour)
	err := c.Confirm(context.Background(), "egb1", "77")
	if !errors.Is(err, ErrRejected) || f.calls["/v1/order/order/confirm"] != 1 {
		t.Fatalf("un rechazo de DiDi no se reintenta aquí: %v (%d llamadas)", err, f.calls["/v1/order/order/confirm"])
	}
	if FailureKind(err) != domain.FalloRespuestaInvalida {
		t.Fatalf("clase %q", FailureKind(err))
	}
}

func TestCancelSendsReason(t *testing.T) {
	f := &fakeDiDi{token: "tok"}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(time.Hour)
	if err := c.Cancel(context.Background(), "egb1", "77", 1020, "Ya cerramos"); err != nil {
		t.Fatal(err)
	}
	if string(f.lastBody["reason_id"]) != "1020" || string(f.lastBody["order_id"]) != "77" {
		t.Fatalf("cuerpo %v", f.lastBody)
	}
}

func TestAuthorizationURL(t *testing.T) {
	f := &fakeDiDi{}
	c, _ := newTestClient(t, f)
	u, err := c.AuthorizationURL(context.Background(), "egb1")
	if err != nil || !strings.HasPrefix(u, "https://didi-food.com/") {
		t.Fatalf("%q %v", u, err)
	}
	if string(f.lastBody["app_id"]) != testApp || string(f.lastBody["app_shop_id"]) != `"egb1"` {
		t.Fatalf("cuerpo %v", f.lastBody)
	}
}

func TestMenu(t *testing.T) {
	f := &fakeDiDi{token: "tok"}
	c, now := newTestClient(t, f)
	f.tokenExpires = now.Add(time.Hour)
	items, err := c.Menu(context.Background(), "egb1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]domain.ItemDePlataforma{
		"crepa-1": {ID: "crepa-1", Clase: domain.ItemPlatillo, Nombre: "Crepa", Centavos: 9000, Activo: true},
		"plt":     {ID: "plt", Clase: domain.ItemOpcion, Nombre: "Plátano", Centavos: 2000, Activo: false},
		"fruta":   {ID: "fruta", Clase: domain.ItemGrupo, Nombre: "Fruta", Activo: true},
	}
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for _, it := range items {
		if want[it.ID] != it {
			t.Errorf("item %+v, quería %+v", it, want[it.ID])
		}
	}
}

// El app_secret viaja en el query string de Get Authtoken: un error de red que imprima la URL lo
// escribiría en el log y en la base (failure_kind). Ningún error de este paquete lo lleva.
func TestErrorsNeverCarryTheSecret(t *testing.T) {
	c, err := newClient(testApp, testSecret, "http://127.0.0.1:1", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Token(context.Background(), "egb1")
	if err == nil {
		t.Fatal("debió fallar la conexión")
	}
	if strings.Contains(err.Error(), testSecret) || strings.Contains(err.Error(), "app_secret") {
		t.Fatalf("el error trae el secreto: %v", err)
	}
	if FailureKind(err) != domain.FalloTiempoAgotado {
		t.Fatalf("clase %q", FailureKind(err))
	}
}
