package uber

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// EDITAR EL MENÚ PUBLICADO SIN PERDER NADA (spec 123).
//
// Subir reemplaza el menú completo, así que se edita el JSON que dio Uber y NO una estructura de Go:
// lo que una estructura no declara —horarios, impuestos, precios por contexto, datos nutrimentales—
// se perdería sin aviso. Los números se leen como texto (UseNumber) para no alterar enteros grandes.
//
// Aquí no hay red: son funciones puras, y las usa también el Uber simulado de desarrollo.

// suspensionReason va en cada agotado del POS y permite reconocer los nuestros al leer el menú.
const suspensionReason = "Out of stock (POS)"

// suspensionLength: Uber pide una fecha de fin. Un año es «hasta que se reactive».
const suspensionLength = 365 * 24 * time.Hour

type object = map[string]any

func parseMenu(raw []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m object
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, fmt.Errorf("%w: el menú no es un objeto JSON", ErrRespuesta)
	}
	return m, nil
}

// objects da los objetos de una lista. Uber manda `null` donde no hay (medido en la tienda de prueba).
func objects(v any) []object {
	list, _ := v.([]any)
	out := make([]object, 0, len(list))
	for _, e := range list {
		if o, ok := e.(object); ok {
			out = append(out, o)
		}
	}
	return out
}

func child(o object, key string) object { c, _ := o[key].(object); return c }

func str(o object, key string) string { s, _ := o[key].(string); return s }

func toList(os []object) []any {
	out := make([]any, len(os))
	for i, o := range os {
		out[i] = o
	}
	return out
}

func titleOf(o object) string {
	t := traducciones{Translations: map[string]string{}}
	for k, v := range child(child(o, "title"), "translations") {
		if s, ok := v.(string); ok {
			t.Translations[k] = s
		}
	}
	return t.texto()
}

func priceOf(it object) int64 {
	n, _ := child(it, "price_info")["price"].(json.Number)
	v, _ := n.Int64()
	return v
}

func isItemRef(e object) bool { return (entidad{Type: str(e, "type")}).esItem() }

func byID(os []object) map[string]object {
	m := make(map[string]object, len(os))
	for _, o := range os {
		m[str(o, "id")] = o
	}
	return m
}

// dishIDs son los artículos que están en alguna categoría: los platillos.
func dishIDs(m object) map[string]bool {
	out := map[string]bool{}
	for _, c := range objects(m["categories"]) {
		for _, e := range objects(c["entities"]) {
			if isItemRef(e) {
				out[str(e, "id")] = true
			}
		}
	}
	return out
}

func optionIDs(m object) map[string]bool {
	out := map[string]bool{}
	for _, g := range objects(m["modifier_groups"]) {
		for _, o := range objects(g["modifier_options"]) {
			out[str(o, "id")] = true
		}
	}
	return out
}

func groupIDsOf(it object) []string {
	list, _ := child(it, "modifier_group_ids")["ids"].([]any)
	var out []string
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// EditMenu aplica los cambios sobre el menú publicado y devuelve el que se va a enviar.
//
// La disponibilidad es siempre la de hoy: `current` es el menú publicado en este momento, y en una
// restauración (base ≠ current) manda sobre lo que dijera el respaldo.
func EditMenu(base, current []byte, edit domain.MenuEdit, now time.Time) ([]byte, []domain.MenuSkip, error) {
	m, err := parseMenu(base)
	if err != nil {
		return nil, nil, err
	}
	cur, err := parseMenu(current)
	if err != nil {
		return nil, nil, err
	}
	var skipped []domain.MenuSkip
	lang := languageOf(m)

	removed := false
	for _, id := range edit.Remove {
		if !dishIDs(m)[id] {
			skipped = append(skipped, domain.MenuSkip{ID: id, Reason: domain.MenuSkipItemGone})
			continue
		}
		removeDish(m, id)
		removed = true
	}
	if removed {
		dropEmptyCategories(m, cur)
	}

	items := byID(objects(m["items"]))
	for id, cents := range edit.Prices {
		it, ok := items[id]
		if !ok {
			skipped = append(skipped, domain.MenuSkip{ID: id, Reason: domain.MenuSkipItemGone})
			continue
		}
		pi := child(it, "price_info")
		if pi == nil {
			pi = object{}
			it["price_info"] = pi
		}
		pi["price"] = number(cents)
	}
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].ID < skipped[j].ID })

	tax := commonTax(m)
	for _, a := range edit.Add {
		if _, ok := byID(objects(m["items"]))[domain.AddedItemID(a.ProductID)]; ok {
			skipped = append(skipped, domain.MenuSkip{ID: domain.AddedItemID(a.ProductID), Reason: domain.MenuSkipAlreadyPublished})
			continue
		}
		addDish(m, a, lang, tax)
	}

	carryAvailability(m, cur, edit.Out, now)
	// Las cuatro listas van siempre: Uber las exige y a veces las entrega en null.
	for _, k := range []string{"menus", "categories", "items", "modifier_groups"} {
		if m[k] == nil {
			m[k] = []any{}
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, nil, fmt.Errorf("armar el menú: %w", err)
	}
	return out, skipped, nil
}

