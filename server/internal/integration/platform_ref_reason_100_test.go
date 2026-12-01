//go:build integration

package integration

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"uuid"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// El folio de plataforma desde el MCP (spec 100, US3) lleva motivo, y la bitácora lo guarda: la
// corrección que finanzas hizo por SQL el 28-nov no dejó ni el motivo ni el rastro. La pantalla, que
// no lo manda, sigue igual.
func TestPlatformRefCarriesItsReason(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	r, token := ordersAPI(t, st, nil)
	cajero, tok := token("cajero_folio_100", "cajero")
	abrirCajaPrincipal(t, st, cajero)
	uber := platformID(t, st, defaultCompanyID, "Uber Eats")
	prod := makeProduct(t, st, "Ramen folio 100", pesos("100"), false)
	o, err := app.NewOrdersService(st, clock).Create(ctx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "domicilio",
		DeliveryPlatformID: &uber, OpenedBy: cajero, Lines: []domain.OrderLineInput{{ProductID: prod, Qty: pesos("1")}}})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/orders/" + strconv.FormatInt(o.ID, 10) + "/platform-ref"
	patch := func(body string) int {
		return do(t, r, http.MethodPatch, path, tok, []byte(body), "application/json").Code
	}
	if c := patch(`{"platformOrderRef": "AB12C", "reason": "` + strings.Repeat("a", 201) + `"}`); c != http.StatusBadRequest {
		t.Fatalf("motivo de 201 letras = %d; quiere 400", c)
	}
	if c := patch(`{"platformOrderRef": "AB12C", "reason": "faltaba el folio del portal"}`); c != http.StatusOK {
		t.Fatalf("con motivo = %d", c)
	}
	if c := patch(`{"platformOrderRef": "AB12D"}`); c != http.StatusOK {
		t.Fatalf("sin motivo, como la pantalla = %d", c)
	}
	var n int
	if err := st.Pool.QueryRow(ctx, `select count(*) from audit_events where action = 'order.platform_ref_set' and order_id = $1
		and after->>'reason' = 'faltaba el folio del portal'`, o.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d eventos con el motivo (%v); quiere 1", n, err)
	}
}
