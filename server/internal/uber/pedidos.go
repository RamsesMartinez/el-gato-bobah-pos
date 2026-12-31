package uber

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// maxBytesDeDetalle acota el detalle de UN pedido. Un pedido con cincuenta renglones y sus opciones
// no llega a 100 KB; el techo es holgado y su razón de ser es que una respuesta degradada no se
// decodifique entera en memoria, igual que el del menú.
const maxBytesDeDetalle = 1 << 20

// TraerDetalleDePedido pide el pedido completo SIGUIENDO la liga que entrega el aviso.
//
// La liga NO se arma a mano, y eso no es estilo: el aviso trae un `resource_href` y ése es el
// contrato. Adivinar la ruta es lo que nos dio 404 en siete formas distintas buscando el detalle de
// un pedido, y el día que la plataforma cambie la forma de esa URL, seguir la liga sigue
// funcionando.
//
// LA LIGA VIENE DENTRO DEL CUERPO QUE MANDA QUIEN LLAMA, así que se verifica antes de seguirla.
// Seguirla a ciegas convierte esta API en un cliente que pide lo que le digan: quien consiga que se
// procese un aviso apunta la liga a una dirección interna y usa el servidor como sonda de la red.
// Por eso se exige el host de la plataforma, y por eso la comparación es por host exacto.
//
// Devuelve el cuerpo CRUDO. Interpretarlo es del dominio, y guardarlo tal cual es lo único desde lo
// cual se puede corregir un mapeo equivocado días después, cuando la plataforma ya no entregue ese
// pedido.
func (c *Client) TraerDetalleDePedido(ctx context.Context, liga string) ([]byte, error) {
	destino, err := c.ligaDeLaPlataforma(liga)
	if err != nil {
		return nil, err
	}
	return c.getOrder(ctx, destino)
}

// getOrder lee un pedido de una dirección ya verificada y devuelve su cuerpo crudo.
func (c *Client) getOrder(ctx context.Context, destino string) ([]byte, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, destino, nil)
	if err != nil {
		return nil, fmt.Errorf("armar la lectura del pedido: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo traer el pedido de %s", ErrRespuesta, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%w: %s rechazó el token al traer un pedido", ErrAuth, NombreDeLaPlataforma)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: %s respondió HTTP %d al detalle del pedido", ErrRespuesta, NombreDeLaPlataforma, resp.StatusCode)
	}

	crudo, err := io.ReadAll(io.LimitReader(resp.Body, maxBytesDeDetalle))
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo leer el detalle del pedido", ErrRespuesta)
	}
	if !json.Valid(crudo) {
		// Puede ser un cuerpo truncado por el techo o una respuesta degradada. En los dos casos, lo
		// que NO se hace es guardarlo como si fuera un pedido: un detalle a medias mapea renglones
		// de menos y el cliente recibe comida incompleta.
		return nil, fmt.Errorf("%w: el detalle del pedido no es JSON completo", ErrRespuesta)
	}
	return crudo, nil
}

// AceptarPedido le confirma a la plataforma que el pedido se va a preparar.
//
// Es UNA de las dos únicas escrituras de todo este paquete, y pasa por la lista blanca del
// transporte. `pickupTime` es cuándo estará listo, si se sabe; vacío deja que la plataforma use su
// estimación.
func (c *Client) AceptarPedido(ctx context.Context, pedidoID, referenciaPropia string) error {
	cuerpo := map[string]any{"reason": "accepted"}
	if referenciaPropia != "" {
		// El folio del POS viaja a la plataforma para poder conciliar después sin adivinar.
		cuerpo["external_reference_id"] = referenciaPropia
	}
	return c.decidirPedido(ctx, pedidoID, "accept_pos_order", cuerpo)
}

// RechazarPedido le dice a la plataforma que no se va a preparar, y por qué.
//
// El motivo va contra la lista cerrada del dominio ANTES de salir: mandar un código inventado hace
// que la plataforma lo rechace o, peor, que lo interprete como otra cosa y el cliente reciba una
// explicación falsa de por qué no le hicieron su pedido.
func (c *Client) RechazarPedido(ctx context.Context, pedidoID, motivo, explicacion string) error {
	if !domain.MotivoDeRechazoValido(motivo) {
		return fmt.Errorf("%w: %q", domain.ErrMotivoDesconocido, motivo)
	}
	return c.decidirPedido(ctx, pedidoID, "deny_pos_order", map[string]any{
		"reason": map[string]any{"code": motivo, "explanation": explicacion},
	})
}