func number(v int64) json.Number { return json.Number(fmt.Sprint(v)) }

// languageOf es la llave de idioma que ya usan los textos de la tienda: la real publica en español
// bajo "en", y mezclar llaves dejaría platillos sin nombre para parte de los clientes.
func languageOf(m object) string {
	for _, list := range []string{"items", "categories", "menus"} {
		for _, o := range objects(m[list]) {
			tr := child(child(o, "title"), "translations")
			keys := make([]string, 0, len(tr))
			for k := range tr {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if len(keys) > 0 {
				return keys[0]
			}
		}
	}
	return "en"
}

func text(lang, s string) object { return object{"translations": object{lang: s}} }

// commonTax es el impuesto de los artículos si todos traen el mismo; si no, vacío.
func commonTax(m object) any {
	var first string
	var tax any = object{}
	for i, it := range objects(m["items"]) {
		b, _ := json.Marshal(prune(it["tax_info"]))
		if i == 0 {
			first = string(b)
			if t := child(it, "tax_info"); t != nil {
				tax = t
			}
		} else if string(b) != first {
			return object{}
		}
	}
	return tax
}

// removeDish quita el platillo de las categorías y retira lo que ESA eliminación dejó sin uso. Lo que
// ya estaba huérfano antes no es parte del cambio y se queda.
func removeDish(m object, id string) {
	for _, c := range objects(m["categories"]) {
		var keep []object
		for _, e := range objects(c["entities"]) {
			if !isItemRef(e) || str(e, "id") != id {
				keep = append(keep, e)
			}
		}
		c["entities"] = toList(keep)
	}
	dropItemIfUnused(m, id)
}

func dropItemIfUnused(m object, id string) {
	if dishIDs(m)[id] || optionIDs(m)[id] {
		return
	}
	it, ok := byID(objects(m["items"]))[id]
	if !ok {
		return
	}
	m["items"] = without(m["items"], id)
	for _, gid := range groupIDsOf(it) {
		used := false
		for _, other := range objects(m["items"]) {
			for _, g := range groupIDsOf(other) {
				used = used || g == gid
			}
		}
		g, ok := byID(objects(m["modifier_groups"]))[gid]
		if used || !ok {
			continue
		}
		m["modifier_groups"] = without(m["modifier_groups"], gid)
		for _, o := range objects(g["modifier_options"]) {
			dropItemIfUnused(m, str(o, "id"))
		}
	}
}

func without(list any, id string) []any {
	var keep []object
	for _, o := range objects(list) {
		if str(o, "id") != id {
			keep = append(keep, o)
		}
	}
	return toList(keep)
}

// dropEmptyCategories retira las categorías que se quedaron sin nada por esta edición, no las que ya
// estaban vacías en lo publicado.
func dropEmptyCategories(m, before object) {
	had := byID(objects(before["categories"]))
	for _, c := range objects(m["categories"]) {
		id := str(c, "id")
		if len(objects(c["entities"])) > 0 || len(objects(had[id]["entities"])) == 0 {
			continue
		}
		m["categories"] = without(m["categories"], id)
		for _, menu := range objects(m["menus"]) {
			ids, _ := menu["category_ids"].([]any)
			keep := []any{}
			for _, v := range ids {
				if v != any(id) {
					keep = append(keep, v)
				}
			}
			menu["category_ids"] = keep
		}
	}
}

func appendTo(m object, key string, o object) {
	list, _ := m[key].([]any)
	m[key] = append(list, any(o))
}

func itemRef(id string) object { return object{"id": id, "type": "ITEM"} }

func addDish(m object, a domain.MenuAddition, lang string, tax any) {
	id := domain.AddedItemID(a.ProductID)
	it := object{
		"id": id, "title": text(lang, a.Name), "tax_info": tax,
		"price_info": object{"price": number(a.PriceCents)},
	}
	if a.Description != "" {
		it["description"] = text(lang, a.Description)
	}
	if a.ImageURL != "" {
		it["image_url"] = a.ImageURL
	}
	groupIDs := []any{}
	for _, g := range a.Groups {
		if len(g.Options) == 0 {
			continue
		}
		gid := domain.AddedGroupID(a.ProductID, g.GroupID)
		refs := []any{}
		for _, o := range g.Options {
			oid := domain.AddedOptionID(o.OptionID)
			refs = append(refs, itemRef(oid))
			// Una opción es UN artículo aunque esté en varios grupos: si ya se publicó, conserva su precio.
			if _, ok := byID(objects(m["items"]))[oid]; ok {
				continue
			}
			opt := object{"id": oid, "title": text(lang, o.Name), "tax_info": tax,
				"price_info": object{"price": number(o.PriceCents)}}
			if o.Max > 1 {
				opt["quantity_info"] = object{"quantity": object{"max_permitted": number(int64(o.Max))}}
			}
			appendTo(m, "items", opt)
		}
		quantity := object{"min_permitted": number(int64(g.Min))}
		if g.Max > 0 {
			quantity["max_permitted"] = number(int64(g.Max))
		}
		// Un grupo que quedó publicado de antes se reemplaza: dos con el mismo id no los acepta Uber.
		m["modifier_groups"] = without(m["modifier_groups"], gid)
		appendTo(m, "modifier_groups", object{"id": gid, "title": text(lang, g.Name),
			"quantity_info": object{"quantity": quantity}, "modifier_options": refs})
		groupIDs = append(groupIDs, gid)
	}
	if len(groupIDs) > 0 {
		it["modifier_group_ids"] = object{"ids": groupIDs}
	}
	appendTo(m, "items", it)
	entities, _ := categoryFor(m, a, lang)["entities"].([]any)
	categoryFor(m, a, lang)["entities"] = append(entities, any(itemRef(id)))
}

// categoryFor encuentra la categoría por nombre —la que ya tiene la tienda, con su id— o la crea.
func categoryFor(m object, a domain.MenuAddition, lang string) object {
	for _, c := range objects(m["categories"]) {
		if domain.FoldName(titleOf(c)) == domain.FoldName(a.CategoryName) {
			return c
		}
	}
	id := domain.AddedCategoryID(a.CategoryID)
	c, ok := byID(objects(m["categories"]))[id]
	if ok {
		return c
	}
	c = object{"id": id, "title": text(lang, a.CategoryName), "entities": []any{}}
	appendTo(m, "categories", c)
	if len(objects(m["menus"])) == 0 {
		appendTo(m, "menus", allDayMenu(lang))
	}
	for _, menu := range objects(m["menus"]) {
		ids, _ := menu["category_ids"].([]any)
		menu["category_ids"] = append(ids, any(id))
	}
	return c
}

// allDayMenu es el menú de una tienda que no tenía ninguno: todos los días, todo el día. La tienda
// sigue abriendo y cerrando con su propio horario.
func allDayMenu(lang string) object {
	days := []any{}
	for _, d := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
		days = append(days, object{"day_of_week": d,
			"time_periods": []any{object{"start_time": "00:00", "end_time": "23:59"}}})
	}
	return object{"id": "egb-menu", "title": text(lang, "Menú"), "service_availability": days, "category_ids": []any{}}
}

