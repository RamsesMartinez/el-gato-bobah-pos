//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
)

// paymentBounceVersion es la migración del pago rebotado (spec 102).
// PROVISIONAL: se mueve al siguiente número libre de develop al fusionar, y esta constante con ella.
const paymentBounceVersion = 133

// LA 0133 SOBRE UN RESPALDO REAL CON DOS EMPRESAS (constitución IV). Lo que solo se ve con datos
// reales: que ningún pago existente amanece rebotado en ninguna empresa, que un insert como los de la
// API anterior sigue entrando (convive con ella durante la subida), que el check no deja un rebote a
// medias y que el Down se niega a perder un rebote.
func TestMigrationPaymentBounceOnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	start := versionDeEsquema(t, st)
	if start < paymentBounceVersion-1 {
		migrarArriba(t, st.Pool)
	}
	migrarAbajoHasta(t, st.Pool, paymentBounceVersion-1)
	t.Cleanup(func() {
		if versionDeEsquema(t, st) < start {
			migrarArriba(t, st.Pool)
		}
	})
	migrarArriba(t, st.Pool)

	var coA, coB int64
	if err := st.Pool.QueryRow(ctx, `
		with c as (select company_id from order_payments group by company_id order by company_id limit 2)
		select min(company_id), max(company_id) from c`).Scan(&coA, &coB); err != nil {
		t.Fatal(err)
	}
	if coA == coB {
		t.Fatal("el respaldo necesita dos empresas con pagos")
	}

	t.Run("ningún pago existente amanece rebotado, en ninguna empresa", func(t *testing.T) {
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from order_payments
			where bounced_at is not null or bounced_by is not null or bounced_reason is not null or bounced_business_date is not null`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%d pagos con marca de rebote tras subir", n)
		}
	})

	// Un pago y un usuario de la SEGUNDA empresa: con una sola, el caso «por cada otra empresa» no existe.
	var pay, user int64
	if err := st.Pool.QueryRow(ctx, `select min(id) from order_payments where company_id = $1`, coB).Scan(&pay); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `select min(id) from users where company_id = $1`, coB).Scan(&user); err != nil {
		t.Fatal(err)
	}
	unbounce := func() {
		_, _ = st.Pool.Exec(context.Background(), `update order_payments set bounced_at = null, bounced_by = null,
			bounced_reason = null, bounced_business_date = null where id = $1`, pay)
	}
	t.Cleanup(unbounce)

	t.Run("un insert como los de la API anterior sigue entrando", func(t *testing.T) {
		tx, err := st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `insert into order_payments (company_id, order_id, payment_method_id, amount, tip_amount)
			select company_id, order_id, payment_method_id, 1, 0 from order_payments where id = $1`, pay); err != nil {
			t.Fatalf("la API anterior no podría cobrar durante la subida: %v", err)
		}
	})
	t.Run("un rebote a medias o sin motivo no entra", func(t *testing.T) {
		for _, q := range []string{
			`update order_payments set bounced_at = now(), bounced_by = $2 where id = $1`,
			`update order_payments set bounced_at = now(), bounced_by = $2, bounced_reason = '  ', bounced_business_date = current_date where id = $1`,
		} {
			_, err := st.Pool.Exec(ctx, q, pay, user)
			exigeViolacionDeRestriccion(t, err, "un rebote incompleto")
		}
	})
	t.Run("quien registró un rebote no se borra en cascada", func(t *testing.T) {
		var regla string
		if err := st.Pool.QueryRow(ctx, `select confdeltype from pg_constraint
			where conrelid = 'order_payments'::regclass and contype = 'f'
			  and confrelid = 'users'::regclass -- simple o compuesta con company_id (0136, #344)
			  and (select attnum from pg_attribute where attrelid = 'order_payments'::regclass and attname = 'bounced_by') = any(conkey)`).Scan(&regla); err != nil {
			t.Fatal(err)
		}
		if regla != "r" {
			t.Fatalf("bounced_by on delete = %q, quiere restrict (r)", regla)
		}
	})
	t.Run("el índice de rebotes por día empieza por la empresa y es parcial", func(t *testing.T) {
		var def string
		if err := st.Pool.QueryRow(ctx, `select indexdef from pg_indexes where indexname = 'order_payments_company_bounce_day'`).Scan(&def); err != nil {
			t.Fatalf("falta el índice: %v", err)
		}
		if !strings.Contains(def, "(company_id, bounced_business_date)") || !strings.Contains(def, "WHERE") {
			t.Fatalf("índice = %s", def)
		}
	})
	t.Run("con un rebote, el Down se niega; sin él, baja", func(t *testing.T) {
		if _, err := st.Pool.Exec(ctx, `update order_payments set bounced_at = now(), bounced_by = $2,
			bounced_reason = 'rebotó', bounced_business_date = current_date where id = $1`, pay, user); err != nil {
			t.Fatalf("un rebote completo debe entrar: %v", err)
		}
		if err := migrarAbajoHastaErr(t, st.Pool, paymentBounceVersion-1); err == nil {
			t.Fatal("la 0133 bajó con un pago rebotado: volvería a contar como cobrado y como perdido")
		}
		unbounce()
		if err := migrarAbajoHastaErr(t, st.Pool, paymentBounceVersion-1); err != nil {
			t.Fatalf("sin rebotes el Down debe bajar: %v", err)
		}
		migrarArriba(t, st.Pool)
	})
}
