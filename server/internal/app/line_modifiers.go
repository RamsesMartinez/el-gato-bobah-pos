package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// LineModifiersCmd cambia las opciones de un renglón ya guardado (spec 100). Picks es la selección
// COMPLETA nueva. CanCorrectCharges lo pone el handler con el permiso del usuario: hace falta cuando el
// pedido ya tiene pagos, y esa condición solo se sabe con el pedido bloqueado.
type LineModifiersCmd struct {
	OrderID, LineID   int64
	Picks             []domain.ModifierPick
	Reason            string
	Actor             int64
	CanCorrectCharges bool
	ExpectedVersion   string
}

// LineModifierView es una opción del renglón.
type LineModifierView struct {
	OptionID   int64           `json:"optionId"`
	Group      string          `json:"group"`
	Name       string          `json:"name"`
	Quantity   int             `json:"quantity"`
	PriceDelta decimal.Decimal `json:"priceDelta"`
}

// StockMoveView es lo que se repone o se descuenta de un insumo o producto.
type StockMoveView struct {
	ItemType     string          `json:"itemType"`
	IngredientID *int64          `json:"ingredientId,omitempty"`
	ProductID    *int64          `json:"productId,omitempty"`
	Name         string          `json:"name"`
	Quantity     decimal.Decimal `json:"quantity"`
}

// LineModifiersView es la vista previa (y lo aplicado).
type LineModifiersView struct {
	OrderID         int64              `json:"orderId"`
	LineID          int64              `json:"lineId"`
	Removed         []LineModifierView `json:"removed"`
	Added           []LineModifierView `json:"added"`
	LineTotalBefore decimal.Decimal    `json:"lineTotalBefore"`
	LineTotalAfter  decimal.Decimal    `json:"lineTotalAfter"`
	TotalBefore     decimal.Decimal    `json:"totalBefore"`
	TotalAfter      decimal.Decimal    `json:"totalAfter"`
	// Restock y Deplete: lo que vuelve al almacén y lo que sale. Vacíos si el renglón es anterior a que
	// los movimientos se ligaran a su renglón: no hay qué reponer, y descontar solo lo nuevo dejaría la
	// mitad de una corrección.
	Restock         []StockMoveView `json:"restock"`
	Deplete         []StockMoveView `json:"deplete"`
	ExpectedVersion string          `json:"expectedVersion"`
}

// PreviewLineModifiers corre el cambio y lo revierte.
func (s *OrdersService) PreviewLineModifiers(ctx context.Context, cmd LineModifiersCmd) (*LineModifiersView, error) {
	var view *LineModifiersView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		v, err := s.setLineModifiers(ctx, q, cmd, true)
		if err != nil {
			return err
		}
		view = v
		return errPreviewRollback
	})
	if errors.Is(err, errPreviewRollback) {
		return view, nil
	}
	return nil, err
}

// SetLineModifiers cambia las opciones de un renglón: repone el neto de lo que salió por las opciones
// que se van y descuenta las que entran. Se repone aunque el renglón ya haya salido a cocina, a
// diferencia de cancelarlo: esto corrige lo que se capturó contra lo que se sirvió, y lo que se capturó
// de más nunca salió del almacén (research R7).
func (s *OrdersService) SetLineModifiers(ctx context.Context, cmd LineModifiersCmd) (*LineModifiersView, error) {
	var view *LineModifiersView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		v, err := s.setLineModifiers(ctx, q, cmd, false)
		view = v
		return err
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}