// carryAvailability deja la disponibilidad como está publicada hoy y agota lo que el POS tiene
// agotado: subir el menú reactivaría en silencio lo que se acabó.
func carryAvailability(m, current object, out []string, now time.Time) {
	today := byID(objects(current["items"]))
	posOut := make(map[string]bool, len(out))
	for _, id := range out {
		posOut[id] = true
	}
	for _, it := range objects(m["items"]) {
		id := str(it, "id")
		if s, ok := today[id]["suspension_info"]; ok {
			it["suspension_info"] = s
		} else {
			delete(it, "suspension_info")
		}
		if posOut[id] {
			it["suspension_info"] = suspension(now)
		}
	}
}

func suspension(now time.Time) object {
	return object{"suspension": object{
		"suspend_until": number(now.Add(suspensionLength).Unix()), "reason": suspensionReason}}
}

// prune quita nulos y vacíos y ordena las listas de objetos con id: es la forma en la que dos menús
// se comparan sin que un `null` contra un campo ausente cuente como cambio.
func prune(v any) any {
	switch x := v.(type) {
	case object:
		out := object{}
		for k, e := range x {
			if p := prune(e); p != nil {
				out[k] = p
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(x) == 0 {
			return nil
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = prune(e)
		}
		return out
	default:
		return v
	}
}

func canonical(o object, except ...string) string {
	c := object{}
	for k, v := range o {
		c[k] = v
	}
	for _, k := range except {
		delete(c, k)
	}
	b, _ := json.Marshal(prune(c)) // un mapa sale con las llaves ordenadas
	return string(b)
}

// Fingerprint identifica el menú publicado sin contar la disponibilidad: un «se acabó» entre revisar y
// confirmar no cambia lo revisado. El orden en que Uber lista los artículos tampoco cuenta.
func Fingerprint(raw []byte) (string, error) {
	m, err := parseMenu(raw)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, k := range []string{"menus", "categories", "items", "modifier_groups"} {
		parts := []string{}
		for _, o := range objects(m[k]) {
			parts = append(parts, canonical(o, "suspension_info"))
		}
		sort.Strings(parts)
		_, _ = fmt.Fprintf(h, "%s%q", k, parts)
		delete(m, k)
	}
	_, _ = h.Write([]byte(canonical(m)))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// newExtras son las opciones de un platillo que entra y que la tienda todavía no tenía.
func newExtras(dish object, old, items, groups map[string]object) []domain.MenuDiffExtra {
	var out []domain.MenuDiffExtra
	ids, _ := child(dish, "modifier_group_ids")["ids"].([]any)
	for _, id := range ids {
		gid, _ := id.(string)
		for _, ref := range objects(groups[gid]["modifier_options"]) {
			oid := str(ref, "id")
			if _, had := old[oid]; had || items[oid] == nil {
				continue
			}
			out = append(out, domain.MenuDiffExtra{Name: titleOf(items[oid]), Cents: priceOf(items[oid])})
		}
	}
	return out
}

// DiffMenus dice qué cambia de un menú a otro. La pantalla de revisión pinta esto y nada más, así que
// todo lo que se vaya a mandar distinto tiene que salir aquí; lo que no es precio, entrada ni salida
// sale como «otro» con el nombre de lo que cambia. La disponibilidad no es un cambio de menú.
func DiffMenus(before, after []byte) ([]domain.MenuDiff, error) {
	b, err := parseMenu(before)
	if err != nil {
		return nil, err
	}
	a, err := parseMenu(after)
	if err != nil {
		return nil, err
	}
	out := []domain.MenuDiff{}
	oldItems, oldDishes, newDishes := byID(objects(b["items"])), dishIDs(b), dishIDs(a)
	allItems, allGroups := byID(objects(a["items"])), byID(objects(a["modifier_groups"]))
	moved := map[string]bool{} // entran o salen: su renglón en una categoría no es otro cambio

	for _, it := range objects(a["items"]) {
		id := str(it, "id")
		if newDishes[id] && !oldDishes[id] {
			moved[id] = true
			p := priceOf(it)
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffAdded, ID: id, Name: titleOf(it), AfterCents: &p,
				Extras: newExtras(it, oldItems, allItems, allGroups)})
			continue
		}
		old, had := oldItems[id]
		if !had {
			continue // opción nueva: sale con su platillo, o con el grupo que cambió
		}
		if p, q := priceOf(old), priceOf(it); p != q {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffPrice, ID: id, Name: titleOf(it), BeforeCents: &p, AfterCents: &q})
		}
		if canonicalItem(old) != canonicalItem(it) {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffOther, ID: id, Name: titleOf(it)})
		}
	}
	for _, it := range objects(b["items"]) {
		if id := str(it, "id"); oldDishes[id] && !newDishes[id] {
			moved[id] = true
			p := priceOf(it)
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffRemoved, ID: id, Name: titleOf(it), BeforeCents: &p})
		}
	}

	newGroups := byID(objects(a["modifier_groups"]))
	for _, g := range objects(b["modifier_groups"]) {
		if n, ok := newGroups[str(g, "id")]; ok && canonical(n) != canonical(g) {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffOther, ID: str(g, "id"), Name: titleOf(g)})
		}
	}
	// Una categoría que nace o se va por lo que entra o sale no es otro cambio; una que cambia de
	// nombre, o que aparece o desaparece con platillos que siguen, sí.
	oldCats, newCats := byID(objects(b["categories"])), byID(objects(a["categories"]))
	catChanged := func(x, y object) bool {
		return canonicalCategory(x, moved) != canonicalCategory(y, moved)
	}
	for _, c := range objects(b["categories"]) {
		n, ok := newCats[str(c, "id")]
		if (ok && catChanged(c, n)) || (!ok && hasOtherEntities(c, moved)) {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffOther, ID: str(c, "id"), Name: titleOf(c)})
		}
	}
	for _, c := range objects(a["categories"]) {
		if _, ok := oldCats[str(c, "id")]; !ok && hasOtherEntities(c, moved) {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffOther, ID: str(c, "id"), Name: titleOf(c)})
		}
	}
	oldMenus, newMenus := byID(objects(b["menus"])), byID(objects(a["menus"]))
	for _, x := range objects(b["menus"]) {
		if y, ok := newMenus[str(x, "id")]; !ok || canonical(x, "category_ids") != canonical(y, "category_ids") {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffOther, ID: str(x, "id"), Name: titleOf(x)})
		}
	}
	for _, y := range objects(a["menus"]) {
		if _, ok := oldMenus[str(y, "id")]; !ok && len(oldMenus) > 0 {
			out = append(out, domain.MenuDiff{Kind: domain.MenuDiffOther, ID: str(y, "id"), Name: titleOf(y)})
		}
	}
	return out, nil
}

