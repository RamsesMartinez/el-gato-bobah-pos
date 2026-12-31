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
	"strings"
	"time"
)

var (
	// ErrMenuRejected: Uber contestó que no acepta lo enviado; no se aplicó.
	ErrMenuRejected = errors.New("uber: no aceptó el cambio de menú")
	// ErrItemUnknown: 404 al cambiar un artículo. También lo da una tienda cuyo menú nunca se ha
	// subido por la API.
	ErrItemUnknown = errors.New("uber: no conoce ese artículo")
)

// FetchMenu trae el menú publicado tal cual, sin interpretarlo: es lo que se guarda antes de subir y
// sobre lo que se edita. A diferencia de LeerMenu, un menú sin platillos es una respuesta válida.
func (c *Client) FetchMenu(ctx context.Context, storeID string) ([]byte, error) {
	body, code, err := c.menuCall(ctx, http.MethodGet, storeID, "", nil, tiempoDeLectura)
	if err != nil {
		return nil, err
	}
	if err := menuError(code, http.StatusNotFound); err != nil {
		return nil, err
	}
	// Una tienda a la que nadie le ha subido menú contesta 404: es un menú vacío, no una falla.
	if code == http.StatusNotFound {
		return []byte(`{"menus":[],"categories":[],"items":[],"modifier_groups":[]}`), nil
	}
	m, err := parseMenu(body)
	if err != nil {
		return nil, err
	}
	// Un objeto sin estas llaves no es un menú vacío, es otra cosa: tomarlo por vacío dejaría subir encima
	// del menú de verdad sin haberlo guardado.
	for _, k := range []string{"menus", "categories", "items"} {
		if _, ok := m[k]; !ok {
			return nil, fmt.Errorf("%w: el menú llegó sin %q", ErrRespuesta, k)
		}
	}
	return body, nil
}

// PutMenu REEMPLAZA el menú publicado completo; allá no se deshace. Quien llama ya guardó el vigente.
//
// ErrUnavailable significa «no se sabe si llegó»: solo leyendo el menú se resuelve.
func (c *Client) PutMenu(ctx context.Context, storeID string, menu []byte) error {
	_, code, err := c.menuCall(ctx, http.MethodPut, storeID, "", menu, tiempoDeLectura)
	if err != nil {
		return err
	}
	return menuError(code)
}

// SetItemOut agota un artículo o lo reactiva, sin tocar nada más del menú (Update Item es parcial).
func (c *Client) SetItemOut(ctx context.Context, storeID, itemID string, out bool, now time.Time) error {
	if !validOrderID(itemID) || strings.Contains(itemID, "/") {
		return fmt.Errorf("%w: id de artículo inválido", ErrItemUnknown)
	}
	info := object{"suspension": object{"suspend_until": nil}}
	if out {
		info = suspension(now)
	}
	payload, err := json.Marshal(object{"suspension_info": info})
	if err != nil {
		return fmt.Errorf("armar el agotado: %w", err)
	}
	_, code, err := c.menuCall(ctx, http.MethodPost, storeID, "/items/"+url.PathEscape(itemID), payload, storeTimeout)
	if err != nil {
		return err
	}
	if code == http.StatusNotFound {
		return ErrItemUnknown
	}
	return menuError(code)
}

func (c *Client) menuCall(ctx context.Context, method, storeID, suffix string, payload []byte, limit time.Duration) ([]byte, int, error) {
	if !validOrderID(storeID) {
		return nil, 0, fmt.Errorf("%w: sin id de tienda", ErrRespuesta)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	tok, err := c.token(ctx)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, method,
		c.apiBase+"/v2/eats/stores/"+url.PathEscape(storeID)+"/menus"+suffix, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, fmt.Errorf("armar la petición de menú: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: no se pudo hablar con %s sobre el menú", ErrUnavailable, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytesDeMenu+1))
	if method == http.MethodGet {
		if err != nil {
			return nil, 0, fmt.Errorf("%w: la lectura del menú se cortó", ErrUnavailable)
		}
		// Guardar o editar un menú a medias y subirlo borraría lo que no cupo.
		if len(body) > MaxBytesDeMenu {
			return nil, 0, ErrTruncado
		}
	}
	return body, resp.StatusCode, nil
}

// menuError traduce el código. El cuerpo de un rechazo NUNCA se devuelve: es texto de un tercero.
func menuError(code int, accepted ...int) error {
	for _, a := range accepted {
		if code == a {
			return nil
		}
	}
	switch {
	case code < 300:
		return nil
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return fmt.Errorf("%w: %w (HTTP %d)", ErrAuth, ErrMenuRejected, code)
	case code < 400, code >= 500: // una redirección tampoco dice si se aplicó
		return fmt.Errorf("%w: %s respondió HTTP %d sobre el menú", ErrUnavailable, NombreDeLaPlataforma, code)
	default:
		return fmt.Errorf("%w (HTTP %d)", ErrMenuRejected, code)
	}
}
