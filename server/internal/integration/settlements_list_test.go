//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// LIQUIDACIONES EN EL MÓDULO DE PLATAFORMAS (spec 107): la lista y sus cifras con el MISMO predicado
// (constitución III). Si divergieran, «24 pedidos» arriba y 27 renglones abajo, y quien concilia no
// sabría cuál miente.

type settlementsFixture struct {
	st      *store.Store
	ctx     context.Context
	admin   int64
	uber    int16
	tiendaA int64
	tiendaB int64
}

func newSettlementsFixture(t *testing.T) *settlementsFixture {
	t.Helper()
	st := newTestStore(t)
	f := &settlementsFixture{st: st, ctx: context.Background()}
	f.admin = makeUser(t, st, "admin_liq_lista", "admin")
	abrirCajaPrincipal(t, st, f.admin)
	f.uber = platformID(t, st, defaultCompanyID, "Uber Eats")
	for i, ext := range []string{"liq-tienda-a", "liq-tienda-b"} {
		var id int64
		if err := st.Pool.QueryRow(f.ctx, `insert into platform_connections (company_id, delivery_platform_id, external_store_id, label)
			values ($1, $2, $3, $4) returning id`, defaultCompanyID, f.uber, ext, []string{"Alitas", "Crepas"}[i]).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			f.tiendaA = id
		} else {
			f.tiendaB = id
		}
	}
	return f
}

// deTienda liga un pedido del POS a la tienda por la que entró, como lo deja la aceptación.
func (f *settlementsFixture) deTienda(t *testing.T, order, conn int64, ext string) {
	t.Helper()
	if _, err := f.st.Pool.Exec(f.ctx, `
		insert into platform_incoming_orders (company_id, connection_id, external_order_id, placed_at, decide_before, total,
		                                      state, settled_at, decided_by, order_id, service_type)
		values ($1, $2, $3, now(), now(), 100, 'aceptado', now(), $4, $5, 'domicilio')`,
		defaultCompanyID, conn, ext, f.admin, order); err != nil {
		t.Fatal(err)
	}
}

func (f *settlementsFixture) filtro(conn int64) domain.SettlementsFilter {
	return domain.SettlementsFilter{Range: filtroBase(fixedNow).Range, PlatformID: f.uber, ConnectionID: conn, Limit: 50}
}

