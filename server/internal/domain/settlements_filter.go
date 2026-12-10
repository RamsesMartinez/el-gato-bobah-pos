package domain

import "fmt"

// SettlementsFilter acota la lista y el resumen de liquidaciones de Plataformas (spec 107).
//
// La lista exige plataforma: una tabla con las tres apps juntas no se puede conciliar contra el
// documento de pago de ninguna. El resumen sin plataforma es el de la pantalla de Ventas.
type SettlementsFilter struct {
	Range        Range
	PlatformID   int16 // 0 = todas (solo en el resumen)
	ConnectionID int64 // 0 = todas las tiendas de la plataforma, incluidos los capturados a mano
	Limit        int32
	Offset       int32
}

// Validate rechaza lo que no se puede responder sin adivinar; nunca lo cambia por un default.
func (f SettlementsFilter) Validate(list bool) error {
	if f.Range.To.Before(f.Range.From) {
		return fmt.Errorf("%w: el periodo termina antes de empezar", ErrValidation)
	}
	if f.PlatformID < 0 || f.ConnectionID < 0 {
		return fmt.Errorf("%w: plataforma o tienda inválida", ErrValidation)
	}
	if f.ConnectionID > 0 && f.PlatformID == 0 {
		return fmt.Errorf("%w: una tienda se pide junto con su plataforma", ErrValidation)
	}
	if list && (f.PlatformID == 0 || f.Limit <= 0) {
		return fmt.Errorf("%w: la lista de liquidaciones es de una plataforma y por páginas", ErrValidation)
	}
	return nil
}
