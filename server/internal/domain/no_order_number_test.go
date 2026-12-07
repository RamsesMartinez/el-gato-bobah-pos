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
// puede escribir «#N», y solo para los anteriores a la referencia.
//
// La guardia no mira cómo se llama la variable: un `fmt.Sprintf("#%d", seq)` o un `'#' || daily_number`
// en una consulta truenan igual que uno con `number`. Todo «#» que se arma con un valor está prohibido
// salvo los de `hashExceptions`, cada uno con su porqué.

// hashBuilders son las formas de armar «#» + valor en Go, en una plantilla de correo y en SQL.
//
// shortcut: mira una línea a la vez; no ve un «#» que llega por argumento (`Sprintf("%s%d", "#", n)`)
// ni uno pegado al final (`n + "#"`), y una línea con una excepción pasa completa. Si aparece una de
// esas formas, ampliar la regex de su extensión.
var hashBuilders = map[string]*regexp.Regexp{
	".go":   regexp.MustCompile(`#%[0-9]*[dvsq]|"[^"\n]*#"\s*\+|'#'|Sprint\w*\("#"`),
	".tmpl": regexp.MustCompile(`#\s*\{\{`),
	".sql":  regexp.MustCompile(`'[^'\n]*#[^'\n]*'`),
}

// hashExceptions son los «#» legítimos: no son un pedido. `file` es la ruta desde server/ y `line`
// un pedazo de la línea; una excepción que ya no encuentra su línea truena, para que la lista no
// guarde permisos de código que ya no existe.
var hashExceptions = []struct{ file, line, why string }{
	{"internal/domain/order_reference.go", `id = "#" + strconv.Itoa(number)`,
		"OrderLabel: el único lugar que nombra por su número a un pedido anterior a la referencia"},
	{"internal/domain/server_alert.go", `fmt.Sprintf("#%d", id)`,
		"el id del usuario en el aviso de error a quien programa; no lo ve ningún cliente"},
	{"internal/domain/server_alert.go", `fmt.Sprintf("#%d %s", id, name)`,
		"el id y el nombre del usuario en el aviso de error a quien programa"},
	{"internal/httpapi/mcp.go", `fmt.Sprintf("%s (#%d)", s.principal.TokenName, s.principal.TokenID)`,
		"el id del token MCP en la bitácora, para distinguir dos tokens con el mismo nombre"},
}

// orderNumberFindings da las líneas de `src` (el archivo `rel`) que arman «#» + valor y no son una
// excepción, y marca en `used` las excepciones que sí encontraron su línea.
func orderNumberFindings(rel, src string, used map[int]bool) []string {
	re := hashBuilders[filepath.Ext(rel)]
	if re == nil {
		return nil
	}
	var out []string
lines:
	for i, line := range strings.Split(src, "\n") {
		if !re.MatchString(line) {
			continue
		}
		for j, e := range hashExceptions {
			if e.file == filepath.ToSlash(rel) && strings.Contains(line, e.line) {
				used[j] = true
				continue lines
			}
		}
		out = append(out, rel+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
	}
	return out
}

func TestNoServerTextNamesAnOrderByItsNumber(t *testing.T) {
	root := filepath.Join("..", "..")
	used := map[int]bool{}
	var findings []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// El código generado repite las consultas (ya se revisan en queries/) y las migraciones son
			// esquema, no texto que alguien lea.
			if rel == "internal/store/db" || rel == "migrations" || (rel != "." && strings.HasPrefix(d.Name(), ".")) || d.Name() == "tmp" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(rel, "_test.go") || (filepath.Ext(rel) == ".sql" && !strings.HasPrefix(rel, "queries/")) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		findings = append(findings, orderNumberFindings(rel, string(b), used)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) > 0 {
		t.Fatalf("textos que arman «#» + un valor; si es un pedido va domain.OrderLabel, si no, agrégalo a hashExceptions con su porqué:\n%s",
			strings.Join(findings, "\n"))
	}
	for j, e := range hashExceptions {
		if !used[j] {
			t.Errorf("la excepción de %s ya no encuentra su línea (%s): bórrala", e.file, e.line)
		}
	}
}

// La guardia truena con un «#» de pedido aunque la variable no se llame `number`, en Go, en SQL y en
// una plantilla; y no con los de la lista de excepciones.
func TestOrderNumberGuardCatchesRenamedVariables(t *testing.T) {
	for _, c := range []struct {
		file, line string
		caught     bool
	}{
		{"internal/app/x.go", `label := fmt.Sprintf("Pedido #%d", o.Seq)`, true},
		{"internal/app/x.go", `msg := "Orden #" + strconv.Itoa(folio)`, true},
		{"internal/app/x.go", `b.WriteRune('#'); b.WriteString(strconv.Itoa(n))`, true},
		{"internal/app/x.go", `s := fmt.Sprint("#", turno)`, true},
		{"internal/app/x.go", `s := fmt.Sprintf("#%v", ord.DailyNumber)`, true},
		{"queries/x.sql", `select '#' || o.daily_number as label from orders o`, true},
		{"queries/x.sql", `select format('Pedido #%s', o.seq) from orders o`, true},
		{"queries/x.sql", `select concat('#', o.n) from orders o`, true},
		{"internal/mailtpl/templates/x.html.tmpl", `<td>Pedido #{{ .Seq }}</td>`, true},
		{"internal/app/x.go", `label := domain.OrderLabel(o.Reference, o.Number)`, false},
		{"queries/x.sql", `select o.reference from orders o where o.id = $1`, false},
		{"internal/mailtpl/templates/x.html.tmpl", `#outlook a { padding:0; }`, false},
		{"internal/domain/server_alert.go", `		return fmt.Sprintf("#%d", id)`, false},
		{"internal/httpapi/mcp.go", `"token": fmt.Sprintf("%s (#%d)", s.principal.TokenName, s.principal.TokenID), "tool": tool})`, false},
	} {
		got := len(orderNumberFindings(c.file, c.line, map[int]bool{})) > 0
		if got != c.caught {
			t.Errorf("%s: %q → atrapado %v, quería %v", c.file, c.line, got, c.caught)
		}
	}
	// Una excepción vale solo en su archivo: la misma línea en otro truena.
	if len(orderNumberFindings("internal/app/x.go", `return fmt.Sprintf("#%d", id)`, map[int]bool{})) == 0 {
		t.Error("una excepción de server_alert.go dejó pasar la misma línea en otro archivo")
	}
}
