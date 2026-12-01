package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// Las herramientas de la spec 100: corregir lo cobrado en un pedido de plataforma, cambiar las
// opciones de un renglón ya guardado y el folio de plataforma. Mandan a la ruta lo mismo que mandaría
// una pantalla; las reglas de dinero e inventario las aplica el servicio.

//nolint:gosec // G101: patrones de rutas; gosec confunde palabras con credenciales.
const (
	pChargeCorrection        = "/api/v1/orders/{id}/charge-correction"
	pChargeCorrectionPreview = "/api/v1/orders/{id}/charge-correction/preview"
	pLineModifiers           = "/api/v1/orders/{id}/lines/{lineId}/modifiers"
	pLineModifiersPreview    = "/api/v1/orders/{id}/lines/{lineId}/modifiers/preview"
	pOrderPlatformRef        = "/api/v1/orders/{id}/platform-ref"
)

func init() {
	for name, routes := range map[string][]mcpRoute{
		"order_charge_correct":     {{http.MethodPost, pChargeCorrection}, {http.MethodPost, pChargeCorrectionPreview}, get(pOrder)},
		"order_line_modifiers_set": {{http.MethodPut, pLineModifiers}, {http.MethodPost, pLineModifiersPreview}, get(pOrder)},
		"order_platform_ref_set":   {{http.MethodPatch, pOrderPlatformRef}, get(pOrder)},
	} {
		mcpToolRoutes[name] = routes
	}
	mcpListTool["order_charge_correct"] = "sales_list"
	mcpListTool["order_line_modifiers_set"] = "order_get"
	mcpListTool["order_platform_ref_set"] = "sales_list"
	moneyFields["unit_price"] = true
	moneyFields["discount"] = true
	register100()
}

type linePriceArg struct {
	LineID    int64  `json:"line_id" jsonschema:"renglón del pedido (de order_get)"`
	UnitPrice string `json:"unit_price" jsonschema:"precio unitario base nuevo, sin opciones, texto decimal"`
}

type chargeCorrectArgs struct {
	writeCommon
	OrderID            int64          `json:"order_id" jsonschema:"pedido de plataforma (de sales_list)"`
	LinePrices         []linePriceArg `json:"line_prices,omitempty" jsonschema:"precios unitarios nuevos de renglones; o discount, o los dos"`
	Discount           *string        `json:"discount,omitempty" jsonschema:"descuento nuevo de la orden en pesos, texto decimal; \"0\" lo quita"`
	DiscountAbsorbedBy string         `json:"discount_absorbed_by,omitempty" jsonschema:"quién absorbe el descuento: store (la tienda) o platform (la plataforma); obligatorio con descuento; sin discount, etiqueta el descuento que ya tiene"`
	Reason             string         `json:"reason" jsonschema:"por qué se corrige (queda en la bitácora), de 1 a 200 letras"`
	ExpectedVersion    string         `json:"expected_version,omitempty" jsonschema:"obligatorio al aplicar: el expectedVersion que devolvió la vista previa"`
}

type modifierPickArg struct {
	OptionID int64 `json:"option_id" jsonschema:"opción (de modifier_options_list o de order_get)"`
	Quantity int   `json:"quantity" jsonschema:"cuántas veces va en el renglón, de 1 en adelante"`
}

type lineModifiersArgs struct {
	writeCommon
	OrderID         int64             `json:"order_id" jsonschema:"pedido (de sales_list)"`
	LineID          int64             `json:"line_id" jsonschema:"renglón del pedido (de order_get)"`
	Modifiers       []modifierPickArg `json:"modifiers" jsonschema:"la selección COMPLETA nueva del renglón (no un cambio): todas las opciones que debe llevar"`
	Reason          string            `json:"reason" jsonschema:"por qué se cambia (queda en la bitácora), de 1 a 200 letras"`
	ExpectedVersion string            `json:"expected_version,omitempty" jsonschema:"obligatorio al aplicar: el expectedVersion que devolvió la vista previa"`
}

