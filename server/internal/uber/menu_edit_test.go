package uber

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

var editNow = time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)

// publishedMenu trae lo que el POS no conoce: horarios, impuestos, precios por contexto, un entero que
// no cabe en float64, un artículo huérfano y uno agotado directamente en la plataforma.
const publishedMenu = `{
 "menu_type":"MENU_TYPE_FULFILLMENT_DELIVERY",
 "menus":[{"id":"m1","title":{"translations":{"en":"Todo el día"}},"service_availability":[{"day_of_week":"monday","time_periods":[{"start_time":"09:00","end_time":"21:00"}]}],"category_ids":["c1","c2"]}],
 "categories":[
  {"id":"c1","title":{"translations":{"en":"Crepas"}},"entities":[{"id":"a"},{"id":"b","type":"ITEM"}]},
  {"id":"c2","title":{"translations":{"en":"Bebidas"}},"entities":[{"id":"d","type":"ITEM"}]}],
 "items":[
  {"id":"a","title":{"translations":{"en":"Crepa Dulce"}},"image_url":"https://x/a.jpg","external_data":"9007199254740993","huge":9007199254740993,
   "price_info":{"price":9500,"core_price":9500,"overrides":[{"context_type":"MENU","context_value":"m1","price":9900}]},
   "tax_info":{"tax_rate":16},"modifier_group_ids":{"ids":["g1"],"overrides":null},"suspension_info":null},
  {"id":"b","title":{"translations":{"en":"Crepa Salada"}},"price_info":{"price":10500},"tax_info":{"tax_rate":16},"modifier_group_ids":{"ids":["g1","g2"]}},
  {"id":"d","title":{"translations":{"en":"Malteada"}},"price_info":{"price":8000},"tax_info":{"tax_rate":16},
   "suspension_info":{"suspension":{"suspend_until":1900000000,"reason":"Portal"}}},
  {"id":"o1","title":{"translations":{"en":"Nutella"}},"price_info":{"price":1500},"tax_info":{"tax_rate":16}},
  {"id":"o2","title":{"translations":{"en":"Queso"}},"price_info":{"price":1000},"tax_info":{"tax_rate":16}},
  {"id":"huerfano","title":{"translations":{"en":"Viejo"}},"price_info":{"price":1},"tax_info":{"tax_rate":16}}],
 "modifier_groups":[
  {"id":"g1","title":{"translations":{"en":"Extras"}},"modifier_options":[{"id":"o1","type":"ITEM"}]},
  {"id":"g2","title":{"translations":{"en":"Quesos"}},"modifier_options":[{"id":"o2"}]}]}`

func edit(t *testing.T, base string, e domain.MenuEdit) (string, []domain.MenuSkip) {
	t.Helper()
	out, skipped, err := EditMenu([]byte(base), []byte(base), e, editNow)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), skipped
}

func diffs(t *testing.T, before, after string) []string {
	t.Helper()
	ds, err := DiffMenus([]byte(before), []byte(after))
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, d := range ds {
		out = append(out, d.Kind+":"+d.Name)
	}
	return out
}

func wantDiffs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("la revisión diría %q y debía decir %q", got, want)
	}
}

func itemOf(t *testing.T, menu, id string) object {
	t.Helper()
	m, err := parseMenu([]byte(menu))
	if err != nil {
		t.Fatal(err)
	}
	return byID(objects(m["items"]))[id]
}

// Cambiar un precio no toca nada más: ni lo que el POS no conoce, ni un entero que no cabe en float64.
func TestPriceEditKeepsEverythingElse(t *testing.T) {
	out, skipped := edit(t, publishedMenu, domain.MenuEdit{Prices: map[string]int64{"a": 10200, "yano": 5}})
	wantDiffs(t, diffs(t, publishedMenu, out), "price:Crepa Dulce")
	if len(skipped) != 1 || skipped[0] != (domain.MenuSkip{ID: "yano", Reason: domain.MenuSkipItemGone}) {
		t.Fatalf("un artículo que ya no existe se dice: %+v", skipped)
	}
	for _, keep := range []string{`"huge":9007199254740993`, `"tax_rate":16`, `"core_price":9500`, `"price":9900`, `"menu_type"`, `"huerfano"`, `"start_time":"09:00"`} {
		if !strings.Contains(out, keep) {
			t.Errorf("se perdió %s", keep)
		}
	}
	back, _ := edit(t, out, domain.MenuEdit{Prices: map[string]int64{"a": 9500}})
	x, _ := Fingerprint([]byte(back))
	y, _ := Fingerprint([]byte(publishedMenu))
	if x != y {
		t.Fatal("regresar el precio no dejó el menú como estaba")
	}
}

