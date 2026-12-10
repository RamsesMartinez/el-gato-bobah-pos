package domain

import (
	"os"
	"strings"
	"testing"
)

// EL ESPEJO DE LAS CLASES DE FALLO DE UN PEDIDO, igual que el de la 0071 y por la misma razón: si
// la lista de Go y el `check` de la migración se separan, el síntoma en producción es un 23514 al
// guardar un aviso fallido — o sea, el pedido falla Y el registro de por qué falló también.
func TestLasClasesDeFalloDePedidoCoincidenConElCheck(t *testing.T) {
	sql, err := os.ReadFile("../../migrations/0073_pedidos_de_plataforma.sql")
	if err != nil {
		t.Fatalf("leer la migración: %v", err)
	}
	texto := string(sql)
	for _, c := range ClasesDeFalloDePedido() {
		if !strings.Contains(texto, "'"+string(c)+"'") {
			t.Errorf("la clase %q existe en Go y NO en el check de la 0073", c)
		}
	}
}

// El detalle real de un pedido, recortado a lo que se usa y con datos inventados. Trae DE MÁS a
// propósito —el teléfono del cliente, la dirección, el desglose de impuestos— porque lo que este
// caso fija es que nada de eso salga del intérprete: se copia campo por campo.
const detalleDePrueba = `{
  "id": "ped-abc-123",
  "display_id": "K4T2",
  "placed_at": "2026-09-17T18:04:00Z",
  "type": "DELIVERY",
  "eater": {"first_name": "Ana", "phone": "+52...", "phone_code": "1234"},
  "delivery": {"location": {"street_address": "Calle Falsa 123"}},
  "payment": {"charges": {"total": {"amount": 34200, "currency_code": "MXN"},
                          "tax": {"amount": 4700}}},
  "cart": {"items": [
    {"id": "crepa-nutella", "title": "Crepa de Nutella", "quantity": 2,
     "price": {"unit_price": {"amount": 12900}},
     "selected_modifier_groups": [
       {"id": "grupo-extras", "title": "Extras", "selected_items": [
         {"id": "extra-fresa", "title": "Extra fresa", "quantity": 1,
          "price": {"unit_price": {"amount": 2000}}}
       ], "removed_items": null},
       {"id": "grupo-vacio", "title": "Salsa", "selected_items": null}
     ]},
    {"id": "cafe", "title": "Café americano", "quantity": 1,
     "price": {"unit_price": {"amount": 4500}}}
  ]}
}`

func TestLeerPedidoDePlataforma(t *testing.T) {
	p, err := LeerPedidoDePlataforma([]byte(detalleDePrueba))
	if err != nil {
		t.Fatalf("interpretar el pedido: %v", err)
	}
	if p.ID != "ped-abc-123" || p.FolioCorto != "K4T2" {
		t.Fatalf("identificadores mal leídos: %+v", p)
	}
	// LOS PRECIOS VIENEN EN CENTAVOS ENTEROS. Si esto se lee como pesos, el POS registra $34,200
	// por un pedido de $342 y el corte del día queda destruido sin que nada falle.
	if got := p.Total.String(); got != "342" {
		t.Fatalf("total = %s, se esperaba 342 (34200 centavos)", got)
	}
	if len(p.Renglones) != 2 {
		t.Fatalf("renglones = %d, se esperaban 2", len(p.Renglones))
	}
	r := p.Renglones[0]
	if r.Nombre != "Crepa de Nutella" || r.Cantidad.String() != "2" || r.PrecioUnitario.String() != "129" {
		t.Fatalf("el primer renglón salió mal: %+v", r)
	}
	if len(r.Opciones) != 1 || r.Opciones[0].Nombre != "Extra fresa" || r.Opciones[0].PrecioUnitario.String() != "20" {
		t.Fatalf("las opciones no colgaron de su renglón: %+v", r.Opciones)
	}
	if p.Cliente != "Ana" {
		t.Fatalf("cliente = %q", p.Cliente)
	}
	// Nada del teléfono ni de la dirección: solo lo que hace falta para preparar y entregar.
	if strings.Contains(p.Cliente, "+52") {
		t.Fatal("se coló el teléfono del cliente")
	}
}

