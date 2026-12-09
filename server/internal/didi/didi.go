// Package didi habla con la API de DiDi Food: token de cada tienda, enlace de autorización, leer el
// menú, y confirmar o cancelar un pedido. Nada más (ver allowedCalls).
//
// Como internal/uber, el conocimiento de una API ajena vive aquí, sin base de datos ni lógica de
// negocio (principio I). Los nombres de campos y códigos vienen de la documentación de DiDi, citada
// por sección; su texto no se copia al repositorio.
package didi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// BaseURL es el host de la API de DiDi. Es el mismo para la app de prueba y la «en directo»: lo que
// cambia es la app (DIDI_ENV), no el host.
const BaseURL = "https://openapi.didi-food.com"

var (
	// ErrCredentialsRejected: DiDi no reconoce el App ID o el App Secret.
	ErrCredentialsRejected = errors.New("didi: credenciales rechazadas")
	// ErrShopNotAuthorized: esa tienda no tiene token: no se autorizó o se desautorizó en DiDi.
	ErrShopNotAuthorized = errors.New("didi: la tienda no está autorizada")
	// ErrTokenCooldown: hace falta token y DiDi no deja pedirlo más de una vez cada 30 s.
	ErrTokenCooldown = errors.New("didi: hay que esperar para volver a pedir el token")
	// ErrUnavailable: DiDi no respondió o respondió algo que no es su JSON.
	ErrUnavailable = errors.New("didi: no respondió")
	// ErrRejected: DiDi respondió con un errno distinto de 0.
	ErrRejected = errors.New("didi: rechazó la operación")
)

// Códigos de DiDi (secciones Get Authtoken y Refresh Authtoken).
const (
	errnoParam        = 10002
	errnoTokenFailed  = 10100
	errnoNoToken      = 10101
	errnoTokenExpired = 10102
	errnoGetAppFailed = 14103
	errnoNoApp        = 14105
	errnoBadSecret    = 14106
)

const (
	// tokenMargin: un token que vence en menos de esto se vuelve a pedir antes de usarlo, para no
	// confirmar un pedido con un token que muere a media llamada.
	tokenMargin = 10 * time.Minute
	// tokenCooldown: DiDi limita la interfaz de token a una llamada cada 30 s.
	tokenCooldown = 30 * time.Second
	// verifyShop es la tienda con la que se comprueban las credenciales: no existe, y DiDi distingue
	// «la app o el secreto están mal» de «esa tienda no tiene token».
	verifyShop = "egb-verificar-credenciales"
)

// Client es el cliente de UNA app de DiDi (una empresa). Guarda el token de cada tienda en memoria:
// la lectura del token no tiene efectos y se puede repetir, así que no se guarda en la base.
type Client struct {
	appID, secret string
	base          *url.URL
	http          *http.Client
	now           func() time.Time

	mu    sync.Mutex
	shops map[string]*shopToken
}

type shopToken struct {
	// mu serializa la obtención del token de ESTA tienda: N pedidos simultáneos hacen una sola
	// petición, que es lo que pide el límite de DiDi.
	mu       sync.Mutex
	token    string
	expires  time.Time
	lastCall time.Time
	lastErr  error
}

// New arma el cliente de una app de DiDi.
func New(appID, secret string) (*Client, error) {
	return newClient(appID, secret, BaseURL, nil)
}

func newClient(appID, secret, base string, rt http.RoundTripper) (*Client, error) {
	if _, err := strconv.ParseUint(appID, 10, 64); err != nil {
		return nil, fmt.Errorf("didi: el App ID es un entero: %w", domain.ErrValidation)
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	return &Client{
		appID: appID, secret: secret, base: u,
		// 4 s por llamada: el webhook ya respondió, pero la confirmación entera (token + confirmar)
		// tiene que caber varias veces en la ventana de 5 minutos de DiDi.
		http:  &http.Client{Timeout: 4 * time.Second, Transport: guarded(u.Host, rt)},
		now:   time.Now,
		shops: map[string]*shopToken{},
	}, nil
}

type envelope struct {
	Errno int             `json:"errno"`
	Data  json.RawMessage `json:"data"`
}

// call hace la petición y devuelve `data`. Los errores NUNCA llevan la URL: Get Authtoken manda el
// app_secret en el query string, y el error de net/http la imprime completa.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, error) {
	u := *c.base
	u.Path = path
	u.RawQuery = query.Encode()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rdr)
	if err != nil {
		return nil, fmt.Errorf("didi %s: armar la petición: %w", path, ErrUnavailable)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("didi %s: %w", path, ctx.Err())
		}
		return nil, fmt.Errorf("didi %s: %w", path, ErrUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("didi %s: leer la respuesta: %w", path, ErrUnavailable)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("didi %s: HTTP %d sin JSON: %w", path, resp.StatusCode, ErrUnavailable)
	}
	if env.Errno != 0 {
		return nil, &apiError{path: path, errno: env.Errno}
	}
	return env.Data, nil
}

