package uber

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// La configuración de la integración de una tienda (spec 116): conectar con el acceso de la persona
// dueña (OAuth authorization_code, scope eats.pos_provisioning), y leer, cambiar y quitar con el de
// la app. Son las cuatro operaciones que Uber exige para verificar la integración.

var (
	// ErrGrantRejected: Uber no aceptó el código (vencido, ya usado o de otra liga de regreso).
	ErrGrantRejected = errors.New("uber: el código de autorización no se aceptó")
	// ErrStoreNotConnected: pos_data respondió 404 — la tienda no está conectada a esta app.
	ErrStoreNotConnected = errors.New("uber: la tienda no está conectada a esta app")
	// errNotFound es el 404 crudo: solo pos_data lo lee como «tienda no conectada».
	errNotFound = fmt.Errorf("%w: %s respondió HTTP 404", ErrRespuesta, NombreDeLaPlataforma)
)

const (
	provisioningScope = "eats.pos_provisioning"
	// maxStorePages acota la lista de tiendas de una cuenta: 10 páginas de 50. Una paginación que no
	// termina —la plataforma degradada— no deja la pantalla esperando para siempre.
	maxStorePages = 10
	maxPosData    = 64 << 10
)

// AuthorizeURL es la dirección de Uber donde la persona dueña inicia sesión y autoriza. Lleva el
// `state` contra CSRF y el desafío PKCE; el verificador no sale nunca del servidor.
func (c *Client) AuthorizeURL(redirectURI, state, challenge string) string {
	q := url.Values{
		"client_id": {c.clientID}, "response_type": {"code"}, "scope": {provisioningScope},
		"redirect_uri": {redirectURI}, "state": {state},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	return c.authBase + "/oauth/v2/authorize?" + q.Encode()
}

// ExchangeCode canjea el código por el acceso de la persona. Ese acceso NO entra al caché del token
// de la app: sirve solo para listar sus tiendas y conectar una, y quien lo pide lo descarta.
func (c *Client) ExchangeCode(ctx context.Context, code, redirectURI, verifier string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	form := url.Values{
		"client_id": {c.clientID}, "client_secret": {c.clientSecret},
		"grant_type": {"authorization_code"}, "redirect_uri": {redirectURI},
		"code": {code}, "code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.authBase+"/oauth/v2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("armar el canje del código: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.auth.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo canjear el código con %s", ErrUnavailable, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error == "invalid_grant" || e.Error == "access_denied" {
			return "", fmt.Errorf("%w (HTTP %d)", ErrGrantRejected, resp.StatusCode)
		}
		if e.Error == "invalid_client" || e.Error == "unauthorized_client" || e.Error == "invalid_scope" || resp.StatusCode >= 500 {
			return "", tokenError(&http.Response{StatusCode: resp.StatusCode, Body: io.NopCloser(bytes.NewReader(body))})
		}
		// Cualquier otro rechazo, sin el texto de Uber.
		return "", fmt.Errorf("%w: el canje del código respondió HTTP %d", ErrAuth, resp.StatusCode)
	}
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil || tr.AccessToken == "" {
		return "", fmt.Errorf("%w: el canje del código no trae un token", ErrRespuesta)
	}
	return tr.AccessToken, nil
}

// MerchantStores lista las tiendas de la cuenta de la persona que autorizó, con su token. Se copia
// campo por campo: los correos de contacto que también manda Uber no salen de aquí.
func (c *Client) MerchantStores(ctx context.Context, userToken string) ([]domain.MerchantStore, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*storeTimeout)
	defer cancel()
	out := []domain.MerchantStore{}
	key := ""
	for range maxStorePages {
		q := url.Values{"limit": {"50"}}
		if key != "" {
			q.Set("start_key", key)
		}
		body, err := c.call(ctx, http.MethodGet, c.apiBase+"/v1/eats/stores?"+q.Encode(), userToken, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			NextKey string `json:"next_key"`
			Stores  []struct {
				StoreID  string `json:"store_id"`
				Name     string `json:"name"`
				Location struct {
					Address string `json:"address"`
					City    string `json:"city"`
				} `json:"location"`
			} `json:"stores"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("%w: la lista de tiendas no se pudo interpretar", ErrRespuesta)
		}
		for _, s := range page.Stores {
			addr := strings.Join(nonEmpty(s.Location.Address, s.Location.City), ", ")
			out = append(out, domain.MerchantStore{ExternalStoreID: s.StoreID, Name: s.Name, Address: addr})
		}
		if page.NextKey == "" {
			break
		}
		key = page.NextKey
	}
	return out, nil
}

func nonEmpty(xs ...string) []string {
	out := []string{}
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// ActivateIntegration conecta la tienda a esta app (Activate Integration) con el acceso de la
// persona. La configuración es la que el POS ya opera: gestiona los pedidos, sin aceptar antes en
// la tableta de Uber, avisos en 1.0.0 y avisos de entrega encendidos. Sin datos personales.
func (c *Client) ActivateIntegration(ctx context.Context, userToken, storeID, integratorStoreID, brandID string) error {
	payload := map[string]any{
		"integrator_store_id":       integratorStoreID,
		"integrator_brand_id":       brandID,
		"is_order_manager":          true,
		"require_manual_acceptance": false,
		"webhooks_config": map[string]any{
			"webhooks_version":         "1.0.0",
			"delivery_status_webhooks": map[string]any{"is_enabled": true},
		},
	}
	_, err := c.posData(ctx, http.MethodPost, storeID, userToken, payload)
	return err
}

// posDataReading es lo que se lee de Retrieve Integration Config. `webhooks_config` se guarda crudo
// para mandarlo de vuelta completo al cambiar.
type posDataReading struct {
	IntegrationEnabled    *bool           `json:"integration_enabled"`
	PosIntegrationEnabled *bool           `json:"pos_integration_enabled"`
	RequireManual         bool            `json:"require_manual_acceptance"`
	WebhooksConfig        json.RawMessage `json:"webhooks_config"`
}

func (r posDataReading) ordersEnabled() bool {
	if r.IntegrationEnabled != nil {
		return *r.IntegrationEnabled
	}
	return r.PosIntegrationEnabled != nil && *r.PosIntegrationEnabled
}

func (c *Client) readPosData(ctx context.Context, storeID string) (posDataReading, error) {
	var r posDataReading
	if !domain.ValidMerchantStoreID(storeID) {
		return r, fmt.Errorf("%w: id de tienda inválido", ErrRespuesta)
	}
	tok, err := c.token(ctx)
	if err != nil {
		return r, err
	}
	body, err := c.posData(ctx, http.MethodGet, storeID, tok, nil)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return r, fmt.Errorf("%w: la configuración de la tienda no es JSON", ErrRespuesta)
	}
	return r, nil
}

// IntegrationConfig lee la configuración de la integración (Retrieve Integration Config).
func (c *Client) IntegrationConfig(ctx context.Context, storeID string) (domain.PlatformIntegration, error) {
	r, err := c.readPosData(ctx, storeID)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	var wc struct {
		Delivery struct {
			IsEnabled bool `json:"is_enabled"`
		} `json:"delivery_status_webhooks"`
	}
	_ = json.Unmarshal(r.WebhooksConfig, &wc)
	return domain.PlatformIntegration{
		OrdersEnabled: r.ordersEnabled(), DeliveryNotices: wc.Delivery.IsEnabled,
		ManualAcceptance: r.RequireManual,
	}, nil
}

// UpdateIntegration cambia recibir pedidos y los avisos de entrega (Update Integration Config). Lee
// antes, porque el PATCH reemplaza `webhooks_config` completo: se manda tal cual se leyó, con solo
// `delivery_status_webhooks.is_enabled` cambiado; lo que el POS no conoce viaja intacto. Al encender
// (o si Uber ya no trae webhooks_version) se manda el objeto completo. nil = no cambiar ese valor,
// salvo los avisos al encender desde apagado, que se piden encendidos (#471).
func (c *Client) UpdateIntegration(ctx context.Context, storeID string, ordersEnabled, deliveryNotices *bool) error {
	r, err := c.readPosData(ctx, storeID)
	if err != nil {
		return err
	}
	enabled := r.ordersEnabled()
	if ordersEnabled != nil {
		enabled = *ordersEnabled
	}
	payload := map[string]any{"integration_enabled": enabled}
	var wc map[string]json.RawMessage
	if len(r.WebhooksConfig) > 0 && string(r.WebhooksConfig) != "null" {
		if err := json.Unmarshal(r.WebhooksConfig, &wc); err != nil {
			return fmt.Errorf("%w: webhooks_config no es un objeto", ErrRespuesta)
		}
	}
	// Medido en el sandbox (issue #471): al apagar, Uber deja los avisos de entrega en false y el GET
	// ya no recuerda el valor anterior. Encender desde apagado los pide encendidos, que es lo que el
	// POS soporta; si el mismo cambio pide otra cosa, gana lo pedido.
	if enabled && !r.ordersEnabled() && deliveryNotices == nil {
		on := true
		deliveryNotices = &on
	}
	if deliveryNotices != nil {
		if wc == nil {
			wc = map[string]json.RawMessage{}
		}
		var d map[string]json.RawMessage
		if raw, ok := wc["delivery_status_webhooks"]; ok {
			if err := json.Unmarshal(raw, &d); err != nil {
				return fmt.Errorf("%w: delivery_status_webhooks no es un objeto", ErrRespuesta)
			}
		}
		if d == nil {
			d = map[string]json.RawMessage{}
		}
		d["is_enabled"], _ = json.Marshal(*deliveryNotices)
		wc["delivery_status_webhooks"], _ = json.Marshal(d)
	}
	// Solo al encender de verdad, o si la lectura ya no trae webhooks_version: con la tienda operando,
	// un cambio de avisos no debe pisar lo que quien administra puso en Uber.
	_, hasVersion := wc["webhooks_version"]
	if enabled && (!r.ordersEnabled() || !hasVersion) {
		// Medido en el sandbox (issue #467): tras apagar, Uber devuelve la tienda sin is_order_manager
		// ni webhooks_version, y un PATCH sin ellos responde 204 sin cambiar nada. Al encender va el
		// objeto completo, sin depender de lo que devuelva el GET.
		payload["is_order_manager"] = true
		payload["require_manual_acceptance"] = false
		if wc == nil {
			wc = map[string]json.RawMessage{}
		}
		wc["webhooks_version"] = json.RawMessage(`"1.0.0"`)
		for _, block := range []string{"schedule_order_webhooks", "order_release_webhooks", "delivery_status_webhooks"} {
			if _, ok := wc[block]; !ok {
				wc[block] = json.RawMessage(`{"is_enabled":false}`)
			}
		}
	}
	if wc != nil {
		payload["webhooks_config"] = wc
	}
	tok, err := c.token(ctx)
	if err != nil {
		return err
	}
	_, err = c.posData(ctx, http.MethodPatch, storeID, tok, payload)
	return err
}

// RemoveIntegration quita la app de la tienda (Remove Integration). Uber le retira el acceso a esta
// app; no se deshace sin que la persona dueña vuelva a conectar.
func (c *Client) RemoveIntegration(ctx context.Context, storeID string) error {
	if !domain.ValidMerchantStoreID(storeID) {
		return fmt.Errorf("%w: id de tienda inválido", ErrRespuesta)
	}
	tok, err := c.token(ctx)
	if err != nil {
		return err
	}
	_, err = c.posData(ctx, http.MethodDelete, storeID, tok, nil)
	return err
}

func (c *Client) posData(ctx context.Context, method, storeID, tok string, payload any) ([]byte, error) {
	if !domain.ValidMerchantStoreID(storeID) {
		return nil, fmt.Errorf("%w: id de tienda inválido", ErrRespuesta)
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	body, err := c.call(ctx, method, c.apiBase+"/v1/eats/stores/"+storeID+"/pos_data", tok, payload)
	if errors.Is(err, errNotFound) {
		return nil, ErrStoreNotConnected
	}
	return body, err
}

// call hace una petición a la API con el token dado y traduce la respuesta. El cuerpo de un error
// se lee acotado y NUNCA se devuelve: es texto de un tercero.
func (c *Client) call(ctx context.Context, method, target, tok string, payload any) ([]byte, error) {
	var rd io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("armar la petición: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, fmt.Errorf("armar la petición: %w", err)
	}
	// Sin Accept-Encoding a mano: net/http ya pide gzip y lo descomprime solo; puesto a mano, deja de
	// descomprimir y el JSON llega ilegible.
	req.Header.Set("Authorization", "Bearer "+tok)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo hablar con %s", ErrUnavailable, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytesDeTiendas))
	if err != nil {
		return nil, fmt.Errorf("%w: respuesta cortada", ErrUnavailable)
	}
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		logCallFailure(ctx, method, req.URL.Path, resp.StatusCode, body)
	}
	switch code := resp.StatusCode; {
	case code < 300:
		return body, nil
	case code == http.StatusNotFound:
		return nil, errNotFound
	case code == http.StatusForbidden && errorCode(body) == "user_not_allowed":
		return nil, fmt.Errorf("%w: %w (HTTP 403)", ErrAuth, ErrStoreRoleRequired)
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return nil, fmt.Errorf("%w: %s rechazó el acceso (HTTP %d)", ErrAuth, NombreDeLaPlataforma, code)
	case code >= 500, code == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%w: %s respondió HTTP %d", ErrUnavailable, NombreDeLaPlataforma, code)
	default:
		return nil, fmt.Errorf("%w: %s respondió HTTP %d", ErrRespuesta, NombreDeLaPlataforma, code)
	}
}

// logCallFailure deja en el journal lo que Uber contestó, que de otro modo se descarta y deja un
// 422 sin causa. Solo code y message, acotados: el cuerpo entero es texto de un tercero. El 404 se
// excluye porque es un resultado normal («la tienda no está conectada»).
func logCallFailure(ctx context.Context, method, path string, status int, body []byte) {
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e) // cuerpo que no es JSON: se registra solo el status
	slog.WarnContext(ctx, "platform_call_failed", "platform", "uber", "method", method, "path", path,
		"status", status, "code", clip(e.Code, 200), "message", clip(e.Message, 200))
}

// errorCode lee solo el `code` del cuerpo de error de Uber; el message nunca sale de aquí.
func errorCode(body []byte) string {
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &e)
	return e.Code
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
