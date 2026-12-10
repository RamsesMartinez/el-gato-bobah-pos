package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// PlatformWebhooks: GET /api/v1/platform/webhooks — el registro de avisos de plataformas (spec 106).
func (h *Handlers) PlatformWebhooks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, err := domain.ParseWebhookDeliveryFilter(domain.WebhookDeliveryQuery{
		Platform: q.Get("platform"), Company: q.Get("company"), Branch: q.Get("branch"),
		Outcome: q.Get("outcome"), From: q.Get("from"), To: q.Get("to"), Page: q.Get("page"),
	}, time.Now().In(domain.LoadBusinessLocation(domain.DefaultTimezone)))
	if err != nil {
		Error(w, err)
		return
	}
	page, err := h.platform.WebhookDeliveries(r.Context(), f)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, page)
}

// PlatformWebhook: GET /api/v1/platform/webhooks/{id} — un aviso con su cuerpo.
func (h *Handlers) PlatformWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		Error(w, fmt.Errorf("%w: id inválido", domain.ErrValidation))
		return
	}
	d, err := h.platform.WebhookDelivery(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, d)
}

// PlatformWebhookBranches: GET /api/v1/platform/webhooks/branches?company= — sucursales del filtro.
func (h *Handlers) PlatformWebhookBranches(w http.ResponseWriter, r *http.Request) {
	company, err := strconv.ParseInt(r.URL.Query().Get("company"), 10, 64)
	if err != nil || company < 1 {
		Error(w, fmt.Errorf("%w: falta la empresa", domain.ErrValidation))
		return
	}
	items, err := h.platform.WebhookBranches(r.Context(), company)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": items})
}
