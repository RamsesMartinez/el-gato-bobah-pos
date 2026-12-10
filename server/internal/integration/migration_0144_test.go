//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"
)

const chargeWithoutRegisterVersion = 144

// LA 0144 (spec 110) CONTRA UN RESPALDO REAL con dos empresas: el ajuste nace apagado en TODAS (nadie
// cambia de comportamiento por subir), una devolución de pago puede quedar sin turno, y el Down se
// niega mientras exista una así.
func TestMigration0144OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, chargeWithoutRegisterVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", chargeWithoutRegisterVersion); err != nil {
		t.Fatal(err)
	}
	var empresas, encendidas int
	if err := st.Pool.QueryRow(ctx, `select count(*), count(*) filter (where charge_without_register) from business_settings`).
		Scan(&empresas, &encendidas); err != nil {
		t.Fatal(err)
	}
	if empresas < 2 || encendidas != 0 {
		t.Fatalf("el ajuste debe nacer apagado en toda empresa (%d empresas, %d encendidas)", empresas, encendidas)
	}
	var nullable string
	if err := st.Pool.QueryRow(ctx, `select is_nullable from information_schema.columns
		where table_name = 'order_payment_voids' and column_name = 'register_session_id'`).Scan(&nullable); err != nil || nullable != "YES" {
		t.Fatalf("la devolución de un pago sin turno necesita turno nulo (is_nullable=%q, err=%v)", nullable, err)
	}

	// Una devolución sin turno, copiada de cualquier pago: el Down tiene que negarse.
	if _, err := st.Pool.Exec(ctx, `insert into order_payment_voids (company_id, order_id, original_payment_id, payment_number,
		payment_method_id, amount, tip_amount, register_session_id, paid_at, voided_by, reason)
		select o.company_id, o.id, -1, 99, p.payment_method_id, 1, 0, null, now(), o.opened_by, 'prueba 0144'
		  from order_payments p join orders o on o.id = p.order_id limit 1`); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownToContext(ctx, prepararGoose(t, st.Pool), ".", chargeWithoutRegisterVersion-1); err == nil {
		t.Fatal("el Down de la 0144 debe negarse con un pago devuelto sin turno: lo perdería")
	}
	if _, err := st.Pool.Exec(ctx, `delete from order_payment_voids where reason = 'prueba 0144'`); err != nil {
		t.Fatal(err)
	}
	migrarAbajoHasta(t, st.Pool, chargeWithoutRegisterVersion-1)
	var col int
	if err := st.Pool.QueryRow(ctx, `select count(*) from information_schema.columns
		where table_name = 'business_settings' and column_name = 'charge_without_register'`).Scan(&col); err != nil || col != 0 {
		t.Fatalf("el Down debe quitar el ajuste (columnas=%d, err=%v)", col, err)
	}
}