// apiError es un errno de DiDi. El mensaje de DiDi no se guarda: puede traer datos del pedido.
type apiError struct {
	path  string
	errno int
}

func (e *apiError) Error() string { return fmt.Sprintf("didi %s: errno %d", e.path, e.errno) }
func (e *apiError) Is(target error) bool {
	switch target {
	case ErrRejected:
		return true
	case ErrCredentialsRejected:
		return e.errno == errnoNoApp || e.errno == errnoBadSecret || e.errno == errnoGetAppFailed
	case ErrShopNotAuthorized:
		return e.errno == errnoNoToken
	}
	return false
}

func errnoOf(err error) int {
	var e *apiError
	if errors.As(err, &e) {
		return e.errno
	}
	return 0
}

func (c *Client) tokenQuery(shop string) url.Values {
	return url.Values{"app_id": {c.appID}, "app_secret": {c.secret}, "app_shop_id": {shop}}
}

// Verify comprueba App ID y App Secret pidiendo el token de una tienda que no existe: con la app y el
// secreto buenos DiDi contesta «esa tienda no tiene token»; con uno malo, «app_id no existe» o
// «app_secret incorrecto».
func (c *Client) Verify(ctx context.Context) error {
	_, err := c.call(ctx, http.MethodGet, "/v1/auth/authtoken/get", c.tokenQuery(verifyShop), nil)
	switch n := errnoOf(err); {
	case err == nil, n == errnoNoToken, n == errnoTokenFailed, n == errnoTokenExpired, n == errnoParam:
		return nil
	default:
		return err
	}
}

func (c *Client) shop(id string) *shopToken {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.shops[id]
	if s == nil {
		s = &shopToken{}
		c.shops[id] = s
	}
	return s
}

// Token devuelve el token vigente de la tienda y su vencimiento. Lo pide a DiDi solo si no hay uno
// que dure más de tokenMargin; si DiDi dice que venció, lo renueva y lo vuelve a pedir.
func (c *Client) Token(ctx context.Context, shop string) (string, time.Time, error) {
	s := c.shop(shop)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := c.now()
	if s.token != "" && now.Before(s.expires.Add(-tokenMargin)) {
		return s.token, s.expires, nil
	}
	if !s.lastCall.IsZero() && now.Sub(s.lastCall) < tokenCooldown {
		// Dentro del límite de DiDi: si hay un token aún vigente se usa aunque esté cerca de vencer.
		if s.token != "" && now.Before(s.expires) {
			return s.token, s.expires, nil
		}
		if s.lastErr != nil {
			return "", time.Time{}, s.lastErr
		}
		return "", time.Time{}, ErrTokenCooldown
	}
	s.lastCall = now
	tok, exp, err := c.fetchToken(ctx, shop)
	if errnoOf(err) == errnoTokenExpired {
		if _, rerr := c.call(ctx, http.MethodGet, "/v1/auth/authtoken/refresh", c.tokenQuery(shop), nil); rerr != nil {
			err = rerr
		} else {
			tok, exp, err = c.fetchToken(ctx, shop)
		}
	}
	s.lastErr = err
	if err != nil {
		s.token = ""
		return "", time.Time{}, err
	}
	s.token, s.expires = tok, exp
	return tok, exp, nil
}

func (c *Client) fetchToken(ctx context.Context, shop string) (string, time.Time, error) {
	data, err := c.call(ctx, http.MethodGet, "/v1/auth/authtoken/get", c.tokenQuery(shop), nil)
	if err != nil {
		return "", time.Time{}, err
	}
	var d struct {
		Token   string `json:"auth_token"`
		Expires int64  `json:"token_expiration_time"`
	}
	if err := json.Unmarshal(data, &d); err != nil || d.Token == "" {
		return "", time.Time{}, fmt.Errorf("didi token: respuesta sin token: %w", ErrUnavailable)
	}
	return d.Token, time.Unix(d.Expires, 0).UTC(), nil
}

// forget olvida el token de la tienda: DiDi lo dio por vencido aunque nuestro reloj diga otra cosa
// (otra versión de la API pudo renovarlo durante una subida).
func (c *Client) forget(shop string) {
	s := c.shop(shop)
	s.mu.Lock()
	s.token = ""
	s.lastCall = time.Time{}
	s.mu.Unlock()
}