// UN PEDIDO PARA RECOGER, que hasta la 0073 no cabía en la tabla de pedidos. Es también el camino
// más barato para probar la integración de punta a punta: no entra repartidor.
func TestUnPedidoParaRecogerSeLeeComoParaLlevar(t *testing.T) {
	crudo := strings.Replace(detalleDePrueba, `"type": "DELIVERY"`, `"type": "PICK_UP"`, 1)
	p, err := LeerPedidoDePlataforma([]byte(crudo))
	if err != nil {
		t.Fatalf("interpretar el pedido: %v", err)
	}
	if p.TipoDeServicio != "para_llevar" {
		t.Fatalf("tipo = %q, se esperaba para_llevar", p.TipoDeServicio)
	}
}

// Los bordes que hacen que un pedido NO entre, y los que no deben impedirlo.
func TestLeerPedidoDePlataformaBordes(t *testing.T) {
	casos := []struct {
		nombre string
		crudo  string
		falla  bool
	}{
		{"no es JSON", `{`, true},
		{"sin identificador", `{"cart":{"items":[{"id":"a","title":"b","quantity":1}]}}`, true},
		// Un pedido sin renglones NO es un pedido vacío: es un detalle que no sirve. Aceptarlo
		// mandaría a la cocina un ticket en blanco.
		{"sin renglones", `{"id":"x","cart":{"items":[]}}`, true},
		{"renglones sin nombre se descartan y el pedido queda sin ninguno",
			`{"id":"x","cart":{"items":[{"id":"a","quantity":1}]}}`, true},
		// Una fecha ilegible NO tumba el pedido: perderlo costaría mucho más que no saber la hora
		// exacta, que además viene también en el aviso.
		{"fecha ilegible", `{"id":"x","placed_at":"ayer","cart":{"items":[{"id":"a","title":"A","quantity":1}]}}`, false},
		// Cantidad cero o ausente se trata como uno: la plataforma no manda pedidos de cero
		// unidades, y rechazar el pedido por eso sería peor que preparar una.
		{"cantidad ausente", `{"id":"x","cart":{"items":[{"id":"a","title":"A"}]}}`, false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			_, err := LeerPedidoDePlataforma([]byte(c.crudo))
			if c.falla && err == nil {
				t.Fatal("se esperaba un error y entró")
			}
			if !c.falla && err != nil {
				t.Fatalf("no debía fallar: %v", err)
			}
		})
	}
}

