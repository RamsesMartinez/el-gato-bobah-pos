package domain

import (
	"crypto/rand"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// referenceAlphabet son los símbolos del sufijo: sin 0/O ni 1/I/L, que se confunden al dictar la
// referencia por teléfono o al leerla de un ticket térmico.
const referenceAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// ReferenceRandom es de donde salen los 6 al azar: crypto/rand. Es variable solo para que una prueba
// de integración fuerce dos sufijos iguales y vea el reintento; nada más la cambia.
var ReferenceRandom io.Reader = rand.Reader

// La referencia es código de sucursal (6) + fecha AAMMDD + 6 al azar: identifica sucursal y día sin
// revelar cuántos pedidos van, que era lo que hacía el «#N» por turno (spec 104).
var (
	referenceShape  = regexp.MustCompile(`^[A-Z0-9]{6}[0-9]{6}[` + referenceAlphabet + `]{6}$`)
	suffixShape     = regexp.MustCompile(`^[` + referenceAlphabet + `]{6}$`)
	branchCodeShape = regexp.MustCompile(`^[A-Z0-9]{3,6}$`)
)

// ValidBranchCode normaliza el código de una sucursal (mayúsculas, sin espacios alrededor) y lo
// rechaza si no es alfanumérico de 3 a 6.
func ValidBranchCode(code string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(code))
	if !branchCodeShape.MatchString(c) {
		return "", fmt.Errorf("%w: el código de sucursal lleva de 3 a 6 letras o números, sin acentos ni símbolos", ErrValidation)
	}
	return c, nil
}

// NewOrderReference arma la referencia de un pedido con el código de su sucursal y su fecha de
// negocio. El sufijo sale de crypto/rand: un generador predecible dejaría adivinar referencias.
func NewOrderReference(branchCode string, businessDate time.Time) (string, error) {
	code, err := ValidBranchCode(branchCode)
	if err != nil {
		return "", err
	}
	suffix, err := newSuffix(ReferenceRandom)
	if err != nil {
		return "", err
	}
	return code + strings.Repeat("0", 6-len(code)) + businessDate.Format("060102") + suffix, nil
}

// newSuffix descarta los bytes de 248 en adelante: 256 no es múltiplo de 31, y sin descartar los
// primeros símbolos saldrían más seguido.
func newSuffix(r io.Reader) (string, error) {
	const limit = 256 - 256%len(referenceAlphabet)
	out := make([]byte, 0, 6)
	buf := make([]byte, 16)
	for len(out) < 6 {
		n, err := io.ReadFull(r, buf[:6-len(out)])
		if err != nil && n == 0 {
			return "", fmt.Errorf("generar la referencia: %w", err)
		}
		for _, b := range buf[:n] {
			if int(b) < limit {
				out = append(out, referenceAlphabet[int(b)%len(referenceAlphabet)])
			}
		}
	}
	return string(out), nil
}

// compact quita todos los espacios y pasa a mayúsculas: así se acepta una referencia dictada o
// pegada con espacios en medio.
func compact(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// ParseOrderReference normaliza lo que alguien escribió para buscar una referencia y la rechaza si
// no tiene la forma. Los caracteres confundibles no se corrigen: una «O» en el sufijo no existe.
func ParseOrderReference(s string) (string, error) {
	r := compact(s)
	if !referenceShape.MatchString(r) {
		return "", fmt.Errorf("%w: la referencia del pedido lleva 18 letras y números", ErrValidation)
	}
	return r, nil
}

// ParseReferenceSuffix normaliza los 6 caracteres del final, que son lo que muestra el tablero.
func ParseReferenceSuffix(s string) (string, error) {
	r := compact(s)
	if !suffixShape.MatchString(r) {
		return "", fmt.Errorf("%w: el final de la referencia lleva 6 letras y números", ErrValidation)
	}
	return r, nil
}

// OrderLabel es el único lugar del servidor que nombra un pedido para una persona: el nombre y la
// referencia, o el «#N» de un pedido anterior a la referencia. Nunca «#0»: los pedidos nuevos no
// tienen número.
func OrderLabel(reference *string, number int, folioName string) string {
	id := ""
	switch {
	case reference != nil && *reference != "":
		id = *reference
	case number > 0:
		id = "#" + strconv.Itoa(number)
	}
	switch {
	case folioName == "":
		return id
	case id == "":
		return folioName
	default:
		return folioName + " · " + id
	}
}
