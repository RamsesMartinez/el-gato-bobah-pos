package domain

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// NINGÚN TEXTO DEL SERVIDOR VUELVE A NOMBRAR UN PEDIDO POR SU «#N» (spec 104). El número por turno le
// decía al cliente cuántos pedidos iban; ahora los pedidos se nombran con `OrderLabel`, el único que
// puede escribir «#N», y solo para los anteriores a la referencia. Un texto nuevo que arme
// «#» + número de pedido a mano truena aquí.
//
// Las plantillas de correo (`mailtpl`) no nombran pedidos hoy; si alguna llega a hacerlo, entra aquí.
func TestNoServerTextNamesAnOrderByItsNumber(t *testing.T) {
	armaNumero := regexp.MustCompile(`#%d|"#"\s*\+|'#'`)
	deUnPedido := regexp.MustCompile(`(?i)number`)
	var hallazgos []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "db" && strings.HasSuffix(filepath.Dir(path), "store") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
			strings.HasSuffix(path, "order_reference.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if armaNumero.MatchString(line) && deUnPedido.MatchString(line) {
				hallazgos = append(hallazgos, path+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hallazgos) > 0 {
		t.Fatalf("textos que nombran un pedido por su número en vez de domain.OrderLabel:\n%s", strings.Join(hallazgos, "\n"))
	}
}
