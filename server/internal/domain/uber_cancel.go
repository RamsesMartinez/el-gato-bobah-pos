package domain

import (
	"fmt"
	"unicode/utf8"
)

// ErrPlatformCancelRefused: la plataforma ya no permite cancelar el pedido (está en un estado final
// allá). Envuelve ErrConflict; la tableta lo distingue de «no confirmó» porque reintentar no sirve.
var ErrPlatformCancelRefused = fmt.Errorf("%w: la plataforma ya no permite cancelar ese pedido", ErrConflict)

// UberCancelReason es el motivo con el que el POS cancela en Uber un pedido ya aceptado. La llave es
// propia (la que viaja al front); el código de Uber no sale del servidor.
type UberCancelReason struct {
	key     string
	details string
}

type uberCancelMeta struct{ label, code string }

// uberCancelReasons es la lista CERRADA de Cancel Order (v1). Va como constante: la define Uber.
var uberCancelReasons = map[string]uberCancelMeta{
	"out_of_items":     {"Se acabó un producto", "OUT_OF_ITEMS"},
	"kitchen_closed":   {"La cocina ya cerró", "KITCHEN_CLOSED"},
	"customer_asked":   {"El cliente pidió cancelar", "CUSTOMER_CALLED_TO_CANCEL"},
	"too_busy":         {"Hay demasiados pedidos", "RESTAURANT_TOO_BUSY"},
	"cannot_meet_note": {"No se puede cumplir lo que pidió el cliente", "CANNOT_COMPLETE_CUSTOMER_NOTE"},
	"other":            {"Otro motivo", "OTHER"},
}

// maxUberCancelDetails deja que «Otro motivo: …» quepa en MaxMotivo, que es lo que se guarda.
const maxUberCancelDetails = 180

// ParseUberCancelReason valida la llave y, con «other», el detalle. Una llave desconocida se rechaza
// en vez de caer a OTHER: Uber le daría al cliente una razón que nadie eligió.
func ParseUberCancelReason(key, details string) (UberCancelReason, error) {
	if _, ok := uberCancelReasons[key]; !ok {
		return UberCancelReason{}, fmt.Errorf("%w: elige el motivo de la cancelación", ErrValidation)
	}
	if key != "other" {
		return UberCancelReason{key: key}, nil
	}
	d := MotivoLimpio(details)
	if n := utf8.RuneCountInString(d); n < 3 || n > maxUberCancelDetails || !PrintableName(d) {
		return UberCancelReason{}, fmt.Errorf("%w: escribe el motivo (entre 3 y %d caracteres)", ErrValidation, maxUberCancelDetails)
	}
	return UberCancelReason{key: key, details: d}, nil
}

// PlatformCode es el código de Uber.
func (r UberCancelReason) PlatformCode() string { return uberCancelReasons[r.key].code }

// Details es el texto que viaja a Uber; solo con OTHER.
func (r UberCancelReason) Details() string { return r.details }

// Saved es el motivo que se guarda en el pedido y en la bitácora, en palabras de quien opera.
func (r UberCancelReason) Saved() string {
	l := uberCancelReasons[r.key].label
	if r.details != "" {
		return l + ": " + r.details
	}
	return l
}

// IsZero dice si no hay motivo.
func (r UberCancelReason) IsZero() bool { return r.key == "" }

// PlatformCancelsOnline dice si el POS le avisa a la plataforma cuando cancela un pedido que entró
// por su API. Hoy solo Uber (spec 114); DiDi se cancela solo en el POS.
func PlatformCancelsOnline(platformName string) bool { return platformName == UberPlatformName }

// UberPlatformName es como se llama Uber en `delivery_platforms`, como DiDiPlatformName: un renombre
// que no pase por aquí apagaría la cancelación en línea sin que nada falle.
const UberPlatformName = "Uber Eats"

// UberCancelReasonKeys son las llaves de los motivos, para que el cliente de Uber pruebe su lista.
func UberCancelReasonKeys() []string {
	out := make([]string, 0, len(uberCancelReasons))
	for k := range uberCancelReasons {
		out = append(out, k)
	}
	return out
}
