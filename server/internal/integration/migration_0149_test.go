//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"
)

// scheduleVersion es la migración de la hora de los pedidos programados.
const scheduleVersion = 149

// LA 0149 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV): no cambia ningún pedido, el insert
// de la API anterior sigue entrando, un rango a medias o al revés se rechaza y el Down quita las dos.
func TestMigrationPlatformOrderScheduleOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, scheduleVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })
	a := seedCompanyWithStores(t, st, "mig0149-a", 1)
	b := seedCompanyWithStores(t, st, "mig0149-b", 1)
	pendienteDirecto(t, st, a.company, a.stores[0], "MIG149-A", time.Now().Add(10*time.Minute))
	pendienteDirecto(t, st, b.company, b.stores[0], "MIG149-B", time.Now().Add(10*time.Minute))
	count := func(where string) (n int) {
		t.Helper()
		if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders `+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	before := count("")
	migrarArriba(t, st.Pool)
	if n := count("where scheduled_from is null and scheduled_to is null"); n != before {
		t.Fatalf("quedaron %d de %d pedidos sin hora", n, before)
	}
	pendienteDirecto(t, st, a.company, a.stores[0], "MIG149-VIEJO", time.Now().Add(10*time.Minute))

	for _, set := range []string{
		"scheduled_from = now()", "scheduled_to = now()",
		"scheduled_from = now(), scheduled_to = now() - interval '1 minute'",
	} {
		if _, err := st.Pool.Exec(ctx, `update platform_incoming_orders set `+set+` where external_order_id = 'MIG149-A'`); err == nil || !strings.Contains(err.Error(), "23514") {
			t.Errorf("%s: se esperaba violar el check, fue %v", set, err)
		}
	}
	if _, err := st.Pool.Exec(ctx, `update platform_incoming_orders set scheduled_from = now(), scheduled_to = now() where external_order_id = 'MIG149-A'`); err != nil {
		t.Errorf("una sola hora tiene que caber: %v", err)
	}

	migrarAbajoHasta(t, st.Pool, scheduleVersion-1)
	var n int
	if err := st.Pool.QueryRow(ctx, `select count(*) from information_schema.columns
		where table_name = 'platform_incoming_orders' and column_name like 'scheduled%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("el Down dejó %d columnas (%v)", n, err)
	}
}
