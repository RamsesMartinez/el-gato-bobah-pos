package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

func TestRateLimiter_BlocksAfterMax(t *testing.T) {
	now := time.Now()
	rl := newRateLimiter("", "rl:", 3, time.Minute)
	rl.now = func() time.Time { return now }
	ctx := t.Context()
	const key = "1.2.3.4"

	for i := 0; i < 3; i++ {
		if rl.blocked(ctx, key) {
			t.Fatalf("attempt %d should be allowed", i)
		}
		rl.record(ctx, key)
	}
	if !rl.blocked(ctx, key) {
		t.Fatal("expected key to be blocked after reaching max attempts")
	}
}

func TestRateLimiter_WindowExpiry(t *testing.T) {
	now := time.Now()
	rl := newRateLimiter("", "rl:", 2, time.Minute)
	rl.now = func() time.Time { return now }
	ctx := t.Context()
	const key = "user:kate"

	rl.record(ctx, key)
	rl.record(ctx, key)
	if !rl.blocked(ctx, key) {
		t.Fatal("expected blocked at limit")
	}
	now = now.Add(time.Minute + time.Second) // window elapsed
	if rl.blocked(ctx, key) {
		t.Fatal("expected counter to reset after the window elapsed")
	}
}

func TestRateLimiter_ResetClearsCounter(t *testing.T) {
	rl := newRateLimiter("", "rl:", 1, time.Minute)
	ctx := t.Context()
	const key = "login:admin"
	rl.record(ctx, key)
	if !rl.blocked(ctx, key) {
		t.Fatal("expected blocked")
	}
	rl.reset(ctx, key) // e.g. after a successful login
	if rl.blocked(ctx, key) {
		t.Fatal("reset must clear the counter so a legit user is not penalized")
	}
}

func TestRateLimitMiddleware_Returns429(t *testing.T) {
	rl := newRateLimiter("", "rl:", 2, time.Minute)
	h := rateLimit(rl, false)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	do := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "10.0.0.9:5555" // distinto puerto no debe crear otra clave
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if c1, c2 := do(), do(); c1 != http.StatusOK || c2 != http.StatusOK {
		t.Fatalf("first two requests should pass, got %d and %d", c1, c2)
	}
	if code := do(); code != http.StatusTooManyRequests {
		t.Fatalf("third request should be rate-limited, got %d", code)
	}
}

func TestRateKeyIP(t *testing.T) {
	// sin proxy: usa el host de RemoteAddr, sin puerto → misma clave por cliente
	r1 := httptest.NewRequest(http.MethodPost, "/", nil)
	r1.RemoteAddr = "203.0.113.7:40001"
	r2 := httptest.NewRequest(http.MethodPost, "/", nil)
	r2.RemoteAddr = "203.0.113.7:59999"
	if rateKeyIP(r1, false) != "203.0.113.7" || rateKeyIP(r1, false) != rateKeyIP(r2, false) {
		t.Fatal("direct: key must be the port-less host, stable across ports")
	}
	// detrás de proxy: el cliente NO puede rotar la clave con un XFF falso — se toma
	// la última entrada (la que agregó Caddy = peer real).
	rp := httptest.NewRequest(http.MethodPost, "/", nil)
	rp.RemoteAddr = "10.0.0.2:8080" // Caddy
	rp.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.9")
	if got := rateKeyIP(rp, true); got != "198.51.100.9" {
		t.Fatalf("proxied: expected the real (last) client IP, got %q", got)
	}
	// un solo salto: el XFF viene sin coma y la entrada única ES la que puso Caddy.
	one := httptest.NewRequest(http.MethodPost, "/", nil)
	one.RemoteAddr = "10.0.0.2:8080"
	one.Header.Set("X-Forwarded-For", "198.51.100.9")
	if got := rateKeyIP(one, true); got != "198.51.100.9" {
		t.Fatalf("proxied single hop: got %q, want 198.51.100.9", got)
	}
	// XFF presente pero vacío: no hay IP que usar, cae a RemoteAddr sin puerto.
	blank := httptest.NewRequest(http.MethodPost, "/", nil)
	blank.RemoteAddr = "10.0.0.2:8080"
	blank.Header.Set("X-Forwarded-For", " , ")
	if got := rateKeyIP(blank, true); got != "10.0.0.2" {
		t.Fatalf("proxied blank XFF: got %q, want the proxy host 10.0.0.2", got)
	}
}

