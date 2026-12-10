package app

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// Los renglones como los guarda el webhook (en profundidad) y como los devuelve la consulta: los
// platillos primero y luego las opciones por padre. Es la forma del primer pedido real de la
// plataforma, el que destapó el defecto.
func incomingRowsLikeTheFirstRealOrder() []db.ListLinesOfIncomingOrdersRow {
	d := decimal.RequireFromString
	p := func(v int64) *int64 { return &v }
	return []db.ListLinesOfIncomingOrdersRow{
		{ID: 1, IncomingOrderID: 10, ExternalName: "Bubble tea Taro", Quantity: d("1"), UnitPrice: d("100")},
		{ID: 4, IncomingOrderID: 10, ExternalName: "Alitas 6 pzas", Quantity: d("1"), UnitPrice: d("149")},
		{ID: 2, IncomingOrderID: 10, ParentLineID: p(1), ExternalName: "Grande", Quantity: d("1"), UnitPrice: d("25")},
		{ID: 3, IncomingOrderID: 10, ParentLineID: p(1), ExternalName: "50%", Quantity: d("1"), UnitPrice: d("0")},
		{ID: 5, IncomingOrderID: 10, ParentLineID: p(4), ExternalName: "Búfalo", Quantity: d("2"), UnitPrice: d("0")},
		{ID: 6, IncomingOrderID: 10, ParentLineID: p(4), ExternalName: "BBQ", Quantity: d("1"), UnitPrice: d("0")},
		{ID: 7, IncomingOrderID: 10, ParentLineID: p(4), ExternalName: "Bubble tea chico", Quantity: d("1"), UnitPrice: d("20")},
		{ID: 8, IncomingOrderID: 10, ParentLineID: p(7), ExternalName: "25%", Quantity: d("1"), UnitPrice: d("0")},
	}
}

// EL PRIMER PLATILLO PERDÍA TODAS SUS OPCIONES en la tarjeta por aceptar. El árbol guardaba un
// puntero al renglón dentro del slice de su pedido, y al agregar el segundo platillo el slice se
// realojaba: las opciones del primero se colgaban de una copia que ya nadie leía. Solo el último
// platillo de cada pedido (y la última opción de cada platillo) conservaba lo suyo.
func TestIncomingLinesTreeKeepsTheOptionsOfTheFirstDish(t *testing.T) {
	tree := incomingLinesTree(incomingRowsLikeTheFirstRealOrder())
	lines := tree[10]
	if len(lines) != 2 {
		t.Fatalf("el pedido trae 2 platillos y salieron %d", len(lines))
	}
	taro := lines[0]
	if len(taro.Options) != 2 || taro.Options[0].ExternalName != "Grande" || taro.Options[1].ExternalName != "50%" {
		t.Fatalf("el Taro perdió sus opciones (Grande, 50%%): %+v", taro.Options)
	}
	alitas := lines[1]
	if len(alitas.Options) != 3 {
		t.Fatalf("las alitas traen 3 opciones y salieron %d", len(alitas.Options))
	}
	if !alitas.Options[0].Quantity.Equal(decimal.NewFromInt(2)) {
		t.Fatalf("Búfalo va 2 veces y salió %s", alitas.Options[0].Quantity)
	}
	chico := alitas.Options[2]
	if len(chico.Options) != 1 || chico.Options[0].ExternalName != "25%" {
		t.Fatalf("el bubble tea de las alitas perdió su opción anidada (25%%): %+v", chico.Options)
	}
	if chico.Options[0].Options == nil {
		t.Fatalf("una opción sin hijos debe traer `options: []`, no null: tumba la pantalla con la API en 200")
	}
}

// LA OPCIÓN EMPAREJADA ANIDADA TAMBIÉN DESCUENTA ALMACÉN, por unidad del platillo y multiplicada
// por su opción padre: dos bubble teas chicos con perla dentro del combo son dos perlas por combo.
// Antes la anidada se ignoraba y su insumo nunca salía del almacén.
func TestMatchedNestedOptionDeductsPerDishTimesItsParent(t *testing.T) {
	d := decimal.RequireFromString
	perla, chico := int64(70), int64(71)
	opts := []RenglonPendiente{
		{ExternalName: "Bubble tea chico", Quantity: d("2"), modifierOptionID: &chico, Options: []RenglonPendiente{
			{ExternalName: "Perla", Quantity: d("1"), modifierOptionID: &perla},
		}},
		{ExternalName: "Sin pareja", Quantity: d("3")},
	}
	got := extrasEmparejados(opts, decimal.NewFromInt(1))
	if len(got) != 2 {
		t.Fatalf("se esperaban 2 extras (el chico y su perla), salieron %d: %+v", len(got), got)
	}
	if got[0].OptionID != chico || !got[0].Qty.Equal(d("2")) {
		t.Fatalf("el bubble tea chico descuenta 2 por combo: %+v", got[0])
	}
	if got[1].OptionID != perla || !got[1].Qty.Equal(d("2")) {
		t.Fatalf("la perla anidada descuenta 1 por cada chico, 2 por combo: %+v", got[1])
	}
}
