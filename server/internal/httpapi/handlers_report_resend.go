package httpapi

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// Topes del reenvío por hora: por persona y por empresa.
const (
	reportResendUserMax    = 10
	reportResendCompanyMax = 30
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
	// El candado del toque doble se toma con un INCR atómico (cierra si Redis falla): «leer y luego
	// marcar» dejaba pasar dos peticiones simultáneas.
	lock := domain.ResendLockKey(u.CompanyID, req)
	if h.resendLocks.recordAndOver(ctx, lock, 1) {
		Error(w, domain.ErrResendTooSoon)
		return
	}
	// Los topes por persona y por empresa cuentan solo lo que de verdad va a salir: se cobran dentro
	// del servicio, después de saber que el día tiene datos y antes de registrar y mandar. Un intento
	// que responde «ese día no tiene cierre» no gasta cupo (prueba con usuario nuevo de la 103). Son
	// INCR atómicos: una ráfaga en paralelo no rebasa el tope.
	retry := 0
	admit := func() error {
		for _, l := range []struct {
			rl  *rateLimiter
			key string
			max int
		}{{h.reportResendUser, fmt.Sprintf("u:%d", u.ID), reportResendUserMax}, {h.reportResendCompany, fmt.Sprintf("c:%d", u.CompanyID), reportResendCompanyMax}} {
			if l.rl.recordAndOver(ctx, l.key, l.max) {
				retry = l.rl.retryAfter(ctx, l.key)
				return domain.ErrTooManyRequests
			}
		}
		return nil
	}
	res, err := h.reportResend.Resend(ctx, req, admit)
	if err != nil {
		// Un reenvío que no salió no deja el candado puesto: el reintento diría «ya se mandó».
		h.resendLocks.reset(ctx, lock)
		if errors.Is(err, domain.ErrTooManyRequests) {
			tooManyRequests(w, retry)
			return
		}
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}
