package httpapi

import (
	"fmt"
	"net/http"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// ResendReport reenvía por correo un reporte de un día (spec 103).
//
// POST /reports/resend {report, date, to} — `to` es "configured" o un correo.
func (h *Handlers) ResendReport(w http.ResponseWriter, r *http.Request) {
	if h.reportResend == nil {
		Error(w, fmt.Errorf("%w: el reenvío de reportes no está disponible", domain.ErrValidation))
		return
	}
	var body struct {
		Report string `json:"report"`
		Date   string `json:"date"`
		To     string `json:"to"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	req, err := domain.ValidateResend(body.Report, body.Date, body.To, h.reportResend.Today(r.Context()))
	if err != nil {
		Error(w, err)
		return
	}
	ctx := r.Context()
	userKey, companyKey := fmt.Sprintf("u:%d", u.ID), fmt.Sprintf("c:%d", u.CompanyID)
	for _, l := range []struct {
		rl  *rateLimiter
		key string
	}{{h.reportResendUser, userKey}, {h.reportResendCompany, companyKey}} {
		if l.rl.blocked(ctx, l.key) {
			tooManyRequests(w, l.rl.retryAfter(ctx, l.key))
			return
		}
	}
	// shortcut: el candado es «leer y luego marcar»; dos peticiones en el mismo milisegundo pasan las
	// dos. El botón se deshabilita mientras viaja; si eso no basta, recordAndOver (falla cerrado).
	lock := domain.ResendLockKey(u.CompanyID, req)
	if h.resendLocks.blocked(ctx, lock) {
		Error(w, domain.ErrResendTooSoon)
		return
	}
	h.resendLocks.record(ctx, lock)
	h.reportResendUser.record(ctx, userKey)
	h.reportResendCompany.record(ctx, companyKey)
	res, err := h.reportResend.Resend(ctx, req)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}
