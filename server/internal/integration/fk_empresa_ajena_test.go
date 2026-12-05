//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// UN ID DE OTRA EMPRESA POR LA RUTA REST (#344). Las FK de una sola columna (products.category_id,
// modifier_options.group_id, …) las revisa Postgres saltándose RLS: un id de la empresa A pasaba la
// FK desde una sesión de B y la fila de B quedaba apuntando a un registro de A. El #335 lo cerró solo
// en el MCP. Lo que se espera por la pantalla: 422 REFERENCE_NOT_FOUND con el MISMO texto que un id
// que no existe en ninguna empresa (no revela que existe en otra), y ninguna fila escrita.
func TestRESTForeignCompanyIDsAreRejected(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	a := makeCompany(t, owner, "fk-344-a")
	b := makeCompany(t, owner, "fk-344-b")
	bAdmin := makeUserIn(t, owner, b, "admin-fk-344-b", "admin")
	q := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := owner.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	// Lo de A, que B intenta nombrar.
	aCat := q(`insert into categories (company_id, name) values ($1, 'Cat de A 344') returning id`, a)
	aGroup := q(`insert into modifier_groups (company_id, name) values ($1, 'Grupo de A 344') returning id`, a)
	aSup := q(`insert into suppliers (company_id, name) values ($1, 'Proveedor de A 344') returning id`, a)
	aExpCat := q(`insert into expense_categories (company_id, name, financial_group) values ($1, 'Gasto de A 344', 'operacional') returning id`, a)
	// Lo de B, para que el único id ajeno sea el que se prueba.
	bCat := q(`insert into categories (company_id, name) values ($1, 'Cat de B 344') returning id`, b)
	bProd := q(`insert into products (company_id, name, category_id, price) values ($1, 'Producto de B 344', $2, 10) returning id`, b, bCat)
	bExpCat := q(`insert into expense_categories (company_id, name, financial_group) values ($1, 'Gasto de B 344', 'operacional') returning id`, b)
	tok, err := jm.Issue(domain.User{ID: bAdmin, CompanyID: b, Name: "admin", Role: domain.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}

	const missing = int64(987654321) // no existe en ninguna empresa
	type tc struct {
		name, path string
		body       func(id int64) string
		id         int64
		// written cuenta en B las filas que la escritura habría dejado apuntando a id.
		written string
	}
	n := 0
	uniq := func() int { n++; return n }
	cases := []tc{
		{"extra en grupo ajeno", "", func(id int64) string {
			return fmt.Sprintf(`{"name":"Extra 344 %d","priceDelta":"1","maxPerLine":1}`, uniq())
		}, aGroup, `select count(*) from modifier_options where company_id = $1 and group_id = $2`},
		{"grupo ajeno ligado a un producto", "/api/v1/admin/products/" + itoa(int(bProd)) + "/groups", func(id int64) string {
			return fmt.Sprintf(`{"groupId":%d,"title":"Grupo 344"}`, id)
		}, aGroup, `select count(*) from product_modifier_groups where company_id = $1 and group_id = $2`},
		{"producto en categoría ajena", "/api/v1/admin/products", func(id int64) string {
			return fmt.Sprintf(`{"name":"Producto 344 %d","categoryId":%d,"price":"10"}`, uniq(), id)
		}, aCat, `select count(*) from products where company_id = $1 and category_id = $2`},
		{"gasto con proveedor ajeno", "/api/v1/expenses", func(id int64) string {
			return fmt.Sprintf(`{"categoryId":%d,"supplierId":%d,"amount":"10","status":"pendiente"}`, bExpCat, id)
		}, aSup, `select count(*) from expenses where company_id = $1 and supplier_id = $2`},
		{"gasto con categoría ajena", "/api/v1/expenses", func(id int64) string {
			return fmt.Sprintf(`{"categoryId":%d,"amount":"10","status":"pendiente"}`, id)
		}, aExpCat, `select count(*) from expenses where company_id = $1 and category_id = $2`},
	}

	inTheThreeCases(t, a, b, func(t *testing.T, st *store.Store, _ context.Context) {
		// La ruta pone la empresa del token (B) en la conexión que le toque del pool de st: el caso
		// «conexión reciclada» le da la misma que ya tuvo empresa y se soltó.
		r := mcpRouter(st, jm)
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				var bodies [2]string
				for i, id := range []int64{c.id, missing} {
					path := c.path
					if path == "" { // el extra cuelga del grupo en la ruta
						path = "/api/v1/admin/groups/" + itoa(int(id)) + "/options"
					}
					res := do(t, r, http.MethodPost, path, tok, []byte(c.body(id)), "application/json")
					var env struct {
						Error struct{ Code, Message string }
					}
					_ = json.Unmarshal(res.Body.Bytes(), &env)
					e := env.Error
					// 422 de la llave y no otro 4xx: una validación distinta (permiso, cuerpo) también
					// rechazaría, y el test pasaría sin probar la FK.
					if res.Code != http.StatusUnprocessableEntity || e.Code != "REFERENCE_NOT_FOUND" {
						t.Errorf("id %d: %d %s, quiere 422 REFERENCE_NOT_FOUND: %s", id, res.Code, e.Code, res.Body.String())
					}
					bodies[i] = itoa(res.Code) + " " + e.Code + " " + e.Message
					if strings.Contains(strings.ToLower(e.Message), "otra empresa") {
						t.Errorf("id %d: el mensaje revela que existe en otra empresa: %s", id, e.Message)
					}
				}
				if bodies[0] != bodies[1] {
					t.Errorf("el id de A responde distinto que uno inexistente (revela que existe):\n  A:          %s\n  inexistente: %s", bodies[0], bodies[1])
				}
				if got := q(c.written, b, c.id); got != 0 {
					t.Errorf("quedaron %d filas de B apuntando al registro de A", got)
				}
			})
		}
	})
}