func (c *Client) decidirPedido(ctx context.Context, pedidoID, accion string, cuerpo map[string]any) error {
	if strings.TrimSpace(pedidoID) == "" {
		return fmt.Errorf("%w: sin id de pedido", ErrRespuesta)
	}
	tok, err := c.token(ctx)
	if err != nil {
		return err
	}
	datos, err := json.Marshal(cuerpo)
	if err != nil {
		return fmt.Errorf("armar la decisión del pedido: %w", err)
	}
	destino := fmt.Sprintf("%s/v1/eats/orders/%s/%s", c.apiBase, url.PathEscape(pedidoID), accion)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, destino, bytes.NewReader(datos))
	if err != nil {
		return fmt.Errorf("armar la decisión del pedido: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: no se pudo avisar la decisión a %s", ErrRespuesta, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s rechazó el token al decidir un pedido", ErrAuth, NombreDeLaPlataforma)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%w: %s respondió HTTP %d a la decisión del pedido", ErrRespuesta, NombreDeLaPlataforma, resp.StatusCode)
	}
	return nil
}

// CancelOrder cancela en Uber un pedido ya aceptado (spec 114), con un código de la lista de Cancel
// Order (v1). `details` solo viaja con OTHER. Un 404 —el pedido ya está en un estado final allá— es
// ErrPermanentRejection: reintentar no lo arregla y quien opera tiene que saberlo.
func (c *Client) CancelOrder(ctx context.Context, orderID, code, details string) error {
	if !validOrderID(orderID) {
		return fmt.Errorf("%w: sin id de pedido", ErrRespuesta)
	}
	if !cancelCodes[code] {
		return fmt.Errorf("%w: código de cancelación %q", domain.ErrValidation, code)
	}
	cuerpo := map[string]string{"reason": code}
	if code == "OTHER" && details != "" {
		cuerpo["details"] = details
	}
	datos, err := json.Marshal(cuerpo)
	if err != nil {
		return fmt.Errorf("armar la cancelación: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	tok, err := c.token(ctx)
	if err != nil {
		return err
	}
	destino := fmt.Sprintf("%s/v1/eats/orders/%s/cancel", c.apiBase, url.PathEscape(orderID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, destino, bytes.NewReader(datos))
	if err != nil {
		return fmt.Errorf("armar la cancelación: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: no se pudo avisar la cancelación a %s", ErrRespuesta, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s rechazó el token al cancelar", ErrAuth, NombreDeLaPlataforma)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: HTTP 404 al cancelar", ErrPermanentRejection)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%w: %s respondió HTTP %d a la cancelación", ErrRespuesta, NombreDeLaPlataforma, resp.StatusCode)
	}
	return nil
}

// cancelCodes son los de Cancel Order (v1). El dominio ya los valida; aquí se repite la lista porque
// este paquete es la última frontera antes de la red.
var cancelCodes = map[string]bool{"OUT_OF_ITEMS": true, "KITCHEN_CLOSED": true,
	"CUSTOMER_CALLED_TO_CANCEL": true, "RESTAURANT_TOO_BUSY": true,
	"CANNOT_COMPLETE_CUSTOMER_NOTE": true, "OTHER": true}

// v1OrderPath es la liga del pedido con webhooks_version 1.0.0 (Order Suite, research R10).
var v1OrderPath = regexp.MustCompile(`^/v1/delivery/order/([^/]+)$`)

// v2OrderLink lee por /v2/eats/order/{id} el pedido que la liga de 1.0.0 nombra en
// /v1/delivery/order/{id}: el id es el mismo y la forma v2 es la que el dominio interpreta (probada
// con un pedido real del sandbox). Cualquier otra liga sigue tal cual. El host ya se verificó.
//
// ponytail: si Uber retira /v2/eats/order, habrá que interpretar la forma v1 (`order.carts[]`); se
// verá como detalle ilegible en la consola de avisos.
func v2OrderLink(u *url.URL) string {
	if m := v1OrderPath.FindStringSubmatch(u.Path); m != nil && validOrderID(m[1]) {
		u.Path, u.RawPath, u.RawQuery = "/v2/eats/order/"+m[1], "", ""
	}
	return u.String()
}

// ErrPermanentRejection: la plataforma rechazó el aviso de un modo que reintentar no arregla (el
// pedido no existe o ya no admite el aviso). Quien llama se rinde y nos avisa.
var ErrPermanentRejection = errors.New("uber: la plataforma rechazó el aviso y reintentar no lo arregla")

// readyTimeout acota la llamada de «listo»: el lote de 5 avisos de una pasada tiene que caber en el
// candado del reclamo (60 s), o el último lo reclamaría otro proceso antes de mandarse.
const readyTimeout = 10 * time.Second

// validOrderID rechaza lo que no puede ser un id de pedido: vacío, o `.`/`..`, que PathEscape deja
// pasar y convertirían la ruta en otra.
func validOrderID(id string) bool {
	id = strings.TrimSpace(id)
	return id != "" && id != "." && id != ".."
}

// MarkReady le avisa a la plataforma que el pedido está listo para recoger (spec 109).
//
// La ruta la midió el dueño en el sandbox el 2026-12-10 (200 `{}` con el token de eats.order); no
// está en la referencia pública, aparece como OrderReady en la guía de surtido. Las variantes
// /v1/eats/orders/{id}/ready y /v2/… dan 404. Va sin cuerpo.
func (c *Client) MarkReady(ctx context.Context, orderID string) error {
	if !validOrderID(orderID) {
		return fmt.Errorf("%w: sin id de pedido", ErrRespuesta)
	}
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	tok, err := c.token(ctx)
	if err != nil {
		return err
	}
	destino := fmt.Sprintf("%s/v1/delivery/order/%s/ready", c.apiBase, url.PathEscape(orderID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, destino, nil)
	if err != nil {
		return fmt.Errorf("armar el aviso de listo: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: no se pudo avisar listo a %s", ErrRespuesta, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s rechazó el token al avisar listo", ErrAuth, NombreDeLaPlataforma)
	case resp.StatusCode == http.StatusConflict:
		// Lo esperable ante un reenvío es «ya estaba listo»: tratarlo como rechazo mandaría un correo
		// falso. No verificado en el sandbox (el primer aviso respondió 200).
		return nil
	case resp.StatusCode == http.StatusBadRequest, resp.StatusCode == http.StatusNotFound,
		resp.StatusCode == http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: HTTP %d", ErrPermanentRejection, resp.StatusCode)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%w: %s respondió HTTP %d al aviso de listo", ErrRespuesta, NombreDeLaPlataforma, resp.StatusCode)
	}
	return nil
}

// FetchOrder lee el pedido por su id (GET /v2/eats/order/{id}) para seguir la entrega. Devuelve el
// cuerpo crudo: interpretarlo es del dominio. A diferencia del detalle del aviso, aquí no hay liga
// que seguir; el id es el que la propia plataforma dio y se escapa como segmento.
func (c *Client) FetchOrder(ctx context.Context, orderID string) ([]byte, error) {
	if !validOrderID(orderID) {
		return nil, fmt.Errorf("%w: sin id de pedido", ErrRespuesta)
	}
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	return c.TraerDetalleDePedido(ctx, fmt.Sprintf("%s/v2/eats/order/%s", c.apiBase, url.PathEscape(orderID)))
}

// ligaDeLaPlataforma acepta solo URLs absolutas con el MISMO esquema y host que la API configurada.
// Cualquier otra cosa —una IP interna, localhost, otro dominio, http cuando la API es https— se
// rechaza sin pedirla. El esquema importa porque para bajar el detalle se manda el token: por http
// viajaría en claro. Las direcciones configuradas son https; los tests usan un servidor local http.
//
// EXCEPCIÓN DEL SANDBOX, medida el 2026-12-10: el sandbox de Uber entrega `resource_href` con el
// host de PRODUCCIÓN (api.uber.com) aunque el aviso sea suyo, y ahí el token del sandbox da 401; el
// mismo pedido en test-api.uber.com responde 200. Con el cliente en sandbox, una liga con host
// exacto api.uber.com e https se sigue con su misma ruta y query pero contra el host configurado.
// La protección contra SSRF se conserva: el destino SIEMPRE es el host configurado, y cualquier
// otro host (IP interna, api.uber.com.evil.com, puerto, credenciales, http) se rechaza.
func (c *Client) ligaDeLaPlataforma(liga string) (string, error) {
	u, err := url.Parse(liga)
	if err != nil || !u.IsAbs() {
		return "", fmt.Errorf("%w: la liga del pedido no es una dirección completa", ErrRespuesta)
	}
	base, err := url.Parse(c.apiBase)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(u.Scheme, base.Scheme) {
		return "", fmt.Errorf("%w: la liga del pedido usa %s y la API es %s", ErrRespuesta, u.Scheme, base.Scheme)
	}
	if c.apiBase == apiSandbox && strings.EqualFold(u.Host, hostDeProduccion) && u.User == nil {
		u.Host = base.Host
		return v2OrderLink(u), nil
	}
	if !strings.EqualFold(u.Host, base.Host) {
		return "", fmt.Errorf("%w: la liga del pedido apunta a %s y no a %s", ErrRespuesta, u.Host, base.Host)
	}
	return v2OrderLink(u), nil
}

// scheduleTimeout es corto porque la lectura corre antes de contestarle el aviso a Uber: si no
// responde a tiempo, el pedido entra sin su hora.
const scheduleTimeout = 4 * time.Second

// FetchSchedule lee el pedido en su forma v1, la única que trae la hora de un pedido programado: la v2
// que interpreta el dominio no la lleva, y el aviso es el mismo que el de un pedido normal (medido
// con un pedido real del sandbox el 2026-12-30).
func (c *Client) FetchSchedule(ctx context.Context, orderID string) ([]byte, error) {
	if !validOrderID(orderID) {
		return nil, fmt.Errorf("%w: sin id de pedido", ErrRespuesta)
	}
	ctx, cancel := context.WithTimeout(ctx, scheduleTimeout)
	defer cancel()
	return c.getOrder(ctx, fmt.Sprintf("%s/v1/delivery/order/%s", c.apiBase, url.PathEscape(orderID)))
}
