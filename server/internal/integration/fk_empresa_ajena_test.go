//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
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
//
// Aquí van solo las rutas donde la barrera es la FK compuesta; las que buscan la referencia antes de
// escribir van en TestRESTForeignIDsRejectedBeforeTheFK.
func TestRESTForeignCompanyIDsAreRejected(t *testing.T) {
	t.Parallel()
	foreignIDRoutes(t, true)
}

// LAS RUTAS QUE BUSCAN LA REFERENCIA ANTES DE ESCRIBIR (#344): bajo RLS el id de otra empresa no
// aparece y responden su «no existe» de siempre (404 o 400), que tiene que ser idéntico al de un id
// inexistente y no dejar ninguna fila escrita.
func TestRESTForeignIDsRejectedBeforeTheFK(t *testing.T) {
	t.Parallel()
	foreignIDRoutes(t, false)
}

// foreignIDRoutes corre los casos cuya barrera es la FK (byFK) o los que rechazan antes de llegar a ella.
func foreignIDRoutes(t *testing.T, byFK bool) {
	t.Helper()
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
	aProd := q(`insert into products (company_id, name, category_id, price) values ($1, 'Producto de A 344', $2, 10) returning id`, a, aCat)
	aIng := q(`insert into ingredients (company_id, name, base_unit_id) select $1, 'Insumo de A 344', id from units where code = 'pieza' returning id`, a)
	aBranch := q(`select id from branches where company_id = $1 order by id limit 1`, a)
	// Un método sin cajón: uno de efectivo pediría caja abierta y rechazaría antes de mirar el id.
	aMethod := q(`select id::bigint from payment_methods where company_id = $1 and not affects_cash_drawer and delivery_platform_id is null order by id limit 1`, a)
	aPlatform := q(`select id::bigint from delivery_platforms where company_id = $1 order by id limit 1`, a)
	bPlatform := q(`select id::bigint from delivery_platforms where company_id = $1 order by id limit 1`, b)
	bGroup := q(`insert into modifier_groups (company_id, name) values ($1, 'Grupo de B 344') returning id`, b)
	bConcept := q(`insert into cash_concepts (company_id, name) values ($1, 'Concepto de B 344') returning id`, b)
	pieza := q(`select id::bigint from units where code = 'pieza'`)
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
		method  string // vacío = POST
		// missing reemplaza al id inexistente cuando la columna es smallint y 987654321 no cabe.
		missing int64
		// want es «estado CÓDIGO»; vacío = 422 REFERENCE_NOT_FOUND, el de la llave foránea. Las rutas
		// que buscan la referencia antes de escribir (bajo RLS, así que la ajena no aparece) responden
		// su «no existe» de siempre; lo que se exige es que sea igual al de un id inexistente.
		want string
		// pathOf arma la ruta cuando el id va en ella y no en el cuerpo.
		pathOf func(id int64) string
	}
	n := 0
	uniq := func() int { n++; return n }
	cases := []tc{
		{name: "extra en grupo ajeno", body: func(id int64) string {
			return fmt.Sprintf(`{"name":"Extra 344 %d","priceDelta":"1","maxPerLine":1}`, uniq())
		}, id: aGroup, written: `select count(*) from modifier_options where company_id = $1 and group_id = $2`},
		{name: "grupo ajeno ligado a un producto", path: "/api/v1/admin/products/" + itoa(int(bProd)) + "/groups", body: func(id int64) string {
			return fmt.Sprintf(`{"groupId":%d,"title":"Grupo 344"}`, id)
		}, id: aGroup, written: `select count(*) from product_modifier_groups where company_id = $1 and group_id = $2`},
		{name: "producto en categoría ajena", path: "/api/v1/admin/products", body: func(id int64) string {
			return fmt.Sprintf(`{"name":"Producto 344 %d","categoryId":%d,"price":"10"}`, uniq(), id)
		}, id: aCat, written: `select count(*) from products where company_id = $1 and category_id = $2`},
		{name: "gasto con proveedor ajeno", path: "/api/v1/expenses", body: func(id int64) string {
			return fmt.Sprintf(`{"categoryId":%d,"supplierId":%d,"amount":"10","status":"pendiente"}`, bExpCat, id)
		}, id: aSup, written: `select count(*) from expenses where company_id = $1 and supplier_id = $2`},
		{name: "gasto con categoría ajena", path: "/api/v1/expenses", body: func(id int64) string {
			return fmt.Sprintf(`{"categoryId":%d,"amount":"10","status":"pendiente"}`, id)
		}, id: aExpCat, written: `select count(*) from expenses where company_id = $1 and category_id = $2`},
		{name: "producto movido a categoría ajena", path: "/api/v1/admin/products/" + itoa(int(bProd)), method: http.MethodPatch, body: func(id int64) string {
			return fmt.Sprintf(`{"name":"Producto de B 344","price":"10","active":true,"categoryId":%d}`, id)
		}, id: aCat, written: `select count(*) from products where company_id = $1 and category_id = $2`, want: "404 NOT_FOUND"},
		{name: "subcategoría de una categoría ajena", path: "/api/v1/admin/categories", body: func(id int64) string {
			return fmt.Sprintf(`{"name":"Sub 344 %d","parentId":%d}`, uniq(), id)
		}, id: aCat, written: `select count(*) from categories where company_id = $1 and parent_id = $2`, want: "404 NOT_FOUND"},
		{name: "receta con insumo ajeno", path: "/api/v1/admin/products/" + itoa(int(bProd)) + "/composition", method: http.MethodPut, body: func(id int64) string {
			return fmt.Sprintf(`{"mode":"items","items":[{"ingredientId":%d,"quantity":"1","unitId":%d}]}`, id, pieza)
		}, id: aIng, written: `select count(*) from recipe_items where company_id = $1 and ingredient_id = $2`, want: "400 VALIDATION"},
		{name: "precio de plataforma de un producto ajeno", path: "/api/v1/platform-prices/product", method: http.MethodPut, body: func(id int64) string {
			return fmt.Sprintf(`{"productId":%d,"platformId":%d,"price":"12"}`, id, bPlatform)
		}, id: aProd, written: `select count(*) from product_platform_prices where company_id = $1 and product_id = $2`, want: "404 NOT_FOUND"},
		{name: "precio en una plataforma ajena", path: "/api/v1/platform-prices/product", method: http.MethodPut, missing: 32000, body: func(id int64) string {
			return fmt.Sprintf(`{"productId":%d,"platformId":%d,"price":"12"}`, bProd, id)
		}, id: aPlatform, written: `select count(*) from product_platform_prices where company_id = $1 and platform_id = $2`, want: "404 NOT_FOUND"},
		{name: "gasto pagado con método ajeno", path: "/api/v1/expenses", missing: 32000, body: func(id int64) string {
			return fmt.Sprintf(`{"categoryId":%d,"amount":"10","status":"pagada","payments":[{"methodId":%d,"amount":"10"}]}`, bExpCat, id)
		}, id: aMethod, written: `select count(*) from expense_payments where company_id = $1 and payment_method_id = $2`, want: "400 VALIDATION"},
		{name: "renglón de compra con insumo ajeno", path: "/api/v1/expenses", body: func(id int64) string {
			return fmt.Sprintf(`{"categoryId":%d,"amount":"10","status":"pendiente","items":[{"itemType":"ingrediente","ingredientId":%d,"description":"Insumo 344","quantity":"1","unitId":%d,"amount":"10"}]}`, bExpCat, id, pieza)
		}, id: aIng, written: `select count(*) from expense_items where company_id = $1 and ingredient_id = $2`, want: "404 NOT_FOUND"},
		{name: "terminal en sucursal ajena", path: "/api/v1/card-terminals", body: func(id int64) string {
			return fmt.Sprintf(`{"branchId":%d,"name":"Terminal 344 %d"}`, id, uniq())
		}, id: aBranch, written: `select count(*) from card_terminals where company_id = $1 and branch_id = $2`},
		{name: "movimiento de almacén de un insumo ajeno", path: "/api/v1/stock/movements", body: func(id int64) string {
			return fmt.Sprintf(`{"itemType":"ingrediente","ingredientId":%d,"movementType":"ajuste","quantity":"1","reason":"prueba 344"}`, id)
		}, id: aIng, written: `select count(*) from stock_movements where company_id = $1 and ingredient_id = $2`},
		{name: "movimiento de almacén de un producto ajeno", path: "/api/v1/stock/movements", body: func(id int64) string {
			return fmt.Sprintf(`{"itemType":"producto","productId":%d,"movementType":"ajuste","quantity":"1","reason":"prueba 344"}`, id)
		}, id: aProd, written: `select count(*) from stock_movements where company_id = $1 and product_id = $2`},
		{name: "grupo propio ligado a un producto ajeno", pathOf: func(id int64) string {
			return "/api/v1/admin/products/" + itoa(int(id)) + "/groups"
		}, body: func(int64) string {
			return fmt.Sprintf(`{"groupId":%d,"title":"Grupo 344"}`, bGroup)
		}, id: aProd, written: `select count(*) from product_modifier_groups where company_id = $1 and product_id = $2`},
		{name: "concepto de caja con categoría ajena", path: "/api/v1/cash-concepts/" + itoa(int(bConcept)), method: http.MethodPatch, body: func(id int64) string {
			return fmt.Sprintf(`{"name":"Concepto de B 344","categoryId":%d}`, id)
		}, id: aExpCat, written: `select count(*) from cash_concepts where company_id = $1 and expense_category_id = $2`},
		{name: "concepto de caja con proveedor ajeno", path: "/api/v1/cash-concepts/" + itoa(int(bConcept)), method: http.MethodPatch, body: func(id int64) string {
			return fmt.Sprintf(`{"name":"Concepto de B 344","supplierId":%d}`, id)
		}, id: aSup, written: `select count(*) from cash_concepts where company_id = $1 and supplier_id = $2`},
	}

	selected := cases[:0]
	for _, c := range cases {
		if (c.want == "") == byFK {
			selected = append(selected, c)
		}
	}
	if byFK && len(selected) < 10 {
		t.Fatalf("solo %d rutas cuya barrera es la FK; el #344 pide al menos 10", len(selected))
	}
	cases = selected

	inTheThreeCases(t, a, b, func(t *testing.T, st *store.Store, _ context.Context) {
		// La ruta pone la empresa del token (B) en la conexión que le toque del pool de st: el caso
		// «conexión reciclada» le da la misma que ya tuvo empresa y se soltó.
		r := mcpRouter(st, jm)
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				var bodies [2]string
				absent, method := missing, c.method
				if c.missing != 0 {
					absent = c.missing
				}
				if method == "" {
					method = http.MethodPost
				}
				for i, id := range []int64{c.id, absent} {
					path := c.path
					if c.pathOf != nil {
						path = c.pathOf(id)
					} else if path == "" { // el extra cuelga del grupo en la ruta
						path = "/api/v1/admin/groups/" + itoa(int(id)) + "/options"
					}
					res := do(t, r, method, path, tok, []byte(c.body(id)), "application/json")
					var env struct {
						Error struct{ Code, Message string }
					}
					_ = json.Unmarshal(res.Body.Bytes(), &env)
					e := env.Error
					// El código exacto y no cualquier 4xx: una validación distinta (permiso, cuerpo) también
					// rechazaría, y el test pasaría sin llegar a la referencia.
					want := c.want
					if want == "" {
						want = "422 REFERENCE_NOT_FOUND"
					}
					if got := itoa(res.Code) + " " + e.Code; got != want {
						t.Errorf("id %d: %s, quiere %s: %s", id, got, want, res.Body.String())
					}
					// El mensaje puede repetir el id que se pidió («el insumo 7 no existe»): eso no
					// revela nada; se compara sin él.
					bodies[i] = itoa(res.Code) + " " + e.Code + " " + regexp.MustCompile(`\b`+itoa(int(id))+`\b`).ReplaceAllString(e.Message, "{id}")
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
