//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"
)

const companyScopedFKVersion = 135

// LA 0135 (FK compuestas por empresa, #344) CONTRA UN RESPALDO REAL CON DOS EMPRESAS.
//
// Lo que se cuida: que una sesión de una empresa ya no pueda apuntar a una fila de la otra (a la 0134
// sí podía: se ve en rojo antes de subir), que el ON DELETE SET NULL de la compuesta deje en paz a
// company_id, que el VALIDATE de la subida siguiente pase sobre los datos reales, y que el Down baje
// limpio y el Up vuelva a subir.
func TestMigration0135OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	exigeDosEmpresas(t, st)
	migrarAbajoHasta(t, st.Pool, companyScopedFKVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })
	up := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", companyScopedFKVersion); err != nil {
			t.Fatal(err)
		}
	}

	var a, b, aCat int64
	if err := st.Pool.QueryRow(ctx, `select min(id), max(id) from companies`).Scan(&a, &b); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `select min(id) from categories where company_id = $1`, a).Scan(&aCat); err != nil {
		t.Fatal(err)
	}
	app := restoredAppRoleStore(t)
	// crossInsert: una sesión de B da de alta un producto en una categoría de A, y se revierte.
	crossInsert := func() error {
		t.Helper()
		conn := conexionDeEmpresa(t, app, b)
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		_, err = tx.Exec(ctx, `insert into products (name, category_id, price) values ('Cruzado 0135', $1, 10)`, aCat)
		return err
	}

	if err := crossInsert(); err != nil {
		t.Fatalf("a la 0134 el cruce ya se frenaba (%v): el test no prueba la 0135", err)
	}
	up()

	t.Run("una sesión de B ya no apunta a una categoría de A", func(t *testing.T) {
		exigeViolacionDeRestriccion(t, crossInsert(), "un producto de B en una categoría de A")
	})

	t.Run("SET NULL de la compuesta deja company_id", func(t *testing.T) {
		tx, err := st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		var user, prod int64
		if err := tx.QueryRow(ctx, `insert into users (company_id, name, username, role_id)
			select $1, 'Confirma 0135', 'confirma-0135', id from roles where company_id = $1 order by id limit 1
			returning id`, b).Scan(&user); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `update products set composition_confirmed_by = $1
			where id = (select min(id) from products where company_id = $2) returning id`, user, b).Scan(&prod); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `delete from users where id = $1`, user); err != nil {
			t.Fatalf("borrar a quien confirmó: %v", err)
		}
		var company int64
		var confirmed *int64
		if err := tx.QueryRow(ctx, `select company_id, composition_confirmed_by from products where id = $1`, prod).
			Scan(&company, &confirmed); err != nil {
			t.Fatal(err)
		}
		if company != b || confirmed != nil {
			t.Fatalf("tras borrar al usuario: company_id=%d (quiere %d), composition_confirmed_by=%v (quiere null)", company, b, confirmed)
		}
	})

	t.Run("el VALIDATE de la subida siguiente pasa sobre el respaldo", func(t *testing.T) {
		tx, err := st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		rows, err := tx.Query(ctx, `select conrelid::regclass::text, conname from pg_constraint
			where contype = 'f' and not convalidated and conname like '%\_company\_fkey'`)
		if err != nil {
			t.Fatal(err)
		}
		var cons [][2]string
		for rows.Next() {
			var c [2]string
			if err := rows.Scan(&c[0], &c[1]); err != nil {
				t.Fatal(err)
			}
			cons = append(cons, c)
		}
		rows.Close()
		if len(cons) < 89 {
			t.Fatalf("solo %d FK compuestas sin validar; la 0135 agrega 89", len(cons))
		}
		for _, c := range cons {
			// El nombre viene del catálogo de Postgres, no de fuera.
			if _, err := tx.Exec(ctx, `alter table "`+c[0]+`" validate constraint "`+c[1]+`"`); err != nil {
				t.Fatalf("%s.%s: hay filas que apuntan a otra empresa: %v", c[0], c[1], err)
			}
		}
	})

	t.Run("el Down baja limpio y el Up vuelve a subir", func(t *testing.T) {
		if err := goose.DownContext(ctx, prepararGoose(t, st.Pool), "."); err != nil {
			t.Fatalf("Down: %v", err)
		}
		if err := crossInsert(); err != nil {
			t.Fatalf("tras el Down el cruce sigue frenado: el Down dejó FK compuestas (%v)", err)
		}
		up()
		exigeViolacionDeRestriccion(t, crossInsert(), "un producto de B en una categoría de A, tras bajar y subir")
	})
}
