package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// DiDiOrder es un pedido de DiDi Food ya interpretado: el pedido común de plataforma más el
// desglose del dinero, que es lo que DiDi trae y Uber no.
//
// CADA PESO SE CLASIFICA UNA VEZ (constitución III). Lo que entra al total y lo que no:
//
//	Subtotal    suma de los renglones a precio de DiDi sin promoción (cada platillo con sus opciones)
//	Discount    la promoción de platillos que vio el cliente (items_discount); excluye envío
//	DeliveryFee el envío SOLO si lo cobra la tienda (delivery_type 2); con repartidor de DiDi es de DiDi
//	Total       Subtotal − Discount + DeliveryFee
//	Cash        lo que llega al cajón en un pedido en efectivo; el resto del total es «en línea»
//
// Fuera del total, y quedan en el crudo: propina (es del personal), cargo de servicio, pedido
// mínimo y recargos, envío con repartidor de DiDi.
type DiDiOrder struct {
	Order       PedidoDePlataforma
	Subtotal    decimal.Decimal
	Discount    decimal.Decimal
	DeliveryFee decimal.Decimal
	Total       decimal.Decimal
	Cash        decimal.Decimal
	// Absorber es quién pagó la promoción cuando es uno solo: "store" o "platform". Nil cuando no hay
	// descuento o es mixta: «no se registró», y el desglose completo sigue en el pedido crudo.
	Absorber *string
	// CashCapped: DiDi dijo que el repartidor paga más que el total. Se acota y quien llama lo deja
	// en el log: el cajón tendría un sobrante que nadie podría explicar.
	CashCapped bool
	// OrderPriceMismatch: la suma de renglones no es el order_price de DiDi. Manda la suma (es lo que
	// el ticket cobra) y quien llama lo deja en el log.
	OrderPriceMismatch bool
}

type didiPrice struct {
	OrderPrice              int64 `json:"order_price"`
	ItemsDiscount           int64 `json:"items_discount"`
	DeliveryPrice           int64 `json:"delivery_price"`
	ShopPaidMoney           int64 `json:"shop_paid_money"`
	CustomerNeedPayingMoney int64 `json:"customer_need_paying_money"`
}

type didiItem struct {
	AppItemID  string     `json:"app_item_id"`
	Name       string     `json:"name"`
	SkuPrice   int64      `json:"sku_price"`
	TotalPrice int64      `json:"total_price"`
	Amount     int64      `json:"amount"`
	SubItems   []didiItem `json:"sub_item_list"`
}

type didiPromo struct {
	PromoType     int   `json:"promo_type"`
	PromoDiscount int64 `json:"promo_discount"`
	ShopSubsidy   int64 `json:"shop_subside_price"`
}

type didiOrderInfo struct {
	OrderID         json.RawMessage `json:"order_id"`
	OrderIndex      json.RawMessage `json:"order_index"`
	FulfillmentMode int             `json:"fulfillment_mode"`
	PayType         int             `json:"pay_type"`
	DeliveryType    int             `json:"delivery_type"`
	CreateTime      int64           `json:"create_time"`
	Price           didiPrice       `json:"price"`
	ReceiveAddress  struct {
		FirstName string `json:"first_name"`
	} `json:"receive_address"`
	Items      []didiItem  `json:"order_items"`
	Promotions []didiPromo `json:"promotions"`
}

// Promociones de ENVÍO (sección Promotions de DiDi): no tocan el precio de los platillos, así que no
// deciden quién pagó el descuento de platillos.
var didiDeliveryPromos = map[int]bool{3: true, 12: true, 20: true, 30: true}

// didiPayCash es el pay_type de efectivo.
const didiPayCash = 2

