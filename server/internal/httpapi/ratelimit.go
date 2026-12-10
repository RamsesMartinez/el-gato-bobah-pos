package httpapi

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
)

// rlSweepEvery bounds the in-memory fallback map: every N writes we drop expired windows, so
// a flood of distinct keys (random usernames/IPs) can't grow memory without limit.
const rlSweepEvery = 1024

// rateLimiter is a fixed-window counter keyed by an arbitrary string (IP, username, or user
// id). Backed by Redis when REDIS_URL is set, so counters survive a restart and are shared
// across replicas — same degrade-gracefully pattern as cache.MenuCache: rdb == nil falls back
// to an in-memory map (dev without Redis, and what the plain unit tests exercise).
// Redis errors fail OPEN (never lock everyone out because the cache hiccuped) and log a
// security event so it's visible — same convention as the HIBP check.
type rateLimiter struct {
	rdb    *redis.Client
	prefix string // namespaces this limiter's keys in Redis (authFails vs authIPs share one instance)

	mu     sync.Mutex
	hits   map[string]*rlWindow
	max    int
	window time.Duration
	writes int
	now    func() time.Time
}

type rlWindow struct {
	count int
	reset time.Time
}

// newRateLimiter builds a limiter under prefix. redisURL empty or unparsable → in-memory only.
func newRateLimiter(redisURL, prefix string, max int, window time.Duration) *rateLimiter {
	rl := &rateLimiter{
		prefix: prefix,
		hits:   make(map[string]*rlWindow),
		max:    max,
		window: window,
		now:    time.Now,
	}
	if redisURL == "" {
		return rl
	}
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return rl
	}
	rl.rdb = redis.NewClient(opt)
	return rl
}

