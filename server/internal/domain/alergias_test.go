package domain

import (
	"strings"
	"testing"
)

// LAS ALERGIAS DE UN PEDIDO DE UBER (spec 114). Uber las manda por renglón —platillo u opción— en
// `special_requests.allergy`; la referencia la tipa como arreglo pero no da ejemplo, así que se
// aceptan las dos formas. Lo que no se puede interpretar completo NO se recorta ni se ignora: el
// pedido se marca NoTransmisible y se rechaza (requisito de Uber), porque preparar como normal un
// pedido con alergia es el peor fallo posible de la integración.
func pedidoConRenglon(item string, cart string) string {
	return `{"id":"p1","display_id":"A1","payment":{"charges":{"total":{"amount":10000}}},
	"cart":{"items":[` + item + `]` + cart + `}}`
}

func TestLasAlergiasDelPedidoSeLeen(t *testing.T) {
	cases := []struct {
		nombre, item, cart string
		alergia, opcion    string
		instrucciones      string
		noTransmisible     bool
	}{
		{nombre: "sin special_requests", item: `{"id":"a","title":"Taro","quantity":1}`},
		{nombre: "nulo", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":null}`},
		{nombre: "objeto vacío", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{}}`},
		{nombre: "alergia nula", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":null}}`},
		{nombre: "arreglo vacío", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":[]}`},
		{nombre: "alergia vacía", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[],"allergy_instructions":"  "}}}`},
		{nombre: "objeto con alérgenos y texto",
			item:    `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{"type":"DAIRY"},{"type":"PEANUTS"},{"type":"OTHER","freeform_text":"ajonjolí"}],"allergy_instructions":"soy alérgico a la leche"}}}`,
			alergia: "Sin: lácteos, cacahuate, «ajonjolí» · «soy alérgico a la leche»"},
		{nombre: "arreglo",
			item:    `{"id":"a","title":"Taro","quantity":1,"special_requests":[{"allergy":{"allergens_to_exclude":[{"type":"GLUTEN"},{"type":"SOY"}]}}]}`,
			alergia: "Sin: gluten, soya"},
		{nombre: "todos los tipos",
			item:    `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{"type":"DAIRY"},{"type":"EGGS"},{"type":"FISH"},{"type":"SHELLFISH"},{"type":"TREENUTS"},{"type":"PEANUTS"},{"type":"GLUTEN"},{"type":"SOY"}]}}}`,
			alergia: "Sin: lácteos, huevo, pescado, mariscos, nueces, cacahuate, gluten, soya"},
		{nombre: "solo instrucciones",
			item:    `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergy_instructions":"nada de nuez"}}}`,
			alergia: "«nada de nuez»"},
		{nombre: "tipo desconocido con nombre se muestra tal cual",
			item:    `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{"type":"SESAME"}]}}}`,
			alergia: "Sin: SESAME"},
		{nombre: "alergia en una opción",
			item:   `{"id":"a","title":"Taro","quantity":1,"selected_modifier_groups":[{"selected_items":[{"id":"o","title":"Perlas","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{"type":"GLUTEN"}]}}}]}]}`,
			opcion: "Sin: gluten"},
		{nombre: "instrucciones de la orden completa", item: `{"id":"a","title":"Taro","quantity":1}`,
			cart: `,"special_instructions":"  Sin cubiertos, tocar el timbre "`, instrucciones: "Sin cubiertos, tocar el timbre"},
		// Lo que no se puede pasar completo.
		{nombre: "OTHER sin texto", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{"type":"OTHER"}]}}}`, noTransmisible: true},
		{nombre: "alérgeno sin tipo", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{}]}}}`, noTransmisible: true},
		{nombre: "special_requests numérico", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":7}`, noTransmisible: true},
		{nombre: "special_requests texto", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":"sin leche"}`, noTransmisible: true},
		// Una forma que Uber cambie mañana no pasa en silencio como «sin alergia».
		{nombre: "llave desconocida", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergies":[{"type":"DAIRY"}]}}`, noTransmisible: true},
		{nombre: "llave desconocida en arreglo", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":[{"dietary":"vegano"}]}`, noTransmisible: true},
		{nombre: "alergia con llaves desconocidas", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"excluded":["DAIRY"]}}}`, noTransmisible: true},
		{nombre: "allergy ilegible", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":"leche"}}`, noTransmisible: true},
		{nombre: "alergia de 1001", item: `{"id":"a","title":"Taro","quantity":1,"special_requests":{"allergy":{"allergy_instructions":"` + strings.Repeat("x", 1001) + `"}}}`, noTransmisible: true},
		{nombre: "instrucciones de 1001", item: `{"id":"a","title":"Taro","quantity":1}`, cart: `,"special_instructions":"` + strings.Repeat("x", 1001) + `"`, noTransmisible: true},
		{nombre: "alergia en un renglón que se descarta (sin título)",
			item:           `{"id":"a","title":"Taro","quantity":1},{"id":"b","title":"","quantity":1,"special_requests":{"allergy":{"allergens_to_exclude":[{"type":"DAIRY"}]}}}`,
			noTransmisible: true},
	}
	for _, c := range cases {
		t.Run(c.nombre, func(t *testing.T) {
			p, err := LeerPedidoDePlataforma([]byte(pedidoConRenglon(c.item, c.cart)))
			if err != nil {
				t.Fatalf("leer: %v", err)
			}
			if p.NoTransmisible != c.noTransmisible {
				t.Fatalf("NoTransmisible = %v; quería %v", p.NoTransmisible, c.noTransmisible)
			}
			if c.noTransmisible {
				return
			}
			if got := p.Renglones[0].Alergia; got != c.alergia {
				t.Errorf("alergia %q; quería %q", got, c.alergia)
			}
			if c.opcion != "" && p.Renglones[0].Opciones[0].Alergia != c.opcion {
				t.Errorf("alergia de la opción %q; quería %q", p.Renglones[0].Opciones[0].Alergia, c.opcion)
			}
			if p.Instrucciones != c.instrucciones {
				t.Errorf("instrucciones %q; quería %q", p.Instrucciones, c.instrucciones)
			}
		})
	}
}

