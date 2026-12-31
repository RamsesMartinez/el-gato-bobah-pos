package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestValidMenuPrice(t *testing.T) {
	for _, c := range []struct {
		price  string
		option bool
		ok     bool
	}{
		{"95", false, true}, {"95.5", false, true}, {"95.50", false, true}, {"0.01", false, true},
		{"0", false, false}, {"0", true, true}, {"-1", true, false}, {"9.999", false, false},
		{"100000000", false, false}, {"1e400", false, false}, {"1e-400", true, false},
	} {
		err := ValidMenuPrice(decimal.RequireFromString(c.price), c.option)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrValidation)) {
			t.Errorf("precio %s (extra=%v): %v", c.price, c.option, err)
		}
	}
}

func TestCentsRoundTrip(t *testing.T) {
	for _, p := range []string{"0", "0.01", "95.5", "1234.56"} {
		d := decimal.RequireFromString(p)
		if !Pesos(Cents(d)).Equal(d) {
			t.Errorf("%s se volvió %s", p, Pesos(Cents(d)))
		}
	}
}

func TestAvailabilityState(t *testing.T) {
	for name, c := range map[string]struct {
		s          AvailabilityState
		want, send bool
		forget     bool
	}{
		"sin causa":                                {AvailabilityState{Managed: true}, false, false, true},
		"se acabó":                                 {AvailabilityState{Managed: true, Auto: true}, true, true, false},
		"se acabó y ya llegó a la plataforma":      {AvailabilityState{Managed: true, Auto: true, SentOut: true}, true, false, false},
		"se acabó y no se sabe si llegó":           {AvailabilityState{Managed: true, Auto: true, SentOut: true, Unconfirmed: true}, true, true, false},
		"volvió a haber sin saber si llegó":        {AvailabilityState{Managed: true, SentOut: true, Unconfirmed: true}, false, true, false},
		"volvió a haber":                           {AvailabilityState{Managed: true, SentOut: true}, false, true, false},
		"a mano":                                   {AvailabilityState{Managed: true, ManualOut: true}, true, true, false},
		"a mano reactivado pero sigue sin haber":   {AvailabilityState{Managed: true, Auto: true, SentOut: true}, true, false, false},
		"la plataforma ya lo tenía agotado":        {AvailabilityState{Managed: true, Auto: true, AlreadyOut: true}, false, false, false},
		"agotado allá y sin causa aquí: se suelta": {AvailabilityState{Managed: true, AlreadyOut: true}, false, false, true},
		"tienda de la plataforma":                  {AvailabilityState{Auto: true}, false, false, true},
		"tienda regresada con algo por reactivar":  {AvailabilityState{Auto: true, SentOut: true}, false, true, false},
	} {
		if c.s.WantOut() != c.want || c.s.NeedsSend() != c.send || c.s.Forgettable() != c.forget {
			t.Errorf("%s: agotar=%v mandar=%v soltar=%v", name, c.s.WantOut(), c.s.NeedsSend(), c.s.Forgettable())
		}
	}
}

// Reactivar nunca se rinde: un platillo que se quedó agotado es venta perdida.
func TestAvailabilityRetry(t *testing.T) {
	last := time.Duration(0)
	for n := 1; n <= 40; n++ {
		wait, alert := AvailabilityRetry(n, false)
		if wait < last || wait <= 0 || wait > 20*time.Minute {
			t.Fatalf("intento %d: espera %v", n, wait)
		}
		if alert != (n >= 6) {
			t.Fatalf("intento %d: aviso=%v", n, alert)
		}
		last = wait
	}
	if wait, alert := AvailabilityRetry(1, true); wait != time.Hour || alert {
		t.Fatalf("artículo desconocido: %v %v", wait, alert)
	}
	if first, _ := AvailabilityRetry(1, false); first != 30*time.Second {
		t.Fatalf("primer reintento a %v", first)
	}
}

func TestOutByStock(t *testing.T) {
	recipe, optRecipe, linked := int64(1), int64(2), int64(20)
	g := StockGraph{
		Ingredients: map[int64]StockIngredient{5: {ID: 5}, 6: {ID: 6}},
		Recipes: map[int64][]RecipeLine{1: {{IngredientID: 5, QtyBase: decimal.NewFromInt(30)}},
			2: {{IngredientID: 6, QtyBase: decimal.NewFromInt(10)}}},
		Products: map[int64]StockProduct{10: {ID: 10, RecipeID: &recipe}, 20: {ID: 20, TrackStock: true}, 30: {ID: 30}},
		Options:  map[int64]StockOption{1: {ID: 1, RecipeID: &optRecipe}, 2: {ID: 2, LinkedProductID: &linked}},
	}
	ing := func(id int64) StockKey { return StockKey{ItemType: "ingrediente", ID: id} }
	prod := StockKey{ItemType: "producto", ID: 20}
	product := func(id int64) PriceTarget { return PriceTarget{Kind: LocalProducto, ID: id} }
	option := func(id int64) PriceTarget { return PriceTarget{Kind: LocalOpcion, ID: id} }
	for name, c := range map[string]struct {
		target   PriceTarget
		reported []StockKey
		strict   []int64
		levels   StockLevels
		want     bool
	}{
		"insumo de su receta":               {product(10), []StockKey{ing(5)}, nil, nil, true},
		"insumo de otra receta":             {product(10), []StockKey{ing(6)}, nil, nil, false},
		"extra por su receta":               {option(1), []StockKey{ing(6)}, nil, nil, true},
		"extra ligado a un producto":        {option(2), []StockKey{prod}, nil, nil, true},
		"producto con existencia propia":    {product(20), []StockKey{prod}, nil, nil, true},
		"en cero pero se vende igual":       {product(20), nil, nil, nil, false},
		"en cero y no se vende sin haber":   {product(20), nil, []int64{20}, nil, true},
		"alcanza":                           {product(20), nil, []int64{20}, StockLevels{prod: decimal.NewFromInt(1)}, false},
		"extra ligado que no se vende así":  {option(2), nil, []int64{20}, nil, true},
		"producto sin receta ni existencia": {product(30), []StockKey{ing(5)}, []int64{30}, nil, false},
		"id que no existe":                  {product(99), []StockKey{ing(5)}, []int64{99}, nil, false},
	} {
		reported, strict := map[StockKey]bool{}, map[int64]bool{}
		for _, k := range c.reported {
			reported[k] = true
		}
		for _, id := range c.strict {
			strict[id] = true
		}
		if got := OutByStock(g, c.levels, reported, strict, c.target); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