// withToken hace una llamada con el token de la tienda y, si DiDi dice que el token no sirve, lo
// olvida y la repite UNA vez con uno nuevo.
func (c *Client) withToken(ctx context.Context, shop string, do func(token string) (json.RawMessage, error)) (json.RawMessage, error) {
	tok, _, err := c.Token(ctx, shop)
	if err != nil {
		return nil, err
	}
	data, err := do(tok)
	if n := errnoOf(err); n == errnoTokenExpired || n == errnoNoToken || n == errnoTokenFailed {
		c.forget(shop)
		if tok, _, err = c.Token(ctx, shop); err != nil {
			return nil, err
		}
		data, err = do(tok)
	}
	return data, err
}

// AuthorizationURL pide a DiDi el enlace donde el gerente de la tienda autoriza ligarla a esta app
// con el identificador propio del POS (sección Get Authorization Web Page).
func (c *Client) AuthorizationURL(ctx context.Context, shop string) (string, error) {
	data, err := c.call(ctx, http.MethodPost, "/v1/auth/authorizationpage/getUrl", nil, map[string]any{
		"app_id": json.Number(c.appID), "app_shop_id": shop,
	})
	if err != nil {
		return "", err
	}
	var d struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &d); err != nil || !strings.HasPrefix(d.URL, "https://") {
		return "", fmt.Errorf("didi enlace: respuesta sin URL https: %w", ErrUnavailable)
	}
	return d.URL, nil
}

// Confirm acepta el pedido ante DiDi. El order_id viaja como ENTERO exacto (json.Number): como texto
// o como float64, DiDi no lo encuentra o encuentra otro.
func (c *Client) Confirm(ctx context.Context, shop, orderID string) error {
	_, err := c.withToken(ctx, shop, func(tok string) (json.RawMessage, error) {
		return c.call(ctx, http.MethodPost, "/v1/order/order/confirm", nil, map[string]any{
			"auth_token": tok, "order_id": json.Number(orderID),
		})
	})
	return err
}

// Cancel cancela el pedido ante DiDi con su reason_id (ver domain.DiDiCancelReason).
func (c *Client) Cancel(ctx context.Context, shop, orderID string, reasonID int, reason string) error {
	_, err := c.withToken(ctx, shop, func(tok string) (json.RawMessage, error) {
		return c.call(ctx, http.MethodPost, "/v1/order/order/cancel", nil, map[string]any{
			"auth_token": tok, "order_id": json.Number(orderID), "reason_id": reasonID, "reason": reason,
		})
	})
	return err
}

// Menu lee el menú publicado de la tienda (Get Store Menu Details) para emparejarlo: los
// `app_item_id` son los mismos que traen los renglones de los pedidos.
func (c *Client) Menu(ctx context.Context, shop string) ([]domain.ItemDePlataforma, error) {
	data, err := c.withToken(ctx, shop, func(tok string) (json.RawMessage, error) {
		return c.call(ctx, http.MethodGet, "/v3/item/item/list", url.Values{"auth_token": {tok}}, nil)
	})
	if err != nil {
		return nil, err
	}
	var d struct {
		Items []struct {
			ID       string `json:"app_item_id"`
			Name     string `json:"item_name"`
			Price    int64  `json:"price"`
			Status   int    `json:"status"`
			Separate bool   `json:"is_sold_separately"`
		} `json:"items"`
		Groups []struct {
			ID   string `json:"app_modifier_group_id"`
			Name string `json:"modifier_group_name"`
		} `json:"modifier_groups"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("didi menú: %w", ErrUnavailable)
	}
	out := make([]domain.ItemDePlataforma, 0, len(d.Items)+len(d.Groups))
	for _, it := range d.Items {
		if it.ID == "" {
			continue
		}
		failKind := domain.ItemOpcion
		if it.Separate {
			failKind = domain.ItemPlatillo
		}
		out = append(out, domain.ItemDePlataforma{ID: it.ID, Clase: failKind, Nombre: it.Name, Centavos: it.Price, Activo: it.Status == 1})
	}
	for _, g := range d.Groups {
		if g.ID == "" {
			continue
		}
		out = append(out, domain.ItemDePlataforma{ID: g.ID, Clase: domain.ItemGrupo, Nombre: g.Name, Activo: true})
	}
	return out, nil
}

// FailureKind traduce el error a la clase que se guarda (nunca el mensaje).
func FailureKind(err error) domain.ClaseDeFallo {
	switch {
	case errors.Is(err, ErrCredentialsRejected), errors.Is(err, ErrShopNotAuthorized):
		return domain.FalloAuthRechazada
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrTokenCooldown),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return domain.FalloTiempoAgotado
	default:
		return domain.FalloRespuestaInvalida
	}
}
