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