// blocked reports whether key has reached the limit within the current window. Read-only: it
// never creates or extends a window (record does that).
func (rl *rateLimiter) blocked(ctx context.Context, key string) bool {
	if rl.rdb != nil {
		n, err := rl.rdb.Get(ctx, rl.prefix+key).Int()
		if err != nil {
			if err != redis.Nil {
				logging.SecurityEvent(ctx, "ratelimit_redis_error", "op", "get", "error", err.Error())
			}
			return false // fail open: down or no-hits-yet ≠ blocked
		}
		return n >= rl.max
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	w := rl.hits[key]
	if w == nil {
		return false
	}
	if rl.now().After(w.reset) {
		delete(rl.hits, key)
		return false
	}
	return w.count >= rl.max
}

// recordAndOver cuenta un intento y dice si YA pasó del tope, en una sola operación.
//
// Existe porque `blocked` + `record` son dos pasos y entre ellos cabe una carrera: 300 peticiones
// simultáneas con el mismo token leen todas un contador por debajo del tope, todas pasan, y el
// control promete un número que no cumple. Con el valor de retorno del INCR no hay hueco.
//
// Y aquí el error de Redis es BLOQUEO, no paso libre — al revés que `blocked`. En el login,
// fallar abierto existe para no dejar a nadie fuera del sistema; en la medición no hay nadie a
// quien dejar fuera: perder mediciones mientras Redis está caído cuesta cero, y quedarse sin tope
// cuesta el disco del VPS.
func (rl *rateLimiter) recordAndOver(ctx context.Context, key string, max int) bool {
	if rl.rdb != nil {
		fullKey := rl.prefix + key
		pipe := rl.rdb.Pipeline()
		incr := pipe.Incr(ctx, fullKey)
		pipe.ExpireNX(ctx, fullKey, rl.window)
		if _, err := pipe.Exec(ctx); err != nil {
			logging.SecurityEvent(ctx, "ratelimit_redis_error", "op", "record_and_over", "error", err.Error())
			return true // fail closed
		}
		return incr.Val() > int64(max)
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	w := rl.hits[key]
	if w == nil || now.After(w.reset) {
		w = &rlWindow{reset: now.Add(rl.window)}
		rl.hits[key] = w
	}
	w.count++
	return w.count > max
}

// record counts one attempt against key. Fixed window: the TTL is set only on the FIRST hit
// (ExpireNX) so a steady stream of attempts doesn't keep pushing the window forward forever.
func (rl *rateLimiter) record(ctx context.Context, key string) {
	if rl.rdb != nil {
		fullKey := rl.prefix + key
		pipe := rl.rdb.Pipeline()
		pipe.Incr(ctx, fullKey)
		pipe.ExpireNX(ctx, fullKey, rl.window)
		if _, err := pipe.Exec(ctx); err != nil {
			logging.SecurityEvent(ctx, "ratelimit_redis_error", "op", "record", "error", err.Error())
		}
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	if rl.writes++; rl.writes >= rlSweepEvery {
		rl.writes = 0
		for k, w := range rl.hits {
			if now.After(w.reset) {
				delete(rl.hits, k)
			}
		}
	}
	w := rl.hits[key]
	if w == nil || now.After(w.reset) {
		rl.hits[key] = &rlWindow{count: 1, reset: now.Add(rl.window)}
		return
	}
	w.count++
}

// reset clears a key — call after a successful auth so a legitimate user who
// mistyped once isn't punished, and to release an account lock on success.
func (rl *rateLimiter) reset(ctx context.Context, key string) {
	if rl.rdb != nil {
		if err := rl.rdb.Del(ctx, rl.prefix+key).Err(); err != nil {
			logging.SecurityEvent(ctx, "ratelimit_redis_error", "op", "reset", "error", err.Error())
		}
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.hits, key)
}

// retryAfter returns whole seconds until key's window resets (for the header).
func (rl *rateLimiter) retryAfter(ctx context.Context, key string) int {
	if rl.rdb != nil {
		d, err := rl.rdb.TTL(ctx, rl.prefix+key).Result()
		if err != nil || d <= 0 {
			return 0
		}
		return int(d.Seconds()) + 1
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	w := rl.hits[key]
	if w == nil {
		return 0
	}
	if d := w.reset.Sub(rl.now()); d > 0 {
		return int(d.Seconds()) + 1
	}
	return 0
}

// rateKeyIP resolves the client IP to key the per-IP throttle on. RemoteAddr always
// carries a port, so we strip it. Behind Caddy (behindProxy) RemoteAddr is the proxy,
// not the client — Caddy appends the real peer as the LAST X-Forwarded-For entry, so
// that's the spoof-resistant client IP (a client-sent XFF ends up to its left).
// ponytail: assumes exactly one trusted proxy (Caddy). If you add another hop, switch
// to a trusted-proxy allowlist.
func rateKeyIP(r *http.Request, behindProxy bool) string {
	if behindProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// CutLast (Go 1.27) deja el último elemento sin partir la lista completa: con un
			// solo proxy de confianza esa es la única entrada que no puede falsear el cliente.
			// Sin coma, `last` es el XFF entero — el caso de un salto único.
			last := xff
			if _, after, found := strings.CutLast(xff, ","); found {
				last = after
			}
			if ip := strings.TrimSpace(last); ip != "" {
				return ip
			}
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// rateLimitKey is the per-IP throttle key: rateKeyIP grouped by ipBucket. Va aparte de rateKeyIP
// porque la bitácora guarda la IP completa como evidencia, y "2001:db8::/64" no es una IP.
func rateLimitKey(r *http.Request, behindProxy bool) string {
	return ipBucket(rateKeyIP(r, behindProxy))
}

// ipBucket groups an IPv6 address by its /64: quien tiene un /64 —lo normal en IPv6— podría rotar
// de dirección en cada petición y nunca llegar al límite (spec 106). Una IPv4, también la mapeada
// en IPv6, se queda tal cual.
func ipBucket(s string) string {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return s
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	p, err := addr.Prefix(64)
	if err != nil {
		return s
	}
	return p.String()
}

// rateLimit is a per-IP request throttle. It counts EVERY request so a flood (login
// spray, bcrypt-CPU DoS, refresh hammering) trips before the handler runs. Scope it to
// the sensitive endpoints (login/refresh/forgot/reset) so routine ops (pin-switch, me) aren't
// throttled; account-targeted guessing is caught separately by the per-account limiter.
// webhookMax: avisos por minuto y por IP que se aceptan en la puerta pública. Un local con mucho
// movimiento no pasa de decenas de pedidos por hora, así que 300 por minuto son dos órdenes de
// magnitud de margen. El número existe para que una ráfaga no cueste una escritura por vuelta, no
// para racionar pedidos.
const webhookMax = 300

// publicMenuMax: peticiones por minuto y por visitante al menú público (spec 097). Al menú llega la
// Function del borde solo cuando su caché venció (una vez por minuto, por negocio y por centro de
// datos), así que 120 es para quien llama directo; un visitante real ni se acerca.
const publicMenuMax = 120

// Encabezados con los que la Function del menú le dice a la API a quién está atendiendo.
const (
	menuEdgeKeyHeader  = "X-Menu-Edge-Key"
	menuClientIPHeader = "X-Menu-Client-IP"
)

// publicMenuKey es la llave del límite del menú público. A la API la llama la Function del borde, y
// por IP la API solo vería la de Cloudflare: todo un centro de datos compartiría el tope. Con el
// secreto compartido (comparado en tiempo constante) se cree la IP del visitante que la Function
// reenvía; sin él, o si lo reenviado no es una IP, se cuenta a quien llama, como en cualquier ruta.
func publicMenuKey(r *http.Request, behindProxy bool, edgeKey string) string {
	if edgeKey != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(menuEdgeKeyHeader)), []byte(edgeKey)) == 1 {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get(menuClientIPHeader))); ip != nil {
			// IPv6 por su /64: es lo que recibe una sola conexión, y contar la dirección completa
			// dejaría que alguien rote dentro de su bloque y estrene tope en cada petición.
			if ip.To4() == nil {
				return (&net.IPNet{IP: ip.Mask(net.CIDRMask(64, 128)), Mask: net.CIDRMask(64, 128)}).String()
			}
			return ip.String()
		}
	}
	return rateLimitKey(r, behindProxy)
}

// rateLimitPublicMenu es rateLimit con la llave del menú público.
func rateLimitPublicMenu(rl *rateLimiter, behindProxy bool, edgeKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			key := publicMenuKey(r, behindProxy, edgeKey)
			if rl.blocked(ctx, key) {
				tooManyRequests(w, rl.retryAfter(ctx, key))
				return
			}
			rl.record(ctx, key)
			next.ServeHTTP(w, r)
		})
	}
}

