package domain

import (
	"fmt"
	"slices"
)

// IncomingSounds es el catálogo del aviso de pedido entrante (spec 112). Los sonidos se generan en el
// front (web/src/shared/entrantes/sonidos.ts); aquí solo vive la lista para validar lo que se guarda.
// Un id es dato guardado: se agrega, nunca se renombra.
var IncomingSounds = []string{"chime", "bell", "triple", "low", "marimba", "siren"}

// IncomingSoundEverySeconds: nada por debajo de 2 s (todos los sonidos duran menos, y abajo se
// encimarían) ni por encima de 15 s (un pedido podría pasar inadvertido entre dos repeticiones).
var IncomingSoundEverySeconds = []int{2, 3, 5, 10, 15}

// IncomingSoundVolumes en porcentaje. Sin cero a propósito: callar el aviso sin atender el pedido es
// lo que la spec 093 quiso impedir.
var IncomingSoundVolumes = []int{100, 75, 50, 25}

// MaxIncomingSoundPlatforms es el tope de plataformas en un solo cambio.
const MaxIncomingSoundPlatforms = 50

// PlatformSound es el sonido propio de una plataforma; nil = igual que el base.
type PlatformSound struct {
	PlatformID int64   `json:"id"`
	Name       string  `json:"name"`
	Sound      *string `json:"sound"`
}

// IncomingSoundSettings es cómo suena el aviso de una empresa.
type IncomingSoundSettings struct {
	Sound        string          `json:"sound"`
	EverySeconds int             `json:"everySeconds"`
	Volume       int             `json:"volume"`
	Platforms    []PlatformSound `json:"platforms"`
}

// DefaultIncomingSound es el aviso de antes de la spec 112: el timbre, cada 2 s, al máximo.
func DefaultIncomingSound() IncomingSoundSettings {
	return IncomingSoundSettings{Sound: "chime", EverySeconds: 2, Volume: 100, Platforms: []PlatformSound{}}
}

// Validate rechaza todo lo que no esté en las listas, sin corregirlo en silencio.
func (s IncomingSoundSettings) Validate() error {
	if !slices.Contains(IncomingSounds, s.Sound) {
		return fmt.Errorf("%w: el sonido %q no existe", ErrValidation, s.Sound)
	}
	if !slices.Contains(IncomingSoundEverySeconds, s.EverySeconds) {
		return fmt.Errorf("%w: el aviso se repite cada 2, 3, 5, 10 o 15 segundos", ErrValidation)
	}
	if !slices.Contains(IncomingSoundVolumes, s.Volume) {
		return fmt.Errorf("%w: el volumen va de 25 %% a 100 %%", ErrValidation)
	}
	// Una empresa tiene un puñado de plataformas; el tope deja fuera un cuerpo que convierta un PUT
	// en miles de updates dentro de una transacción.
	if len(s.Platforms) > MaxIncomingSoundPlatforms {
		return fmt.Errorf("%w: demasiadas plataformas", ErrValidation)
	}
	seen := map[int64]bool{}
	for _, p := range s.Platforms {
		if seen[p.PlatformID] {
			return fmt.Errorf("%w: la plataforma %d viene dos veces", ErrValidation, p.PlatformID)
		}
		seen[p.PlatformID] = true
		if p.Sound != nil && !slices.Contains(IncomingSounds, *p.Sound) {
			return fmt.Errorf("%w: el sonido %q no existe", ErrValidation, *p.Sound)
		}
	}
	return nil
}