// canonicalItem compara un artículo sin su precio ni su disponibilidad.
func canonicalItem(it object) string {
	price := object{}
	for k, v := range child(it, "price_info") {
		if k != "price" {
			price[k] = v
		}
	}
	return canonical(it, "price_info", "suspension_info") + canonical(price)
}

func canonicalCategory(c object, moved map[string]bool) string {
	refs := []string{}
	for _, e := range objects(c["entities"]) {
		if !moved[str(e, "id")] {
			refs = append(refs, str(e, "id"))
		}
	}
	return canonical(c, "entities") + fmt.Sprintf("%q", refs)
}

func hasOtherEntities(c object, moved map[string]bool) bool {
	for _, e := range objects(c["entities"]) {
		if !moved[str(e, "id")] {
			return true
		}
	}
	return false
}

// SameMenu dice si el menú publicado es el que se envió, para resolver una subida sin respuesta. No
// exige igualdad de JSON: Uber puede devolver campos que nadie mandó. Lo que decide es que no falte
// ningún precio, entrada ni salida — y que no sea simplemente el menú que había antes.
func SameMenu(previous, sent, published []byte) (bool, error) {
	fp, err := Fingerprint(published)
	if err != nil {
		return false, err
	}
	old, err := Fingerprint(previous)
	if err != nil {
		return false, err
	}
	fs, err := Fingerprint(sent)
	if err != nil {
		return false, err
	}
	if fp == fs {
		return true, nil
	}
	if fp == old {
		return false, nil
	}
	diffs, err := DiffMenus(sent, published)
	if err != nil {
		return false, err
	}
	for _, d := range diffs {
		if d.Kind != domain.MenuDiffOther {
			return false, nil
		}
	}
	return true, nil
}

