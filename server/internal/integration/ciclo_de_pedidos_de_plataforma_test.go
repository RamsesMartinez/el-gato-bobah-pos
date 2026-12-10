//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// El ciclo de vida de un pedido de plataforma después de la decisión (pruebas reales contra el
// sandbox de Uber del 2026-12-10). Tres defectos con el mismo fondo: algo pasó en la plataforma y
// el POS se quedó como si nada.
//   - El cliente cancela DESPUÉS de aceptado: el pedido seguía «En preparación», se cobraba al
//     entregarlo y contaba como venta aunque Uber lo tenía cancelado.
//   - El pedido vence sin decidir: Uber lo cancela solo y el POS lo dejaba pendiente para siempre,
//     sin rastro de que se perdió.
//   - El pendiente que el cliente cancela desaparecía de «Por aceptar» sin quedar en ningún lado.

type cicloEscenario struct {
	owner    *store.Store
	app      *store.Store
	empresa  int64
	usuario  int64
	conexion int64
	llave    string
	tienda   string
	svc      *app.PedidosDePlataformaService
	orders   *app.OrdersService
	decisor  *decisorFalso
}

func nuevoCiclo(t *testing.T, nombre string, ahora time.Time) cicloEscenario {
	t.Helper()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "ciclo-"+nombre)
	usuario := makeUserIn(t, owner, empresa, "cajera-ciclo-"+nombre, "cajero")
	llave := "llave-ciclo-" + nombre + "-suficientemente-larga"
	tienda := "tienda-ciclo-" + nombre
	conexion := tiendaConLlave(t, owner, empresa, tienda, llave)
	st := appRoleStore(t)
	reloj := func() time.Time { return ahora }
	dec := &decisorFalso{detalle: []byte(detalleDeUnPedido)}
	svc := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": dec}},
		signingKeyCipher, "sandbox", reloj)
	orders := app.NewOrdersService(st, reloj)
	svc.WithOrderCanceller(orders.CancelarConDevolucion)
	return cicloEscenario{owner, st, empresa, usuario, conexion, llave, tienda, svc, orders, dec}
}

func (e cicloEscenario) tenant(t *testing.T) context.Context {
	t.Helper()
	ctx, soltar, err := e.app.AcquireTenant(context.Background(), e.empresa)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(soltar)
	return ctx
}

func (e cicloEscenario) cancelar(t *testing.T, evento, folio string) app.AvisoRecibido {
	t.Helper()
	cuerpo := avisoDeCancelacion(evento, e.tienda, folio)
	r, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
	})
	if err != nil {
		t.Fatalf("la cancelación de %s respondió error (la plataforma la reintentaría): %v", folio, err)
	}
	return r
}

