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
	var crudos []map[string]json.RawMessage
	if strings.HasPrefix(t, "[") {
		if err := json.Unmarshal(raw, &crudos); err != nil {
			return "", false
		}
	} else {
		var uno map[string]json.RawMessage
		if err := json.Unmarshal(raw, &uno); err != nil {
			return "", false
		}
		crudos = []map[string]json.RawMessage{uno}
	}
	// Una forma que no se reconoce NO se lee como «sin alergia»: un objeto con llaves pero sin
	// `allergy`, o un `allergy` con llaves pero sin las dos conocidas, se rechaza (el fallo seguro).
	lista := make([]alergiaCruda, 0, len(crudos))
	for _, c := range crudos {
		a, hay := c["allergy"]
		if !hay {
			if len(c) > 0 {
				return "", false
			}
			continue
		}
		var campos map[string]json.RawMessage
		if err := json.Unmarshal(a, &campos); err != nil {
			return "", false
		}
		_, conAlergenos := campos["allergens_to_exclude"]
		_, conTexto := campos["allergy_instructions"]
		if len(campos) > 0 && !conAlergenos && !conTexto {
			return "", false
		}
		var una alergiaCruda
		if err := json.Unmarshal(json.RawMessage(`{"allergy":`+string(a)+`}`), &una); err != nil {
			return "", false
		}
		lista = append(lista, una)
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