// Describe lista lo publicado: platillos con su categoría y las opciones después.
func Describe(raw []byte, now time.Time) ([]domain.PublishedItem, error) {
	m, err := parseMenu(raw)
	if err != nil {
		return nil, err
	}
	items := byID(objects(m["items"]))
	out := []domain.PublishedItem{}
	seen := map[string]bool{}
	add := func(id string, kind domain.ClaseDeItem, category string) {
		it, ok := items[id]
		if !ok || seen[id] {
			return
		}
		seen[id] = true
		s := child(child(it, "suspension_info"), "suspension")
		until, _ := s["suspend_until"].(json.Number)
		u, _ := until.Int64()
		available := u == 0 || time.Unix(u, 0).Before(now)
		out = append(out, domain.PublishedItem{ID: id, Kind: kind, Name: titleOf(it), Category: category,
			PriceCents: priceOf(it), Available: available, OutByPOS: !available && str(s, "reason") == suspensionReason})
	}
	for _, c := range objects(m["categories"]) {
		for _, e := range objects(c["entities"]) {
			if isItemRef(e) {
				add(str(e, "id"), domain.ItemPlatillo, titleOf(c))
			}
		}
	}
	for _, g := range objects(m["modifier_groups"]) {
		for _, o := range objects(g["modifier_options"]) {
			add(str(o, "id"), domain.ItemOpcion, titleOf(g))
		}
	}
	return out, nil
}

// SuspendInMenu deja un artículo agotado o disponible en el menú crudo. Solo lo usa el Uber simulado,
// que hace en memoria lo que Uber hace con la ruta del artículo.
func SuspendInMenu(raw []byte, itemID string, out bool, now time.Time) ([]byte, bool, error) {
	m, err := parseMenu(raw)
	if err != nil {
		return nil, false, err
	}
	it, ok := byID(objects(m["items"]))[itemID]
	if !ok {
		return raw, false, nil
	}
	delete(it, "suspension_info")
	if out {
		it["suspension_info"] = suspension(now)
	}
	b, err := json.Marshal(m)
	return b, true, err
}
