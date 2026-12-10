package httpapi

import (
	"net/http"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// IncomingSound GET /orders/incoming/sound: cómo suena el aviso de pedido entrante (spec 112).
func (h *Handlers) IncomingSound(w http.ResponseWriter, r *http.Request) {
	v, err := h.incomingSound.Settings(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// SetIncomingSound PUT /orders/incoming/sound.
func (h *Handlers) SetIncomingSound(w http.ResponseWriter, r *http.Request) {
	var body domain.IncomingSoundSettings
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	v, err := h.incomingSound.SetSettings(r.Context(), u.ID, body)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}
