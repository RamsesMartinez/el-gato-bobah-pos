//go:build integration

package integration

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

const orderReferenceVersion = 137
const orderReferenceIndexVersion = 138

// LA 0137 Y LA 0138 (referencia del pedido, spec 104) CONTRA UN RESPALDO REAL CON DOS EMPRESAS Y UNA
// SEGUNDA SUCURSAL. Lo que ninguna otra prueba ve: que los códigos de sucursal se derivan del nombre
// sin chocar dentro de la empresa, que la API anterior sigue numerando mientras la nueva guarda 0, que
// la referencia es única por empresa y no entre empresas, y que el Down deja a la API anterior
// numerando sin chocar.
func TestMigration0137OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	exigeDosEmpresas(t, st)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, orderReferenceVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	var companyA, companyB int64
	if err := st.Pool.QueryRow(ctx, `select min(id), max(id) from companies`).Scan(&companyA, &companyB); err != nil {
		t.Fatal(err)
	}
	// Una segunda sucursal en la empresa B cuyo nombre deriva al mismo código que su matriz, y con
	// acento: el relleno tiene que esquivar el choque y quitar el acento sin borrar la letra.
	var hqName string
	if err := st.Pool.QueryRow(ctx, `select name from branches where company_id = $1 and is_headquarters`, companyB).Scan(&hqName); err != nil {
		t.Fatal(err)
	}
	var segunda, cafeteria int64
	if err := st.Pool.QueryRow(ctx, `insert into branches (company_id, code, name) values ($1, 'X2', $2) returning id`,
		companyB, hqName).Scan(&segunda); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `insert into branches (company_id, code, name) values ($1, 'X3', 'Cafetería Ñu') returning id`,
		companyB).Scan(&cafeteria); err != nil {
		t.Fatal(err)
	}
	// Un turno con pedidos numerados por la versión anterior.
	var session, maxAntes int64
	if err := st.Pool.QueryRow(ctx, `
		select register_session_id, max(daily_number) from orders
		where company_id = $1 and register_session_id is not null
		group by register_session_id order by count(*) desc limit 1`, companyB).Scan(&session, &maxAntes); err != nil {
		t.Fatal(err)
	}

	inicio := time.Now()
	if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", orderReferenceIndexVersion); err != nil {
		t.Fatal(err)
	}
	t.Logf("0137+0138 sobre el respaldo: %s", time.Since(inicio))

	shape := regexp.MustCompile(`^[A-Z0-9]{3,6}$`)
	t.Run("toda sucursal tiene código de 3 a 6, único en su empresa", func(t *testing.T) {
		rows, err := st.Pool.Query(ctx, `select company_id, code::text, name from branches`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		seen := map[[2]any]bool{}
		for rows.Next() {
			var c int64
			var code, name string
			if err := rows.Scan(&c, &code, &name); err != nil {
				t.Fatal(err)
			}
			if !shape.MatchString(code) {
				t.Errorf("la sucursal %q quedó con el código %q, fuera de 3 a 6", name, code)
			}
			if seen[[2]any{c, code}] {
				t.Errorf("dos sucursales de la empresa %d con el código %q", c, code)
			}
			seen[[2]any{c, code}] = true
		}
	})
	t.Run("la segunda con el nombre de la matriz no choca y el acento no se come la letra", func(t *testing.T) {
		var hq, dup, cafe string
		_ = st.Pool.QueryRow(ctx, `select code::text from branches where company_id = $1 and is_headquarters`, companyB).Scan(&hq)
		_ = st.Pool.QueryRow(ctx, `select code::text from branches where id = $1`, segunda).Scan(&dup)
		_ = st.Pool.QueryRow(ctx, `select code::text from branches where id = $1`, cafeteria).Scan(&cafe)
		if hq == dup {
			t.Fatalf("la matriz y la segunda sucursal quedaron con el mismo código %q", hq)
		}
		if cafe != "CAFETE" {
			t.Fatalf("«Cafetería Ñu» derivó a %q; esperaba CAFETE (sin acento, sin perder la letra)", cafe)
		}
	})
	t.Run("el mismo código se permite en otra empresa", func(t *testing.T) {
		var hqA string
		_ = st.Pool.QueryRow(ctx, `select code::text from branches where company_id = $1 and is_headquarters`, companyA).Scan(&hqA)
		if _, err := st.Pool.Exec(ctx, `update branches set code = $1 where id = $2`, hqA, cafeteria); err != nil {
			t.Fatalf("el código %q de otra empresa debería poder repetirse: %v", hqA, err)
		}
	})
	t.Run("el código ya se puede cambiar, en minúsculas queda en mayúsculas", func(t *testing.T) {
		var code string
		if err := st.Pool.QueryRow(ctx, `update branches set code = 'nor' where id = $1 returning code::text`, segunda).Scan(&code); err != nil {
			t.Fatalf("cambiar el código: %v", err)
		}
		if code != "NOR" {
			t.Fatalf("el código quedó %q: en minúsculas metería minúsculas en la referencia", code)
		}
	})
	t.Run("un código de 7 o de 2 lo rechaza la base", func(t *testing.T) {
		_, err := st.Pool.Exec(ctx, `update branches set code = 'ABCDEFG' where id = $1`, segunda)
		exigeViolacionDeRestriccion(t, err, "un código de 7, con el que la referencia no se arma")
		_, err = st.Pool.Exec(ctx, `update branches set code = 'AB' where id = $1`, segunda)
		exigeViolacionDeRestriccion(t, err, "un código de 2")
	})
	t.Run("headquarters_code de la API anterior da de 3 a 6", func(t *testing.T) {
		for _, slug := range []string{"a", "--", "ñ", "una-empresa-con-slug-largo"} {
			var code string
			if err := st.Pool.QueryRow(ctx, `select headquarters_code($1)`, slug).Scan(&code); err != nil {
				t.Fatal(err)
			}
			if !shape.MatchString(code) {
				t.Errorf("headquarters_code(%q) = %q: la API anterior no podría dar de alta esa empresa", slug, code)
			}
		}
	})

	clon := func(dailyNumber int64, ref any) error {
		_, err := st.Pool.Exec(ctx, `
			insert into orders (company_id, client_uuid, business_date, daily_number, service_type, register_session_id,
			                    opened_by, subtotal, total, status, branch_id, reference)
			select company_id, gen_random_uuid(), business_date, $2, service_type, register_session_id,
			       opened_by, 0, 0, 'entregada', branch_id, $3
			from orders where register_session_id = $1 limit 1`, session, dailyNumber, ref)
		return err
	}
	t.Run("dos pedidos nuevos con número 0 en el mismo turno conviven", func(t *testing.T) {
		if err := clon(0, nil); err != nil {
			t.Fatal(err)
		}
		if err := clon(0, nil); err != nil {
			t.Fatalf("el segundo pedido con número 0 en el turno chocó: %v", err)
		}
	})
	t.Run("la API anterior sigue numerando encima", func(t *testing.T) {
		if err := clon(maxAntes+1, nil); err != nil {
			t.Fatalf("la versión anterior no pudo guardar su número %d: %v", maxAntes+1, err)
		}
	})
	t.Run("la referencia es única en la empresa y no entre empresas", func(t *testing.T) {
		if err := clon(0, "NOR000261205K7M3PX"); err != nil {
			t.Fatal(err)
		}
		exigeViolacionDeRestriccion(t, clon(0, "NOR000261205K7M3PX"), "dos pedidos de la empresa con la misma referencia")
		var otraSesion int64
		if err := st.Pool.QueryRow(ctx, `select register_session_id from orders where company_id = $1 and register_session_id is not null limit 1`, companyA).Scan(&otraSesion); err != nil {
			t.Fatal(err)
		}
		_, err := st.Pool.Exec(ctx, `
			insert into orders (company_id, client_uuid, business_date, daily_number, service_type, register_session_id,
			                    opened_by, subtotal, total, status, branch_id, reference)
			select company_id, gen_random_uuid(), business_date, 0, service_type, register_session_id,
			       opened_by, 0, 0, 'entregada', branch_id, 'NOR000261205K7M3PX'
			from orders where register_session_id = $1 limit 1`, otraSesion)
		if err != nil {
			t.Fatalf("otra empresa no pudo usar la misma referencia: %v", err)
		}
		exigeViolacionDeRestriccion(t, clon(0, "NOR000261205K7M3PO"), "una referencia con O en el sufijo")
	})

	t.Run("el Down renumera, resiembra el contador y deja a la API anterior sin chocar", func(t *testing.T) {
		migrarAbajoHasta(t, st.Pool, orderReferenceVersion-1)
		var ceros, repetidos int
		if err := st.Pool.QueryRow(ctx, `select count(*) from orders where register_session_id = $1 and daily_number = 0`, session).Scan(&ceros); err != nil {
			t.Fatal(err)
		}
		if ceros != 0 {
			t.Fatalf("quedaron %d pedidos con número 0 en el turno después del Down", ceros)
		}
		if err := st.Pool.QueryRow(ctx, `select count(*) - count(distinct daily_number) from orders where register_session_id = $1`, session).Scan(&repetidos); err != nil {
			t.Fatal(err)
		}
		if repetidos != 0 {
			t.Fatalf("%d números repetidos en el turno después del Down", repetidos)
		}
		var contador, maximo int64
		_ = st.Pool.QueryRow(ctx, `select last_number from folio_counters where register_session_id = $1`, session).Scan(&contador)
		_ = st.Pool.QueryRow(ctx, `select max(daily_number) from orders where register_session_id = $1`, session).Scan(&maximo)
		if contador < maximo {
			t.Fatalf("el contador quedó en %d con el número %d ya usado: la API anterior repetiría números", contador, maximo)
		}
		var code string
		_ = st.Pool.QueryRow(ctx, `select code::text from branches where id = $1`, segunda).Scan(&code)
		_, err := st.Pool.Exec(ctx, `update branches set code = 'OTRO' where id = $1`, segunda)
		exigeViolacionDeRestriccion(t, err, "cambiar el código después del Down (vuelve a ser inmutable)")
	})
}
