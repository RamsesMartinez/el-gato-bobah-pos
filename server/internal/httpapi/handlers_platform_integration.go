package httpapi

import (
	"fmt"
	"net/http"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// La integración de la tienda de Uber con el POS (spec 116): conectar por OAuth, y leer, cambiar y
// desconectar su configuración. Handlers finos: la sesión da empresa y usuario, el servicio decide.

func (h *Handlers) integrationUser(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	if h.uberIntegration == nil {
		Error(w, fmt.Errorf("%w: la conexión con Uber Eats no está disponible", domain.ErrValidation))
		return AuthUser{}, false
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return AuthUser{}, false
	}
	return u, true
}

// StartUberConnect: POST /admin/platform-menus/uber/connect/start → a dónde mandar a la persona.
func (h *Handlers) StartUberConnect(w http.ResponseWriter, r *http.Request) {
	u, ok := h.integrationUser(w, r)
	if !ok {
		return
	}
	link, err := h.uberIntegration.Start(r.Context(), u.CompanyID, u.ID)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]string{"authorizeUrl": link})
}

// UberConnectReturn: POST /admin/platform-menus/uber/connect/return {state, code?, error?}. Solo
// esos tres campos: cualquier otra cosa que traiga la liga de regreso no se lee.
func (h *Handlers) UberConnectReturn(w http.ResponseWriter, r *http.Request) {
	u, ok := h.integrationUser(w, r)
	if !ok {
		return
	}
	var body struct {
		State string `json:"state"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	res, err := h.uberIntegration.Return(r.Context(), u.CompanyID, u.ID, body.State, body.Code, body.Error)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}

// ActivateUberStore: POST /admin/platform-menus/uber/connect/activate {attempt, externalStoreId}.
func (h *Handlers) ActivateUberStore(w http.ResponseWriter, r *http.Request) {
	u, ok := h.integrationUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Attempt         string `json:"attempt"`
		ExternalStoreID string `json:"externalStoreId"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	res, err := h.uberIntegration.Activate(r.Context(), u.CompanyID, u.ID, body.Attempt, body.ExternalStoreID)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}

// PlatformIntegration: GET /admin/platform-menus/connections/{id}/integration.
func (h *Handlers) PlatformIntegration(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.integrationUser(w, r); !ok {
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	res, err := h.uberIntegration.Integration(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}

// UpdatePlatformIntegration: PATCH …/integration {ordersEnabled?, deliveryNotices?}.
func (h *Handlers) UpdatePlatformIntegration(w http.ResponseWriter, r *http.Request) {
	u, ok := h.integrationUser(w, r)
	if !ok {
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		OrdersEnabled   *bool `json:"ordersEnabled"`
		DeliveryNotices *bool `json:"deliveryNotices"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	res, err := h.uberIntegration.Update(r.Context(), id, body.OrdersEnabled, body.DeliveryNotices, u.ID)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}

// DisconnectPlatformIntegration: DELETE …/integration {confirm} — confirm es el nombre de la tienda.
func (h *Handlers) DisconnectPlatformIntegration(w http.ResponseWriter, r *http.Request) {
	u, ok := h.integrationUser(w, r)
	if !ok {
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Confirm string `json:"confirm"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if err := h.uberIntegration.Disconnect(r.Context(), id, body.Confirm, u.ID); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
