//go:build integration

package integration

import (
	"context"
	"testing"
	"time"
)

// fulfillmentVersion es la migración del aviso de «listo» y el seguimiento (spec 109).
// PROVISIONAL: si otra feature llega antes a develop con la 0142, se mueve al siguiente número y
// esta constante con ella.
const fulfillmentVersion = 142

// LA 0142 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV).
//
// Solo agrega columnas, y lo que se prueba es eso: que los pedidos entrantes que ya existían quedan
// sin aviso pedido ni seguimiento (nadie les mandará un «listo» por haber subido), que los checks
// rechazan lo incoherente, y que el Down regresa la tabla como estaba.
func TestMigrationPlatformFulfillmentOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()

	start := versionDeEsquema(t, st)
	if start < fulfillmentVersion-1 {
		migrarArriba(t, st.Pool)
	}
	migrarAbajoHasta(t, st.Pool, fulfillmentVersion-1)
	t.Cleanup(func() {
		if versionDeEsquema(t, st) < start {
			migrarArriba(t, st.Pool)
		}
	})

	a := seedCompanyWithStores(t, st, "mig0142-a", 1)
	b := seedCompanyWithStores(t, st, "mig0142-b", 1)
	plazo := time.Now().Add(10 * time.Minute)
	idA := pendienteDirecto(t, st, a.company, a.stores[0], "MIG142-A", plazo)
	idB := pendienteDirecto(t, st, b.company, b.stores[0], "MIG142-B", plazo)
	var antes int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders`).Scan(&antes); err != nil {
		t.Fatal(err)
	}

	migrarArriba(t, st.Pool)

	t.Run("lo que ya existía queda sin aviso ni seguimiento", func(t *testing.T) {
		var despues, conAviso int
		if err := st.Pool.QueryRow(ctx, `select count(*), count(*) filter (where ready_state is not null
			or delivery_state is not null or ready_attempts <> 0) from platform_incoming_orders`).Scan(&despues, &conAviso); err != nil {
			t.Fatal(err)
		}
		if despues != antes {
			t.Fatalf("la migración cambió el número de pedidos entrantes: %d → %d", antes, despues)
		}
		if conAviso != 0 {
			t.Fatalf("%d pedidos entrantes viejos amanecieron con aviso o seguimiento: al subir les "+
				"saldría un «listo» que nadie pidió", conAviso)
		}
	})

	rechaza := func(t *testing.T, nombre, set string, id int64) {
		t.Helper()
		tx, err := st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `update platform_incoming_orders set `+set+` where id = $1`, id); err == nil {
			t.Fatalf("la base aceptó %s", nombre)
		}
	}
	t.Run("los checks rechazan lo incoherente", func(t *testing.T) {
		rechaza(t, "un aviso pedido sin hora", `ready_state = 'pending', ready_next_at = now()`, idA)
		rechaza(t, "un pendiente sin próximo intento (quedaría atascado sin alerta)",
			`ready_state = 'pending', ready_requested_at = now()`, idA)
		rechaza(t, "un enviado sin hora de envío", `ready_state = 'sent', ready_requested_at = now()`, idA)
		rechaza(t, "una hora de envío sin estar enviado",
			`ready_state = 'failed', ready_requested_at = now(), ready_sent_at = now()`, idA)
		rechaza(t, "intentos negativos", `ready_attempts = -1`, idA)
		rechaza(t, "un nombre de repartidor vacío", `courier_name = ''`, idA)
		rechaza(t, "un vehículo de 300 caracteres", `courier_vehicle = repeat('x', 300)`, idA)
	})

	t.Run("lo coherente entra", func(t *testing.T) {
		if _, err := st.Pool.Exec(ctx, `update platform_incoming_orders set ready_state = 'sent',
			ready_requested_at = now(), ready_sent_at = now(), ready_attempts = 1,
			delivery_state = 'to_pickup', delivery_state_at = now(), courier_name = 'R',
			courier_vehicle = 'Marca Modelo', pickup_eta = now(), tracked_at = now()
			where id = $1`, idB); err != nil {
			t.Fatalf("la base rechazó un aviso enviado con su seguimiento: %v", err)
		}
	})

	t.Run("el Down regresa la tabla como estaba", func(t *testing.T) {
		migrarAbajoHasta(t, st.Pool, fulfillmentVersion-1)
		var cols int
		if err := st.Pool.QueryRow(ctx, `select count(*) from information_schema.columns
			where table_name = 'platform_incoming_orders'
			  and column_name in ('ready_state','delivery_state','courier_name','tracked_at')`).Scan(&cols); err != nil {
			t.Fatal(err)
		}
		var tipos int
		if err := st.Pool.QueryRow(ctx, `select count(*) from pg_type
			where typname in ('platform_ready_state','platform_delivery_state')`).Scan(&tipos); err != nil {
			t.Fatal(err)
		}
		if cols != 0 || tipos != 0 {
			t.Fatalf("el Down dejó %d columnas y %d tipos de la 0142", cols, tipos)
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
