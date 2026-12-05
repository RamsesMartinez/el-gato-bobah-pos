package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// ListBranchCodes lista las sucursales con su código (spec 104).
func (h *Handlers) ListBranchCodes(w http.ResponseWriter, r *http.Request) {
	items, err := h.company.BranchCodes(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": items})
}

// SetBranchCode cambia el código de una sucursal.
func (h *Handlers) SetBranchCode(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	v, err := h.company.SetBranchCode(r.Context(), id, body.Code)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}
