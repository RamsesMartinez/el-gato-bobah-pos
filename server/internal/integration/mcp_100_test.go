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

// Las herramientas de la spec 100 por la puerta del MCP: vista previa sin escribir, aplicar con clave
// y con la versión que dio la vista previa, repetir sin duplicar, y nada sobre un pedido ajeno.

// paidPlatformOrder crea un pedido de Uber y lo cobra completo con «Uber Eats en línea».
func paidPlatformOrder(t *testing.T, o orderWorld) *app.OrderView {
	t.Helper()
	var online int16
	if err := o.w.owner.Pool.QueryRow(context.Background(), `select id from payment_methods
		where company_id = $1 and delivery_platform_id = $2 and not affects_cash_drawer`, o.w.company, o.uber).Scan(&online); err != nil {
		t.Fatal(err)
	}
	order, err := o.orders.Create(o.octx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "domicilio", DeliveryPlatformID: &o.uber,
		OpenedBy: o.w.admin, Lines: []domain.OrderLineInput{{ProductID: o.propio, Qty: decimal.NewFromInt(1)}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.orders.Charge(o.octx, app.ChargeCmd{OrderID: order.ID, MethodID: online, Amount: order.Total, ActorID: o.w.admin}); err != nil {
		t.Fatal(err)
	}
	return order
}

func TestMCPOrderChargeCorrect(t *testing.T) {
	t.Parallel()
	o := newOrderWorld(t)
	w := o.w
	order := paidPlatformOrder(t, o) // 150 de precio propio en Uber
	args := map[string]any{"order_id": order.ID, "discount": "30", "discount_absorbed_by": "store", "reason": "promoción del portal"}

	prev := callTool(t, w.router, o.tok, "order_charge_correct", args)
	previewed(t, prev)
	for _, want := range []string{`"total":"120"`, `"amountAfter":"120"`, "expectedVersion"} {
		if !strings.Contains(prev.text, want) {
			t.Fatalf("la vista previa no dice %s: %s", want, prev.text)
		}
	}
	if n := scalar(t, w, `select count(*) from orders where id = $1 and discount_total > 0`, order.ID); n != 0 {
		t.Fatal("la vista previa escribió el descuento")
	}
	refused(t, callTool(t, w.router, o.tok, "order_charge_correct", applyArgs(args, "corr-sin-version")), "expected_version")
	refused(t, callTool(t, w.router, o.tok, "order_charge_correct", map[string]any{"order_id": order.ID, "reason": "x"}), "nada que corregir")

	resolved, _ := prev.data["resolved"].(map[string]any)
	version, _ := resolved["expectedVersion"].(string)
	apply := applyArgs(map[string]any{"order_id": order.ID, "discount": "30", "discount_absorbed_by": "store",
		"reason": "promoción del portal", "expected_version": version}, "corr-uber-0001")
	applied(t, callTool(t, w.router, o.tok, "order_charge_correct", apply))
	again := callTool(t, w.router, o.tok, "order_charge_correct", apply)
	if again.data["replayed"] != true {
		t.Fatalf("la repetición no se reconoció: %s", again.text)
	}
	if n := scalar(t, w, `select count(*) from audit_events where action = 'order.charge_corrected' and order_id = $1`, order.ID); n != 1 {
		t.Fatalf("eventos de bitácora = %d; quiere 1", n)
	}
	if n := scalar(t, w, `select count(*) from orders o where id = $1 and total = 120 and discount_absorbed_by = 'store'
		and (select sum(amount) from order_payments where order_id = o.id) = 120`, order.ID); n != 1 {
		t.Fatal("el pedido no quedó en 120 con el pago en 120 y la promoción de la tienda")
	}
	if d := auditDevice(t, w, "order.charge_corrected", order.ID); !strings.Contains(d, `"agent": "mcp"`) {
		t.Fatalf("la bitácora no dice que vino del agente: %s", d)
	}

	t.Run("un token de otra empresa no ve el pedido", func(t *testing.T) {
		other := w.token(t, w.other, w.otherAdm, "write:orders")
		res := callTool(t, w.router, other, "order_charge_correct", args)
		if !res.isError {
			t.Fatalf("la otra empresa previsualizó la corrección de un pedido ajeno: %s", res.text)
		}
	})
}

func TestMCPOrderPlatformRefAndLineModifiers(t *testing.T) {
	t.Parallel()
	o := newOrderWorld(t)
	w := o.w
	ctx := context.Background()
	order := paidPlatformOrder(t, o)

	t.Run("folio con motivo, una sola vez", func(t *testing.T) {
		previewed(t, callTool(t, w.router, o.tok, "order_platform_ref_set", map[string]any{"order_id": order.ID, "platform_order_ref": "F41FA", "reason": "faltaba"}))
		refused(t, callTool(t, w.router, o.tok, "order_platform_ref_set", map[string]any{"order_id": order.ID, "platform_order_ref": "F41FA"}), "reason")
		args := applyArgs(map[string]any{"order_id": order.ID, "platform_order_ref": "F41FA", "reason": "faltaba el folio del portal"}, "folio-100-0001")
		applied(t, callTool(t, w.router, o.tok, "order_platform_ref_set", args))
		applied(t, callTool(t, w.router, o.tok, "order_platform_ref_set", args))
		if n := scalar(t, w, `select count(*) from audit_events where action = 'order.platform_ref_set' and order_id = $1
			and after->>'reason' = 'faltaba el folio del portal'`, order.ID); n != 1 {
			t.Fatalf("eventos con el motivo = %d; quiere 1", n)
		}
	})

	t.Run("cambiar un aderezo de $0 en un pedido abierto", func(t *testing.T) {
		var group, catsup, queso int64
		q := func(dst *int64, sql string, args ...any) {
			t.Helper()
			if err := w.owner.Pool.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
				t.Fatal(err)
			}
		}
		q(&group, `insert into modifier_groups (company_id, name) values ($1, 'Aderezos MCP 100') returning id`, w.company)
		if _, err := w.owner.Pool.Exec(ctx, `insert into product_modifier_groups (company_id, product_id, group_id, title, min_select, max_select)
			values ($1, $2, $3, 'Aderezo', 1, 1)`, w.company, o.propio, group); err != nil {
			t.Fatal(err)
		}
		q(&catsup, `insert into modifier_options (company_id, group_id, name, price_delta) values ($1, $2, 'Catsup', 0) returning id`, w.company, group)
		q(&queso, `insert into modifier_options (company_id, group_id, name, price_delta) values ($1, $2, 'Queso para nachos', 0) returning id`, w.company, group)
		mod, err := o.orders.Create(o.octx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "domicilio", DeliveryPlatformID: &o.uber,
			OpenedBy: w.admin, Lines: []domain.OrderLineInput{{ProductID: o.propio, Qty: decimal.NewFromInt(1),
				Modifiers: []domain.OrderModInput{{OptionID: catsup, Qty: 1}}}}})
		if err != nil {
			t.Fatal(err)
		}
		base := map[string]any{"order_id": mod.ID, "line_id": mod.Lines[0].ID, "reason": "aderezo equivocado",
			"modifiers": []map[string]any{{"option_id": queso, "quantity": 1}}}
		prev := callTool(t, w.router, o.tok, "order_line_modifiers_set", base)
		previewed(t, prev)
		if !strings.Contains(prev.text, "Queso para nachos") || !strings.Contains(prev.text, "expectedVersion") {
			t.Fatalf("la vista previa no dice qué entra: %s", prev.text)
		}
		resolved, _ := prev.data["resolved"].(map[string]any)
		version, _ := resolved["expectedVersion"].(string)
		apply := map[string]any{}
		for k, v := range base {
			apply[k] = v
		}
		apply["expected_version"] = version
		applied(t, callTool(t, w.router, o.tok, "order_line_modifiers_set", applyArgs(apply, "mods-100-0001")))
		if n := scalar(t, w, `select count(*) from order_line_modifiers where order_line_id = $1 and modifier_option_id = $2`, mod.Lines[0].ID, queso); n != 1 {
			t.Fatal("el renglón no quedó con el queso")
		}
	})
}