func (s *OrdersService) setLineModifiers(ctx context.Context, q *db.Queries, cmd LineModifiersCmd, preview bool) (*LineModifiersView, error) {
	why, err := domain.MotivoValido(cmd.Reason)
	if err != nil {
		return nil, err
	}
	o, err := q.LockOrderForChargeCorrection(ctx, cmd.OrderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: Ese pedido no existe", domain.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if o.Status == "cancelada" || o.Status == "reembolsada" {
		return nil, fmt.Errorf("%w: el pedido está %s", domain.ErrConflict, o.Status)
	}
	version, err := chargeVersion(ctx, q, cmd.OrderID, o.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if !preview && cmd.ExpectedVersion != version {
		return nil, domain.ErrOrderChanged
	}
	paid, err := q.SumOrderPayments(ctx, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	hasPayments := paid.Pagado.IsPositive()
	// Sin el permiso de corregir cobros, solo un pedido que todavía se atiende: sin pagos, sin nada dado
	// por perdido, sin entregar y con su turno abierto. Cualquier otro ya está en un corte o un reporte,
	// y moverle el total o el inventario desde la caja reescribiría un día cerrado.
	vivo := !hasPayments && !o.WrittenOffAmount.IsPositive() && (o.Status == "abierta" || o.Status == "lista") &&
		// La consulta no trae el turno: `session_status` sale '' solo cuando no hay (coalesce).
		domain.OrderShiftLive(o.SessionStatus != "", o.SessionStatus, string(o.Status))
	if !vivo && !cmd.CanCorrectCharges {
		return nil, fmt.Errorf("%w: %s", domain.ErrForbidden, domain.PermissionDeniedMessage(domain.PermOrdersCorrectCharges))
	}
	line, err := q.LockLineForModifiers(ctx, db.LockLineForModifiersParams{LineID: cmd.LineID, OrderID: cmd.OrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: Ese renglón no es de este pedido", domain.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if line.CancelledAt.Valid || line.ProductID == nil {
		return nil, fmt.Errorf("%w: ese renglón está cancelado", domain.ErrConflict)
	}
	oldMods, err := q.ListLineModifiersForEdit(ctx, cmd.LineID)
	if err != nil {
		return nil, err
	}
	groupRows, err := q.ListProductGroupsForEdit(ctx, *line.ProductID)
	if err != nil {
		return nil, err
	}
	in := domain.ModifierEditInput{New: cmd.Picks, LineQty: line.Quantity, UnitPrice: line.UnitPrice,
		LineTotal: line.LineTotal, HasPayments: hasPayments, Options: map[int64]domain.EditOption{}}
	groupIDs := make([]int64, 0, len(groupRows))
	for _, g := range groupRows {
		in.Groups = append(in.Groups, domain.EditGroup{ID: g.GroupID, Title: g.Title, Min: int(g.MinSelect), Max: int(g.MaxSelect)})
		groupIDs = append(groupIDs, g.GroupID)
	}
	lista, err := listaDePreciosQ(ctx, q, o.DeliveryPlatformID)
	if err != nil {
		return nil, err
	}
	optRows, err := q.ListGroupOptionsForEdit(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	catalog := map[int64]db.ListGroupOptionsForEditRow{}
	for _, r := range optRows {
		catalog[r.ID] = r
		in.Options[r.ID] = domain.EditOption{ID: r.ID, GroupID: r.GroupID, Name: r.Name, Active: r.IsActive,
			MaxPerLine: int(r.MaxPerLine), PriceDelta: domain.PlatformPrice(r.PriceDelta, lista.margen, lista.opcion[r.ID])}
	}
	snapshot := map[int64]db.ListLineModifiersForEditRow{}
	for _, m := range oldMods {
		snapshot[m.ModifierOptionID] = m
		in.Old = append(in.Old, domain.LineModifier{OptionID: m.ModifierOptionID, Qty: int(m.Quantity), PriceDelta: m.PriceDelta})
	}
	plan, err := domain.ModifierEditPlan(in)
	if err != nil {
		return nil, err
	}

	view := &LineModifiersView{OrderID: cmd.OrderID, LineID: cmd.LineID, LineTotalBefore: line.LineTotal, LineTotalAfter: plan.LineTotal,
		TotalBefore: o.Total, ExpectedVersion: version, Removed: []LineModifierView{}, Added: []LineModifierView{},
		Restock: []StockMoveView{}, Deplete: []StockMoveView{}}
	for _, m := range plan.Removed {
		sm := snapshot[m.OptionID]
		view.Removed = append(view.Removed, LineModifierView{OptionID: m.OptionID, Group: sm.GroupTitle, Name: sm.OptionName, Quantity: m.Qty, PriceDelta: m.PriceDelta})
	}
	for _, m := range plan.Added {
		c := catalog[m.OptionID]
		view.Added = append(view.Added, LineModifierView{OptionID: m.OptionID, Group: c.GroupTitle, Name: c.Name, Quantity: m.Qty, PriceDelta: m.PriceDelta})
	}

	// Las opciones del renglón se reescriben: las que se quedan con su copia de entonces (nombre, precio
	// y costo), las que entran con la de hoy.
	if err := q.DeleteLineModifiers(ctx, cmd.LineID); err != nil {
		return nil, err
	}
	unitCost := decimal.Zero
	for _, m := range plan.Kept {
		sm := snapshot[m.OptionID]
		if err := q.InsertLineModifier(ctx, db.InsertLineModifierParams{OrderLineID: cmd.LineID, ModifierOptionID: m.OptionID,
			GroupTitle: sm.GroupTitle, OptionName: sm.OptionName, Quantity: sm.Quantity, PriceDelta: sm.PriceDelta, UnitCost: sm.UnitCost}); err != nil {
			return nil, err
		}
		unitCost = unitCost.Add(sm.UnitCost.Mul(decimal.NewFromInt(int64(sm.Quantity))))
	}
	for _, m := range plan.Added {
		c := catalog[m.OptionID]
		if err := q.InsertLineModifier(ctx, db.InsertLineModifierParams{OrderLineID: cmd.LineID, ModifierOptionID: m.OptionID,
			GroupTitle: c.GroupTitle, OptionName: c.Name, Quantity: int16(m.Qty), PriceDelta: m.PriceDelta, UnitCost: c.CurrentCost}); err != nil {
			return nil, err
		}
		unitCost = unitCost.Add(c.CurrentCost.Mul(decimal.NewFromInt(int64(m.Qty))))
	}
	// El costo del renglón: el del producto (lo que no era de las opciones) más el de las opciones nuevas.
	oldModsCost := decimal.Zero
	for _, m := range oldMods {
		oldModsCost = oldModsCost.Add(m.UnitCost.Mul(decimal.NewFromInt(int64(m.Quantity))))
	}
	if err := q.UpdateLineModifiersTotals(ctx, db.UpdateLineModifiersTotalsParams{ID: cmd.LineID, ModifiersTotal: plan.ModifiersTotal,
		LineTotal: plan.LineTotal, UnitCost: line.UnitCost.Sub(oldModsCost).Add(unitCost)}); err != nil {
		return nil, err
	}
	if err := q.RecalcOrderTotals(ctx, cmd.OrderID); err != nil {
		return nil, err
	}

	if err := s.moveLineOptionsStock(ctx, q, cmd, plan, line.Quantity, view); err != nil {
		return nil, err
	}
	after, err := q.LockOrderForChargeCorrection(ctx, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	view.TotalAfter = after.Total

	if err := auditOrder(ctx, q, "order.line_modifiers_changed", cmd.OrderID, &cmd.Actor,
		map[string]any{"lineId": cmd.LineID, "removed": view.Removed, "lineTotal": line.LineTotal},
		map[string]any{"lineId": cmd.LineID, "added": view.Added, "lineTotal": plan.LineTotal, "reason": why,
			"restock": view.Restock, "deplete": view.Deplete}); err != nil {
		return nil, err
	}
	return view, nil
}

// moveLineOptionsStock repone el neto de las opciones que salen y descuenta las que entran, en el
// almacén del renglón. Un renglón sin movimientos ligados no mueve nada.
func (s *OrdersService) moveLineOptionsStock(ctx context.Context, q *db.Queries, cmd LineModifiersCmd, plan domain.ModifierEditResult,
	lineQty decimal.Decimal, view *LineModifiersView) error {
	has, err := q.LineHasMovements(ctx, cmd.LineID)
	if err != nil || !has {
		return err
	}
	warehouse, err := q.LineMovementWarehouse(ctx, cmd.LineID)
	if err != nil {
		return err
	}
	if len(plan.Removed) > 0 {
		ids := make([]int64, 0, len(plan.Removed))
		for _, m := range plan.Removed {
			ids = append(ids, m.OptionID)
		}
		before, err := lineOptionNet(ctx, q, cmd.LineID)
		if err != nil {
			return err
		}
		if err := q.RestockLineOptionsNet(ctx, db.RestockLineOptionsNetParams{LineID: &cmd.LineID, OptionIds: ids, ActorID: &cmd.Actor}); err != nil {
			return err
		}
		for _, id := range ids {
			for _, mv := range before[id] {
				mv.Quantity = mv.Quantity.Neg()
				view.Restock = append(view.Restock, mv)
			}
		}
	}
	if len(plan.Added) == 0 {
		return nil
	}
	graph, err := loadStockGraph(ctx, q)
	if err != nil {
		return err
	}
	sale := domain.SaleLine{Qty: lineQty}
	added := map[int64]bool{}
	for _, m := range plan.Added {
		sale.Options = append(sale.Options, domain.SaleOption{OptionID: m.OptionID, Qty: decimal.NewFromInt(int64(m.Qty))})
		added[m.OptionID] = true
	}
	deltas, _ := graph.ExpandSale(sale)
	if graph.DeductExpectedWaste {
		for _, d := range graph.ExpectedWasteOfSale(sale) {
			d.ItemType = "merma:" + d.ItemType
			deltas = append(deltas, d)
		}
	}
	for _, d := range deltas {
		if d.OptionID == nil || !added[*d.OptionID] {
			continue
		}
		reason, kind := "venta", "venta"
		itemType := d.ItemType
		if len(itemType) > 6 && itemType[:6] == "merma:" {
			itemType, reason, kind = itemType[6:], "merma esperada", "merma_esperada"
		}
		p := movementIngredientOrProduct(cmd.OrderID, cmd.LineID, cmd.Actor, reason, itemType, d.IngredientID, d.ProductID, d.Qty.Neg())
		p.MovementType = db.StockMovementType(kind)
		p.ModifierOptionID = d.OptionID
		p.ComponentOfProductID = d.ComponentOf
		p.WarehouseID = &warehouse
		if err := insertDepletion(ctx, q, p); err != nil {
			return err
		}
		if kind == "venta" {
			view.Deplete = append(view.Deplete, StockMoveView{ItemType: itemType, IngredientID: d.IngredientID, ProductID: d.ProductID,
				Quantity: domain.Round4(d.Qty)})
		}
	}
	return nil
}

// lineOptionNet es el neto de lo que salió por cada opción del renglón (negativo = salió).
func lineOptionNet(ctx context.Context, q *db.Queries, lineID int64) (map[int64][]StockMoveView, error) {
	rows, err := q.LineOptionNetMovements(ctx, lineID)
	if err != nil {
		return nil, err
	}
	out := map[int64][]StockMoveView{}
	for _, r := range rows {
		if r.ModifierOptionID == nil {
			continue
		}
		out[*r.ModifierOptionID] = append(out[*r.ModifierOptionID], StockMoveView{ItemType: r.ItemType, IngredientID: r.IngredientID,
			ProductID: r.ProductID, Name: r.Name, Quantity: r.Net})
	}
	return out, nil
}
