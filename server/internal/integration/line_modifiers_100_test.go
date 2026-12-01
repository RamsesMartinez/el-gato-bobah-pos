//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"uuid"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// CAMBIAR LAS OPCIONES DE UN RENGLÓN YA GUARDADO (spec 100, US2). El caso de DiDi: unas papas salieron
// con queso para nachos y el POS guardó catsup. Al corregirlo, el catsup que nunca salió vuelve al
// almacén y el queso se descuenta; nada más se mueve.
type modKit struct {
	st                     *store.Store
	ctx                    context.Context
	svc                    *app.OrdersService
	admin, cajero          int64
	catsupIng, quesoIng    int64
	papas                  int64
	catsup, queso, sinNada int64
	extra                  int64
}

func newModKit(t *testing.T) modKit {
	t.Helper()
	st := newTestStore(t)
	k := modKit{st: st, ctx: context.Background(), svc: app.NewOrdersService(st, clock)}
	k.admin = makeUser(t, st, "admin_mods_100", "admin")
	k.cajero = makeUser(t, st, "cajero_mods_100", "cajero")
	k.catsupIng = ingredientIn(t, st, defaultCompanyID, "Catsup mods", "g")
	k.quesoIng = ingredientIn(t, st, defaultCompanyID, "Queso mods", "g")
	k.papas = makeProduct(t, st, "Papas mods", pesos("100"), false)
	sinPreparacion(t, st, k.papas)
	one := func(dst *int64, sql string, args ...any) {
		t.Helper()
		if err := st.Pool.QueryRow(k.ctx, sql, args...).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	var aderezos, extras int64
	one(&aderezos, `insert into modifier_groups (company_id, name) values ($1, 'Aderezos mods') returning id`, defaultCompanyID)
	one(&extras, `insert into modifier_groups (company_id, name) values ($1, 'Extras mods') returning id`, defaultCompanyID)
	for _, g := range []struct {
		id       int64
		min, max int
	}{{aderezos, 1, 1}, {extras, 0, 2}} {
		if _, err := st.Pool.Exec(k.ctx, `insert into product_modifier_groups (company_id, product_id, group_id, title, min_select, max_select)
			values ($1, $2, $3, 'g', $4, $5)`, defaultCompanyID, k.papas, g.id, g.min, g.max); err != nil {
			t.Fatal(err)
		}
	}
	one(&k.catsup, `insert into modifier_options (company_id, group_id, name, price_delta, recipe_id) values ($1, $2, 'Catsup', 0, $3) returning id`,
		defaultCompanyID, aderezos, makeRecipe(t, st, map[int64]string{k.catsupIng: "50"}))
	one(&k.queso, `insert into modifier_options (company_id, group_id, name, price_delta, recipe_id) values ($1, $2, 'Queso para nachos', 0, $3) returning id`,
		defaultCompanyID, aderezos, makeRecipe(t, st, map[int64]string{k.quesoIng: "40"}))
	one(&k.sinNada, `insert into modifier_options (company_id, group_id, name, price_delta) values ($1, $2, 'No aplica', 0) returning id`,
		defaultCompanyID, extras)
	one(&k.extra, `insert into modifier_options (company_id, group_id, name, price_delta, recipe_id) values ($1, $2, 'Queso extra', 20, $3) returning id`,
		defaultCompanyID, extras, makeRecipe(t, st, map[int64]string{k.quesoIng: "30"}))
	abrirCajaPrincipal(t, st, k.admin)
	return k
}

// sell vende unas papas con catsup; paid las cobra en efectivo.
func (k modKit) sell(t *testing.T, paid bool) *app.OrderView {
	t.Helper()
	o, err := k.svc.Create(k.ctx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: k.admin,
		Lines: []domain.OrderLineInput{{ProductID: k.papas, Qty: pesos("1"), Modifiers: []domain.OrderModInput{{OptionID: k.catsup, Qty: 1}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if paid {
		if _, err := k.svc.Charge(k.ctx, app.ChargeCmd{OrderID: o.ID, MethodID: paymentMethodID(t, k.st, "Efectivo"), Amount: o.Total, ActorID: k.admin}); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

// moved suma lo que se movió de un insumo por ese pedido.
func (k modKit) moved(t *testing.T, ing int64) decimal.Decimal {
	t.Helper()
	var q decimal.Decimal
	if err := k.st.Pool.QueryRow(k.ctx, `select coalesce(sum(quantity), 0) from stock_movements where ingredient_id = $1`, ing).Scan(&q); err != nil {
		t.Fatal(err)
	}
	return q
}

func (k modKit) set(t *testing.T, o *app.OrderView, actor int64, picks ...domain.ModifierPick) (*app.LineModifiersView, error) {
	t.Helper()
	cmd := app.LineModifiersCmd{OrderID: o.ID, LineID: o.Lines[0].ID, Picks: picks, Reason: "aderezo equivocado", Actor: actor, CanCorrectCharges: actor == k.admin}
	prev, err := k.svc.PreviewLineModifiers(k.ctx, cmd)
	if err != nil {
		return nil, err
	}
	cmd.ExpectedVersion = prev.ExpectedVersion
	return k.svc.SetLineModifiers(k.ctx, cmd)
}

func TestLineModifiersEditRestocksAndDepletes(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o := k.sell(t, true)
	if err := k.svc.DeliverAll(k.ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	v, err := k.set(t, o, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !k.moved(t, k.catsupIng).IsZero() || !k.moved(t, k.quesoIng).Equal(pesos("-40")) {
		t.Fatalf("catsup %s y queso %s; quiere 0 (nunca salió) y -40", k.moved(t, k.catsupIng), k.moved(t, k.quesoIng))
	}
	if !v.TotalAfter.Equal(v.TotalBefore) {
		t.Fatalf("el total cambió de %s a %s por un aderezo de $0", v.TotalBefore, v.TotalAfter)
	}
	d, _ := k.svc.Detail(k.ctx, o.ID)
	if len(d.Lines[0].Modifiers) != 1 || d.Lines[0].Modifiers[0].Name != "Queso para nachos" {
		t.Fatalf("el renglón quedó con %+v", d.Lines[0].Modifiers)
	}
	var n int
	_ = k.st.Pool.QueryRow(k.ctx, `select count(*) from audit_events where action = 'order.line_modifiers_changed' and order_id = $1
		and after->>'reason' = 'aderezo equivocado'`, o.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("%d eventos de bitácora; quiere 1 con su motivo", n)
	}
}

func TestLineModifiersRemoveAddRemoveNetsToZero(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o := k.sell(t, false)
	for _, p := range []int64{k.queso, k.catsup, k.queso} {
		if _, err := k.set(t, o, k.admin, domain.ModifierPick{OptionID: p, Qty: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if !k.moved(t, k.catsupIng).IsZero() || !k.moved(t, k.quesoIng).Equal(pesos("-40")) {
		t.Fatalf("tras quitar, agregar y quitar: catsup %s, queso %s; quiere 0 y -40 (se repuso de más)", k.moved(t, k.catsupIng), k.moved(t, k.quesoIng))
	}
}

func TestLineModifiersThenCancellingTheLineDoesNotRestockTwice(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o := k.sell(t, false)
	if _, err := k.set(t, o, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.svc.CancelarRenglon(k.ctx, o.ID, o.Lines[0].ID, k.admin, "ya no lo quiso"); err != nil {
		t.Fatal(err)
	}
	if !k.moved(t, k.catsupIng).IsZero() || !k.moved(t, k.quesoIng).IsZero() {
		t.Fatalf("tras cancelar: catsup %s, queso %s; los dos deben quedar en 0", k.moved(t, k.catsupIng), k.moved(t, k.quesoIng))
	}
}

func TestLineModifiersLineWithoutMovementsMovesNothing(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o := k.sell(t, false)
	// Un renglón anterior a que los movimientos se ligaran: no hay qué reponer y no se descuenta solo lo nuevo.
	if _, err := k.st.Pool.Exec(k.ctx, `update stock_movements set order_line_id = null where order_id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.set(t, o, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	if !k.moved(t, k.quesoIng).IsZero() {
		t.Fatalf("un renglón sin movimientos descontó queso %s: dejaría la mitad de una corrección", k.moved(t, k.quesoIng))
	}
}

func TestLineModifiersRejects(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	paid := k.sell(t, true)
	if _, err := k.set(t, paid, k.admin, domain.ModifierPick{OptionID: k.catsup, Qty: 1}, domain.ModifierPick{OptionID: k.extra, Qty: 1}); !errors.Is(err, domain.ErrModifiersChangePriceWithPayments) {
		t.Fatalf("agregar un extra de $20 a un pedido cobrado = %v; quiere MODIFIERS_CHANGE_PRICE_WITH_PAYMENTS", err)
	}
	if _, err := k.set(t, paid, k.cajero, domain.ModifierPick{OptionID: k.queso, Qty: 1}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("un cajero cambiando las opciones de un pedido cobrado = %v; quiere prohibido", err)
	}
	if _, err := k.set(t, paid, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1}, domain.ModifierPick{OptionID: k.sinNada, Qty: 1},
		domain.ModifierPick{OptionID: k.extra, Qty: 1}); !errors.Is(err, domain.ErrModifierGroupLimits) {
		t.Fatalf("«No aplica» con otra del grupo = %v; quiere MODIFIER_GROUP_LIMITS", err)
	}
	open := k.sell(t, false)
	if err := k.svc.Cancel(k.ctx, open.ID, k.admin, "prueba"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.set(t, open, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1}); err == nil {
		t.Fatal("se cambiaron las opciones de un pedido cancelado")
	}
	unpaid := k.sell(t, false)
	if v, err := k.set(t, unpaid, k.cajero, domain.ModifierPick{OptionID: k.catsup, Qty: 1}, domain.ModifierPick{OptionID: k.extra, Qty: 1}); err != nil || !v.TotalAfter.Equal(pesos("120")) {
		t.Fatalf("sin pagos, un cajero agrega el extra: %v, %+v; quiere total 120", err, v)
	}
}

func TestLineModifiersIsolation(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o := k.sell(t, false)
	other := makeCompany(t, k.st, "otra-mods-100")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		cmd := app.LineModifiersCmd{OrderID: o.ID, LineID: o.Lines[0].ID, Picks: []domain.ModifierPick{{OptionID: k.queso, Qty: 1}},
			Reason: "x", Actor: k.admin, CanCorrectCharges: true}
		if _, err := app.NewOrdersService(st, clock).PreviewLineModifiers(ctx, cmd); err == nil {
			t.Fatal("se previsualizó el cambio de opciones de un pedido ajeno")
		}
	})
	if !k.moved(t, k.quesoIng).IsZero() {
		t.Fatal("se movió inventario desde otra empresa")
	}
}

func TestLineModifiersHTTP(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o := k.sell(t, true)
	r, token := ordersAPI(t, k.st, nil)
	_, cajeroTok := token("cajero_http_mods", "cajero")
	_, adminTok := token("admin_http_mods", "admin")
	path := "/api/v1/orders/" + strconv.FormatInt(o.ID, 10) + "/lines/" + strconv.FormatInt(o.Lines[0].ID, 10) + "/modifiers/preview"
	body := `{"modifiers": [{"optionId": ` + strconv.FormatInt(k.queso, 10) + `, "quantity": 1}], "reason": "aderezo equivocado"}`
	if w := do(t, r, http.MethodPost, path, cajeroTok, []byte(body), "application/json"); w.Code != http.StatusForbidden {
		t.Fatalf("cajero sobre un pedido cobrado = %d %s; quiere 403", w.Code, w.Body.String())
	}
	if w := do(t, r, http.MethodPost, path, adminTok, []byte(`{"modifiers": [], "reason": "x", "total": 1}`), "application/json"); w.Code != http.StatusBadRequest {
		t.Fatalf("campo desconocido = %d; quiere 400", w.Code)
	}
	w := do(t, r, http.MethodPost, path, adminTok, []byte(body), "application/json")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"restock":[{`) {
		t.Fatalf("vista previa del admin = %d %s; quiere 200 con lo que se repone", w.Code, w.Body.String())
	}
}

// Revisión de código (db-architect, alto): partir un renglón al que ya se le quitó una opción
// repartía solo la venta de esa opción y no su reposición. La pieza nueva se llevaba un consumo de algo
// que ya no lleva, y al cancelarla volvía al almacén un insumo que ya había vuelto.
func TestLineModifiersThenSplittingTheLineKeepsTheNet(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	o, err := k.svc.Create(k.ctx, app.CreateOrderCmd{ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: k.admin,
		Lines: []domain.OrderLineInput{{ProductID: k.papas, Qty: pesos("2"), Modifiers: []domain.OrderModInput{{OptionID: k.catsup, Qty: 1}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.set(t, o, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	uno := pesos("1")
	if _, err := k.svc.RemovePieces(k.ctx, o.ID, o.Lines[0].ID, k.admin, "sobró una", &uno); err != nil {
		t.Fatal(err)
	}
	if got := k.moved(t, k.catsupIng); !got.IsZero() {
		t.Fatalf("el catsup quedó movido %s tras quitarlo y partir el renglón; quiere 0 (salió y volvió una sola vez)", got)
	}
	if got := k.moved(t, k.quesoIng); !got.Equal(pesos("-40")) {
		t.Fatalf("el queso quedó movido %s; quiere -40 (una pieza se quedó, la otra se repuso)", got)
	}
}

// Revisión de seguridad (medio): sin el permiso de corregir cobros, cambiar opciones solo vale en un
// pedido que todavía se está atendiendo. Un pedido entregado (aunque no tenga pagos: total $0, o de un
// turno ya cerrado) o con algo dado por perdido ya está en un corte o en un reporte, y moverle el total o
// el inventario desde la caja reescribe un día cerrado.
func TestLineModifiersWithoutPermissionOnlyOnALiveOrder(t *testing.T) {
	t.Parallel()
	k := newModKit(t)
	entregado := k.sell(t, false)
	if err := k.svc.DeliverAll(k.ctx, entregado.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.set(t, entregado, k.cajero, domain.ModifierPick{OptionID: k.queso, Qty: 1}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("un cajero cambiando las opciones de un pedido entregado = %v; quiere prohibido", err)
	}
	perdido := k.sell(t, false)
	if _, err := k.st.Pool.Exec(k.ctx, `update orders set written_off_amount = 10, written_off_reason = 'x', written_off_by = $2,
		written_off_at = now(), written_off_business_date = business_date where id = $1`, perdido.ID, k.admin); err != nil {
		t.Fatal(err)
	}
	if _, err := k.set(t, perdido, k.cajero, domain.ModifierPick{OptionID: k.queso, Qty: 1}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("un cajero sobre un pedido con algo dado por perdido = %v; quiere prohibido", err)
	}
	if _, err := k.set(t, entregado, k.admin, domain.ModifierPick{OptionID: k.queso, Qty: 1}); err != nil {
		t.Fatalf("con el permiso de corregir cobros sí se corrige un pedido entregado: %v", err)
	}
}