// EL CLIENTE CANCELA DESPUÉS DE ACEPTADO: el pedido del POS se cancela con la devolución de lo que
// la plataforma cobró, sale del tablero y deja de ser venta. La venta cancelada es ingreso que no
// ocurrió (principio III): si el total la sigue sumando, el corte reporta dinero que Uber nunca
// va a depositar.
func TestUberCancelsAnAcceptedOrderAndItIsNoLongerASale(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "aceptado", fixedNow)
	ctx := e.tenant(t)
	id := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CA-1", fixedNow.Add(5*time.Minute))
	aceptado, err := e.svc.Aceptar(ctx, id, e.usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	sales := app.NewSalesService(e.app, clock)
	antes, err := sales.Summary(ctx, filtroBase(fixedNow))
	if err != nil {
		t.Fatal(err)
	}
	if !antes.Total.Equal(decimal.NewFromInt(120)) {
		t.Fatalf("antes de cancelar el total es %s; el escenario esperaba la venta de 120", antes.Total)
	}

	r := e.cancelar(t, "evt-ca-1", "CA-1")
	if r.CancelledOrderID != aceptado.ID {
		t.Fatalf("la cancelación de Uber no canceló el pedido del POS %d (dio %d): cocina lo sigue "+
			"preparando y «Entregar todo» lo cobra", aceptado.ID, r.CancelledOrderID)
	}
	var status, reason string
	if err := e.owner.Pool.QueryRow(context.Background(),
		`select status::text, coalesce(cancel_reason, '') from orders where id = $1`, aceptado.ID).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "cancelada" || reason != app.UberCancelledReason {
		t.Fatalf("el pedido del POS quedó %s / %q", status, reason)
	}

	despues, err := sales.Summary(ctx, filtroBase(fixedNow))
	if err != nil {
		t.Fatal(err)
	}
	if !despues.Total.IsZero() {
		t.Fatalf("la venta que Uber canceló sigue sumando %s al total de ventas: ingreso que no ocurrió", despues.Total)
	}
	// Lo que la plataforma cobró sale como devolución por SU método, una sola vez: es lo que deja el
	// neto de «Uber Eats en línea» en cero sin tocar el efectivo del cajón.
	if despues.Cancelled.Count != 1 || !despues.Refunded.Amount.Equal(decimal.NewFromInt(120)) {
		t.Fatalf("la venta cancelada quedó como %d cancelada(s) con %s devuelto; quería 1 y los 120 "+
			"que cobró la plataforma, una vez", despues.Cancelled.Count, despues.Refunded.Amount)
	}

	// La plataforma reintenta lo que no se confirma, y a veces lo que sí: el segundo aviso no
	// devuelve el dinero dos veces ni falla.
	if r2 := e.cancelar(t, "evt-ca-2", "CA-1"); r2.CancelledOrderID != 0 || r2.CancelledOrder.ID != 0 {
		t.Fatalf("el segundo aviso volvió a cancelar o a avisar el pedido: %+v", r2)
	}
	// La bitácora nombra a la plataforma como autora: quien aceptó el pedido no lo canceló.
	var actorKind, actorLabel string
	if err := e.owner.Pool.QueryRow(context.Background(), `
		select actor_kind::text, coalesce(actor_label, '') from audit_events
		 where order_id = $1 and action = 'order.cancelled'`, aceptado.ID).Scan(&actorKind, &actorLabel); err != nil {
		t.Fatal(err)
	}
	if actorKind != "platform" || actorLabel != "Uber Eats" {
		t.Fatalf("la bitácora atribuye la cancelación a %s %q; la hizo la plataforma", actorKind, actorLabel)
	}
	var devoluciones int
	if err := e.owner.Pool.QueryRow(context.Background(),
		`select count(*) from order_refunds where order_id = $1`, aceptado.ID).Scan(&devoluciones); err != nil {
		t.Fatal(err)
	}
	if devoluciones != 1 {
		t.Fatalf("la cancelación dejó %d devoluciones; quería 1", devoluciones)
	}
}

// CERRADOS DICE LO QUE NO SE ENTREGÓ, Y POR QUÉ. El vencido, el rechazado, el que canceló el
// cliente antes de decidir y el que canceló después de aceptado quedan a la vista de quien opera.
// El vencido no tiene aviso de la plataforma: se deriva de su plazo, con la misma hora del servicio
// que decide si todavía se puede aceptar.
func TestClosedListShowsWhatWasNotDeliveredAndWhy(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "cerrados", fixedNow)
	ctx := e.tenant(t)

	vencido := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CE-VENCIDO", fixedNow.Add(-time.Minute))
	vigente := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CE-VIGENTE", fixedNow.Add(5*time.Minute))
	rechazado := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CE-RECHAZADO", fixedNow.Add(5*time.Minute))
	cancelado := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CE-CANCELADO", fixedNow.Add(5*time.Minute))
	aceptado := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CE-ACEPTADO", fixedNow.Add(5*time.Minute))
	entregable := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "CE-VIVO", fixedNow.Add(5*time.Minute))
	if err := e.svc.Rechazar(ctx, rechazado, e.usuario, "too_busy"); err != nil {
		t.Fatal(err)
	}
	e.cancelar(t, "evt-ce-1", "CE-CANCELADO")
	if _, err := e.svc.Aceptar(ctx, aceptado, e.usuario); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Aceptar(ctx, entregable, e.usuario); err != nil {
		t.Fatal(err)
	}
	e.cancelar(t, "evt-ce-2", "CE-ACEPTADO")

	got, err := e.orders.PlatformOrdersNotDelivered(ctx)
	if err != nil {
		t.Fatal(err)
	}
	porID := map[int64]app.PlatformOrderNotDelivered{}
	for _, p := range got {
		porID[p.IncomingID] = p
	}
	want := map[int64]string{
		vencido:   domain.IncomingOutcomeExpired,
		rechazado: domain.IncomingOutcomeRejected,
		cancelado: domain.IncomingOutcomeCancelled,
		aceptado:  domain.IncomingOutcomeCancelledAfterAccept,
	}
	for id, outcome := range want {
		p, ok := porID[id]
		if !ok {
			t.Errorf("el pedido %d (%s) no aparece en Cerrados: se perdió sin rastro", id, outcome)
			continue
		}
		if p.Outcome != outcome || p.Platform != "Uber Eats" || p.DisplayID == "" {
			t.Errorf("el pedido %d salió %+v; quería %s", id, p, outcome)
		}
	}
	if p := porID[rechazado]; p.Reason != "Estamos saturados" {
		t.Errorf("el rechazado no dice por qué: %q", p.Reason)
	}
	if p := porID[aceptado]; p.OrderID == nil || p.Reason != app.UberCancelledReason {
		t.Errorf("el cancelado después de aceptar no lleva su pedido ni su motivo: %+v", p)
	}
	for _, id := range []int64{vigente, entregable} {
		if _, ok := porID[id]; ok {
			t.Errorf("el pedido %d sigue vivo y ya aparece como no entregado", id)
		}
	}
	if len(got) != len(want) {
		t.Errorf("Cerrados trae %d pedidos no entregados; quería %d", len(got), len(want))
	}
}

