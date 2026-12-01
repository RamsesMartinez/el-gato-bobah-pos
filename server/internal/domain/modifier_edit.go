package domain

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

// ErrModifierGroupLimits: la selección deja un grupo fuera de su mínimo, o junta «No aplica» con otra
// opción del mismo grupo. El texto nombra el grupo.
var ErrModifierGroupLimits = fmt.Errorf("%w: la selección no cabe en el grupo", ErrValidation)

// EditGroup es un grupo de opciones que admite el producto del renglón, con sus límites en ese producto.
type EditGroup struct {
	ID       int64
	Title    string
	Min, Max int
}

// EditOption es una opción del catálogo con su precio en la lista del pedido HOY.
type EditOption struct {
	ID, GroupID int64
	Name        string
	Active      bool
	MaxPerLine  int
	PriceDelta  decimal.Decimal
}

// LineModifier es una opción de un renglón con el precio que se cobró (o se cobraría).
type LineModifier struct {
	OptionID   int64
	Qty        int
	PriceDelta decimal.Decimal
}

// ModifierPick es una opción elegida.
type ModifierPick struct {
	OptionID int64
	Qty      int
}

// ModifierEditInput es el renglón como está y la selección COMPLETA nueva.
type ModifierEditInput struct {
	Groups      []EditGroup
	Options     map[int64]EditOption
	Old         []LineModifier
	New         []ModifierPick
	LineQty     decimal.Decimal
	UnitPrice   decimal.Decimal
	LineTotal   decimal.Decimal
	HasPayments bool
}

// ModifierEditResult dice qué sale, qué entra y en cuánto queda el renglón.
type ModifierEditResult struct {
	Removed, Added            []LineModifier
	Kept                      []LineModifier
	ModifiersTotal, LineTotal decimal.Decimal
	PriceChanged              bool
}

// IsNotApplicableOption reconoce la opción «No aplica» de un grupo por su nombre. Existe porque un grupo
// con mínimo 1 la necesita para que se pueda pedir «nada», y junto con otra opción la comanda dice dos
// cosas contrarias (spec 100, FR-018). Por nombre y no por columna: se puede marcar después al mismo
// costo si un negocio la llama distinto.
func IsNotApplicableOption(name string) bool {
	return foldName(name) == "no aplica"
}

// IsExclusiveOption: «No aplica», o «Sin X» cuando X es de lo que trata el grupo («Sin aderezo» en
// «Aderezos para papas») y el grupo pide a lo más una. Va sola en su grupo (issue #408). «Sin cebolla»
// en «Ingredientes» no lo es (se combina con «Sin tomate»), ni «Sin salsa» en unas salsas que piden dos:
// ahí ocupa un lugar junto a otra salsa.
func IsExclusiveOption(name, group string, groupMin int) bool {
	if IsNotApplicableOption(name) {
		return true
	}
	if groupMin > 1 {
		return false
	}
	n := foldName(name)
	if !strings.HasPrefix(n, "sin ") {
		return false
	}
	what := strings.TrimSuffix(strings.Fields(n[len("sin "):])[0], "s")
	return what != "" && strings.Contains(foldName(group), what)
}

func foldName(s string) string {
	n := strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u").Replace(n)
}

