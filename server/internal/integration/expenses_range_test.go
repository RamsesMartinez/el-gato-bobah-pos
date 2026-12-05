//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// GASTOS POR PERIODO (spec 103): la lista y su conteo usan el MISMO predicado de fechas. Si
// divergieran, el paginador contaría un conjunto y la tabla mostraría otro — «N gastos» que no son
// los de la pantalla.
func TestExpensesByPeriodListAndCountAgree(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	co := makeCompany(t, st, "gastos-103-periodo")
	user := makeUserIn(t, st, co, "admin_103_periodo", "admin")
	ids := expensesOn(t, st, co, user, "2026-10-31", "2026-11-01", "2026-11-30", "2026-12-01")

	ast := appRoleStore(t)
	actx, release, err := ast.AcquireTenant(ctx, co)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	svc := app.NewBackofficeService(ast, time.Now)

	nov := &domain.Range{From: isoDay(t, "2026-11-01"), To: isoDay(t, "2026-11-30")}
	items, total, err := svc.ListExpenses(actx, "", false, nov, "", "asc", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("noviembre: lista %d y conteo %d; quería 2 y 2 (los bordes del mes entran, los vecinos no)", len(items), total)
	}
	for _, it := range items {
		if it.ID != ids[1] && it.ID != ids[2] {
			t.Fatalf("noviembre trajo el gasto %d del %s", it.ID, it.ExpenseDate)
		}
	}
	// Con una página más chica que el periodo, el conteo sigue siendo del periodo, no de la página.
	page, total, err := svc.ListExpenses(actx, "", false, nov, "", "asc", 1, 0)
	if err != nil || len(page) != 1 || total != 2 {
		t.Fatalf("página de 1: %d renglones, conteo %d (%v); quería 1 y 2", len(page), total, err)
	}
	all, total, err := svc.ListExpenses(actx, "", false, nil, "", "asc", 50, 0)
	if err != nil || len(all) != 4 || total != 4 {
		t.Fatalf("sin periodo: %d renglones, conteo %d (%v); quería los 4", len(all), total, err)
	}
}

// El filtro por fecha no abre una puerta a los gastos de otra empresa, en los tres casos donde RLS
// ya falló.
func TestExpensesByPeriodStayInTheirCompany(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	co := makeCompany(t, st, "gastos-103-ajena")
	user := makeUserIn(t, st, co, "admin_103_ajena", "admin")
	ids := expensesOn(t, st, co, user, "2026-11-10", "2026-11-20")
	nov := &domain.Range{From: isoDay(t, "2026-11-01"), To: isoDay(t, "2026-11-30")}

	inTheThreeCases(t, co, defaultCompanyID, func(t *testing.T, ast *store.Store, actx context.Context) {
		items, _, err := app.NewBackofficeService(ast, time.Now).ListExpenses(actx, "", false, nov, "", "asc", 100, 0)
		if err != nil {
			return // sin empresa, la consulta puede negarse: lo que no puede es traer filas ajenas.
		}
		for _, it := range items {
			if it.ID == ids[0] || it.ID == ids[1] {
				t.Fatalf("el periodo trajo el gasto %d de otra empresa", it.ID)
			}
		}
	})
}

func expensesOn(t *testing.T, st *store.Store, co, user int64, days ...string) []int64 {
	t.Helper()
	ctx := context.Background()
	var cat int64
	if err := st.Pool.QueryRow(ctx, `insert into expense_categories (company_id, name, financial_group)
		values ($1, 'Periodo 103', 'operacional') returning id`, co).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, len(days))
	for i, d := range days {
		if err := st.Pool.QueryRow(ctx, `insert into expenses (company_id, category_id, amount, expense_date, created_by, status)
			values ($1, $2, 10, $3::date, $4, 'pendiente') returning id`, co, cat, d, user).Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	return ids
}

func isoDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