// ParseDiDiOrder interpreta el `data` de un orderNew (la misma estructura de Get Order Details), con
// el pedido anidado en `order_info` o plano.
func ParseDiDiOrder(data []byte) (DiDiOrder, error) {
	var envelope struct {
		OrderInfo json.RawMessage `json:"order_info"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return DiDiOrder{}, fmt.Errorf("%w: %v", ErrPedidoIlegible, err)
	}
	body := data
	if len(envelope.OrderInfo) > 0 && envelope.OrderInfo[0] == '{' {
		body = envelope.OrderInfo
	}
	var in didiOrderInfo
	if err := json.Unmarshal(body, &in); err != nil {
		return DiDiOrder{}, fmt.Errorf("%w: %v", ErrPedidoIlegible, err)
	}
	id, err := exactID(in.OrderID)
	if err != nil || id == "" {
		return DiDiOrder{}, fmt.Errorf("%w: sin order_id entero", ErrPedidoIlegible)
	}
	orderRef, _ := exactID(in.OrderIndex)

	lines, sumCents, err := didiLines(in.Items, true)
	if err != nil {
		return DiDiOrder{}, err
	}
	if len(lines) == 0 {
		// Un pedido sin renglones es un detalle que no sirve: aceptarlo mandaría un ticket en blanco.
		return DiDiOrder{}, fmt.Errorf("%w: el pedido no trae renglones", ErrPedidoIlegible)
	}
	p := in.Price
	for _, v := range []int64{p.OrderPrice, p.ItemsDiscount, p.DeliveryPrice, p.ShopPaidMoney, p.CustomerNeedPayingMoney} {
		if v < 0 {
			return DiDiOrder{}, fmt.Errorf("%w: precio negativo", ErrPedidoIlegible)
		}
	}

	for _, l := range lines {
		if !ValidQty(l.Cantidad, MaxOrderQty, false) {
			return DiDiOrder{}, fmt.Errorf("%w: cantidad fuera de rango", ErrPedidoIlegible)
		}
	}
	// Un monto que no cabe en las columnas reventaría el insert, y el aviso fallaría para siempre.
	if sumCents < 0 || !ValidMoney(deCentavos(sumCents), true) || !ValidMoney(deCentavos(p.DeliveryPrice), true) {
		return DiDiOrder{}, fmt.Errorf("%w: monto fuera de rango", ErrPedidoIlegible)
	}
	o := DiDiOrder{OrderPriceMismatch: p.OrderPrice != 0 && p.OrderPrice != sumCents}
	o.Subtotal = deCentavos(sumCents)
	discount := min(p.ItemsDiscount, sumCents)
	o.Discount = deCentavos(discount)
	var delivery int64
	if in.DeliveryType == 2 {
		delivery = p.DeliveryPrice
	}
	o.DeliveryFee = deCentavos(delivery)
	totalCents := sumCents - discount + delivery
	o.Total = deCentavos(totalCents)

	if in.PayType == didiPayCash {
		cash := p.ShopPaidMoney
		if in.DeliveryType == 2 {
			cash = p.CustomerNeedPayingMoney
		}
		// DiDi llena shop_paid_money hasta asignar repartidor: sin monto, el repartidor paga el
		// pedido completo, que es como se captura hoy a mano.
		if cash == 0 {
			cash = totalCents
		}
		if cash > totalCents {
			cash, o.CashCapped = totalCents, true
		}
		o.Cash = deCentavos(cash)
	}
	if discount > 0 {
		o.Absorber = didiAbsorber(in.Promotions)
	}

	o.Order = PedidoDePlataforma{
		ID: id, FolioCorto: orderRef, Cliente: didiCustomerName(in.ReceiveAddress.FirstName),
		TipoDeServicio: "domicilio", Total: o.Total, Renglones: lines,
	}
	if in.FulfillmentMode == 1 {
		o.Order.TipoDeServicio = "para_llevar"
	}
	if in.CreateTime > 0 {
		o.Order.Colocado = time.Unix(in.CreateTime, 0).UTC()
	}
	return o, nil
}

// didiLines baja platillos y opciones. El platillo lleva el precio CON sus opciones (total_price /
// amount): así lo cobra DiDi y así cuadra el renglón del POS, que no suma las opciones aparte. La
// opción conserva su propio precio para que cocina y la pantalla vean qué se pidió.
func didiLines(items []didiItem, top bool) ([]RenglonDePlataforma, int64, error) {
	out := make([]RenglonDePlataforma, 0, len(items))
	var sum int64
	for _, it := range items {
		if it.SkuPrice < 0 || it.TotalPrice < 0 {
			return nil, 0, fmt.Errorf("%w: precio negativo", ErrPedidoIlegible)
		}
		if it.AppItemID == "" || strings.TrimSpace(it.Name) == "" {
			continue
		}
		qty := it.Amount
		if qty <= 0 {
			qty = 1
		}
		opts, _, err := didiLines(it.SubItems, false)
		if err != nil {
			return nil, 0, err
		}
		unit := it.SkuPrice
		if top {
			switch {
			case it.TotalPrice > 0 && it.TotalPrice%qty == 0:
				unit = it.TotalPrice / qty
			default:
				for _, s := range it.SubItems {
					unit += s.SkuPrice * max(s.Amount, 1)
				}
			}
			// Antes de multiplicar: un int64 que da la vuelta saldría como un subtotal plausible y falso.
			if qty > 10_000 || unit > 1_000_000_000 {
				return nil, 0, fmt.Errorf("%w: cantidad o precio fuera de rango", ErrPedidoIlegible)
			}
			sum += unit * qty
		}
		out = append(out, RenglonDePlataforma{
			ItemID: it.AppItemID, Nombre: it.Name,
			Cantidad: decimal.NewFromInt(qty), PrecioUnitario: deCentavos(unit),
			Opciones: opts,
		})
	}
	return out, sum, nil
}

func didiAbsorber(promos []didiPromo) *string {
	var perceived, store int64
	for _, p := range promos {
		if didiDeliveryPromos[p.PromoType] {
			continue
		}
		perceived += p.PromoDiscount
		store += p.ShopSubsidy
	}
	switch {
	case perceived == 0:
		return nil
	case store == 0:
		v := "platform"
		return &v
	case store >= perceived:
		v := "store"
		return &v
	default:
		return nil
	}
}

// didiCustomerName descarta los marcadores de privacidad: no son un nombre y en la comanda confunden.
func didiCustomerName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "privacy protection") || strings.Trim(s, "*") == "" {
		return ""
	}
	return s
}
