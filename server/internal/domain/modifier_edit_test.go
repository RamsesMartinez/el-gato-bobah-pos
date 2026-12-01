package domain

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

// CAMBIAR LAS OPCIONES DE UN RENGLÓN YA GUARDADO (spec 100, US2). El caso: unas papas de DiDi salieron
// con «Queso para nachos» y el POS guardó «Catsup». Cada caso nombra el defecto que atrapa.

func papasConCatsup() ModifierEditInput {
	return ModifierEditInput{
		Groups: []EditGroup{{ID: 176, Title: "Aderezos para papas", Min: 1, Max: 3}, {ID: 99, Title: "Extras", Min: 0, Max: 2}},
		Options: map[int64]EditOption{
			1256: {ID: 1256, GroupID: 176, Name: "Catsup", Active: true, MaxPerLine: 1, PriceDelta: dd("0")},
			1258: {ID: 1258, GroupID: 176, Name: "Queso para nachos", Active: true, MaxPerLine: 1, PriceDelta: dd("0")},
			1259: {ID: 1259, GroupID: 176, Name: "Sin aderezo", Active: true, MaxPerLine: 1, PriceDelta: dd("0")},
			1300: {ID: 1300, GroupID: 99, Name: "Queso extra", Active: true, MaxPerLine: 2, PriceDelta: dd("20")},
			1301: {ID: 1301, GroupID: 99, Name: "Tocino", Active: false, MaxPerLine: 1, PriceDelta: dd("25")},
			1302: {ID: 1302, GroupID: 99, Name: "No aplica", Active: true, MaxPerLine: 1, PriceDelta: dd("0")},
			7777: {ID: 7777, GroupID: 555, Name: "De otro producto", Active: true, MaxPerLine: 1, PriceDelta: dd("0")},
		},
		Old:       []LineModifier{{OptionID: 1256, Qty: 1, PriceDelta: dd("0")}},
		LineQty:   dd("1"),
		UnitPrice: dd("145"),
		LineTotal: dd("145"),
	}
}

func TestModifierEditSwapsAFreeDressingWithoutTouchingThePrice(t *testing.T) {
	in := papasConCatsup()
	in.HasPayments = true
	in.New = []ModifierPick{{OptionID: 1258, Qty: 1}}
	out, err := ModifierEditPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Removed) != 1 || out.Removed[0].OptionID != 1256 || len(out.Added) != 1 || out.Added[0].OptionID != 1258 {
		t.Fatalf("sale %+v entra %+v; quiere sale catsup y entra queso", out.Removed, out.Added)
	}
	if !out.LineTotal.Equal(dd("145")) || out.PriceChanged {
		t.Fatalf("el renglón quedó en %s (cambió %v); un aderezo de $0 no mueve el precio", out.LineTotal, out.PriceChanged)
	}
}

func TestModifierEditKeptOptionsKeepTheirSnapshotPrice(t *testing.T) {
	in := papasConCatsup()
	// El extra se vendió a 15 y hoy la lista dice 20: el que se queda conserva lo que se cobró.
	in.Old = append(in.Old, LineModifier{OptionID: 1300, Qty: 1, PriceDelta: dd("15")})
	in.LineTotal = dd("160")
	in.New = []ModifierPick{{OptionID: 1258, Qty: 1}, {OptionID: 1300, Qty: 1}}
	out, err := ModifierEditPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if !out.LineTotal.Equal(dd("160")) || len(out.Removed) != 1 || len(out.Added) != 1 {
		t.Fatalf("renglón %s, sale %d, entra %d; el extra que se queda no se vuelve a valuar", out.LineTotal, len(out.Removed), len(out.Added))
	}
}

func TestModifierEditChangingAQuantityIsOutAndIn(t *testing.T) {
	in := papasConCatsup()
	in.Old = append(in.Old, LineModifier{OptionID: 1300, Qty: 1, PriceDelta: dd("20")})
	in.LineTotal = dd("165")
	in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1300, Qty: 2}}
	out, err := ModifierEditPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Removed) != 1 || out.Removed[0].Qty != 1 || len(out.Added) != 1 || out.Added[0].Qty != 2 || !out.LineTotal.Equal(dd("185")) {
		t.Fatalf("sale %+v entra %+v total %s; quiere sale 1, entra 2 y 185", out.Removed, out.Added, out.LineTotal)
	}
}

func TestModifierEditWithoutPaymentsCanMoveThePrice(t *testing.T) {
	in := papasConCatsup()
	in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1300, Qty: 1}}
	out, err := ModifierEditPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if !out.PriceChanged || !out.LineTotal.Equal(dd("165")) || !out.ModifiersTotal.Equal(dd("20")) {
		t.Fatalf("total %s opciones %s cambió %v; quiere 165, 20 y true", out.LineTotal, out.ModifiersTotal, out.PriceChanged)
	}
}

