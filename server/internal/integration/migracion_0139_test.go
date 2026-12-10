//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// storePricesVersion es la migración del precio por tienda (spec 107).
// PROVISIONAL: se mueve al siguiente número libre de develop al fusionar, y esta constante con ella.
const storePricesVersion = 139

// LA 0139 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV).
//
// Lo que se prueba es el relleno: un precio que la plataforma puso cuando la empresa tenía UNA tienda
// pasa a esa tienda; uno cuya pareja está en DOS tiendas no se copia a ninguna, porque la fila vieja
// no dice de cuál vino y copiarlo a las dos inventaría un precio con «lo pone la plataforma».
func TestMigrationStorePricesOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()

	start := versionDeEsquema(t, st)
	if start < storePricesVersion-1 {
		migrarArriba(t, st.Pool)
	}
	migrarAbajoHasta(t, st.Pool, storePricesVersion-1)
	t.Cleanup(func() {
		if versionDeEsquema(t, st) < start {
			migrarArriba(t, st.Pool)
		}
	})

	a := seedCompanyWithStores(t, st, "mig0139-a", 2)
	b := seedCompanyWithStores(t, st, "mig0139-b", 1)

	// Empresa A: «solo» emparejado en la primera tienda; «doble» en las dos; «manual» capturado a mano.
	solo := storePriceProduct(t, st, a.company, "Solo")
	doble := storePriceProduct(t, st, a.company, "Doble")
	manual := storePriceProduct(t, st, a.company, "Manual")
	storePriceLink(t, st, a.company, a.stores[0], "solo-ext", solo)
	storePriceLink(t, st, a.company, a.stores[0], "doble-ext-1", doble)
	storePriceLink(t, st, a.company, a.stores[1], "doble-ext-2", doble)
	platformPriceRow(t, st, a.company, solo, a.platform, "111.00", "platform")
	platformPriceRow(t, st, a.company, doble, a.platform, "122.00", "platform")
	platformPriceRow(t, st, a.company, manual, a.platform, "133.00", "manual")
	// Una opción emparejada en una sola tienda.
	opcion := storePriceOption(t, st, a.company, "Extra")
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_item_links (company_id, connection_id, external_id, kind, product_id, modifier_option_id, local_kind, confirmed_at, is_capture_price)
		values ($1, $2, 'extra-ext', 'opcion', null, $3, 'opcion_de_modificador', now(), true)`, a.company, a.stores[0], opcion); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into modifier_option_platform_prices (company_id, option_id, platform_id, price_delta, updated_by, source, synced_at)
		values ($1, $2, $3, 9.50, $4, 'platform', now())`, a.company, opcion, a.platform, a.user); err != nil {
		t.Fatal(err)
	}

	// Empresa B: una sola tienda.
	deB := storePriceProduct(t, st, b.company, "DeB")
	storePriceLink(t, st, b.company, b.stores[0], "deb-ext", deB)
	platformPriceRow(t, st, b.company, deB, b.platform, "144.00", "platform")

	migrarArriba(t, st.Pool)

	precioDeTienda := func(conn, product int64) (string, int64, bool) {
		var price string
		var company int64
		err := st.Pool.QueryRow(ctx, `select price::text, company_id from platform_store_product_prices
			where connection_id = $1 and product_id = $2`, conn, product).Scan(&price, &company)
		if err != nil {
			return "", 0, false
		}
		return price, company, true
	}

	t.Run("el precio de una sola tienda pasa a esa tienda, con su empresa", func(t *testing.T) {
		p, co, ok := precioDeTienda(a.stores[0], solo)
		if !ok || p != "111.00" || co != a.company {
			t.Fatalf("esperaba 111.00 de la empresa %d, obtuve %q de %d (ok=%v)", a.company, p, co, ok)
		}
		p, co, ok = precioDeTienda(b.stores[0], deB)
		if !ok || p != "144.00" || co != b.company {
			t.Fatalf("la otra empresa: esperaba 144.00 de %d, obtuve %q de %d (ok=%v)", b.company, p, co, ok)
		}
	})

	t.Run("con dos tiendas candidatas no se inventa de cuál vino", func(t *testing.T) {
		for _, s := range a.stores {
			if p, _, ok := precioDeTienda(s, doble); ok {
				t.Fatalf("la tienda %d recibió %s: la fila vieja no dice de qué tienda era", s, p)
			}
		}
	})

	t.Run("lo capturado a mano no se mueve a ninguna tienda", func(t *testing.T) {
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from platform_store_product_prices where product_id = $1`, manual).Scan(&n); err != nil || n != 0 {
			t.Fatalf("un precio manual no es de ninguna tienda: %d filas (%v)", n, err)
		}
	})

	t.Run("la opción también pasa a su tienda", func(t *testing.T) {
		var d string
		if err := st.Pool.QueryRow(ctx, `select price_delta::text from platform_store_option_prices
			where connection_id = $1 and modifier_option_id = $2`, a.stores[0], opcion).Scan(&d); err != nil || d != "9.50" {
			t.Fatalf("delta de la opción: %q (%v)", d, err)
		}
	})

	t.Run("la versión anterior sigue escribiendo y leyendo el precio por plataforma", func(t *testing.T) {
		// Las sentencias de la API anterior, tal cual: captura a mano, sincronía y lectura.
		if _, err := st.Pool.Exec(ctx, `
			insert into product_platform_prices (company_id, product_id, platform_id, price, updated_by)
			values ($1, $2, $3, 150, $4)
			on conflict (product_id, platform_id) do update set price = excluded.price, updated_by = excluded.updated_by`,
			a.company, manual, a.platform, a.user); err != nil {
			t.Fatalf("la captura de la versión anterior truena tras la 0139: %v", err)
		}
		if _, err := st.Pool.Exec(ctx, `
			insert into product_platform_prices (company_id, product_id, platform_id, price, updated_by, source, synced_at)
			values ($1, $2, $3, 160, $4, 'platform', now())
			on conflict (product_id, platform_id) do update set price = excluded.price, source = 'platform', synced_at = excluded.synced_at`,
			a.company, solo, a.platform, a.user); err != nil {
			t.Fatalf("la sincronía de la versión anterior truena tras la 0139: %v", err)
		}
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from product_platform_prices where platform_id = $1`, a.platform).Scan(&n); err != nil || n != 3 {
			t.Fatalf("la lectura por plataforma de la versión anterior: %d filas (%v)", n, err)
		}
	})

	t.Run("la sucursal de precios no truena", func(t *testing.T) {
		var got *int64
		if err := st.Pool.QueryRow(ctx, `select pricing_branch_id($1)`, a.company).Scan(&got); err != nil || got == nil {
			t.Fatalf("con una sucursal, esa: %v (%v)", got, err)
		}
		if err := st.Pool.QueryRow(ctx, `select pricing_branch_id(null)`).Scan(&got); err != nil || got != nil {
			t.Fatalf("sin empresa, null y sin error: %v (%v)", got, err)
		}
	})

	t.Run("el Down borra lo nuevo y deja la tabla por plataforma intacta", func(t *testing.T) {
		migrarAbajoHasta(t, st.Pool, storePricesVersion-1)
		var tablas int
		if err := st.Pool.QueryRow(ctx, `select count(*) from information_schema.tables
			where table_name in ('platform_store_product_prices', 'platform_store_option_prices')`).Scan(&tablas); err != nil || tablas != 0 {
			t.Fatalf("quedaron %d tablas nuevas (%v)", tablas, err)
		}
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from product_platform_prices where platform_id = $1`, a.platform).Scan(&n); err != nil || n != 3 {
			t.Fatalf("el Down tocó la tabla por plataforma: %d filas (%v)", n, err)
		}
		migrarArriba(t, st.Pool)
	})
}

type empresaConTiendas struct {
	company  int64
	platform int16
	user     int64
	stores   []int64
}

// sembrarEmpresaConTiendas crea, como owner, una empresa con su matriz, Uber Eats y n tiendas.
func seedCompanyWithStores(t *testing.T, st *store.Store, slug string, n int) empresaConTiendas {
	t.Helper()
	ctx := context.Background()
	e := empresaConTiendas{company: makeCompany(t, st, slug)}
	e.platform = plataformaUber(t, st, e.company)
	e.user = makeUserIn(t, st, e.company, slug+"-admin", "admin")
	for i := range n {
		var id int64
		if err := st.Pool.QueryRow(ctx, `
			insert into platform_connections (company_id, delivery_platform_id, external_store_id, label)
			values ($1, $2, $3, $4) returning id`, e.company, e.platform, slug+"-tienda-"+string(rune('a'+i)), "Tienda").Scan(&id); err != nil {
			t.Fatal(err)
		}
		e.stores = append(e.stores, id)
	}
	return e
}

func storePriceProduct(t *testing.T, st *store.Store, company int64, name string) int64 {
	t.Helper()
	ctx := context.Background()
	var cat, id int64
	if err := st.Pool.QueryRow(ctx, `insert into categories (company_id, name) values ($1, $2) returning id`, company, "cat-"+name).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `insert into products (company_id, name, category_id, price) values ($1, $2, $3, 80) returning id`,
		company, name, cat).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func storePriceOption(t *testing.T, st *store.Store, company int64, name string) int64 {
	t.Helper()
	ctx := context.Background()
	var g, id int64
	if err := st.Pool.QueryRow(ctx, `insert into modifier_groups (company_id, name) values ($1, $2) returning id`, company, "g-"+name).Scan(&g); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `insert into modifier_options (company_id, group_id, name, price_delta) values ($1, $2, $3, 5) returning id`,
		company, g, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func storePriceLink(t *testing.T, st *store.Store, company, conn int64, ext string, product int64) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), `
		insert into platform_item_links (company_id, connection_id, external_id, kind, product_id, local_kind, confirmed_at, is_capture_price)
		values ($1, $2, $3, 'platillo', $4, 'producto', now(), true)`, company, conn, ext, product); err != nil {
		t.Fatal(err)
	}
}

func platformPriceRow(t *testing.T, st *store.Store, company, product int64, platform int16, price, source string) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), `
		insert into product_platform_prices (company_id, product_id, platform_id, price, updated_by, source, synced_at)
		select $1, $2, $3, $4::numeric, u.id, $5, case when $5 = 'platform' then now() end
		  from users u where u.company_id = $1 limit 1`, company, product, platform, price, source); err != nil {
		t.Fatal(err)
	}
}