func TestLaListaDeLiquidacionesYSuResumenCuentanLosMismosPedidos(t *testing.T) {
	t.Parallel()
	f := newSettlementsFixture(t)
	svc := app.NewSettlementsService(f.st)

	liquidado := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "lista-liq")
	sinLiquidar := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "lista-sin")
	manual := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "lista-manual")
	cancelado := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "lista-cancelado")
	reembolsado := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "lista-reembolsado")
	juntado := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "lista-juntado")
	f.deTienda(t, liquidado, f.tiendaA, "ext-liq")
	f.deTienda(t, sinLiquidar, f.tiendaB, "ext-sin")
	// Un pedido con DOS filas de pedido entrante no tumba la lista ni sale dos veces.
	f.deTienda(t, liquidado, f.tiendaA, "ext-liq-repetido")
	if _, err := svc.Upsert(f.ctx, liquidado, liquidacionReal(), f.admin); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql string
		id  int64
	}{
		{`update orders set status = 'cancelada', cancelled_at = now(), cancelled_by = opened_by, cancel_reason = 'prueba' where id = $1`, cancelado},
		{`update orders set status = 'reembolsada' where id = $1`, reembolsado},
		{`update orders set status = 'cancelada', cancelled_at = now(), cancelled_by = opened_by, cancel_reason = 'juntado', merged_into_order_id = $2 where id = $1`, juntado},
	} {
		args := []any{q.id}
		if q.id == juntado {
			args = append(args, manual)
		}
		if _, err := f.st.Pool.Exec(f.ctx, q.sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	page, err := svc.List(f.ctx, f.filtro(0))
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	sum, err := svc.Summary(f.ctx, f.filtro(0))
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("la lista tiene %d renglones (total %d); deben ser 3: sin cancelados, reembolsados ni juntados", len(page.Items), page.Total)
	}
	if sum.Vendido.Orders != page.Total {
		t.Fatalf("el resumen cuenta %d pedidos vendidos y la lista %d: uno de los dos miente", sum.Vendido.Orders, page.Total)
	}
	sinLiq := 0
	for _, it := range page.Items {
		if !it.Settled {
			sinLiq++
		}
	}
	if sum.SinLiquidar.Orders != sinLiq {
		t.Fatalf("«sin liquidar» dice %d y la lista tiene %d renglones sin liquidar", sum.SinLiquidar.Orders, sinLiq)
	}

	byID := map[int64]app.PlatformSettlementRow{}
	for _, it := range page.Items {
		byID[it.OrderID] = it
	}
	if r := byID[liquidado]; !r.Settled || r.StoreLabel == nil || *r.StoreLabel != "Alitas" || r.NetAmount == nil {
		t.Fatalf("el liquidado sale con su tienda y su neto: %+v", r)
	}
	if r := byID[manual]; r.ConnectionID != nil || r.StoreLabel != nil {
		t.Fatalf("un pedido capturado a mano no tiene tienda: %+v", r)
	}

	// Con un chip de tienda: solo lo que entró por ella; los capturados a mano no.
	pageB, err := svc.List(f.ctx, f.filtro(f.tiendaB))
	if err != nil {
		t.Fatal(err)
	}
	sumB, err := svc.Summary(f.ctx, f.filtro(f.tiendaB))
	if err != nil {
		t.Fatal(err)
	}
	if pageB.Total != 1 || pageB.Items[0].OrderID != sinLiquidar || sumB.Vendido.Orders != 1 {
		t.Fatalf("la tienda B tiene un pedido: lista %+v, resumen %d", pageB.Items, sumB.Vendido.Orders)
	}

	// Paginación: el total no cambia con la página.
	f1 := f.filtro(0)
	f1.Limit = 2
	p1, err := svc.List(f.ctx, f1)
	if err != nil {
		t.Fatal(err)
	}
	f1.Offset = 2
	p2, err := svc.List(f.ctx, f1)
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Items) != 2 || len(p2.Items) != 1 || p1.Total != 3 || p2.Total != 3 {
		t.Fatalf("páginas: %d + %d de %d/%d", len(p1.Items), len(p2.Items), p1.Total, p2.Total)
	}

	// Sin plataforma, el resumen es el de Ventas: todas las plataformas.
	todas, err := svc.Summary(f.ctx, domain.SettlementsFilter{Range: filtroBase(fixedNow).Range})
	if err != nil || todas.Vendido.Orders != 3 {
		t.Fatalf("resumen de todas las plataformas: %v (%v)", todas, err)
	}
}

func TestLasLiquidacionesNoCruzanEntreEmpresas(t *testing.T) {
	t.Parallel()
	f := newSettlementsFixture(t)
	pedido := otroPedidoDePlataforma(t, f.ctx, f.st, f.admin, "iso-liq")
	f.deTienda(t, pedido, f.tiendaA, "ext-iso")
	otra := makeCompany(t, f.st, "otra-liquidaciones")
	inTheThreeCases(t, defaultCompanyID, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewSettlementsService(st)
		if p, err := svc.List(ctx, f.filtro(0)); err == nil && p.Total > 0 {
			t.Fatalf("otra sesión vio %d pedidos de plataforma ajenos", p.Total)
		}
		if s, err := svc.Summary(ctx, f.filtro(0)); err == nil && s.Vendido.Orders > 0 {
			t.Fatalf("otra sesión vio cifras ajenas: %d pedidos", s.Vendido.Orders)
		}
	})
}
