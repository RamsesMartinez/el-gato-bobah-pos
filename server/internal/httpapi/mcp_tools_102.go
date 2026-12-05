package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// La herramienta de la spec 102: registrar un pago rebotado y dar por perdido lo que el pedido queda
// debiendo. Manda a la ruta lo mismo que mandaría una pantalla; la regla la aplica el servicio.

//nolint:gosec // G101: patrones de rutas; gosec confunde palabras con credenciales.
const (
	pPaymentBounce        = "/api/v1/orders/{id}/payments/{paymentId}/bounce"
	pPaymentBouncePreview = "/api/v1/orders/{id}/payments/{paymentId}/bounce/preview"
)

func init() {
	mcpToolRoutes["order_payment_bounce"] = []mcpRoute{{http.MethodPost, pPaymentBounce}, {http.MethodPost, pPaymentBouncePreview}, get(pOrder)}
	mcpListTool["order_payment_bounce"] = "order_get"
	register102()
}

type paymentBounceArgs struct {
	writeCommon
	OrderID         int64  `json:"order_id" jsonschema:"pedido de mostrador entregado (de sales_list)"`
	PaymentID       int64  `json:"payment_id" jsonschema:"pago que rebotó (de order_get)"`
	Reason          string `json:"reason" jsonschema:"por qué rebotó, por ejemplo «el banco devolvió la transferencia» (queda en la bitácora), de 1 a 200 letras"`
	ExpectedVersion string `json:"expected_version,omitempty" jsonschema:"obligatorio al aplicar: el expectedVersion que devolvió la vista previa"`
}

func (in paymentBounceArgs) body(withVersion bool) (map[string]any, error) {
	if err := positive("order_id", in.OrderID); err != nil {
		return nil, err
	}
	if err := positive("payment_id", in.PaymentID); err != nil {
		return nil, err
	}
	if err := requireReason(in.Reason, "registra el rebote"); err != nil {
		return nil, err
	}
	b := map[string]any{"reason": strings.TrimSpace(in.Reason)}
	if withVersion {
		if in.ExpectedVersion == "" {
			return nil, toolErr("Falta expected_version: pide primero la vista previa y copia su expectedVersion.")
		}
		b["expectedVersion"] = in.ExpectedVersion
	}
	return b, nil
}

func register102() {
	bounceState := orderState("order_payment_bounce")
	writeTool(writeSpec[paymentBounceArgs]{
		name: "order_payment_bounce",
		refs: func(in paymentBounceArgs) []domain.Ref {
			var l refList
			l.add(domain.RefOrder, in.OrderID)
			return l
		},
		route: func(_ *mcpSession, _ context.Context, in paymentBounceArgs) (string, string, map[string]int64, url.Values, any, error) {
			dry := in.DryRun == nil || *in.DryRun
			body, err := in.body(!dry)
			if err != nil {
				return "", "", nil, nil, nil, err
			}
			return http.MethodPost, pPaymentBounce, orderAndPayment(in.OrderID, in.PaymentID), nil, body, nil
		},
		strictPreview: func(s *mcpSession, ctx context.Context, in paymentBounceArgs) (any, []string, error) {
			body, err := in.body(false)
			if err != nil {
				return nil, nil, err
			}
			resp, err := previewDispatch(s, ctx, "order_payment_bounce", pPaymentBouncePreview, orderAndPayment(in.OrderID, in.PaymentID), body)
			if err != nil {
				return nil, nil, err
			}
			return resp, []string{
				"Al aplicar manda dry_run: false, una idempotency_key nueva y expected_version con el expectedVersion de aquí.",
				"El pago se queda en su día y en su turno (el corte no cambia); writeOff.amount se da por perdido con la " +
					"fecha de negocio de hoy (writeOff.businessDate), y Ventas de hoy resta lo rebotado de su método.",
				"payment.tipPaidOut es la propina de ese pago que ya se entregó al personal: no se reescribe.",
			}, nil
		},
		state: func(s *mcpSession, ctx context.Context, in paymentBounceArgs, _ json.RawMessage) any {
			return bounceState(s, ctx, in.OrderID)
		},
	})
}