func (in lineModifiersArgs) body(withVersion bool) (map[string]any, error) {
	if err := positive("order_id", in.OrderID); err != nil {
		return nil, err
	}
	if err := positive("line_id", in.LineID); err != nil {
		return nil, err
	}
	if err := requireReason(in.Reason, "cambia las opciones"); err != nil {
		return nil, err
	}
	mods := make([]map[string]any, 0, len(in.Modifiers))
	for _, m := range in.Modifiers {
		if err := positive("option_id", m.OptionID); err != nil {
			return nil, err
		}
		mods = append(mods, map[string]any{"optionId": m.OptionID, "quantity": m.Quantity})
	}
	b := map[string]any{"modifiers": mods, "reason": strings.TrimSpace(in.Reason)}
	if withVersion {
		if in.ExpectedVersion == "" {
			return nil, toolErr("Falta expected_version: pide primero la vista previa y copia su expectedVersion.")
		}
		b["expectedVersion"] = in.ExpectedVersion
	}
	return b, nil
}

type platformRefArgs struct {
	writeCommon
	OrderID          int64  `json:"order_id" jsonschema:"pedido de plataforma (de sales_list)"`
	PlatformOrderRef string `json:"platform_order_ref" jsonschema:"el folio del pedido en el portal de la plataforma"`
	Reason           string `json:"reason" jsonschema:"por qué se cambia (queda en la bitácora), de 1 a 200 letras"`
}

func (in chargeCorrectArgs) body(withVersion bool) (map[string]any, error) {
	if err := positive("order_id", in.OrderID); err != nil {
		return nil, err
	}
	if len(in.LinePrices) == 0 && in.Discount == nil && in.DiscountAbsorbedBy == "" {
		return nil, toolErr("No hay nada que corregir: manda line_prices, discount o discount_absorbed_by.")
	}
	if err := requireReason(in.Reason, "corrige lo cobrado"); err != nil {
		return nil, err
	}
	b := map[string]any{"reason": strings.TrimSpace(in.Reason)}
	if len(in.LinePrices) > 0 {
		lp := make([]map[string]any, 0, len(in.LinePrices))
		for _, l := range in.LinePrices {
			if err := positive("line_id", l.LineID); err != nil {
				return nil, err
			}
			lp = append(lp, map[string]any{"lineId": l.LineID, "unitPrice": l.UnitPrice})
		}
		b["linePrices"] = lp
	}
	if in.Discount != nil {
		b["discount"] = *in.Discount
	}
	// Sin discount, etiqueta quién absorbió el descuento que ya tiene el pedido (uno anterior a la 0131).
	if in.DiscountAbsorbedBy != "" {
		b["discountAbsorbedBy"] = in.DiscountAbsorbedBy
	}
	if withVersion {
		if in.ExpectedVersion == "" {
			return nil, toolErr("Falta expected_version: pide primero la vista previa y copia su expectedVersion.")
		}
		b["expectedVersion"] = in.ExpectedVersion
	}
	return b, nil
}

// previewDispatch corre la ruta de vista previa y devuelve su respuesta o el error para el agente.
func previewDispatch(s *mcpSession, ctx context.Context, tool, pattern string, params map[string]int64, body any) (json.RawMessage, error) {
	status, resp, err := s.dispatch(ctx, tool, http.MethodPost, pattern, params, nil, body)
	if err != nil {
		slog.ErrorContext(ctx, "mcp_dispatch_failed", "tool", tool, "pattern", pattern, "error", err.Error())
		return nil, toolError{msg: "Error interno del servidor MCP. Avísale al administrador.", status: http.StatusInternalServerError}
	}
	if status >= 400 {
		return nil, toolError{msg: toolHint(status, resp, mcpListTool[tool]), status: status}
	}
	return json.RawMessage(resp), nil
}

