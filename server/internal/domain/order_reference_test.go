package domain

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

var shapeOfReference = regexp.MustCompile(`^[A-Z0-9]{6}[0-9]{6}[23456789ABCDEFGHJKMNPQRSTUVWXYZ]{6}$`)

func TestNewOrderReference(t *testing.T) {
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name, code, prefix string
		wantErr            bool
	}{
		{"código de 3 se completa con ceros a la derecha", "CEN", "CEN000261205", false},
		{"código de 6 va tal cual", "PLAZAN", "PLAZAN261205", false},
		{"código en minúsculas se normaliza", "cen", "CEN000261205", false},
		{"código de 2 se rechaza: la referencia saldría con otra forma", "AB", "", true},
		{"código de 7 se rechaza: la referencia pasaría de 18", "ABCDEFG", "", true},
		{"código con símbolos se rechaza", "CE-N", "", true},
		{"código vacío se rechaza", "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ref, err := NewOrderReference(c.code, day)
			if c.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("esperaba ErrValidation, obtuve %v (%q)", err, ref)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(ref) != 18 || !strings.HasPrefix(ref, c.prefix) || !shapeOfReference.MatchString(ref) {
				t.Fatalf("referencia %q: no tiene 18 caracteres, el prefijo %q o la forma", ref, c.prefix)
			}
		})
	}
}

// El sufijo no revela un orden: dos referencias del mismo día no comparten sufijo, y sobre muchas
// el alfabeto entero aparece (ningún carácter confundible).
func TestOrderReferenceSuffixIsRandomAndUnambiguous(t *testing.T) {
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	chars := map[rune]bool{}
	for range 2000 {
		ref, err := NewOrderReference("CEN", day)
		if err != nil {
			t.Fatal(err)
		}
		if seen[ref] {
			t.Fatalf("referencia repetida en 2000 intentos: %s (el sufijo no es al azar)", ref)
		}
		seen[ref] = true
		for _, r := range ref[12:] {
			chars[r] = true
		}
	}
	for _, bad := range "01OIL" {
		if chars[bad] {
			t.Fatalf("el sufijo usó %q, que se confunde al dictarlo", bad)
		}
	}
	if len(chars) != len(referenceAlphabet) {
		t.Fatalf("en 2000 sufijos solo aparecieron %d de %d símbolos: el reparto está sesgado", len(chars), len(referenceAlphabet))
	}
}

// El generador se inyecta: con bytes que caen fuera del múltiplo del alfabeto se descartan en vez
// de sesgar el módulo.
func TestOrderReferenceRejectsBiasedBytes(t *testing.T) {
	src := bytes.NewReader(append(bytes.Repeat([]byte{255}, 10), 0, 1, 2, 3, 4, 5))
	got, err := newSuffix(src)
	if err != nil {
		t.Fatal(err)
	}
	if got != referenceAlphabet[:6] {
		t.Fatalf("sufijo %q: los bytes por encima del múltiplo de %d no se descartaron", got, len(referenceAlphabet))
	}
}

func TestParseOrderReference(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"CEN000261205K7M3PX", "CEN000261205K7M3PX", true},
		{"cen000261205k7m3px", "CEN000261205K7M3PX", true},
		{"  CEN000261205K7M3PX \n", "CEN000261205K7M3PX", true},
		{"CEN000 261205 K7M3PX", "CEN000261205K7M3PX", true},
		{"CEN000261205K7M3P", "", false},   // 17
		{"CEN000261205K7M3PXX", "", false}, // 19
		{"CEN000261205K7M3PO", "", false},  // O no existe en el sufijo
		{"CEN000261205K7M3P1", "", false},  // 1 tampoco
		{"CEN00026A205K7M3PX", "", false},  // letra en la fecha
		{"CEN-00261205K7M3PX", "", false},  // símbolo en el código
		{"", "", false},
	}
	for _, c := range cases {
		got, err := ParseOrderReference(c.in)
		if c.ok != (err == nil) || got != c.want {
			t.Errorf("ParseOrderReference(%q) = %q, %v; esperaba %q ok=%v", c.in, got, err, c.want, c.ok)
		}
		if !c.ok && !errors.Is(err, ErrValidation) {
			t.Errorf("ParseOrderReference(%q): el rechazo debe ser ErrValidation, fue %v", c.in, err)
		}
	}
}

func TestParseReferenceSuffix(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"K7M3PX", "K7M3PX", true},
		{" k7m3px ", "K7M3PX", true},
		{"234567", "234567", true},
		{"K7M3P", "", false},
		{"K7M3PO", "", false},
		{"K7M3PXX", "", false},
	}
	for _, c := range cases {
		got, err := ParseReferenceSuffix(c.in)
		if c.ok != (err == nil) || got != c.want {
			t.Errorf("ParseReferenceSuffix(%q) = %q, %v; esperaba %q ok=%v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestValidBranchCode(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"CEN", "CEN", true},
		{"cen", "CEN", true},
		{" Plazan ", "PLAZAN", true},
		{"A1B2", "A1B2", true},
		{"AB", "", false},
		{"ABCDEFG", "", false},
		{"CE-N", "", false},
		{"CAFÉ", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, err := ValidBranchCode(c.in)
		if c.ok != (err == nil) || got != c.want {
			t.Errorf("ValidBranchCode(%q) = %q, %v; esperaba %q ok=%v", c.in, got, err, c.want, c.ok)
		}
		if !c.ok && !errors.Is(err, ErrValidation) {
			t.Errorf("ValidBranchCode(%q): el rechazo debe ser ErrValidation", c.in)
		}
	}
}

func TestOrderLabel(t *testing.T) {
	ref := "CEN000261205K7M3PX"
	cases := []struct {
		name      string
		reference *string
		number    int
		folio     string
		want      string
	}{
		{"con referencia y nombre", &ref, 0, "Persa", "Persa · CEN000261205K7M3PX"},
		{"con referencia sin nombre", &ref, 0, "", "CEN000261205K7M3PX"},
		{"la referencia gana aunque haya número", &ref, 12, "", "CEN000261205K7M3PX"},
		{"pedido anterior con nombre", nil, 12, "Persa", "Persa · #12"},
		{"pedido anterior sin nombre", nil, 12, "", "#12"},
		{"sin referencia ni número nunca dice #0", nil, 0, "Persa", "Persa"},
		{"nada", nil, 0, "", ""},
	}
	for _, c := range cases {
		if got := OrderLabel(c.reference, c.number, c.folio); got != c.want {
			t.Errorf("%s: OrderLabel = %q, esperaba %q", c.name, got, c.want)
		}
	}
}
