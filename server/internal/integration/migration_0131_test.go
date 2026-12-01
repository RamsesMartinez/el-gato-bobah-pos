//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"
)

const platformOrderCaptureVersion = 131

// LA 0131 (spec 100) CONTRA UN RESPALDO REAL CON DOS EMPRESAS. Agrega el total del portal y quién
// absorbe el descuento a pedidos y cuentas en captura, y el permiso de corregir cobros. Lo delicado
// es que la API anterior sigue escribiendo durante la subida sin conocer las columnas: ninguno de
// sus `update` puede chocar con un `check` nuevo.
func TestMigration0131OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	exigeDosEmpresas(t, st)
	migrarAbajoHasta(t, st.Pool, platformOrderCaptureVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", platformOrderCaptureVersion); err != nil {
		t.Fatal(err)
	}

	t.Run("lo existente queda en nulo", func(t *testing.T) {
		var n int
		if err := st.Pool.QueryRow(ctx, `
			select (select count(*) from orders where discount_absorbed_by is not null or platform_portal_total is not null)
			     + (select count(*) from order_drafts where discount_absorbed_by is not null or platform_portal_total is not null)`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d filas con valor tras migrar: %v", n, err)
		}
	})

	var platformOrder, counterOrder int64
	if err := st.Pool.QueryRow(ctx, `select id from orders where delivery_platform_id is not null order by id desc limit 1`).Scan(&platformOrder); err != nil {
		t.Skip("el respaldo no trae pedidos de plataforma")
	}
	if err := st.Pool.QueryRow(ctx, `select id from orders where delivery_platform_id is null order by id desc limit 1`).Scan(&counterOrder); err != nil {
		t.Skip("el respaldo no trae pedidos de mostrador")
	}

	t.Run("el absorbente solo vale en pedidos de plataforma y con sus dos valores", func(t *testing.T) {
		if _, err := st.Pool.Exec(ctx, `update orders set discount_absorbed_by = 'store' where id = $1`, counterOrder); err == nil {
			t.Fatal("un pedido de mostrador aceptó absorbente de promoción")
		}
		if _, err := st.Pool.Exec(ctx, `update orders set discount_absorbed_by = 'nadie' where id = $1`, platformOrder); err == nil {
			t.Fatal("aceptó un absorbente fuera de store/platform")
		}
		if _, err := st.Pool.Exec(ctx, `update orders set platform_portal_total = -1 where id = $1`, platformOrder); err == nil {
			t.Fatal("aceptó un total del portal negativo")
		}
	})

	t.Run("lo que escribe la API anterior no choca con los checks nuevos", func(t *testing.T) {
		if _, err := st.Pool.Exec(ctx, `
			update orders set discount_absorbed_by = 'platform', platform_portal_total = 100 where id = $1`, platformOrder); err != nil {
			t.Fatal(err)
		}
		// La API anterior baja el descuento a cero sin nombrar las columnas nuevas (SetOrderDiscount).
		if _, err := st.Pool.Exec(ctx, `
			update orders set discount_total = 0, total = subtotal + delivery_fee, discount_set_by = null, discount_set_at = null
			 where id = $1`, platformOrder); err != nil {
			t.Fatalf("la API anterior no podría quitar un descuento con absorbente puesto: %v", err)
		}
		// Y en una cuenta en captura reescribe la cabecera completa (UpdateDraftHeader), quitándole la
		// plataforma y el descuento a una cuenta que la nueva marcó.
		var draft string
		if err := st.Pool.QueryRow(ctx, `select id::text from order_drafts order by created_at desc limit 1`).Scan(&draft); err != nil {
			t.Skip("el respaldo no trae cuentas en captura")
		}
		if _, err := st.Pool.Exec(ctx, `
			update order_drafts set discount_absorbed_by = 'store', platform_portal_total = 50 where id = $1::uuid`, draft); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(ctx, `
			update order_drafts set delivery_platform_id = null, discount_amount = null, discount_percent = null, discount_set_by = null
			 where id = $1::uuid`, draft); err != nil {
			t.Fatalf("la API anterior no podría quitar plataforma y descuento de una cuenta marcada: %v", err)
		}
	})

	t.Run("el permiso de corregir cobros lo hereda solo el sugerido de administración", func(t *testing.T) {
		var roles []int64
		rows, err := st.Pool.Query(ctx, `
			select sp.system_role_id from system_role_permissions sp join permissions p on p.id = sp.permission_id
			 where p.code = 'orders.correct_charges' order by 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var r int64
			if err := rows.Scan(&r); err != nil {
				t.Fatal(err)
			}
			roles = append(roles, r)
		}
		if len(roles) != 1 || roles[0] != 1 {
			t.Fatalf("orders.correct_charges en los sugeridos %v; debía ser solo el de administración (1)", roles)
		}
	})

	t.Run("el Down se niega con datos y con un permiso quitado, y con su limpieza baja y vuelve", func(t *testing.T) {
		if _, err := st.Pool.Exec(ctx, `update orders set platform_portal_total = 100 where id = $1`, platformOrder); err != nil {
			t.Fatal(err)
		}
		if err := goose.DownToContext(ctx, prepararGoose(t, st.Pool), ".", platformOrderCaptureVersion-1); err == nil {
			t.Fatal("el Down tiró totales del portal guardados sin negarse")
		}
		if _, err := st.Pool.Exec(ctx, `update orders set platform_portal_total = null, discount_absorbed_by = null`); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(ctx, `update order_drafts set platform_portal_total = null, discount_absorbed_by = null`); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(ctx, `
			insert into role_permission_overrides (company_id, role_id, permission_id, granted)
			select r.company_id, r.id, 42, false from roles r where r.system_role_id = 1 limit 1`); err != nil {
			t.Fatal(err)
		}
		if err := goose.DownToContext(ctx, prepararGoose(t, st.Pool), ".", platformOrderCaptureVersion-1); err == nil {
			t.Fatal("el Down borró la decisión de una empresa de quitar orders.correct_charges")
		}
		migrarAbajoHasta(t, st.Pool, platformOrderCaptureVersion-1)
		if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", platformOrderCaptureVersion); err != nil {
			t.Fatalf("no vuelve a subir tras bajar: %v", err)
		}
	})
}
