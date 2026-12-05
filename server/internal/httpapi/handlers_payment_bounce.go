package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
)

// paymentBounceBody es lo que mandan la vista previa y aplicar (spec 102).
type paymentBounceBody struct {
	Reason          string `json:"reason"`
	ExpectedVersion string `json:"expectedVersion"`
}

func (h *Handlers) paymentBounceCmd(w http.ResponseWriter, r *http.Request) (app.PaymentBounceCmd, int64, bool) {
	orderID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || orderID <= 0 {
		Error(w, domain.ErrValidation)
		return app.PaymentBounceCmd{}, 0, false
	}
	paymentID, err := strconv.ParseInt(chi.URLParam(r, "paymentId"), 10, 64)
	if err != nil || paymentID <= 0 {
		Error(w, domain.ErrValidation)
		return app.PaymentBounceCmd{}, 0, false
	}
	var body paymentBounceBody
	if err := DecodeStrict(r, &body); err != nil {
		Error(w, err)
		return app.PaymentBounceCmd{}, 0, false
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return app.PaymentBounceCmd{}, 0, false
	}
	return app.PaymentBounceCmd{OrderID: orderID, PaymentID: paymentID, Reason: body.Reason, Actor: u.ID,
		ExpectedVersion: body.ExpectedVersion}, u.CompanyID, true
}

// POST /orders/{id}/payments/{paymentId}/bounce/preview — corre el rebote y lo revierte.
func (h *Handlers) PreviewPaymentBounce(w http.ResponseWriter, r *http.Request) {
	cmd, _, ok := h.paymentBounceCmd(w, r)
	if !ok {
		return
	}
	v, err := h.orders.PreviewPaymentBounce(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// POST /orders/{id}/payments/{paymentId}/bounce — el pago nunca llegó: se marca y se da por perdido
// lo que el pedido queda debiendo.
func (h *Handlers) BouncePayment(w http.ResponseWriter, r *http.Request) {
	cmd, company, ok := h.paymentBounceCmd(w, r)
	if !ok {
		return
	}
	v, err := h.orders.BouncePayment(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	// Dinero de un pedido ya cobrado, casi siempre de un turno cerrado: evento de seguridad además de
	// la bitácora. Sin PII: ids y montos.
	logging.SecurityEvent(r.Context(), "order_payment_bounced", "user_id", cmd.Actor, "order_id", cmd.OrderID,
		"payment_id", cmd.PaymentID, "amount", v.Payment.Amount.StringFixed(2), "written_off", v.WriteOff.Amount.StringFixed(2))
	h.broker.Publish(company, realtime.Event{Type: "order.updated", Data: map[string]any{"id": cmd.OrderID}})
	JSON(w, http.StatusOK, v)
}