func TestRemoveDropsOnlyWhatItLeftUnused(t *testing.T) {
	out, _ := edit(t, publishedMenu, domain.MenuEdit{Remove: []string{"b"}})
	wantDiffs(t, diffs(t, publishedMenu, out), "removed:Crepa Salada")
	for id, stays := range map[string]bool{"b": false, "o2": false, "o1": true, "huerfano": true, "a": true} {
		if (itemOf(t, out, id) != nil) != stays {
			t.Errorf("%s: debía quedarse=%v", id, stays)
		}
	}
	if strings.Contains(out, `"g2"`) || !strings.Contains(out, `"id":"g1"`) {
		t.Error("solo se retira el grupo que nadie más usa")
	}
	// La categoría que se queda sin nada se va, y del menú también.
	out, _ = edit(t, publishedMenu, domain.MenuEdit{Remove: []string{"d"}})
	wantDiffs(t, diffs(t, publishedMenu, out), "removed:Malteada")
	if strings.Contains(out, `"c2"`) {
		t.Error("quedó una categoría vacía")
	}
	// Una opción no se quita por aquí.
	_, skipped := edit(t, publishedMenu, domain.MenuEdit{Remove: []string{"o1"}})
	if len(skipped) != 1 {
		t.Fatalf("%+v", skipped)
	}
}

func addition(id int64, category string) domain.MenuAddition {
	return domain.MenuAddition{ProductID: id, Name: "Bobah de taro", Description: "Con tapioca", ImageURL: "https://x/t.jpg",
		CategoryID: 7, CategoryName: category, PriceCents: 8900, Groups: []domain.MenuAdditionGroup{
			{GroupID: 3, Name: "Tamaño", Min: 1, Max: 1, Options: []domain.MenuAdditionOption{{OptionID: 30, Name: "Chico"}, {OptionID: 31, Name: "Grande", PriceCents: 1200, Max: 2}}},
			{GroupID: 4, Name: "Vacío"},
		}}
}

func TestAddUsesTheStoreCategoryAndLanguage(t *testing.T) {
	out, _ := edit(t, publishedMenu, domain.MenuEdit{Add: []domain.MenuAddition{addition(12, "  CREPAS ")}})
	wantDiffs(t, diffs(t, publishedMenu, out), "added:Bobah de taro")
	it := itemOf(t, out, "egb-p-12")
	if titleOf(it) != "Bobah de taro" || priceOf(it) != 8900 || str(it, "image_url") == "" {
		t.Fatalf("%v", it)
	}
	if child(child(it, "title"), "translations")["en"] == nil {
		t.Error("no usó la llave de idioma de la tienda")
	}
	if b, _ := json.Marshal(it["tax_info"]); string(b) != `{"tax_rate":16}` {
		t.Errorf("el impuesto común de la tienda no se copió: %s", b)
	}
	if strings.Contains(out, "egb-c-7") || strings.Contains(out, "egb-g-12-4") {
		t.Error("creó una categoría que ya existía o un grupo sin opciones")
	}
	for _, id := range []string{"egb-o-30", "egb-o-31"} {
		if itemOf(t, out, id) == nil {
			t.Errorf("falta la opción %s", id)
		}
	}
	// Agregarlo otra vez no duplica el id.
	again, skipped := edit(t, out, domain.MenuEdit{Add: []domain.MenuAddition{addition(12, "Crepas")}})
	if len(skipped) != 1 || skipped[0].Reason != domain.MenuSkipAlreadyPublished || strings.Count(again, `"id":"egb-p-12"`) != strings.Count(out, `"id":"egb-p-12"`) {
		t.Fatalf("se duplicó: %+v", skipped)
	}
	// Y quitarlo deja el menú como estaba.
	back, _ := edit(t, out, domain.MenuEdit{Remove: []string{"egb-p-12"}})
	x, _ := Fingerprint([]byte(back))
	y, _ := Fingerprint([]byte(publishedMenu))
	if x != y {
		t.Fatal("agregar y quitar no dejó el menú como estaba")
	}
}

func TestAddToAnEmptyMenu(t *testing.T) {
	for _, empty := range []string{`{"menus":null,"categories":null,"items":null,"modifier_groups":null}`, `{}`} {
		out, _ := edit(t, empty, domain.MenuEdit{Add: []domain.MenuAddition{addition(12, "Bebidas"), addition(13, "Bebidas")}})
		m, _ := parseMenu([]byte(out))
		menus, cats := objects(m["menus"]), objects(m["categories"])
		if len(menus) != 1 || len(objects(menus[0]["service_availability"])) != 7 || len(cats) != 1 || len(objects(cats[0]["entities"])) != 2 {
			t.Fatalf("menú de una tienda vacía: %s", out)
		}
		if ids, _ := menus[0]["category_ids"].([]any); len(ids) != 1 || ids[0] != any("egb-c-7") {
			t.Fatalf("la categoría no quedó en el menú: %v", ids)
		}
		wantDiffs(t, diffs(t, empty, out), "added:Bobah de taro", "added:Bobah de taro")
	}
}