func TestRateLimiter_MapStaysBounded(t *testing.T) {
	now := time.Now()
	rl := newRateLimiter("", "rl:", 5, time.Minute)
	rl.now = func() time.Time { return now }
	ctx := t.Context()
	// floodea claves distintas y ya vencidas; el sweep debe podarlas
	for i := 0; i < rlSweepEvery*2; i++ {
		rl.record(ctx, "k"+strconv.Itoa(i))
		now = now.Add(2 * time.Minute) // cada entrada vence de inmediato
	}
	rl.mu.Lock()
	n := len(rl.hits)
	rl.mu.Unlock()
	if n > rlSweepEvery {
		t.Fatalf("map should be swept, has %d entries", n)
	}
}

// rateLimitUser cuenta por USUARIO, no por IP: todo el local sale por la misma dirección, así que
// un tope por IP castigaría al segundo cajero por lo que hizo el primero.
func TestRateLimitUsuario_CuentaPorUsuarioYNoPorIP(t *testing.T) {
	rl := newRateLimiter("", "rl-user:", 2, time.Minute)
	h := rateLimitUser(rl)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	do := func(userID int64) int {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/platform-prices/product", nil)
		req.RemoteAddr = "10.0.0.9:5555" // la MISMA IP para los dos usuarios
		req = req.WithContext(context.WithValue(req.Context(), userCtxKey, AuthUser{ID: userID}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if c1, c2 := do(7), do(7); c1 != http.StatusOK || c2 != http.StatusOK {
		t.Fatalf("las primeras dos del usuario 7 deben pasar, dieron %d y %d", c1, c2)
	}
	if code := do(7); code != http.StatusTooManyRequests {
		t.Fatalf("la tercera del usuario 7 debe frenarse, dio %d", code)
	}
	// Mismo equipo, otro cajero: su contador arranca en cero.
	if code := do(8); code != http.StatusOK {
		t.Fatalf("el usuario 8 no debe pagar el tope del 7, dio %d", code)
	}
}

// Sin usuario en el contexto no hay clave que contar. Devolver 401 y no "pasar de largo" evita que
// una ruta mal cableada —el limitador antes de RequireAuth— quede sin tope y sin que nada avise.
func TestRateLimitUsuario_SinUsuarioEs401(t *testing.T) {
	rl := newRateLimiter("", "rl-user:", 2, time.Minute)
	llamado := false
	h := rateLimitUser(rl)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		llamado = true
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/platform-prices/product", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sin usuario debe ser 401, dio %d", rec.Code)
	}
	if llamado {
		t.Fatal("el handler no debe correr sin usuario")
	}
}

// Una fecha malformada en la frontera NO puede caer al default en silencio.
//
// Antes `parseDate("2026-13-45", hace30dias)` devolvía el fallback sin avisar: un `from` mal
// escrito —o un front con un bug de formato— hacía que el reporte contestara OTROS 30 días con la
// pantalla viéndose perfecta. Es peor que un error, porque nadie audita una pantalla que se ve
// bien. El default aplica al parámetro AUSENTE, nunca al presente y malformado.
func TestUnaFechaMalformadaNoCaeAlDefault(t *testing.T) {
	base := time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

	if got, err := parseDate("", base); err != nil || !got.Equal(base) {
		t.Fatalf("ausente debe usar el default: %v, %v", got, err)
	}
	if got, err := parseDate("2026-08-01", base); err != nil || got.Format("2006-01-02") != "2026-08-01" {
		t.Fatalf("una fecha buena debe parsearse: %v, %v", got, err)
	}
	for _, malo := range []string{"2026-13-45", "ayer", "30/08/2026", "2026-08-01T00:00:00Z"} {
		if _, err := parseDate(malo, base); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%q debe rechazarse como validación, fue %v", malo, err)
		}
	}
}

