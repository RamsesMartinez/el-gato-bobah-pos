//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"uuid"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// EL ASISTENTE (MCP) NOMBRA EL PEDIDO POR SU REFERENCIA (spec 104): order_get reenvía la vista del
// pedido, que trae la referencia, y no un número por turno.
func TestMCPOrderGetCarriesTheReference(t *testing.T) {
	t.Parallel()
	w := newMCPWorld(t)
	ctx := context.Background()
	prod := makeProduct(t, w.owner, "Café MCP referencia", decimal.RequireFromString("30"), true)
	abrirCajaPrincipal(t, w.owner, w.admin)
	pedido, err := app.NewOrdersService(w.owner, clock).Create(ctx, app.CreateOrderCmd{
		ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: w.admin,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := callTool(t, w.router, w.token(t, w.company, w.admin), "order_get", map[string]any{"order_id": pedido.ID})
	if res.isError {
		t.Fatalf("order_get: %s", res.text)
	}
	if !strings.Contains(res.text, *pedido.Reference) {
		t.Fatalf("order_get no trae la referencia %s: %s", *pedido.Reference, res.text)
	}
}