// EL DETALLE REAL DEL SANDBOX DE UBER (anonimizado), con el tipo DELIVERY_BY_UBER, un renglón y
// `selected_modifier_groups: null`. Fija que la forma que sí entrega la plataforma se lee, y no la
// que habíamos supuesto.
func TestLeerPedidoDePlataformaConElDetalleRealDelSandbox(t *testing.T) {
	crudo, err := os.ReadFile("testdata/uber_sandbox_order.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := LeerPedidoDePlataforma(crudo)
	if err != nil {
		t.Fatalf("el detalle real no se pudo leer: %v", err)
	}
	if p.ID != "00000000-0000-4000-8000-000000000001" || p.FolioCorto != "A1B2C" {
		t.Fatalf("identificadores mal leídos: %+v", p)
	}
	if p.TipoDeServicio != "domicilio" {
		t.Fatalf("tipo = %q, DELIVERY_BY_UBER es a domicilio", p.TipoDeServicio)
	}
	if p.Total.String() != "1" {
		t.Fatalf("total = %s, se esperaba 1 (100 centavos)", p.Total)
	}
	if len(p.Renglones) != 1 || p.Renglones[0].Nombre != "Best Burger" || len(p.Renglones[0].Opciones) != 0 {
		t.Fatalf("renglones mal leídos: %+v", p.Renglones)
	}
	if p.Renglones[0].Instruccion != "Sin popote, por favor" {
		t.Fatalf("la instrucción especial del item no se leyó: %q", p.Renglones[0].Instruccion)
	}
}

// LOS MODIFICADORES SE PIERDEN EN SILENCIO SI SE LEE LA LLAVE EQUIVOCADA: el pedido entra, cobra bien
// y la cocina no ve la opción. Uber los entrega en cart.items[].selected_modifier_groups[].selected_items
// (referencia oficial del GET /v2/eats/order/{id}); anidados, dentro del item elegido.
func TestLosModificadoresSeLeenDeSelectedModifierGroups(t *testing.T) {
	crudo := `{"id":"p","cart":{"items":[{"id":"a","title":"Burger","quantity":1,
	  "price":{"unit_price":{"amount":10000}},
	  "selected_modifier_groups":[{"id":"g","title":"Extras","selected_items":[
	    {"id":"queso","title":"Queso","quantity":2,"price":{"unit_price":{"amount":1500}},
	     "selected_modifier_groups":[{"id":"g2","title":"Tipo","selected_items":[
	       {"id":"manchego","title":"Manchego","quantity":1,"price":{"unit_price":{"amount":0}}}]}]}]}]}]}}`
	p, err := LeerPedidoDePlataforma([]byte(crudo))
	if err != nil {
		t.Fatal(err)
	}
	ops := p.Renglones[0].Opciones
	if len(ops) != 1 || ops[0].Nombre != "Queso" || ops[0].Cantidad.String() != "2" || ops[0].PrecioUnitario.String() != "15" {
		t.Fatalf("la opción no se leyó de selected_modifier_groups: %+v", ops)
	}
	if len(ops[0].Opciones) != 1 || ops[0].Opciones[0].Nombre != "Manchego" {
		t.Fatalf("la opción anidada se perdió: %+v", ops[0].Opciones)
	}
}

// LA INSTRUCCIÓN ESPECIAL DE UN PRODUCTO («sin popote») llega en cart.items[].special_instructions
// y se perdía en silencio: el pedido entraba, cobraba bien y cocina no la veía.
func TestLaInstruccionEspecialDelProductoSeLee(t *testing.T) {
	crudo := `{"id":"p","cart":{"items":[
	  {"id":"a","title":"Taro","quantity":1,"special_instructions":"  sin popote ","price":{"unit_price":{"amount":11000}}},
	  {"id":"b","title":"Agua","quantity":2,"price":{"unit_price":{"amount":3000}}}]}}`
	p, err := LeerPedidoDePlataforma([]byte(crudo))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Renglones[0].Instruccion; got != "sin popote" {
		t.Fatalf("la instrucción especial del Taro no se leyó: %q", got)
	}
	if got := p.Renglones[1].Instruccion; got != "" {
		t.Fatalf("un producto sin instrucción no debe inventarla: %q", got)
	}
}

// UNA INSTRUCCIÓN DESMESURADA NO TUMBA EL PEDIDO: el cliente ya pagó, y el check de la columna
// (1000 caracteres) haría fallar el insert y revertir todo. Se recorta en la frontera.
func TestUnaInstruccionDemasiadoLargaSeRecortaYNoTumbaElPedido(t *testing.T) {
	larga := strings.Repeat("ñ", 1500)
	crudo := `{"id":"p","cart":{"items":[{"id":"a","title":"Taro","quantity":1,"special_instructions":"` + larga + `","price":{"unit_price":{"amount":100}}}]}}`
	p, err := LeerPedidoDePlataforma([]byte(crudo))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(p.Renglones[0].Instruccion)); n != 1000 {
		t.Fatalf("la instrucción mide %d caracteres, se esperaba el tope de 1000", n)
	}
}

func TestUnaInstruccionConNULNoTumbaElPedido(t *testing.T) {
	crudo := `{"id":"p","cart":{"items":[{"id":"a","title":"Taro","quantity":1,"special_instructions":"sin popote\u0000","price":{"unit_price":{"amount":100}}}]}}`
	p, err := LeerPedidoDePlataforma([]byte(crudo))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Renglones[0].Instruccion; got != "sin popote" {
		t.Fatalf("la instrucción quedó %q: un NUL no cabe en una columna text", got)
	}
}