// Subir y restaurar no reactivan lo agotado, y un respaldo no resucita un agotado viejo.
func TestAvailabilityIsAlwaysTodays(t *testing.T) {
	backup := strings.Replace(publishedMenu, `"suspension_info":null`, `"suspension_info":{"suspension":{"suspend_until":1900000000}}`, 1)
	out, _, err := EditMenu([]byte(backup), []byte(publishedMenu), domain.MenuEdit{Out: []string{"b"}}, editNow)
	if err != nil {
		t.Fatal(err)
	}
	items, err := Describe(out, editNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]bool{}
	for _, i := range items {
		got[i.ID] = [2]bool{i.Available, i.OutByPOS}
	}
	if got["a"] != [2]bool{true, false} || got["b"] != [2]bool{false, true} || got["d"] != [2]bool{false, false} {
		t.Fatalf("disponibilidad: %v", got)
	}
	wantDiffs(t, diffs(t, publishedMenu, string(out)))
}

func TestFingerprintIgnoresAvailabilityOrderAndNulls(t *testing.T) {
	base, _ := Fingerprint([]byte(publishedMenu))
	out, ok, err := SuspendInMenu([]byte(publishedMenu), "a", true, editNow)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if fp, _ := Fingerprint(out); fp != base {
		t.Error("un agotado cambió la huella")
	}
	m, _ := parseMenu([]byte(publishedMenu))
	list := m["items"].([]any)
	list[0], list[1] = list[1], list[0]
	reordered, _ := json.Marshal(m)
	if fp, _ := Fingerprint(reordered); fp != base {
		t.Error("el orden de los artículos cambió la huella")
	}
	changed, _ := edit(t, publishedMenu, domain.MenuEdit{Prices: map[string]int64{"o1": 1}})
	if fp, _ := Fingerprint([]byte(changed)); fp == base {
		t.Error("un precio distinto da la misma huella")
	}
	renamed := strings.Replace(publishedMenu, "09:00", "10:00", 1)
	if fp, _ := Fingerprint([]byte(renamed)); fp == base {
		t.Error("un horario distinto da la misma huella")
	}
}

// Lo que se manda distinto y no es precio, entrada ni salida, se dice: la revisión no calla nada.
func TestDiffNamesOtherChanges(t *testing.T) {
	for change, want := range map[[2]string]string{
		{"https://x/a.jpg", "https://x/z.jpg"}:   "other:Crepa Dulce",
		{`"en":"Quesos"`, `"en":"Otros quesos"`}: "other:Quesos",
		{`"en":"Bebidas"`, `"en":"Fríos"`}:       "other:Bebidas",
		{"09:00", "10:00"}:                       "other:Todo el día",
	} {
		wantDiffs(t, diffs(t, publishedMenu, strings.Replace(publishedMenu, change[0], change[1], 1)), want)
	}
}

func TestSameMenu(t *testing.T) {
	sent, _ := edit(t, publishedMenu, domain.MenuEdit{Prices: map[string]int64{"a": 10200}})
	withDefaults := strings.Replace(sent, `"image_url"`, `"added_by_uber":true,"image_url"`, 1)
	other, _ := edit(t, publishedMenu, domain.MenuEdit{Prices: map[string]int64{"b": 1}})
	for name, c := range map[string]struct {
		published string
		want      bool
	}{"llegó": {sent, true}, "llegó con campos de más": {withDefaults, true}, "sigue el de antes": {publishedMenu, false}, "es otro": {other, false}} {
		if got, err := SameMenu([]byte(publishedMenu), []byte(sent), []byte(c.published)); err != nil || got != c.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestEditRejectsWhatIsNotAMenu(t *testing.T) {
	for _, bad := range []string{``, `null`, `[]`, `<html>`} {
		if _, _, err := EditMenu([]byte(bad), []byte(bad), domain.MenuEdit{}, editNow); !errors.Is(err, ErrRespuesta) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestDescribe(t *testing.T) {
	items, err := Describe([]byte(publishedMenu), editNow)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range items {
		got = append(got, string(i.Kind)+"/"+i.Category+"/"+i.Name)
	}
	want := "platillo/Crepas/Crepa Dulce|platillo/Crepas/Crepa Salada|platillo/Bebidas/Malteada|opcion/Extras/Nutella|opcion/Quesos/Queso"
	if strings.Join(got, "|") != want {
		t.Fatalf("%v", got)
	}
}
