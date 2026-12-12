//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"
)

// allergiesVersion es la migración de las alergias de los pedidos de plataforma (spec 114).
// PROVISIONAL: si otra feature llega antes a develop con la 0148, se mueve al siguiente número y esta
// constante con ella.
const allergiesVersion = 148

// LA 0148 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV).
//
// Solo agrega tres columnas nullable con su tope. Lo que se prueba: que subir no cambia un solo
// pedido, que un insert sin las columnas (la API anterior durante el traslape) sigue entrando, que
// los topes rechazan la cadena vacía y el exceso, y que el Down se lleva las tres.
func TestMigrationPlatformOrderAllergiesOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, allergiesVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	a := seedCompanyWithStores(t, st, "mig0148-a", 1)
	b := seedCompanyWithStores(t, st, "mig0148-b", 1)
	pendienteDirecto(t, st, a.company, a.stores[0], "MIG148-A", time.Now().Add(10*time.Minute))
	pendienteDirecto(t, st, b.company, b.stores[0], "MIG148-B", time.Now().Add(10*time.Minute))
	contar := func() (pedidos, renglones, lineas int) {
		t.Helper()
		if err := st.Pool.QueryRow(ctx, `select (select count(*) from platform_incoming_orders),
			(select count(*) from platform_incoming_order_lines), (select count(*) from order_lines)`).
			Scan(&pedidos, &renglones, &lineas); err != nil {
			t.Fatal(err)
		}
		return
	}
	p0, r0, l0 := contar()

	migrarArriba(t, st.Pool)

	t.Run("subir no cambia ningún pedido ni renglón", func(t *testing.T) {
		p, r, l := contar()
		if p != p0 || r != r0 || l != l0 {
			t.Fatalf("pedidos %d→%d, renglones entrantes %d→%d, renglones %d→%d", p0, p, r0, r, l0, l)
		}
	})

	t.Run("el insert de la versión anterior, sin las columnas, sigue entrando", func(t *testing.T) {
		id := pendienteDirecto(t, st, a.company, a.stores[0], "MIG148-VIEJO", time.Now().Add(10*time.Minute))
		if _, err := st.Pool.Exec(ctx, `insert into platform_incoming_order_lines
			(incoming_order_id, external_item_id, external_name, quantity, unit_price, company_id)
			values ($1, 'x', 'Taro', 1, 10, $2)`, id, a.company); err != nil {
			t.Fatalf("el insert anterior ya no entra: %v", err)
		}
	})

	t.Run("los topes rechazan la cadena vacía y el exceso", func(t *testing.T) {
		for _, c := range []struct{ sql, val string }{
			{`update platform_incoming_orders set special_instructions = $1 where external_order_id = 'MIG148-A'`, ""},
			{`update platform_incoming_orders set special_instructions = $1 where external_order_id = 'MIG148-A'`, strings.Repeat("a", 1001)},
			{`update platform_incoming_order_lines set allergy = $1 where external_item_id = 'x'`, ""},
			{`update platform_incoming_order_lines set allergy = $1 where external_item_id = 'x'`, strings.Repeat("a", 1001)},
			{`update order_lines set allergy = $1 where id = (select min(id) from order_lines)`, ""},
			{`update order_lines set allergy = $1 where id = (select min(id) from order_lines)`, strings.Repeat("a", 4001)},
		} {
			if _, err := st.Pool.Exec(ctx, c.sql, c.val); err == nil || !strings.Contains(err.Error(), "23514") {
				t.Errorf("%s con %d caracteres: se esperaba violar el check, fue %v", c.sql, len(c.val), err)
			}
		}
	})

	t.Run("el Down se lleva las tres columnas", func(t *testing.T) {
		migrarAbajoHasta(t, st.Pool, allergiesVersion-1)
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from information_schema.columns
			where (table_name, column_name) in (('platform_incoming_order_lines','allergy'),
			('platform_incoming_orders','special_instructions'), ('order_lines','allergy'))`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("el Down dejó %d de las tres columnas", n)
		}
		migrarArriba(t, st.Pool)
	})
}
