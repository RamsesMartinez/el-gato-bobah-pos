package domain

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Las alergias de un pedido de Uber (spec 114, research R7).

// MaxAllergy es el tope de la alergia de un renglón de plataforma; MaxLineAllergy, el de la del
// renglón del POS, que junta la del platillo con la de sus opciones. Los dos son los `check` de la
// 0147: el dominio rechaza el pedido antes de que el `check` tumbe el aceptar.
const (
	MaxAllergy     = 1000
	MaxLineAllergy = 4000
)

var alergenos = map[string]string{
	"DAIRY": "lácteos", "EGGS": "huevo", "FISH": "pescado", "SHELLFISH": "mariscos",
	"TREENUTS": "nueces", "PEANUTS": "cacahuate", "GLUTEN": "gluten", "SOY": "soya",
}

type alergiaCruda struct {
	Allergy *struct {
		AllergensToExclude []struct {
			Type         string `json:"type"`
			FreeformText string `json:"freeform_text"`
		} `json:"allergens_to_exclude"`
		AllergyInstructions string `json:"allergy_instructions"`
	} `json:"allergy"`
}

// leerAlergia escribe para cocina la alergia de un renglón. ok = false si viene algo que no se puede
// pasar completo: una forma desconocida, un «otro» sin texto, un alérgeno sin tipo o un texto que no
// cabe. Una alergia NO se recorta: el recorte puede cortar justo lo importante.
func leerAlergia(raw json.RawMessage) (string, bool) {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return "", true
	}
	var lista []alergiaCruda
	if strings.HasPrefix(t, "[") {
		if err := json.Unmarshal(raw, &lista); err != nil {
			return "", false
		}
	} else {
		var una alergiaCruda
		if err := json.Unmarshal(raw, &una); err != nil {
			return "", false
		}
		lista = []alergiaCruda{una}
	}
	var sin, notas []string
	for _, a := range lista {
		if a.Allergy == nil {
			continue
		}
		for _, al := range a.Allergy.AllergensToExclude {
			libre := limpio(al.FreeformText)
			switch {
			case al.Type == "OTHER" && libre == "":
				return "", false
			case al.Type == "OTHER":
				sin = append(sin, "«"+libre+"»")
			case alergenos[al.Type] != "":
				sin = append(sin, alergenos[al.Type])
			case strings.TrimSpace(al.Type) != "":
				// Un tipo que Uber agregue mañana se muestra tal cual: perderlo es peor que no traducirlo.
				sin = append(sin, limpio(al.Type))
			default:
				return "", false
			}
		}
		if n := limpio(a.Allergy.AllergyInstructions); n != "" {
			notas = append(notas, "«"+n+"»")
		}
	}
	var partes []string
	if len(sin) > 0 {
		partes = append(partes, "Sin: "+strings.Join(sin, ", "))
	}
	partes = append(partes, notas...)
	out := strings.Join(partes, " · ")
	if utf8.RuneCountInString(out) > MaxAllergy {
		return "", false
	}
	return out, true
}

// instruccionesDelPedido limpia las instrucciones de la orden completa. No se recortan: Uber exige
// rechazar lo que no se puede pasar completo.
func instruccionesDelPedido(s string) (string, bool) {
	s = limpio(s)
	return s, utf8.RuneCountInString(s) <= MaxAllergy
}

// limpio quita espacios y el NUL que Postgres no admite en un text.
func limpio(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\x00", "")) }

// LineAllergy es la alergia del renglón del POS: la del platillo y, nombradas, las de sus opciones a
// cualquier profundidad. Una sola línea dice todo lo que cocina tiene que cuidar de ese platillo.
func LineAllergy(own string, opts []PlatformLineOption) string {
	var partes []string
	if own != "" {
		partes = append(partes, own)
	}
	var bajar func([]PlatformLineOption)
	bajar = func(os []PlatformLineOption) {
		for _, o := range os {
			if o.Allergy != "" {
				partes = append(partes, o.Name+": "+o.Allergy)
			}
			bajar(o.Options)
		}
	}
	bajar(opts)
	return strings.Join(partes, " · ")
}

// allergiesFitTheLine dice si la alergia de cada platillo, junta con la de sus opciones, cabe en el
// renglón del POS.
func allergiesFitTheLine(renglones []RenglonDePlataforma) bool {
	for _, r := range renglones {
		if utf8.RuneCountInString(LineAllergy(r.Alergia, opcionesConAlergia(r.Opciones))) > MaxLineAllergy {
			return false
		}
	}
	return true
}

func opcionesConAlergia(rs []RenglonDePlataforma) []PlatformLineOption {
	out := make([]PlatformLineOption, 0, len(rs))
	for _, r := range rs {
		out = append(out, PlatformLineOption{Name: r.Nombre, Allergy: r.Alergia, Options: opcionesConAlergia(r.Opciones)})
	}
	return out
}
