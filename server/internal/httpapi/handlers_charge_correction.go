package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
)

// chargeCorrectionBody es lo que manda la vista previa y lo que manda aplicar (spec 100).
type chargeCorrectionBody struct {
	LinePrices []struct {
		LineID    int64           `json:"lineId"`
		UnitPrice decimal.Decimal `json:"unitPrice"`
	} `json:"linePrices"`
	Discount           *decimal.Decimal `json:"discount"`
	DiscountAbsorbedBy *string          `json:"discountAbsorbedBy"`
	Reason             string           `json:"reason"`
	ExpectedVersion    string           `json:"expectedVersion"`
	PaymentID          *int64           `json:"paymentId"`
	AmountBefore       *decimal.Decimal `json:"amountBefore"`
}

// cmd valida la forma; las reglas de dinero las decide domain.ChargeCorrection.
func (b chargeCorrectionBody) cmd(orderID, actor int64) (app.ChargeCorrectionCmd, error) {
	reason := domain.MotivoLimpio(b.Reason)
	if reason == "" || len([]rune(reason)) > 200 {
		return app.ChargeCorrectionCmd{}, domain.ErrValidation
	}
	if b.DiscountAbsorbedBy != nil && !domain.ValidDiscountAbsorber(*b.DiscountAbsorbedBy) {
		return app.ChargeCorrectionCmd{}, domain.ErrValidation
	}
	cmd := app.ChargeCorrectionCmd{OrderID: orderID, Discount: b.Discount, AbsorbedBy: b.DiscountAbsorbedBy, Reason: reason,
		Actor: actor, ExpectedVersion: b.ExpectedVersion, PaymentID: b.PaymentID, AmountBefore: b.AmountBefore}
	if len(b.LinePrices) > 0 {
		cmd.LinePrices = map[int64]decimal.Decimal{}
		for _, lp := range b.LinePrices {
			if _, dup := cmd.LinePrices[lp.LineID]; dup || lp.LineID <= 0 || !domain.ValidMoney(domain.Round2(lp.UnitPrice), true) {
				return app.ChargeCorrectionCmd{}, domain.ErrValidation
			}
			cmd.LinePrices[lp.LineID] = lp.UnitPrice
		}
	}
	return cmd, nil
}

func (h *Handlers) chargeCorrectionCmd(w http.ResponseWriter, r *http.Request) (app.ChargeCorrectionCmd, int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		Error(w, domain.ErrValidation)
		return app.ChargeCorrectionCmd{}, 0, false
	}
	var body chargeCorrectionBody
	if err := DecodeStrict(r, &body); err != nil {
		Error(w, err)
		return app.ChargeCorrectionCmd{}, 0, false
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return app.ChargeCorrectionCmd{}, 0, false
	}
	cmd, err := body.cmd(id, u.ID)
	if err != nil {
		Error(w, err)
		return app.ChargeCorrectionCmd{}, 0, false
	}
	return cmd, u.CompanyID, true
}

// POST /orders/{id}/charge-correction/preview — corre la corrección y la revierte.
func (h *Handlers) PreviewChargeCorrection(w http.ResponseWriter, r *http.Request) {
	cmd, _, ok := h.chargeCorrectionCmd(w, r)
	if !ok {
		return
	}
	v, err := h.orders.PreviewChargeCorrection(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// POST /orders/{id}/charge-correction — corrige lo cobrado en un pedido de plataforma.
func (h *Handlers) CorrectCharge(w http.ResponseWriter, r *http.Request) {
	cmd, company, ok := h.chargeCorrectionCmd(w, r)
	if !ok {
		return
	}
	v, err := h.orders.CorrectCharge(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	// Dinero de un pedido ya cobrado, a veces de un corte cerrado: evento de seguridad además de la
	// bitácora. Sin PII: ids y montos.
	before, after := v.Before.Total.StringFixed(2), v.After.Total.StringFixed(2)
	logging.SecurityEvent(r.Context(), "order_charge_corrected", "user_id", cmd.Actor, "order_id", cmd.OrderID,
		"total_before", before, "total_after", after)
	h.broker.Publish(company, realtime.Event{Type: "order.updated", Data: map[string]any{"id": cmd.OrderID}})
	JSON(w, http.StatusOK, v)
}
