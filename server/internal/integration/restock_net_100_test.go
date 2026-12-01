//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
)

// REPONER EL NETO, NO LA VENTA (spec 100, FR-027; revisión de arquitectura G1). Desde que se pueden
// cambiar las opciones de un renglón ya guardado, un renglón puede tener una reposición parcial antes
// de cancelarse: lo que salió por la opción que se quitó ya volvió al almacén. Cancelar después el
// renglón entero invertía TODA su venta, y la parte ya repuesta volvía dos veces: existencias
// inventadas que el siguiente conteo lee como faltante del personal.
func TestCancellingALineAfterAPartialRestockGivesBackOnlyTheNet(t *testing.T) {
	t.Parallel()
	k := newDeductKit(t, false)
	o := k.sell(t, "1")
	// La parte que ya volvió: lo que hace la edición de opciones al quitar una (aquí, la leche entera).
	if _, err := k.st.Pool.Exec(context.Background(), `
		insert into stock_movements (item_type, ingredient_id, movement_type, quantity, order_id, order_line_id, user_id, reason, warehouse_id)
		select item_type, ingredient_id, 'cancelacion', -quantity, order_id, order_line_id, user_id, 'opción quitada', warehouse_id
		  from stock_movements where order_line_id = $1 and movement_type = 'venta'`, o.Lines[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.svc.CancelarRenglon(context.Background(), o.ID, o.Lines[0].ID, k.cajero, "el cliente cambió de opinión"); err != nil {
		t.Fatal(err)
	}
	total := decimal.Zero
	for _, q := range k.moved(t) {
		total = total.Add(q)
	}
	if !total.IsZero() {
		t.Fatalf("la leche quedó movida %s (%v) tras cancelar un renglón ya repuesto: se repuso dos veces", total, k.moved(t))
	}
}
