package domain

import (
	"errors"
	"testing"
)

// Los límites del aviso (spec 112, FR-003/FR-004/FR-010): un valor fuera de la lista se rechaza; nunca
// cae a un default ni deja el aviso mudo.
func TestIncomingSoundSettingsValidate(t *testing.T) {
	ok := IncomingSoundSettings{Sound: "chime", EverySeconds: 2, Volume: 100}
	cases := []struct {
		name string
		edit func(s *IncomingSoundSettings)
		bad  bool
	}{
		{"los valores de hoy", func(*IncomingSoundSettings) {}, false},
		{"otro sonido, cada 15 s, al 25 %", func(s *IncomingSoundSettings) { s.Sound, s.EverySeconds, s.Volume = "siren", 15, 25 }, false},
		{"plataforma igual que el base", func(s *IncomingSoundSettings) { s.Platforms = []PlatformSound{{PlatformID: 1}} }, false},
		{"plataforma con sonido propio", func(s *IncomingSoundSettings) { s.Platforms = []PlatformSound{{PlatformID: 1, Sound: new("bell")}} }, false},
		{"sonido base desconocido", func(s *IncomingSoundSettings) { s.Sound = "uber" }, true},
		{"sonido base vacío", func(s *IncomingSoundSettings) { s.Sound = "" }, true},
		{"sonido de plataforma desconocido", func(s *IncomingSoundSettings) { s.Platforms = []PlatformSound{{PlatformID: 1, Sound: new("x")}} }, true},
		{"volumen cero: el aviso quedaría mudo", func(s *IncomingSoundSettings) { s.Volume = 0 }, true},
		{"volumen fuera de la lista", func(s *IncomingSoundSettings) { s.Volume = 60 }, true},
		{"volumen arriba del máximo", func(s *IncomingSoundSettings) { s.Volume = 150 }, true},
		{"cada 1 s: los sonidos se encimarían", func(s *IncomingSoundSettings) { s.EverySeconds = 1 }, true},
		{"cada 30 s: un pedido pasaría inadvertido", func(s *IncomingSoundSettings) { s.EverySeconds = 30 }, true},
		{"más plataformas que el tope", func(s *IncomingSoundSettings) {
			for i := range MaxIncomingSoundPlatforms + 1 {
				s.Platforms = append(s.Platforms, PlatformSound{PlatformID: int64(i + 1)})
			}
		}, true},
		{"la misma plataforma dos veces", func(s *IncomingSoundSettings) {
			s.Platforms = []PlatformSound{{PlatformID: 1}, {PlatformID: 1, Sound: new("bell")}}
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := ok
			c.edit(&s)
			err := s.Validate()
			if c.bad && !errors.Is(err, ErrValidation) {
				t.Fatalf("se aceptó %+v; tenía que rechazarse con ErrValidation, dio %v", s, err)
			}
			if !c.bad && err != nil {
				t.Fatalf("se rechazó un ajuste válido %+v: %v", s, err)
			}
		})
	}
}

// Sin configurar suena lo de hoy (FR-005): el timbre, cada 2 s, al máximo.
func TestDefaultIncomingSoundIsTodaysChime(t *testing.T) {
	d := DefaultIncomingSound()
	if d.Sound != "chime" || d.EverySeconds != 2 || d.Volume != 100 {
		t.Fatalf("el ajuste por omisión cambió el aviso de hoy: %+v", d)
	}
	if d.Platforms == nil {
		t.Fatal("Platforms nil sale como null en el JSON y la pantalla hace .map()")
	}
}
