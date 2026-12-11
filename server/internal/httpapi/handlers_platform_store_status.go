package httpapi

import (
	"fmt"
	"net/http"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
)

// PlatformStoreStatusChanged es el evento que manda a las tabletas a volver a preguntar por el
// estado de las tiendas: tras un cambio desde el POS y tras el aviso de Uber. Sin datos, a propósito:
// cada tableta vuelve a pedir la lista, que ya sale filtrada por su empresa.
const PlatformStoreStatusChanged = "platform.store.status_changed"

// PlatformStoresStatus: GET /platform-stores/status.
func (h *Handlers) PlatformStoresStatus(w http.ResponseWriter, r *http.Request) {
	if h.platformStoreStatus == nil {
		JSON(w, http.StatusOK, []domain.PlatformStoreStatus{})
		return
	}
	list, err := h.platformStoreStatus.List(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

// PausePlatformStore: POST /platform-stores/{id}/pause {duration}.
func (h *Handlers) PausePlatformStore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Duration string `json:"duration"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	h.storeWrite(w, r, func(svc *app.PlatformStoreStatusService, id, actor int64) (domain.PlatformStoreStatus, error) {
		return svc.Pause(r.Context(), id, body.Duration, actor)
	})
}

// ReopenPlatformStore: POST /platform-stores/{id}/reopen.
func (h *Handlers) ReopenPlatformStore(w http.ResponseWriter, r *http.Request) {
	h.storeWrite(w, r, func(svc *app.PlatformStoreStatusService, id, actor int64) (domain.PlatformStoreStatus, error) {
		return svc.Reopen(r.Context(), id, actor)
	})
}

// SetPlatformStorePrepTime: PUT /platform-stores/{id}/prep-time {minutes}.
func (h *Handlers) SetPlatformStorePrepTime(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Minutes int `json:"minutes"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	h.storeWrite(w, r, func(svc *app.PlatformStoreStatusService, id, actor int64) (domain.PlatformStoreStatus, error) {
		return svc.SetPrepTime(r.Context(), id, body.Minutes, actor)
	})
}

// storeWrite es lo común de las tres escrituras: id de la ruta, quién, y avisar a las demás tabletas.
func (h *Handlers) storeWrite(w http.ResponseWriter, r *http.Request,
	do func(svc *app.PlatformStoreStatusService, id, actor int64) (domain.PlatformStoreStatus, error)) {
	if h.platformStoreStatus == nil {
		Error(w, fmt.Errorf("%w: el estado de la tienda no está disponible", domain.ErrValidation))
		return
	}
	id, err := urlID(r, "id")
	if err != nil {
		Error(w, fmt.Errorf("%w: tienda inválida", domain.ErrValidation))
		return
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	st, err := do(h.platformStoreStatus, id, u.ID)
	if err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: PlatformStoreStatusChanged, Data: map[string]any{}})
	JSON(w, http.StatusOK, st)
}