// EL LÍMITE DEL MENÚ PÚBLICO CUENTA AL VISITANTE, NO A CLOUDFLARE (spec 097). Quien llama a la API es
// la Function del borde; solo con el secreto compartido se le cree la IP que reenvía. Sin él, una IP
// puesta a mano en el encabezado se ignora: si no, cualquiera elegiría con qué IP lo cuentan.
func TestPublicMenuKey(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	req := func(key, client string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/public/menus/x", nil)
		r.RemoteAddr = "172.68.1.1:443" // la IP de salida de Cloudflare
		if key != "" {
			r.Header.Set(menuEdgeKeyHeader, key)
		}
		if client != "" {
			r.Header.Set(menuClientIPHeader, client)
		}
		return r
	}
	cases := []struct {
		name, secret, key, client, want string
	}{
		{"con el secreto se cuenta al visitante", secret, secret, "201.141.10.5", "201.141.10.5"},
		{"sin secreto la IP reenviada se ignora", secret, "", "201.141.10.5", "172.68.1.1"},
		{"con secreto equivocado se ignora", secret, "x" + secret[1:], "201.141.10.5", "172.68.1.1"},
		{"sin secreto configurado nada se cree", "", secret, "201.141.10.5", "172.68.1.1"},
		{"con el secreto y una IP que no es IP se cuenta a quien llama", secret, secret, "no-soy-ip", "172.68.1.1"},
		{"con el secreto y sin IP se cuenta a quien llama", secret, secret, "", "172.68.1.1"},
		// Un /64 de IPv6 es de una sola persona: rotar la dirección dentro de él no da un tope nuevo.
		{"IPv6 cuenta por su /64", secret, secret, "2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::/64"},
		{"otra dirección del mismo /64 es la misma llave", secret, secret, "2001:db8:1:2::1", "2001:db8:1:2::/64"},
	}
	for _, c := range cases {
		if got := publicMenuKey(req(c.key, c.client), false, c.secret); got != c.want {
			t.Errorf("%s: %q, quiero %q", c.name, got, c.want)
		}
	}
}

// Un 500 del menú público no se guarda en ninguna caché: la Function o un CDN lo servirían a todos
// los visitantes del negocio. El menú y el «no existe» sí.
func TestPublicMenuCacheControl(t *testing.T) {
	if got := publicMenuCacheControl(nil); got != publicMenuCache {
		t.Fatalf("menú: %q", got)
	}
	if got := publicMenuCacheControl(fmt.Errorf("x: %w", domain.ErrNotFound)); got != publicMenuCache {
		t.Fatalf("no existe: %q", got)
	}
	if got := publicMenuCacheControl(errors.New("db caída")); got != "no-store" {
		t.Fatalf("un error del servidor se dejaría guardar: %q", got)
	}
}

// UN /64 DE IPv6 ES UN SOLO CLIENTE PARA EL LIMITADOR (spec 106). Con la dirección completa, quien
// tiene un /64 —lo normal en IPv6— rota de dirección en cada petición y nunca llega al límite: en la
// puerta pública de las plataformas, eso era escribir sin tope en el registro de avisos.
func TestRateLimitKeyGroupsIPv6By64(t *testing.T) {
	key := func(remote, xff string, proxy bool) string {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return rateLimitKey(r, proxy)
	}
	a := key("[2001:db8:1:2::1]:443", "", false)
	b := key("[2001:db8:1:2:ffff:ffff:ffff:ffff]:443", "", false)
	if a != b {
		t.Fatalf("dos direcciones del mismo /64 dan llaves distintas: %q y %q", a, b)
	}
	if c := key("[2001:db8:1:3::1]:443", "", false); c == a {
		t.Fatal("dos /64 distintos comparten llave")
	}
	if p := key("10.0.0.2:8080", "2001:db8:9:9::5", true); p != key("10.0.0.2:8080", "2001:db8:9:9::6", true) {
		t.Fatal("detrás del proxy, el /64 tampoco se agrupa")
	}
	if v4 := key("203.0.113.7:1", "", false); v4 != "203.0.113.7" {
		t.Fatalf("IPv4 cambió de llave: %q", v4)
	}
	if m := key("[::ffff:203.0.113.7]:1", "", false); m != "203.0.113.7" {
		t.Fatalf("una IPv4 mapeada en IPv6 debe ser su IPv4: %q", m)
	}
}