// AISLAMIENTO EN LOS TRES CASOS: lo que no se entregó de una empresa no se ve desde otra, ni con
// la conexión reciclada, ni sin empresa.
func TestPlatformOrdersNotDeliveredAreIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "aislado", fixedNow)
	otra := makeCompany(t, e.owner, "ciclo-aislado-otra")
	pendienteDirecto(t, e.owner, e.empresa, e.conexion, "AI-VENCIDO", fixedNow.Add(-time.Minute))
	if got, err := e.orders.PlatformOrdersNotDelivered(e.tenant(t)); err != nil || len(got) != 1 {
		t.Fatalf("la dueña ve %d (%v); quería 1", len(got), err)
	}
	inTheThreeCases(t, e.empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		got, _ := app.NewOrdersService(st, func() time.Time { return fixedNow }).PlatformOrdersNotDelivered(ctx)
		if len(got) != 0 {
			t.Fatalf("vio %d pedidos de otra empresa", len(got))
		}
	})
}

// UN PEDIDO DE $0 SE ACEPTA: un regalo, un 2x1 o un producto gratis en el menú de la
// plataforma. El pago automático iba con monto 0, el check de order_payments lo rechazaba y el
// Aceptar respondía 500 para siempre. Sin dinero no hay cobro que registrar: el pedido nace saldado.
func TestAZeroTotalPlatformOrderIsAcceptedWithoutAZeroPayment(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "cero", fixedNow)
	ctx := e.tenant(t)
	id := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "Z-1", fixedNow.Add(5*time.Minute))
	if _, err := e.owner.Pool.Exec(context.Background(), `update platform_incoming_orders set total = 0 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Aceptar(ctx, id, e.usuario)
	if err != nil {
		t.Fatalf("un pedido de plataforma de $0 no se pudo aceptar: %v", err)
	}
	var total decimal.Decimal
	var pagos int
	if err := e.owner.Pool.QueryRow(context.Background(), `
		select o.total, (select count(*) from order_payments p where p.order_id = o.id)
		  from orders o where o.id = $1`, got.ID).Scan(&total, &pagos); err != nil {
		t.Fatal(err)
	}
	if !total.IsZero() || pagos != 0 {
		t.Fatalf("el pedido de $0 quedó con total %s y %d pagos; quería 0 y ninguno", total, pagos)
	}
	if estado, _, _ := estadoDe(t, e.owner, id); estado != "aceptado" {
		t.Fatalf("el entrante quedó %q", estado)
	}
}

// NO SE LE CONFIRMA A LA PLATAFORMA LO QUE EL POS NO PUDO REGISTRAR. Se confirmaba
// primero y se registraba después: si lo segundo fallaba, la plataforma tenía el pedido aceptado,
// el cliente esperaba su comida y ninguna tableta lo tenía en cocina.
func TestThePlatformIsNotToldAboutAnOrderThePOSCouldNotRecord(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "orden", fixedNow)
	ctx := e.tenant(t)
	id := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "O-1", fixedNow.Add(5*time.Minute))
	// Sin el método de pago de la plataforma el POS no puede registrar el cobro.
	if _, err := e.owner.Pool.Exec(context.Background(), `
		update payment_methods set is_active = false
		 where company_id = $1 and delivery_platform_id in (select id from delivery_platforms where name = 'Uber Eats')`,
		e.empresa); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Aceptar(ctx, id, e.usuario); err == nil {
		t.Fatal("se aceptó sin poder registrar el cobro")
	}
	if n := e.decisor.decisiones.Load(); n != 0 {
		t.Fatalf("la plataforma recibió %d confirmaciones de un pedido que el POS no registró", n)
	}
	if estado, _, _ := estadoDe(t, e.owner, id); estado != "pendiente" {
		t.Fatalf("el entrante quedó %q", estado)
	}

	// Y si la plataforma no confirma, no queda nada del lado del POS.
	if _, err := e.owner.Pool.Exec(context.Background(), `update payment_methods set is_active = true where company_id = $1`, e.empresa); err != nil {
		t.Fatal(err)
	}
	e.decisor.niega = errors.New("la plataforma no respondió")
	if _, err := e.svc.Aceptar(ctx, id, e.usuario); !errors.Is(err, domain.ErrPlatformDidNotConfirm) {
		t.Fatalf("la plataforma no confirmó y el error fue %v; quería ErrPlatformDidNotConfirm", err)
	}
	var pedidos int
	if err := e.owner.Pool.QueryRow(context.Background(),
		`select count(*) from orders where platform_order_ref = 'O-1'`).Scan(&pedidos); err != nil {
		t.Fatal(err)
	}
	if pedidos != 0 {
		t.Fatalf("quedaron %d pedidos en el POS de algo que la plataforma no confirmó", pedidos)
	}
}

// SIN PEDIDOS NO ENTREGADOS, LA LISTA ES `[]` Y NO `null`: la pestaña hace `.map` sobre ella, y un
// `null` deja la pantalla en blanco con la API respondiendo 200. Va sobre el JSON crudo porque
// deserializar a Go borra justo esa diferencia.
func TestPlatformOrdersNotDeliveredIsAnEmptyArrayNotNull(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, Orders: app.NewOrdersService(st, clock)})
	r := httpapi.Router(config.Config{}, jm, h, st)
	u := makeUser(t, st, "admin_no_entregados", "admin")
	tok, err := jm.Issue(domain.User{ID: u, CompanyID: defaultCompanyID, Name: "Admin", Role: domain.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	w := do(t, r, http.MethodGet, "/api/v1/orders/platform-not-delivered", tok, nil, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("→ %d %s; quería 200 con items: []", w.Code, w.Body.String())
	}
}

// YA ENTREGADO, NO SE CANCELA SOLO, PERO SE AVISA. La comida ya salió: cancelarlo repondría
// inventario que no volvió. Se queda como está y la tableta avisa que la plataforma lo canceló, en
// vez de que el aviso se pierda en el log.
func TestAPlatformCancellationThePOSCannotApplyIsReported(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "entregado", fixedNow)
	ctx := e.tenant(t)
	id := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "EN-1", fixedNow.Add(5*time.Minute))
	aceptado, err := e.svc.Aceptar(ctx, id, e.usuario)
	if err != nil {
		t.Fatal(err)
	}
	// El entrante sembrado no trae renglones: se marca entregado directo, como quedaría al entregarlo.
	if _, err := e.owner.Pool.Exec(context.Background(),
		`update orders set status = 'entregada', completed_at = now() where id = $1`, aceptado.ID); err != nil {
		t.Fatalf("entregar: %v", err)
	}
	r := e.cancelar(t, "evt-en-1", "EN-1")
	if r.CancelledOrderID != 0 || !r.CancelledOrder.NotApplied || r.CancelledOrder.ID != aceptado.ID {
		t.Fatalf("la cancelación de un entregado dio %+v: quería avisar sin cancelarlo", r)
	}
	var status string
	if err := e.owner.Pool.QueryRow(context.Background(), `select status::text from orders where id = $1`, aceptado.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "entregada" {
		t.Fatalf("el entregado quedó %s", status)
	}
}

// UN AVISO DE CANCELACIÓN SIN LA FIRMA DE LA TIENDA NO TOCA NADA. Antes un aviso así a lo sumo
// apagaba un pendiente; ahora uno válido cancela un pedido aceptado con devolución, así que la
// barrera importa más: con la llave de otra tienda, el pedido sigue abierto y sin devoluciones.
func TestAnUnsignedCancellationDoesNotCancelAnAcceptedOrder(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "firma", fixedNow)
	ctx := e.tenant(t)
	id := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "FI-1", fixedNow.Add(5*time.Minute))
	aceptado, err := e.svc.Aceptar(ctx, id, e.usuario)
	if err != nil {
		t.Fatal(err)
	}
	cuerpo := avisoDeCancelacion("evt-fi-1", e.tienda, "FI-1")
	_, err = e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, "otra-llave-que-no-es-la-de-la-tienda"), Ambiente: "sandbox",
	})
	if !errors.Is(err, domain.ErrFirmaInvalida) {
		t.Fatalf("un aviso mal firmado dio %v; quería ErrFirmaInvalida", err)
	}
	var status string
	var devoluciones int
	if err := e.owner.Pool.QueryRow(context.Background(), `
		select o.status::text, (select count(*) from order_refunds r where r.order_id = o.id)
		  from orders o where o.id = $1`, aceptado.ID).Scan(&status, &devoluciones); err != nil {
		t.Fatal(err)
	}
	if status != "abierta" || devoluciones != 0 {
		t.Fatalf("un aviso sin firma dejó el pedido %s con %d devoluciones", status, devoluciones)
	}
}