func TestModifierEditRejects(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(*ModifierEditInput)
		want  error
		about string
	}{
		{"cambia el precio de un pedido cobrado", func(in *ModifierEditInput) {
			in.HasPayments = true
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1300, Qty: 1}}
		}, ErrModifiersChangePriceWithPayments, "el pedido quedaría con saldo"},
		{"deja el grupo obligatorio vacío", func(in *ModifierEditInput) { in.New = []ModifierPick{} }, ErrModifierGroupLimits,
			"una comanda sin el aderezo que el producto exige"},
		{"pasa del máximo del grupo", func(in *ModifierEditInput) {
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1300, Qty: 2}, {OptionID: 1302, Qty: 1}}
		}, ErrValidation, "más opciones de las que el grupo admite"},
		{"opción de otro producto", func(in *ModifierEditInput) {
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 7777, Qty: 1}}
		},
			ErrValidation, "una opción que este producto no ofrece"},
		{"opción que no existe", func(in *ModifierEditInput) {
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 4040, Qty: 1}}
		},
			ErrValidation, "un id inventado"},
		{"opción apagada que entra", func(in *ModifierEditInput) {
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1301, Qty: 1}}
		},
			ErrValidation, "vendería algo que ya no se ofrece"},
		{"más veces que el tope por renglón", func(in *ModifierEditInput) { in.New = []ModifierPick{{OptionID: 1258, Qty: 2}} },
			ErrValidation, "dos quesos donde solo cabe uno"},
		{"cantidad cero", func(in *ModifierEditInput) { in.New = []ModifierPick{{OptionID: 1258, Qty: 0}} },
			ErrValidation, "una opción que no se pidió"},
		{"la misma opción dos veces", func(in *ModifierEditInput) {
			in.New = []ModifierPick{{OptionID: 1258, Qty: 1}, {OptionID: 1258, Qty: 1}}
		}, ErrValidation, "una selección ambigua"},
		{"«No aplica» junto con otra del grupo", func(in *ModifierEditInput) {
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1302, Qty: 1}, {OptionID: 1300, Qty: 1}}
		}, ErrModifierGroupLimits, "la comanda diría «No aplica» y un extra a la vez, como en el pedido de Uber"},
		{"un importe que no cabe en la columna", func(in *ModifierEditInput) {
			in.LineQty = dd("200")
			in.Options[1300] = EditOption{ID: 1300, GroupID: 99, Name: "Queso extra", Active: true, MaxPerLine: 2, PriceDelta: dd("9999999")}
			in.New = []ModifierPick{{OptionID: 1256, Qty: 1}, {OptionID: 1300, Qty: 1}}
		}, ErrValidation, "Postgres respondería 22003 y el cliente vería un 500"},
		{"sin cambios", func(in *ModifierEditInput) { in.New = []ModifierPick{{OptionID: 1256, Qty: 1}} },
			ErrValidation, "un evento de bitácora de algo que no cambió"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := papasConCatsup()
			c.edit(&in)
			if _, err := ModifierEditPlan(in); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, quiere %v: sin el rechazo %s", err, c.want, c.about)
			}
		})
	}
}

func TestModifierEditOptionStillOffBecauseInactiveCanStay(t *testing.T) {
	in := papasConCatsup()
	in.Old = append(in.Old, LineModifier{OptionID: 1301, Qty: 1, PriceDelta: dd("25")})
	in.LineTotal = dd("170")
	in.New = []ModifierPick{{OptionID: 1258, Qty: 1}, {OptionID: 1301, Qty: 1}}
	if _, err := ModifierEditPlan(in); err != nil {
		t.Fatalf("una opción apagada que ya estaba en el renglón no impide cambiar las otras: %v", err)
	}
}

func TestIsNotApplicableOption(t *testing.T) {
	for _, s := range []string{"No Aplica", "no aplica", "NO APLICA", " No aplica ", "No Aplicá"} {
		if !IsNotApplicableOption(s) {
			t.Errorf("%q no se reconoce como «No aplica»", s)
		}
	}
	for _, s := range []string{"Aplica", "No aplica tocino", "Catsup"} {
		if IsNotApplicableOption(s) {
			t.Errorf("%q se tomó por «No aplica»", s)
		}
	}
}

var _ = decimal.Zero

// Issue #408: «Sin aderezo» es excluyente en un grupo de aderezos; «Sin cebolla» no en uno de ingredientes.
func TestExclusiveOptionByGroup(t *testing.T) {
	cases := []struct {
		name, group string
		min         int
		want        bool
	}{
		{"No aplica", "Ingrediente extra", 1, true},
		{"Sin aderezo", "Aderezos para papas", 1, true},
		{"Sin cebolla", "Ingredientes", 0, false},
		{"Catsup", "Aderezos para papas", 1, false},
		{"Sin salsa", "Salsas", 2, false},
	}
	for _, c := range cases {
		if got := IsExclusiveOption(c.name, c.group, c.min); got != c.want {
			t.Errorf("IsExclusiveOption(%q, %q) = %v, quiere %v", c.name, c.group, got, c.want)
		}
	}
}
