//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"
)

const cashCloseOpenerModeVersion = 132

// LA 0132 (modo del cierre con la entrada de quien abrió abierta, spec 101) CONTRA UN RESPALDO REAL
// CON DOS EMPRESAS. Es una columna con default: toda empresa queda en «avisar» —el cambio de
// comportamiento que decidió el dueño el 2026-12-02 para las existentes—, cada empresa tiene su
// fila de ajustes (sin ella no podría elegir «bloquear») y un valor fuera de los dos se rechaza.
func TestMigration0132OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, cashCloseOpenerModeVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })
	if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", cashCloseOpenerModeVersion); err != nil {
		t.Fatal(err)
	}
	var empresas, conFila, avisan int
	if err := st.Pool.QueryRow(ctx, `
		select count(*), count(b.company_id), count(*) filter (where b.close_opener_clock_out_mode = 'warn')
		from companies c left join business_settings b on b.company_id = c.id`).Scan(&empresas, &conFila, &avisan); err != nil {
		t.Fatal(err)
	}
	if empresas < 2 {
		t.Fatalf("el respaldo trae %d empresas: con una sola, este test no prueba nada", empresas)
	}
	if conFila != empresas {
		t.Fatalf("%d de %d empresas tienen fila de ajustes: la que no, no podría elegir «bloquear»", conFila, empresas)
	}
	if avisan != empresas {
		t.Fatalf("%d de %d empresas quedaron en «avisar»: el dueño decidió avisar en todas", avisan, empresas)
	}
	_, err := st.Pool.Exec(ctx, `update business_settings set close_opener_clock_out_mode = 'avisar'`)
	exigeViolacionDeRestriccion(t, err, "un modo que no es warn ni block")
	if err := goose.DownContext(ctx, prepararGoose(t, st.Pool), "."); err != nil {
		t.Fatalf("el Down de la 0132: %v", err)
	}
	var sigue bool
	if err := st.Pool.QueryRow(ctx, `select exists (select 1 from information_schema.columns
		where table_name = 'business_settings' and column_name = 'close_opener_clock_out_mode')`).Scan(&sigue); err != nil {
		t.Fatal(err)
	}
	if sigue {
		t.Fatal("el Down de la 0132 dejó la columna")
	}
}