// La alergia del renglón del POS junta la del platillo con la de sus opciones, nombrándolas: en la
// comanda una sola línea dice todo lo que cocina tiene que cuidar de ese platillo.
func TestLineAllergy(t *testing.T) {
	opts := []PlatformLineOption{
		{Name: "Perlas", Allergy: "Sin: gluten", Options: []PlatformLineOption{{Name: "Miel", Allergy: "«sin miel»"}}},
		{Name: "Leche", Allergy: ""},
	}
	if got := LineAllergy("Sin: lácteos", opts); got != "Sin: lácteos · Perlas: Sin: gluten · Miel: «sin miel»" {
		t.Errorf("%q", got)
	}
	if got := LineAllergy("", nil); got != "" {
		t.Errorf("sin alergia dio %q", got)
	}
	if got := LineAllergy("", opts[:1]); got != "Perlas: Sin: gluten · Miel: «sin miel»" {
		t.Errorf("%q", got)
	}
}

// Juntas, la del platillo y la de sus opciones pueden no caber en el renglón del POS: el pedido se
// rechaza al llegar en vez de reventar el check al aceptarlo (cocina no podría aceptarlo y Uber lo
// expiraría).
func TestUnaAlergiaQueNoCabeEnElRenglonDelPOSNoSeTransmite(t *testing.T) {
	opcion := func(i int) string {
		return `{"id":"o` + string(rune('a'+i)) + `","title":"Opción","quantity":1,"special_requests":{"allergy":{"allergy_instructions":"` + strings.Repeat("x", 900) + `"}}}`
	}
	var ops []string
	for i := range 5 {
		ops = append(ops, opcion(i))
	}
	item := `{"id":"a","title":"Taro","quantity":1,"selected_modifier_groups":[{"selected_items":[` + strings.Join(ops, ",") + `]}]}`
	p, err := LeerPedidoDePlataforma([]byte(pedidoConRenglon(item, "")))
	if err != nil {
		t.Fatal(err)
	}
	if !p.NoTransmisible {
		t.Fatal("cinco opciones con 900 caracteres de alergia cada una pasaron: el aceptar reventaría el check de 4000")
	}
}

func TestElRechazoAutomaticoUsaSpecialInstructions(t *testing.T) {
	r, err := ParseIncomingRejectReason(string(RejectSpecialInstructions))
	if err != nil || r.PlatformCode() != "SPECIAL_INSTRUCTIONS" || r.Label() == "" {
		t.Fatalf("%v %q %q", err, r.PlatformCode(), r.Label())
	}
}
