//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// menuPublishingVersion es la migración del menú desde el POS (spec 123).
const menuPublishingVersion = 150

func seedMenuUpload(t *testing.T, st *store.Store, e empresaConTiendas, conn int64, status string) int64 {
	t.Helper()
	var id int64
	if err := st.Pool.QueryRow(context.Background(), `
		insert into platform_menu_uploads (company_id, connection_id, status, previous_menu, sent_menu, change_count, created_by, finished_at)
		values ($1, $2, $3, '{"items":[]}', '{"items":[]}', 1, $4, case when $3 = 'in_progress' then null else now() end)
		returning id`, e.company, conn, status, e.user).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// LA 0150 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV): lo que ya estaba conectado no
// cambia de responsable, y las reglas que impiden perder un respaldo o cruzar empresas las pone la base.
func TestMigrationMenuPublishingOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	if versionDeEsquema(t, st) < menuPublishingVersion-1 {
		migrarArriba(t, st.Pool)
	}
	migrarAbajoHasta(t, st.Pool, menuPublishingVersion-1)
	a := seedCompanyWithStores(t, st, "mig0150-a", 2)
	b := seedCompanyWithStores(t, st, "mig0150-b", 1)
	migrarArriba(t, st.Pool)

	mustFail := func(t *testing.T, constraint, sql string, args ...any) {
		t.Helper()
		if _, err := st.Pool.Exec(ctx, sql, args...); err == nil || !strings.Contains(err.Error(), constraint) {
			t.Fatalf("esperaba que lo impidiera %s: %v", constraint, err)
		}
	}

	t.Run("toda tienda ya conectada la sigue manejando la plataforma", func(t *testing.T) {
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from platform_connections where menu_manager <> 'platform'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d tiendas cambiaron de responsable solas (%v)", n, err)
		}
	})
	t.Run("la versión anterior sigue conectando tiendas", func(t *testing.T) {
		var m string
		if err := st.Pool.QueryRow(ctx, `insert into platform_connections (company_id, delivery_platform_id, external_store_id, label)
			values ($1, $2, 'mig0150-vieja', 'Tienda') returning menu_manager`, a.company, a.platform).Scan(&m); err != nil || m != "platform" {
			t.Fatalf("%q (%v)", m, err)
		}
	})
	p := storePriceProduct(t, st, a.company, "Mig0150")
	t.Run("cada cambio lleva solo lo suyo", func(t *testing.T) {
		mustFail(t, "platform_menu_changes_shape", `insert into platform_menu_changes (company_id, connection_id, action, product_id, price, created_by)
			values ($1, $2, 'add', $3, 0, $4)`, a.company, a.stores[0], p, a.user)
		mustFail(t, "platform_menu_changes_shape", `insert into platform_menu_changes (company_id, connection_id, action, external_id, created_by)
			values ($1, $2, 'price', 'x', $3)`, a.company, a.stores[0], a.user)
	})
	t.Run("nada cruza de empresa", func(t *testing.T) {
		mustFail(t, "platform_menu_changes_connection_of_company", `insert into platform_menu_changes (company_id, connection_id, action, external_id, created_by)
			values ($1, $2, 'remove', 'x', $3)`, a.company, b.stores[0], a.user)
		mustFail(t, "platform_menu_changes_product_of_company", `insert into platform_menu_changes (company_id, connection_id, action, product_id, price, created_by)
			values ($1, $2, 'add', $3, 10, $4)`, b.company, b.stores[0], p, b.user)
	})
	up := seedMenuUpload(t, st, a, a.stores[0], "unconfirmed")
	t.Run("una sin confirmar no deja abrir otra", func(t *testing.T) {
		mustFail(t, "platform_menu_uploads_one_open", `insert into platform_menu_uploads (company_id, connection_id, previous_menu, sent_menu, change_count, created_by)
			values ($1, $2, '{}', '{}', 0, $3)`, a.company, a.stores[0], a.user)
	})
	t.Run("no se restaura el menú de otra tienda", func(t *testing.T) {
		mustFail(t, "platform_menu_uploads_restored_from_same_store", `insert into platform_menu_uploads (company_id, connection_id, previous_menu, sent_menu, change_count, created_by, restored_from)
			values ($1, $2, '{}', '{}', 0, $3, $4)`, a.company, a.stores[1], a.user, up)
	})
	t.Run("borrar la tienda no se lleva sus respaldos", func(t *testing.T) {
		mustFail(t, "platform_menu_uploads_connection_of_company", `delete from platform_connections where id = $1`, a.stores[0])
	})
	t.Run("el Down, ya limpio, deja el esquema anterior", func(t *testing.T) {
		migrarAbajoHasta(t, st.Pool, menuPublishingVersion-1)
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from information_schema.columns where column_name = 'menu_manager'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("quedó la columna (%d, %v)", n, err)
		}
		migrarArriba(t, st.Pool)
	})
}
