//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"uuid"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// La herramienta de la spec 102 por la puerta del MCP: vista previa sin escribir, aplicar con clave y
// con la versión de la vista previa, repetir sin duplicar.
func TestMCPOrderPaymentBounce(t *testing.T) {
	t.Parallel()
	o := newOrderWorld(t)
	w := o.w
	var spei int16
	if err := w.owner.Pool.QueryRow(context.Background(), `select id from payment_methods where company_id = $1 and name = 'Transferencia SPEI'`,
		w.company).Scan(&spei); err != nil {
		t.Fatal(err)
	}
	order, err := o.orders.Create(o.octx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "mostrador",
		OpenedBy: w.admin, Lines: []domain.OrderLineInput{{ProductID: o.propio, Qty: decimal.NewFromInt(1)}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.orders.Charge(o.octx, app.ChargeCmd{OrderID: order.ID, MethodID: spei, Amount: order.Total, ActorID: w.admin}); err != nil {
		t.Fatal(err)
	}
	if err := o.orders.DeliverAll(o.octx, order.ID); err != nil {
		t.Fatal(err)
	}
	var pay int64
	if err := w.owner.Pool.QueryRow(context.Background(), `select id from order_payments where order_id = $1`, order.ID).Scan(&pay); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"order_id": order.ID, "payment_id": pay, "reason": "el banco devolvió la transferencia"}

	prev := callTool(t, w.router, o.tok, "order_payment_bounce", args)
	previewed(t, prev)
	for _, want := range []string{"writeOff", "expectedVersion", "tipPaidOut"} {
		if !strings.Contains(prev.text, want) {
			t.Fatalf("la vista previa no dice %s: %s", want, prev.text)
		}
	}
	if n := scalar(t, w, `select count(*) from order_payments where id = $1 and bounced_at is not null`, pay); n != 0 {
		t.Fatal("la vista previa escribió el rebote")
	}
	refused(t, callTool(t, w.router, o.tok, "order_payment_bounce", applyArgs(args, "rebote-sin-version")), "expected_version")

	resolved, _ := prev.data["resolved"].(map[string]any)
	version, _ := resolved["expectedVersion"].(string)
	apply := applyArgs(map[string]any{"order_id": order.ID, "payment_id": pay, "reason": "el banco devolvió la transferencia",
		"expected_version": version}, "rebote-spei-0001")
	applied(t, callTool(t, w.router, o.tok, "order_payment_bounce", apply))
	again := callTool(t, w.router, o.tok, "order_payment_bounce", apply)
	if again.data["replayed"] != true {
		t.Fatalf("la repetición no se reconoció: %s", again.text)
	}
	if n := scalar(t, w, `select count(*) from audit_events where action = 'payment.bounced' and order_id = $1`, order.ID); n != 1 {
		t.Fatalf("eventos del rebote = %d; quiere 1", n)
	}
	if n := scalar(t, w, `select count(*) from orders where id = $1 and written_off_amount = total`, order.ID); n != 1 {
		t.Fatal("lo perdido no es el total del pedido")
	}
	if d := auditDevice(t, w, "payment.bounced", order.ID); !strings.Contains(d, `"agent": "mcp"`) {
		t.Fatalf("la bitácora no dice que vino del agente: %s", d)
	}
}
