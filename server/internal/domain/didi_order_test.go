package domain

import (
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// didiOrder arma un pedido con la forma de DiDi (Get Order Details / orderNew) con los campos que
// el test quiere cambiar. Los números son inventados: el contrato es la forma, no el negocio.
func didiOrder(price, items, extra string) string {
	if items == "" {
		items = `[{"app_item_id":"crepa-1","name":"Crepa de nutella","sku_price":9000,"total_price":11000,"amount":1,
		  "sub_item_list":[{"app_item_id":"plt","name":"Plátano","sku_price":2000,"total_price":2000,"amount":1,"sub_item_list":[]}]}]`
	}
	return `{"order_id":5764607801871631353,"order_info":{"order_id":5764607801871631353,"status":100,
	  "fulfillment_mode":0,"order_index":28,"pay_type":1,"delivery_type":1,"create_time":1765230000,
	  "price":` + price + `,
	  "shop":{"shop_id":5764609568493014000,"app_shop_id":"egb1"},
	  "receive_address":{"first_name":"Ana","name":"Ana P"},
	  "order_items":` + items + `,
	  "promotions":[]` + extra + `}}`
}

func didiDec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func mustDiDi(t *testing.T, body string) DiDiOrder {
	t.Helper()
	o, err := ParseDiDiOrder([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestDiDiOrderOnlinePaid(t *testing.T) {
	o := mustDiDi(t, didiOrder(`{"order_price":11000,"items_discount":0,"delivery_discount":0,"refund_price":0}`, "", ""))
	if o.Pedido.ID != "5764607801871631353" {
		t.Fatalf("el folio se corrompió: %q", o.Pedido.ID)
	}
	if o.Pedido.FolioCorto != "28" || o.Pedido.Cliente != "Ana" || o.Pedido.TipoDeServicio != "domicilio" {
		t.Fatalf("datos del pedido: %+v", o.Pedido)
	}
	if o.Pedido.Colocado.Unix() != 1765230000 {
		t.Fatal("hora del pedido")
	}
	// El platillo lleva el precio CON sus opciones: así lo cobra DiDi (total_price) y así cuadra el
	// renglón del POS, que no suma las opciones aparte.
	r := o.Pedido.Renglones[0]
	if !r.PrecioUnitario.Equal(didiDec("110")) || !r.Cantidad.Equal(didiDec("1")) || len(r.Opciones) != 1 {
		t.Fatalf("renglón: %+v", r)
	}
	if !r.Opciones[0].PrecioUnitario.Equal(didiDec("20")) || r.Opciones[0].ItemID != "plt" {
		t.Fatalf("opción: %+v", r.Opciones[0])
	}
	if !o.Subtotal.Equal(didiDec("110")) || !o.Discount.IsZero() || !o.Total.Equal(didiDec("110")) {
		t.Fatalf("dinero: sub %s desc %s total %s", o.Subtotal, o.Discount, o.Total)
	}
	if !o.Cash.IsZero() || o.Absorber != nil {
		t.Fatal("un pedido pagado en línea no lleva efectivo ni quién absorbe")
	}
}

// Cada peso se clasifica UNA vez: efectivo + en línea = total, nunca más.
func TestDiDiOrderCashIsCountedOnce(t *testing.T) {
	cases := []struct {
		name, price, extra string
		wantCash           string
	}{
		{"reparto de DiDi: lo que paga el repartidor", `{"order_price":11000,"items_discount":0,"shop_paid_money":8000}`, `,"pay_type":2`, "80"},
		{"aún sin asignar repartidor: el total", `{"order_price":11000,"items_discount":0,"shop_paid_money":0}`, `,"pay_type":2`, "110"},
		{"más que el total: se acota", `{"order_price":11000,"items_discount":0,"shop_paid_money":99900}`, `,"pay_type":2`, "110"},
		{"reparto de la tienda: lo que paga el cliente", `{"order_price":11000,"items_discount":0,"delivery_price":2500,"customer_need_paying_money":13500}`, `,"pay_type":2,"delivery_type":2`, "135"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := mustDiDi(t, didiOrder(c.price, "", c.extra))
			if !o.Cash.Equal(didiDec(c.wantCash)) {
				t.Fatalf("efectivo %s, quería %s", o.Cash, c.wantCash)
			}
			if o.Cash.GreaterThan(o.Total) {
				t.Fatalf("el efectivo (%s) excede el total (%s): el mismo peso contaría dos veces", o.Cash, o.Total)
			}
		})
	}
}

func TestDiDiOrderStoreDeliveryChargesDelivery(t *testing.T) {
	o := mustDiDi(t, didiOrder(`{"order_price":11000,"items_discount":0,"delivery_price":2500,"others_fees":{"total_tip_money":1000,"service_price":500}}`, "", `,"delivery_type":2`))
	if !o.DeliveryFee.Equal(didiDec("25")) || !o.Total.Equal(didiDec("135")) {
		t.Fatalf("envío de la tienda: fee %s total %s", o.DeliveryFee, o.Total)
	}
}

// La propina es del personal y el envío con repartidor de DiDi es de DiDi: ninguno es ingreso.
func TestDiDiOrderTipAndDiDiDeliveryAreNotIncome(t *testing.T) {
	o := mustDiDi(t, didiOrder(`{"order_price":11000,"items_discount":0,"delivery_price":3000,"store_charged_delivery_price":3000,"others_fees":{"total_tip_money":1500}}`, "", ""))
	if !o.Total.Equal(didiDec("110")) || !o.DeliveryFee.IsZero() {
		t.Fatalf("la propina o el envío de DiDi entraron al total: %s", o.Total)
	}
}

func TestDiDiOrderPromotionAbsorber(t *testing.T) {
	cases := []struct {
		name, promos string
		want         *string
	}{
		{"todo la tienda", `,"promotions":[{"promo_type":2,"promo_discount":2000,"shop_subside_price":2000}]`, new("store")},
		{"todo DiDi", `,"promotions":[{"promo_type":11,"promo_discount":2000,"shop_subside_price":0}]`, new("platform")},
		{"mixta: sin registrar", `,"promotions":[{"promo_type":2,"promo_discount":1000,"shop_subside_price":1000},{"promo_type":11,"promo_discount":1000,"shop_subside_price":0}]`, nil},
		// El envío gratis de DiDi no hace mixta una promoción de platillos que paga la tienda.
		{"envío de DiDi no cuenta", `,"promotions":[{"promo_type":2,"promo_discount":2000,"shop_subside_price":2000},{"promo_type":3,"promo_discount":3000,"shop_subside_price":0}]`, new("store")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := strings.Replace(didiOrder(`{"order_price":11000,"items_discount":2000}`, "", ""), `"promotions":[]`, strings.TrimPrefix(c.promos, ","), 1)
			o := mustDiDi(t, body)
			if !o.Discount.Equal(didiDec("20")) || !o.Total.Equal(didiDec("90")) || !o.Subtotal.Equal(didiDec("110")) {
				t.Fatalf("descuento %s total %s", o.Discount, o.Total)
			}
			switch {
			case c.want == nil && o.Absorber != nil:
				t.Fatalf("mixta debió quedar sin registrar, quedó %q", *o.Absorber)
			case c.want != nil && (o.Absorber == nil || *o.Absorber != *c.want):
				t.Fatalf("absorbe %v, quería %q", o.Absorber, *c.want)
			}
		})
	}
}

func TestDiDiOrderDiscountNeverExceedsSubtotal(t *testing.T) {
	o := mustDiDi(t, didiOrder(`{"order_price":11000,"items_discount":50000}`, "", ""))
	if !o.Total.IsZero() || !o.Discount.Equal(o.Subtotal) {
		t.Fatalf("descuento %s total %s", o.Discount, o.Total)
	}
}

func TestDiDiOrderQuantitiesAndOptions(t *testing.T) {
	items := `[{"app_item_id":"crepa-1","name":"Crepa","sku_price":9000,"total_price":22000,"amount":2,
	  "sub_item_list":[{"app_item_id":"plt","name":"Plátano","sku_price":1000,"amount":2,"sub_item_list":[]}]}]`
	o := mustDiDi(t, didiOrder(`{"order_price":22000,"items_discount":0}`, items, ""))
	r := o.Pedido.Renglones[0]
	if !r.Cantidad.Equal(didiDec("2")) || !r.PrecioUnitario.Equal(didiDec("110")) {
		t.Fatalf("renglón: %s × %s", r.Cantidad, r.PrecioUnitario)
	}
	// La cantidad de la opción es POR UNIDAD del platillo (sección Get Order Details).
	if !r.Opciones[0].Cantidad.Equal(didiDec("2")) {
		t.Fatalf("opción por unidad: %s", r.Opciones[0].Cantidad)
	}
	if !o.Subtotal.Equal(didiDec("220")) {
		t.Fatalf("subtotal %s", o.Subtotal)
	}
}

func TestDiDiOrderShapes(t *testing.T) {
	flat := `{"order_id":"5764607801871631353","order_index":3,"fulfillment_mode":1,"pay_type":1,"delivery_type":1,
	  "price":{"order_price":5000},"receive_address":{"first_name":"privacy protection"},
	  "order_items":[{"app_item_id":"x","name":"Té","sku_price":5000,"total_price":5000,"amount":1}]}`
	o := mustDiDi(t, flat)
	if o.Pedido.TipoDeServicio != "para_llevar" {
		t.Fatal("fulfillment_mode 1 es para recoger")
	}
	if o.Pedido.Cliente != "" {
		t.Fatalf("el nombre anonimizado no es un nombre: %q", o.Pedido.Cliente)
	}
}

func TestDiDiOrderUnreadable(t *testing.T) {
	cases := map[string]string{
		"no es JSON":              `x`,
		"sin pedido":              `{"order_info":{"order_items":[{"app_item_id":"x","name":"Té","sku_price":1,"amount":1}]}}`,
		"sin renglones":           didiOrder(`{"order_price":0}`, `[]`, ""),
		"precio negativo":         didiOrder(`{"order_price":-5}`, `[{"app_item_id":"x","name":"Té","sku_price":-5,"amount":1}]`, ""),
		"cantidad absurda":        didiOrder(`{"order_price":0}`, `[{"app_item_id":"x","name":"Té","sku_price":5000,"total_price":5000,"amount":9000000000000}]`, ""),
		"precio que da la vuelta": didiOrder(`{"order_price":0}`, `[{"app_item_id":"x","name":"Té","sku_price":4611686018427387904,"amount":4}]`, ""),
		"folio flotante":          `{"order_id":5.7e18,"order_items":[{"app_item_id":"x","name":"Té","sku_price":1,"amount":1}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDiDiOrder([]byte(body)); !errors.Is(err, ErrPedidoIlegible) {
				t.Fatalf("debió ser ilegible, salió %v", err)
			}
		})
	}
}