func rateLimit(rl *rateLimiter, behindProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			ip := rateLimitKey(r, behindProxy)
			if rl.blocked(ctx, ip) {
				tooManyRequests(w, rl.retryAfter(ctx, ip))
				return
			}
			rl.record(ctx, ip)
			next.ServeHTTP(w, r)
		})
	}
}

// rateLimitUser acota un grupo de rutas POR USUARIO autenticado, no por IP.
//
// Por IP no sirve aquí: todo el local sale por la misma dirección, así que el segundo cajero
// pagaría el tope del primero. La clave es el id del usuario, que ya viene del token.
//
// Sin usuario en el contexto responde 401 en vez de dejar pasar: si alguien cablea el limitador
// antes de RequireAuth, la ruta queda sin tope y nada lo delata. Fallar cerrado hace que ese error
// de orden se note en el primer request.
func rateLimitUser(rl *rateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			u, ok := userFrom(ctx)
			if !ok {
				Error(w, domain.ErrUnauthorized)
				return
			}
			key := strconv.FormatInt(u.ID, 10)
			if rl.blocked(ctx, key) {
				logging.SecurityEvent(ctx, "rate_limited_user", "user_id", u.ID, "path", r.URL.Path, "ip", clientIP(r))
				tooManyRequests(w, rl.retryAfter(ctx, key))
				return
			}
			rl.record(ctx, key)
			next.ServeHTTP(w, r)
		})
	}
}

// maxBody caps every request body so a huge payload can't exhaust memory. SSE and
// other GETs carry no body, so this is transparent to them. 1 MiB is ample for POS
// orders (the biggest payload).
func maxBody(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, n)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func tooManyRequests(w http.ResponseWriter, retryAfterSec int) {
	if retryAfterSec > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
	}
	Error(w, domain.ErrTooManyRequests)
}