func register100() {
	chargeState := orderState("order_charge_correct")
	writeTool(writeSpec[chargeCorrectArgs]{
		name: "order_charge_correct",
		refs: func(in chargeCorrectArgs) []domain.Ref {
			var l refList
			l.add(domain.RefOrder, in.OrderID)
			return l
		},
		route: func(_ *mcpSession, _ context.Context, in chargeCorrectArgs) (string, string, map[string]int64, url.Values, any, error) {
			dry := in.DryRun == nil || *in.DryRun
			body, err := in.body(!dry)
			if err != nil {
				return "", "", nil, nil, nil, err
			}
			return http.MethodPost, pChargeCorrection, ids(in.OrderID), nil, body, nil
		},
		strictPreview: func(s *mcpSession, ctx context.Context, in chargeCorrectArgs) (any, []string, error) {
			body, err := in.body(false)
			if err != nil {
				return nil, nil, err
			}
			resp, err := previewDispatch(s, ctx, "order_charge_correct", pChargeCorrectionPreview, ids(in.OrderID), body)
			if err != nil {
				return nil, nil, err
			}
			return resp, []string{
				"Al aplicar manda dry_run: false, una idempotency_key nueva y expected_version con el expectedVersion de aquí.",
				"Solo se ajusta el pago en línea de la plataforma del pedido; si su turno ya cerró (payment.sessionClosed), " +
					"el corte de ese método se mueve por la misma diferencia. El efectivo y la tarjeta no se tocan.",
				"settlement es lo que dijo el documento de pago de la plataforma, si ya se capturó: no se modifica.",
			}, nil
		},
		state: func(s *mcpSession, ctx context.Context, in chargeCorrectArgs, _ json.RawMessage) any {
			return chargeState(s, ctx, in.OrderID)
		},
	})

	modsState := orderState("order_line_modifiers_set")
	writeTool(writeSpec[lineModifiersArgs]{
		name: "order_line_modifiers_set",
		refs: func(in lineModifiersArgs) []domain.Ref {
			var l refList
			l.add(domain.RefOrder, in.OrderID)
			for _, m := range in.Modifiers {
				l.add(domain.RefOption, m.OptionID)
			}
			return l
		},
		route: func(_ *mcpSession, _ context.Context, in lineModifiersArgs) (string, string, map[string]int64, url.Values, any, error) {
			dry := in.DryRun == nil || *in.DryRun
			body, err := in.body(!dry)
			if err != nil {
				return "", "", nil, nil, nil, err
			}
			return http.MethodPut, pLineModifiers, orderAndLine(in.OrderID, in.LineID), nil, body, nil
		},
		strictPreview: func(s *mcpSession, ctx context.Context, in lineModifiersArgs) (any, []string, error) {
			body, err := in.body(false)
			if err != nil {
				return nil, nil, err
			}
			resp, err := previewDispatch(s, ctx, "order_line_modifiers_set", pLineModifiersPreview, orderAndLine(in.OrderID, in.LineID), body)
			if err != nil {
				return nil, nil, err
			}
			return resp, []string{
				"Al aplicar manda dry_run: false, una idempotency_key nueva y expected_version con el expectedVersion de aquí.",
				"restock vuelve al almacén (lo que se capturó y no salió) y deplete sale; un renglón muy viejo puede no mover nada.",
				"Si el pedido ya está cobrado, el cambio no puede mover su precio: para eso es order_charge_correct.",
			}, nil
		},
		state: func(s *mcpSession, ctx context.Context, in lineModifiersArgs, _ json.RawMessage) any {
			return modsState(s, ctx, in.OrderID)
		},
	})

	refState := orderState("order_platform_ref_set")
	writeTool(writeSpec[platformRefArgs]{
		name: "order_platform_ref_set",
		refs: func(in platformRefArgs) []domain.Ref {
			var l refList
			l.add(domain.RefOrder, in.OrderID)
			return l
		},
		route: func(_ *mcpSession, _ context.Context, in platformRefArgs) (string, string, map[string]int64, url.Values, any, error) {
			if err := positive("order_id", in.OrderID); err != nil {
				return "", "", nil, nil, nil, err
			}
			if strings.TrimSpace(in.PlatformOrderRef) == "" {
				return "", "", nil, nil, nil, toolErr("platform_order_ref es obligatorio: el folio del portal.")
			}
			if err := requireReason(in.Reason, "cambia el folio"); err != nil {
				return "", "", nil, nil, nil, err
			}
			return http.MethodPatch, pOrderPlatformRef, ids(in.OrderID), nil,
				map[string]any{"platformOrderRef": strings.TrimSpace(in.PlatformOrderRef), "reason": strings.TrimSpace(in.Reason)}, nil
		},
		preview: func(_ *mcpSession, _ context.Context, _ platformRefArgs) (any, []string) {
			return nil, []string{"Si otro pedido de la misma plataforma ya tiene ese folio, aplicar se rechaza y dice cuál (número y fecha)."}
		},
		state: func(s *mcpSession, ctx context.Context, in platformRefArgs, _ json.RawMessage) any {
			return refState(s, ctx, in.OrderID)
		},
	})
}
