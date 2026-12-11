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
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// ErrReopenBlocked: Uber detectó una falla en el sistema que recibe sus pedidos y no deja reabrir
// la tienda mientras dure (changelog de Uber, 2024-05-27).
var ErrReopenBlocked = errors.New("uber: no permite reabrir la tienda durante una falla detectada")

// storeTimeout acota cada llamada de tienda: quien opera está esperando con la hoja abierta.
const storeTimeout = 10 * time.Second

// maxStoreBody acota las respuestas de tienda: el detalle de una tienda son pocos KB.
const maxStoreBody = 256 << 10

// maxPrepSeconds es el techo que documenta Uber para el tiempo de preparación (3 horas).
const maxPrepSeconds = 10_800

// pauseReason va a Uber con cada pausa. Fijo y sin nombre de quien opera: es para su soporte.
const pauseReason = "Paused from POS"

// StoreStatus lee el estado de la tienda (Retrieve Store Status) y su tiempo de preparación (Get
// Store Details). Si la segunda lectura falla se devuelve el estado sin tiempo: es lo que quien
// opera necesita en hora pico.
func (c *Client) StoreStatus(ctx context.Context, storeID string) (domain.PlatformStoreReading, error) {
	var r domain.PlatformStoreReading
	if !validOrderID(storeID) {
		return r, fmt.Errorf("%w: sin id de tienda", ErrRespuesta)
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()

	body, err := c.storeCall(ctx, http.MethodGet, storeID, "/status", nil, false)
	if err != nil {
		return r, err
	}
	var st struct {
		Status                string `json:"status"`
		IsOfflineUntil        string `json:"is_offline_until"`
		OfflineReason         string `json:"offline_reason"`
		OfflineReasonMetadata string `json:"offline_reason_metadata"`
	}
	if err := json.Unmarshal(body, &st); err != nil {
		return r, fmt.Errorf("%w: el estado de la tienda no es JSON", ErrRespuesta)
	}
	r.Status, r.OfflineReason, r.OfflineReasonMetadata = st.Status, st.OfflineReason, st.OfflineReasonMetadata
	if t, err := time.Parse(time.RFC3339, st.IsOfflineUntil); err == nil {
		r.OfflineUntil = &t
	}

	// Sin el tiempo de preparación el estado sigue sirviendo, pero el fallo se dice: callado, el
	// control de preparación desaparecía sin rastro (app-dev, 2026-12-11).
	if s, err := c.prepSeconds(ctx, storeID); err != nil {
		slog.WarnContext(ctx, "platform_store_prep_time_unavailable", "error", err)
	} else {
		r.PrepSeconds = &s
	}
	return r, nil
}

// storeDetails es lo que se lee de Get Store Details. Medido en el sandbox (2026-12-11): el detalle
// viene dentro de `store`; el ejemplo de la referencia lo pone plano. Se aceptan las dos formas.
type storeDetails struct {
	PrepTimes struct {
		DefaultValue *float64 `json:"default_value"`
	} `json:"prep_times"`
}

func (c *Client) prepSeconds(ctx context.Context, storeID string) (int, error) {
	body, err := c.storeCall(ctx, http.MethodGet, storeID, "", nil, false)
	if err != nil {
		return 0, err
	}
	var d struct {
		Store *storeDetails `json:"store"`
		storeDetails
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return 0, fmt.Errorf("%w: el detalle de la tienda no es JSON", ErrRespuesta)
	}
	v := d.PrepTimes.DefaultValue
	if d.Store != nil && d.Store.PrepTimes.DefaultValue != nil {
		v = d.Store.PrepTimes.DefaultValue
	}
	if v == nil {
		return 0, fmt.Errorf("%w: el detalle de la tienda no trae prep_times.default_value", ErrRespuesta)
	}
	return int(*v), nil
}

// SetStoreStatus pausa la tienda hasta `until` o, con nil, la reabre (Set Store Status). Uber pide
// mandar siempre la hora de regreso al pausar; va en UTC, que su referencia acepta.
func (c *Client) SetStoreStatus(ctx context.Context, storeID string, until *time.Time) error {
	if !validOrderID(storeID) {
		return fmt.Errorf("%w: sin id de tienda", ErrRespuesta)
	}
	payload := map[string]any{"status": "ONLINE"}
	if until != nil {
		payload = map[string]any{"status": "OFFLINE", "is_offline_until": until.UTC().Format(time.RFC3339), "reason": pauseReason}
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	_, err := c.storeCall(ctx, http.MethodPost, storeID, "/update-store-status", payload, true)
	return err
}

// SetPrepTime cambia el tiempo de preparación por omisión (Update Prep Time), en segundos.
func (c *Client) SetPrepTime(ctx context.Context, storeID string, seconds int) error {
	if !validOrderID(storeID) {
		return fmt.Errorf("%w: sin id de tienda", ErrRespuesta)
	}
	if seconds <= 0 || seconds > maxPrepSeconds {
		return fmt.Errorf("%w: tiempo de preparación de %d s", ErrRespuesta, seconds)
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	_, err := c.storeCall(ctx, http.MethodPost, storeID, "/update-store-prep-time", map[string]any{"default_prep_time": seconds}, true)
	return err
}

// storeCall hace una llamada a la Store API y traduce la respuesta. El payload de un error se lee
// acotado y NUNCA se devuelve: es texto de un tercero.
//
// Un 401/403 al escribir es casi siempre un permiso que la app no tiene (la referencia y la guía
// de autenticación de Uber no coinciden en cuál pide cambiar el estado); al leer, es el acceso.
func (c *Client) storeCall(ctx context.Context, method, storeID, suffix string, payload any, write bool) ([]byte, error) {
	tokenOf := c.token
	if write {
		tokenOf = c.storeWriteToken
	}
	tok, err := tokenOf(ctx)
	if err != nil {
		return nil, err
	}
	var rd io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("armar la petición de tienda: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase+"/v1/delivery/store/"+url.PathEscape(storeID)+suffix, rd)
	if err != nil {
		return nil, fmt.Errorf("armar la petición de tienda: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo hablar con %s sobre la tienda", ErrUnavailable, NombreDeLaPlataforma)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxStoreBody))

	switch code := resp.StatusCode; {
	case code < 300:
		return body, nil
	case (code == http.StatusUnauthorized || code == http.StatusForbidden) && write:
		return nil, fmt.Errorf("%w: %w (HTTP %d al cambiar la tienda)", ErrAuth, ErrMissingScopes, code)
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, fmt.Errorf("%w: %s rechazó el token al leer la tienda (HTTP %d)", ErrAuth, NombreDeLaPlataforma, code)
	case code == http.StatusBadRequest && write && strings.Contains(strings.ToLower(string(body)), "outage"):
		return nil, ErrReopenBlocked
	case code >= 500, code == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%w: %s respondió HTTP %d sobre la tienda", ErrUnavailable, NombreDeLaPlataforma, code)
	default:
		return nil, fmt.Errorf("%w: %s respondió HTTP %d sobre la tienda", ErrRespuesta, NombreDeLaPlataforma, code)
	}
}