// ModifierEditPlan valida la selección nueva de un renglón y calcula lo que sale, lo que entra y el
// precio. Una opción que se queda con la misma cantidad conserva el precio con el que se cobró; una que
// entra (o cambia de cantidad) se valúa con la lista de hoy. Si el pedido ya tiene pagos, el precio no
// puede moverse: el pedido quedaría con saldo, y ese cambio va por la corrección de lo cobrado.
func ModifierEditPlan(in ModifierEditInput) (ModifierEditResult, error) {
	var out ModifierEditResult
	groups := map[int64]EditGroup{}
	for _, g := range in.Groups {
		groups[g.ID] = g
	}
	old := map[int64]LineModifier{}
	for _, m := range in.Old {
		old[m.OptionID] = m
	}

	seen := map[int64]bool{}
	perGroup := map[int64]int{}
	notApplicable := map[int64]bool{}
	for _, p := range in.New {
		if seen[p.OptionID] {
			return out, fmt.Errorf("%w: la opción %d viene dos veces; manda su cantidad", ErrValidation, p.OptionID)
		}
		seen[p.OptionID] = true
		o, ok := in.Options[p.OptionID]
		if !ok {
			return out, fmt.Errorf("%w: la opción %d no existe", ErrValidation, p.OptionID)
		}
		if _, ok := groups[o.GroupID]; !ok {
			return out, fmt.Errorf("%w: «%s» no es opción de este producto", ErrValidation, o.Name)
		}
		if p.Qty < 1 || p.Qty > max(o.MaxPerLine, 1) {
			return out, fmt.Errorf("%w: «%s» va de 1 a %d por renglón", ErrValidation, o.Name, max(o.MaxPerLine, 1))
		}
		was, stays := old[p.OptionID]
		if !o.Active && (!stays || was.Qty != p.Qty) {
			return out, fmt.Errorf("%w: «%s» está apagada; no se puede agregar", ErrValidation, o.Name)
		}
		perGroup[o.GroupID] += p.Qty
		if IsExclusiveOption(o.Name, groups[o.GroupID].Title, groups[o.GroupID].Min) {
			notApplicable[o.GroupID] = true
		}
	}
	for _, g := range in.Groups {
		n := perGroup[g.ID]
		if notApplicable[g.ID] && n > 1 {
			return out, fmt.Errorf("%w: en «%s» va la opción sin nada o las demás, no las dos", ErrModifierGroupLimits, g.Title)
		}
		if n < g.Min {
			return out, fmt.Errorf("%w: «%s» pide al menos %d", ErrModifierGroupLimits, g.Title, g.Min)
		}
		if g.Max > 0 && n > g.Max {
			return out, fmt.Errorf("%w: «%s» admite hasta %d", ErrValidation, g.Title, g.Max)
		}
	}

	mods := decimal.Zero
	for _, p := range in.New {
		if was, ok := old[p.OptionID]; ok && was.Qty == p.Qty {
			out.Kept = append(out.Kept, was)
			mods = mods.Add(was.PriceDelta.Mul(decimal.NewFromInt(int64(was.Qty))))
			continue
		}
		m := LineModifier{OptionID: p.OptionID, Qty: p.Qty, PriceDelta: in.Options[p.OptionID].PriceDelta}
		out.Added = append(out.Added, m)
		mods = mods.Add(m.PriceDelta.Mul(decimal.NewFromInt(int64(m.Qty))))
	}
	for _, m := range in.Old {
		if p, ok := pickOf(in.New, m.OptionID); !ok || p.Qty != m.Qty {
			out.Removed = append(out.Removed, m)
		}
	}
	if len(out.Removed) == 0 && len(out.Added) == 0 {
		return out, fmt.Errorf("%w: el renglón ya tiene esas opciones", ErrValidation)
	}
	out.ModifiersTotal = Round2(mods)
	out.LineTotal = Round2(in.UnitPrice.Add(mods).Mul(in.LineQty))
	// Un importe que no cabe en numeric(10,2) sería un 22003 (500) en vez de un 400.
	if !ValidMoney(out.LineTotal, true) || !ValidMoney(out.ModifiersTotal.Abs(), true) {
		return out, fmt.Errorf("%w: el importe del renglón no es un monto válido", ErrValidation)
	}
	out.PriceChanged = !out.LineTotal.Equal(in.LineTotal)
	if out.PriceChanged && in.HasPayments {
		return out, ErrModifiersChangePriceWithPayments
	}
	return out, nil
}

func pickOf(picks []ModifierPick, id int64) (ModifierPick, bool) {
	for _, p := range picks {
		if p.OptionID == id {
			return p, true
		}
	}
	return ModifierPick{}, false
}
