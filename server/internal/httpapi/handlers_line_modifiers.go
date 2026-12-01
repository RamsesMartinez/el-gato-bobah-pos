package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
)

type lineModifiersBody struct {
	// Puntero: ausente no es «sin opciones». Leído como lista vacía, un cliente con un defecto de
	// serialización vaciaría el renglón y repondría su inventario sin un error.
	Modifiers *[]struct {
		OptionID int64 `json:"optionId"`
		Quantity int   `json:"quantity"`
	} `json:"modifiers"`
	Reason          string `json:"reason"`
	ExpectedVersion string `json:"expectedVersion"`
}

// lineModifiersCmd arma el comando. El permiso de corregir cobros no va en la ruta: sin pagos, cambiar
// el aderezo de un pedido es la misma captura que levantarlo; con pagos, mueve un pedido cobrado. Esa
// condición solo se sabe con el pedido bloqueado, así que el servicio la decide con lo que aquí se lee.
func (h *Handlers) lineModifiersCmd(w http.ResponseWriter, r *http.Request) (app.LineModifiersCmd, int64, bool) {
	orderID, err1 := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	lineID, err2 := strconv.ParseInt(chi.URLParam(r, "lineId"), 10, 64)
	if err1 != nil || err2 != nil || orderID <= 0 || lineID <= 0 {
		Error(w, domain.ErrValidation)
		return app.LineModifiersCmd{}, 0, false
	}
	var body lineModifiersBody
	if err := DecodeStrict(r, &body); err != nil {
		Error(w, err)
		return app.LineModifiersCmd{}, 0, false
	}
	if body.Modifiers == nil {
		Error(w, fmt.Errorf("%w: manda modifiers (una lista vacía si el renglón va sin opciones)", domain.ErrValidation))
		return app.LineModifiersCmd{}, 0, false
	}
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return app.LineModifiersCmd{}, 0, false
	}
	perms, err := h.permissions(r.Context(), u)
	if err != nil {
		Error(w, err)
		return app.LineModifiersCmd{}, 0, false
	}
	cmd := app.LineModifiersCmd{OrderID: orderID, LineID: lineID, Reason: body.Reason, Actor: u.ID,
		CanCorrectCharges: slices.Contains(perms, domain.PermOrdersCorrectCharges), ExpectedVersion: body.ExpectedVersion,
		Picks: make([]domain.ModifierPick, 0, len(*body.Modifiers))}
	for _, m := range *body.Modifiers {
		cmd.Picks = append(cmd.Picks, domain.ModifierPick{OptionID: m.OptionID, Qty: m.Quantity})
	}
	return cmd, u.CompanyID, true
}

// POST /orders/{id}/lines/{lineId}/modifiers/preview — corre el cambio de opciones y lo revierte.
func (h *Handlers) PreviewLineModifiers(w http.ResponseWriter, r *http.Request) {
	cmd, _, ok := h.lineModifiersCmd(w, r)
	if !ok {
		return
	}
	v, err := h.orders.PreviewLineModifiers(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// PUT /orders/{id}/lines/{lineId}/modifiers — cambia las opciones de un renglón ya guardado.
func (h *Handlers) SetLineModifiers(w http.ResponseWriter, r *http.Request) {
	cmd, company, ok := h.lineModifiersCmd(w, r)
	if !ok {
		return
	}
	v, err := h.orders.SetLineModifiers(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(company, realtime.Event{Type: "order.updated", Data: map[string]any{"id": cmd.OrderID}})
	JSON(w, http.StatusOK, v)
}
