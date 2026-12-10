//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

const shiftlessIndexVersion = 142

// LA 0142 (spec 108) CONTRA UN RESPALDO REAL. Los pedidos tomados con la caja cerrada se buscan por
// sucursal y desde el último cierre, una vez por pedido (bajo candado) y otra al abrir caja. Sin este
// índice, las dos consultas barren todo el historial de la sucursal. Se prueba que sube sobre datos
// reales, que es parcial sobre el turno nulo y que el Down lo quita.
func TestMigration0142OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, shiftlessIndexVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	def := func() string {
		t.Helper()
		var d string
		_ = st.Pool.QueryRow(ctx, `select indexdef from pg_indexes where indexname = 'orders_shiftless_by_branch'`).Scan(&d)
		return d
	}
	if d := def(); d != "" {
		t.Fatalf("antes de la 0142 no debe existir el índice: %s", d)
	}
	if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", shiftlessIndexVersion); err != nil {
		t.Fatal(err)
	}
	d := def()
	if !strings.Contains(d, "(company_id, branch_id, opened_at)") || !strings.Contains(d, "WHERE (register_session_id IS NULL)") {
		t.Fatalf("el índice de los pedidos sin turno quedó distinto: %q", d)
	}
	var valido bool
	if err := st.Pool.QueryRow(ctx, `select indisvalid from pg_index where indexrelid = 'orders_shiftless_by_branch'::regclass`).Scan(&valido); err != nil || !valido {
		t.Fatalf("el índice concurrente debe quedar válido (válido=%v, err=%v)", valido, err)
	}
	migrarAbajoHasta(t, st.Pool, shiftlessIndexVersion-1)
	if d := def(); d != "" {
		t.Fatalf("el Down debe quitar el índice: %s", d)
	}
}
