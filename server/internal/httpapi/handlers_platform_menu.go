package httpapi

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// maxMenuBody acota los cuerpos de esta función: el menú nunca viene de la pantalla, solo el cambio.
const maxMenuBody = 16 << 10

// menuRequest es lo común del menú de una tienda: servicio, tienda, persona y cuerpo (si lleva).
func (h *Handlers) menuRequest(w http.ResponseWriter, r *http.Request, body any) (id, user int64, ok bool) {
	if h.platformMenu == nil {
		Error(w, fmt.Errorf("%w: el menú de la plataforma no está disponible", domain.ErrValidation))
		return 0, 0, false
	}
	id, err := urlID(r, "id")
	if err != nil {
		Error(w, fmt.Errorf("%w: tienda inválida", domain.ErrValidation))
		return 0, 0, false
	}
	u, found := userFrom(r.Context())
	if !found {
		Error(w, domain.ErrUnauthorized)
		return 0, 0, false
	}
	if body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxMenuBody)
		if err := DecodeStrict(r, body); err != nil {
			Error(w, err)
			return 0, 0, false
		}
	}
	return id, u.ID, true
}

// reply responde el resultado o el error.
func reply[T any](w http.ResponseWriter, v T, err error) {
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

func replyNoContent(w http.ResponseWriter, err error) {
	if err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetMenuManager: PUT …/connections/{id}/menu-manager {manager}.
func (h *Handlers) SetMenuManager(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Manager string `json:"manager"`
	}
	if id, user, ok := h.menuRequest(w, r, &body); ok {
		replyNoContent(w, h.platformMenu.SetManager(r.Context(), id, body.Manager, user))
	}
}

// PublishedMenu: GET …/connections/{id}/published-menu[?fresh=true].
func (h *Handlers) PublishedMenu(w http.ResponseWriter, r *http.Request) {
	fresh := false
	if v := r.URL.Query().Get("fresh"); v != "" {
		var err error
		if fresh, err = strconv.ParseBool(v); err != nil {
			Error(w, fmt.Errorf("%w: fresh inválido", domain.ErrValidation))
			return
		}
	}
	if id, _, ok := h.menuRequest(w, r, nil); ok {
		v, err := h.platformMenu.Published(r.Context(), id, fresh)
		reply(w, v, err)
	}
}

// SaveMenuChange: PUT …/connections/{id}/menu-changes. id 0 = quedó como está publicado.
func (h *Handlers) SaveMenuChange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action     string           `json:"action"`
		ExternalID string           `json:"externalId"`
		ProductID  int64            `json:"productId"`
		Price      *decimal.Decimal `json:"price"`
	}
	if id, user, ok := h.menuRequest(w, r, &body); ok {
		changeID, err := h.platformMenu.SaveChange(r.Context(), id, app.MenuChangeInput{Action: body.Action,
			ExternalID: body.ExternalID, ProductID: body.ProductID, Price: body.Price}, user)
		reply(w, map[string]int64{"id": changeID}, err)
	}
}

// DiscardMenuChange: DELETE …/connections/{id}/menu-changes/{changeId}.
func (h *Handlers) DiscardMenuChange(w http.ResponseWriter, r *http.Request) {
	changeID, err := urlID(r, "changeId")
	if err != nil {
		Error(w, fmt.Errorf("%w: cambio inválido", domain.ErrValidation))
		return
	}
	if id, _, ok := h.menuRequest(w, r, nil); ok {
		replyNoContent(w, h.platformMenu.DiscardChange(r.Context(), id, changeID))
	}
}

// ReviewMenu: POST …/connections/{id}/menu-review {restoreFrom?}. No escribe en la plataforma.
func (h *Handlers) ReviewMenu(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RestoreFrom *int64 `json:"restoreFrom"`
	}
	if id, _, ok := h.menuRequest(w, r, &body); ok {
		v, err := h.platformMenu.Review(r.Context(), id, body.RestoreFrom)
		reply(w, v, err)
	}
}

// UploadMenu: POST …/connections/{id}/menu-uploads {fingerprint, restoreFrom?}.
func (h *Handlers) UploadMenu(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Fingerprint string `json:"fingerprint"`
		RestoreFrom *int64 `json:"restoreFrom"`
	}
	if id, user, ok := h.menuRequest(w, r, &body); ok {
		v, err := h.platformMenu.Upload(r.Context(), id, body.Fingerprint, body.RestoreFrom, user)
		reply(w, v, err)
	}
}

// ListMenuUploads: GET …/connections/{id}/menu-uploads.
func (h *Handlers) ListMenuUploads(w http.ResponseWriter, r *http.Request) {
	if id, _, ok := h.menuRequest(w, r, nil); ok {
		v, err := h.platformMenu.Uploads(r.Context(), id)
		reply(w, map[string][]app.MenuUploadView{"uploads": v}, err)
	}
}

// CheckMenuUpload: POST …/connections/{id}/menu-uploads/{uploadId}/check.
func (h *Handlers) CheckMenuUpload(w http.ResponseWriter, r *http.Request) {
	uploadID, err := urlID(r, "uploadId")
	if err != nil {
		Error(w, fmt.Errorf("%w: subida inválida", domain.ErrValidation))
		return
	}
	if id, _, ok := h.menuRequest(w, r, nil); ok {
		v, err := h.platformMenu.Check(r.Context(), id, uploadID)
		reply(w, v, err)
	}
}

// PublishedDishes: GET /stock/platform-items?q=. Sin q, los agotados a mano.
func (h *Handlers) PublishedDishes(w http.ResponseWriter, r *http.Request) {
	if h.platformAvailability == nil {
		JSON(w, http.StatusOK, map[string][]app.PublishedDish{"items": {}})
		return
	}
	v, err := h.platformAvailability.Dishes(r.Context(), r.URL.Query().Get("q"))
	reply(w, map[string][]app.PublishedDish{"items": v}, err)
}

// SetPublishedDishes: PUT /stock/platform-items {refs, out}.
func (h *Handlers) SetPublishedDishes(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Refs []app.PublishedDishRef `json:"refs"`
		Out  *bool                  `json:"out"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMenuBody)
	if err := DecodeStrict(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	// Sin `out` no se adivina: agotar por omisión quitaría un platillo de la venta.
	if body.Out == nil || h.platformAvailability == nil {
		Error(w, fmt.Errorf("%w: falta decir si se agota o se reactiva", domain.ErrValidation))
		return
	}
	replyNoContent(w, h.platformAvailability.SetDishes(r.Context(), body.Refs, *body.Out, u.ID))
}
