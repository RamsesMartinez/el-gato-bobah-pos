//go:build integration

package integration

import (
	"context"
	"testing"
	"time"
)

// deliveryNoticeVersion es la migración de la vista que resuelve el aviso de entrega por su pedido
// (spec 111). PROVISIONAL: si otra feature llega antes a develop con la 0145, se mueve al siguiente
// número y esta constante con ella.
const deliveryNoticeVersion = 145

// LA 0145 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV).
//
// Solo agrega una vista, una política, un grant por columna y un índice. Lo que se prueba: que el
// rol del webhook ve de quién es cada pedido de TODAS las empresas y nada más del pedido, que la
// aplicación lee la vista, y que el Down se lleva las cuatro cosas sin tocar un pedido.
func TestMigrationDeliveryNoticeByOrderOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, deliveryNoticeVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	a := seedCompanyWithStores(t, st, "mig0145-a", 1)
	b := seedCompanyWithStores(t, st, "mig0145-b", 1)
	pendienteDirecto(t, st, a.company, a.stores[0], "MIG145-A", time.Now().Add(10*time.Minute))
	pendienteDirecto(t, st, b.company, b.stores[0], "MIG145-B", time.Now().Add(10*time.Minute))
	var antes int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders`).Scan(&antes); err != nil {
		t.Fatal(err)
	}

	migrarArriba(t, st.Pool)

	t.Run("la vista resuelve los pedidos de las dos empresas bajo el rol de la aplicación", func(t *testing.T) {
		app := restoredAppRoleStore(t)
		var n int
		if err := app.Pool.QueryRow(ctx, `select count(distinct company_id) from order_notice_candidates
			where external_order_id in ('MIG145-A', 'MIG145-B')`).Scan(&n); err != nil {
			t.Fatalf("la aplicación no puede leer la vista: %v", err)
		}
		if n != 2 {
			t.Fatalf("la vista resolvió %d empresas de 2: sin eso el aviso sin tienda no autentica", n)
		}
	})

	t.Run("el rol del webhook no alcanza nada del pedido salvo de quién es", func(t *testing.T) {
		for _, c := range []struct {
			col  string
			want bool
		}{
			{"external_order_id", true}, {"connection_id", true},
			{"customer_name", false}, {"total", false}, {"raw_detail", false},
		} {
			var got bool
			if err := st.Pool.QueryRow(ctx, `select has_column_privilege('gatobobah_webhook',
				'platform_incoming_orders', $1, 'select')`, c.col).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("gatobobah_webhook select sobre %s = %v; se esperaba %v", c.col, got, c.want)
			}
		}
	})

	t.Run("el Down se lleva la vista, la política, el grant y el índice", func(t *testing.T) {
		migrarAbajoHasta(t, st.Pool, deliveryNoticeVersion-1)
		var vista, politica, indice int
		var grant bool
		if err := st.Pool.QueryRow(ctx, `select
			(select count(*) from pg_views where viewname = 'order_notice_candidates'),
			(select count(*) from pg_policies where policyname = 'webhook_resolves_order'),
			(select count(*) from pg_indexes where indexname = 'platform_incoming_orders_external_order'),
			has_column_privilege('gatobobah_webhook', 'platform_incoming_orders', 'external_order_id', 'select')`).
			Scan(&vista, &politica, &indice, &grant); err != nil {
			t.Fatal(err)
		}
		if vista+politica+indice != 0 || grant {
			t.Fatalf("el Down dejó vista=%d política=%d índice=%d grant=%v", vista, politica, indice, grant)
		}
		var despues int
		if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders`).Scan(&despues); err != nil {
			t.Fatal(err)
		}
		if despues != antes {
			t.Fatalf("el Down cambió el número de pedidos entrantes: %d → %d", antes, despues)
		}
		migrarArriba(t, st.Pool)
	})
}
