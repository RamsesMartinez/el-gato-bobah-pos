package domain

import "github.com/shopspring/decimal"

// Quién pagó el descuento de un pedido de plataforma (spec 100). Nulo es descuento de mostrador, o
// «no se registró» en uno de plataforma anterior a la 0131: nunca se lee como «la tienda».
const (
	DiscountAbsorbedByStore    = "store"
	DiscountAbsorbedByPlatform = "platform"
)

// ValidDiscountAbsorber dice si el valor es uno de los dos que existen.
func ValidDiscountAbsorber(s string) bool {
	return s == DiscountAbsorbedByStore || s == DiscountAbsorbedByPlatform
}

// DiscountAbsorber es quién absorbió el descuento tal como se debe leer: solo vale con descuento.
// La API anterior a la 0131 baja el descuento sin conocer la columna, y la base no puede exigir la
// regla sin romperla durante la subida; por eso se aplica al leer.
func DiscountAbsorber(stored *string, discount decimal.Decimal) *string {
	if stored == nil || !discount.IsPositive() || !ValidDiscountAbsorber(*stored) {
		return nil
	}
	v := *stored
	return &v
}
