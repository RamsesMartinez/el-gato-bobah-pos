package domain

import (
	"fmt"
	"strings"
	"time"
)

// Cobrar sin abrir caja (spec 110): un ajuste de la empresa para negocios que no cuentan su cajón.
// Encendido, ninguna caja abre turno y todo cobro, devolución y gasto en efectivo queda sin corte,
// con su día de negocio.

var (
	// ErrRegisterOpenForSetting: se quiso encender el ajuste con una caja abierta. Cerrarla por quien
	// configura perdería el conteo del cajón, que nadie puede inventar: primero se cierra con su corte.
	ErrRegisterOpenForSetting = fmt.Errorf("%w: hay una caja abierta", ErrConflict)
	// ErrChargesWithoutRegister: se quiso abrir caja con el ajuste encendido. Un turno abierto junto a
	// cobros sin turno repartiría el mismo día entre un corte y ningún corte.
	ErrChargesWithoutRegister = fmt.Errorf("%w: el negocio cobra sin abrir caja; para abrir caja, cambia el ajuste en Ajustes del negocio", ErrConflict)
)

// EffectiveCountsCash dice si una caja se cuenta: su «lleva arqueo», salvo que la empresa cobre sin
// abrir caja. Se calcula al leer y no se escribe en la caja: apagar el ajuste devuelve cada caja a su
// configuración sin tocar nada, y la regla de la 0099 (la principal lleva arqueo) sigue en pie.
func EffectiveCountsCash(countsCash, chargeWithoutRegister bool) bool {
	return countsCash && !chargeWithoutRegister
}

// CanEnableChargeWithoutRegister rechaza encender el ajuste mientras alguna caja tenga turno abierto,
// nombrándolas para que quien configura sepa cuál cerrar.
func CanEnableChargeWithoutRegister(openRegisters []string) error {
	if len(openRegisters) == 0 {
		return nil
	}
	return fmt.Errorf("%w: Cierra %s con su corte para poder cobrar sin abrir caja", ErrRegisterOpenForSetting, strings.Join(openRegisters, ", "))
}

// PaymentVoidableWithoutShift dice si un pago sin turno se puede devolver como mal cobrado: con el
// ajuste encendido, el día de negocio hace de turno, así que solo el mismo día. Después ya está en
// las Ventas de su día y se corrige con una devolución.
func PaymentVoidableWithoutShift(chargeWithoutRegister bool, paidOn, today time.Time) bool {
	return chargeWithoutRegister && paidOn.Format(time.DateOnly) == today.Format(time.DateOnly)
}
