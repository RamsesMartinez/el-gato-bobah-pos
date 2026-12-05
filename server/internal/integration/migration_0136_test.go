//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pressly/goose/v3"
)

const validateCompanyFKVersion = 136

// LA 0136 (VALIDATE de las FK por empresa y adiós a las de una columna, #344) CONTRA UN RESPALDO REAL
// CON DOS EMPRESAS. Lo que se cuida: que el VALIDATE pase sobre los datos reales y que, con una sola
// fila cruzada, la migración se niegue entera en vez de dejar la base a medias; que tras subir no
// quede ninguna FK de una columna entre tablas de empresa y el cruce siga frenado; y que el Down
// devuelva las de una columna.
func TestMigration0136OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	exigeDosEmpresas(t, st)
	migrarAbajoHasta(t, st.Pool, validateCompanyFKVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })
	up := func() error {
		return goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", validateCompanyFKVersion)
	}
	count := func(sql string) int {
		t.Helper()
		var n int
		if err := st.Pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const singles = `select count(*) from pg_constraint c join pg_attribute a on a.attrelid = c.conrelid and a.attnum = c.conkey[1]
		where c.contype = 'f' and c.connamespace = 'public'::regnamespace and array_length(c.conkey, 1) = 1
		  and a.attname <> 'company_id'
		  and exists (select 1 from pg_attribute where attrelid = c.conrelid and attname = 'company_id' and not attisdropped)
		  and exists (select 1 from pg_attribute where attrelid = c.confrelid and attname = 'company_id' and not attisdropped)`
	const notValidated = `select count(*) from pg_constraint where contype = 'f' and not convalidated and conname like '%\_company\_fkey'`

	var a, b, aCat int64
	if err := st.Pool.QueryRow(ctx, `select min(id), max(id) from companies`).Scan(&a, &b); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `select min(id) from categories where company_id = $1`, a).Scan(&aCat); err != nil {
		t.Fatal(err)
	}
	crossInsert := func() error {
		t.Helper()
		conn := conexionDeEmpresa(t, restoredAppRoleStore(t), b)
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		_, err = tx.Exec(ctx, `insert into products (name, category_id, price) values ('Cruzado 0136', $1, 10)`, aCat)
		return err
	}

	t.Run("con una fila cruzada se niega entera", func(t *testing.T) {
		// La fila que dejaba el defecto antes de la 0135: se planta saltando las FK (replica), como
		// estaría en una base que la escribió antes de subir.
		var prod int64
		if err := st.Pool.QueryRow(ctx, `select min(id) from products where company_id = $1`, b).Scan(&prod); err != nil {
			t.Fatal(err)
		}
		var orig int64
		if err := st.Pool.QueryRow(ctx, `select category_id from products where id = $1`, prod).Scan(&orig); err != nil {
			t.Fatal(err)
		}
		plant := func(cat int64) {
			t.Helper()
			tx, err := st.Pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `set local session_replication_role = replica`); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `update products set category_id = $1 where id = $2`, cat, prod); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
		plant(aCat)
		t.Cleanup(func() { plant(orig) })
		var pg *pgconn.PgError
		if err := up(); !errors.As(err, &pg) || pg.Code != "23503" || pg.ConstraintName != "products_category_id_company_fkey" {
			t.Fatalf("la 0136 con un producto de B en una categoría de A = %v; quiere que la frene el VALIDATE de products_category_id_company_fkey", err)
		}
		if v := versionDeEsquema(t, st); v != validateCompanyFKVersion-1 {
			t.Fatalf("la migración fallida dejó la base en la %d", v)
		}
		if n := count(singles); n != 89 {
			t.Fatalf("la migración fallida quitó FK de una columna: quedan %d de 89", n)
		}
	})

	if err := up(); err != nil {
		t.Fatalf("la 0136 no subió sobre el respaldo real: %v", err)
	}

	t.Run("no queda ninguna FK de una columna y todas las compuestas están validadas", func(t *testing.T) {
		if n := count(singles); n != 0 {
			t.Fatalf("quedan %d FK de una columna entre tablas de empresa", n)
		}
		if n := count(notValidated); n != 0 {
			t.Fatalf("quedan %d compuestas sin validar", n)
		}
		if n := count(`select count(*) from pg_constraint where contype = 'f' and convalidated and conname like '%\_company\_fkey'`); n < 89 {
			t.Fatalf("solo %d compuestas validadas; la 0135 agregó 89", n)
		}
	})

	// La 0135 agregó unique (id, company_id) en 7 padres que ya tenían su *_tenant_key (company_id, id).
	// Dos equivalentes y un pg_restore liga las FK al que no toca: el Down de la 0135 ya no podía
	// quitarlo y toda prueba de migración que baja de ahí tronaba.
	t.Run("ningún padre queda con dos unique equivalentes sobre (id, company_id)", func(t *testing.T) {
		const dup = `select count(*) from (
			select i.indrelid from pg_index i
			  join pg_attribute a1 on a1.attrelid = i.indrelid and a1.attname = 'id'
			  join pg_attribute a2 on a2.attrelid = i.indrelid and a2.attname = 'company_id'
			 where i.indisunique and i.indpred is null and i.indnatts = 2
			   -- products ya traía los dos antes de la 0135, y ninguna migración quita uno
			   and i.indrelid <> 'products'::regclass
			   and i.indkey::int2[] @> array[a1.attnum, a2.attnum]
			 group by i.indrelid having count(*) > 1) d`
		if n := count(dup); n != 0 {
			t.Fatalf("%d tablas con dos unique equivalentes sobre (id, company_id)", n)
		}
	})

	t.Run("el cruce sigue frenado", func(t *testing.T) {
		var pg *pgconn.PgError
		if err := crossInsert(); !errors.As(err, &pg) || pg.ConstraintName != "products_category_id_company_fkey" {
			t.Fatalf("un producto de B en una categoría de A = %v; quiere que lo frene la compuesta", err)
		}
	})

	t.Run("el Down devuelve las de una columna y el Up las vuelve a quitar", func(t *testing.T) {
		if err := goose.DownContext(ctx, prepararGoose(t, st.Pool), "."); err != nil {
			t.Fatalf("Down: %v", err)
		}
		if n := count(singles); n != 89 {
			t.Fatalf("tras el Down hay %d FK de una columna; la 0135 dejaba 89", n)
		}
		// NOT VALID como las dejó la 0135: validadas, volver a subir no revisaría nada.
		if n := count(notValidated); n != 89 {
			t.Fatalf("tras el Down hay %d compuestas sin validar; la 0135 dejaba 89", n)
		}
		// Y los siete uniques que el Down de la 0135 quita.
		if n := count(`select count(*) from pg_constraint where contype = 'u' and conname in (
			'expense_categories_id_company_key', 'payment_methods_id_company_key', 'platform_connections_id_company_key',
			'register_cash_movements_id_company_key', 'register_sessions_id_company_key', 'suppliers_id_company_key',
			'users_id_company_key')`); n != 7 {
			t.Fatalf("tras el Down hay %d de los 7 uniques de la 0135", n)
		}
		if err := up(); err != nil {
			t.Fatal(err)
		}
		if n := count(singles); n != 0 {
			t.Fatalf("tras volver a subir quedan %d FK de una columna", n)
		}
	})
}
