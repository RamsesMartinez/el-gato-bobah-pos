//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// CANCELAR EN UBER UN PEDIDO YA ACEPTADO (spec 114). Uber exige que la integración cancele con un
// motivo de su lista; antes el POS cancelaba solo aquí, Uber seguía esperando la comida y mandaba
// repartidor por nada. Primero el POS registra y al final, en la misma transacción, le confirma a
// Uber: si Uber no confirma, nada cambió.

// aceptadoDeUber deja un pedido de Uber aceptado en el POS.
func (e cicloEscenario) aceptadoDeUber(t *testing.T, folio string) (ctx context.Context, orderID int64) {
	t.Helper()
	ctx = e.tenant(t)
	id := pendienteDirecto(t, e.owner, e.empresa, e.conexion, folio, fixedNow.Add(5*time.Minute))
	a, err := e.svc.Aceptar(ctx, id, e.usuario)
	if err != nil {
		t.Fatalf("aceptar %s: %v", folio, err)
	}
	return ctx, a.ID
}

type estadoDelPedido struct {
	status, reason       string
	refunds, cancelAudit int
}

func (e cicloEscenario) estadoDe(t *testing.T, orderID int64) estadoDelPedido {
	t.Helper()
	var s estadoDelPedido
	if err := e.owner.Pool.QueryRow(context.Background(), `select status::text, coalesce(cancel_reason, ''),
		(select count(*) from order_refunds where order_id = $1),
		(select count(*) from audit_events where order_id = $1 and action = 'order.cancelled')
		from orders where id = $1`, orderID).Scan(&s.status, &s.reason, &s.refunds, &s.cancelAudit); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCancellingAnUberOrderTellsUberWithTheChosenReason(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "cancela-pos", fixedNow)
	ctx, id := e.aceptadoDeUber(t, "CP-1")

	err := e.svc.CancelPOSOrder(ctx, app.CancelacionCmd{OrderID: id, ActorID: e.usuario, Devolver: true,
		PlatformReason: "other", PlatformReasonDetails: "Se descompuso la máquina"})
	if err != nil {
		t.Fatalf("cancelar: %v", err)
	}
	if n := e.decisor.cancelaciones.Load(); n != 1 {
		t.Fatalf("Uber recibió %d cancelaciones; quería 1", n)
	}
	if e.decisor.ultimaCancelacion != [2]string{"OTHER", "Se descompuso la máquina"} {
		t.Fatalf("Uber recibió %v", e.decisor.ultimaCancelacion)
	}
	got := e.estadoDe(t, id)
	if got.status != "cancelada" || got.reason != "Otro motivo: Se descompuso la máquina" || got.refunds != 1 || got.cancelAudit != 1 {
		t.Fatalf("el pedido quedó %+v", got)
	}

	// Uber avisa después que el pedido se canceló (o falló, con 1.0.0): no hay segunda devolución, ni
	// segundo registro, ni aviso a la tableta.
	for i, tipo := range []string{"orders.cancel", "orders.failure"} {
		r := e.avisoDeTipo(t, tipo, fmt.Sprintf("evt-cp-%d", i), "CP-1")
		if r.CancelledOrderID != 0 || r.CancelledOrder.ID != 0 {
			t.Fatalf("%s después de cancelar desde el POS volvió a cancelar o avisó: %+v", tipo, r)
		}
	}
	if after := e.estadoDe(t, id); after.refunds != 1 || after.cancelAudit != 1 {
		t.Fatalf("el aviso posterior dejó %+v", after)
	}
}

func TestAnUberCancellationThatUberDoesNotConfirmChangesNothing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		nombre string
		falla  error
		want   error
	}{
		{"no-responde", fmt.Errorf("%w: HTTP 503", domain.ErrPlatformDidNotConfirm), domain.ErrPlatformDidNotConfirm},
		{"ya-no-se-puede", fmt.Errorf("%w: HTTP 404", domain.ErrPlatformCancelRefused), domain.ErrPlatformCancelRefused},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			e := nuevoCiclo(t, "nc-"+c.nombre, fixedNow)
			ctx, id := e.aceptadoDeUber(t, "NC-"+c.nombre)
			e.decisor.cancelFalla = c.falla
			antes := e.estadoDe(t, id)
			err := e.svc.CancelPOSOrder(ctx, app.CancelacionCmd{OrderID: id, ActorID: e.usuario, Devolver: true, PlatformReason: "too_busy"})
			if !errors.Is(err, c.want) {
				t.Fatalf("error %v; quería %v", err, c.want)
			}
			if got := e.estadoDe(t, id); got != antes {
				t.Fatalf("Uber no confirmó y el pedido cambió: %+v → %+v", antes, got)
			}
		})
	}
}

func TestWhatThePOSCannotCancelNeverReachesUber(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "nc-entregado", fixedNow)
	ctx, id := e.aceptadoDeUber(t, "NE-1")
	if _, err := e.owner.Pool.Exec(context.Background(),
		`update orders set status = 'entregada', completed_at = now() where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.CancelPOSOrder(ctx, app.CancelacionCmd{OrderID: id, ActorID: e.usuario, Devolver: true, PlatformReason: "too_busy"}); err == nil {
		t.Fatal("se canceló un pedido entregado")
	}
	if n := e.decisor.cancelaciones.Load(); n != 0 {
		t.Fatalf("Uber recibió %d cancelaciones de un pedido que el POS no cancela: allá queda cancelado y aquí vivo", n)
	}
}

func TestAnUberOrderNeedsAReasonFromTheList(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "sin-motivo", fixedNow)
	ctx, id := e.aceptadoDeUber(t, "SM-1")
	for _, cmd := range []app.CancelacionCmd{
		{OrderID: id, ActorID: e.usuario, Devolver: true, Motivo: "texto libre"},
		{OrderID: id, ActorID: e.usuario, Devolver: true, PlatformReason: "OUT_OF_ITEMS"},
		{OrderID: id, ActorID: e.usuario, Devolver: true, PlatformReason: "other"},
	} {
		if err := e.svc.CancelPOSOrder(ctx, cmd); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%+v: error %v; quería validación", cmd, err)
		}
	}
	if n := e.decisor.cancelaciones.Load(); n != 0 {
		t.Fatalf("Uber recibió %d cancelaciones sin motivo válido", n)
	}
	if got := e.estadoDe(t, id); got.status == "cancelada" {
		t.Fatal("se canceló sin motivo de Uber")
	}
}

func TestTwoTabletsCancellingTheSameUberOrderTellUberOnce(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "dos-tabletas", fixedNow)
	_, id := e.aceptadoDeUber(t, "DT-1")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() {
			errs[i] = e.svc.CancelPOSOrder(e.tenant(t), app.CancelacionCmd{OrderID: id, ActorID: e.usuario, Devolver: true, PlatformReason: "kitchen_closed"})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("quería una cancelación y un conflicto: %v / %v", errs[0], errs[1])
	}
	if n := e.decisor.cancelaciones.Load(); n != 1 {
		t.Fatalf("Uber recibió %d cancelaciones", n)
	}
	if got := e.estadoDe(t, id); got.refunds != 1 {
		t.Fatalf("quedaron %d devoluciones", got.refunds)
	}
}

// Un pedido que no entró por la API de Uber se cancela como siempre, aunque llegue un motivo de Uber.
func TestACounterOrderCancelsAsAlwaysWithoutCallingUber(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	orders := app.NewOrdersService(st, clock)
	ord, _, cajero := pedidoEnCurso(t, st, orders, "mostrador-114", false)
	dec := &decisorFalso{}
	svc := app.NewPedidosDePlataformaService(st, fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": dec}},
		signingKeyCipher, "sandbox", clock)
	svc.WithOrderCanceller(orders.CancelarConDevolucion)
	if err := svc.CancelPOSOrder(context.Background(), app.CancelacionCmd{OrderID: ord.ID, ActorID: cajero,
		Motivo: "El cliente se arrepintió", PlatformReason: "too_busy"}); err != nil {
		t.Fatalf("cancelar: %v", err)
	}
	if n := dec.cancelaciones.Load(); n != 0 {
		t.Fatalf("un pedido de mostrador llamó %d veces a Uber", n)
	}
	var status, reason string
	if err := st.Pool.QueryRow(context.Background(), `select status::text, coalesce(cancel_reason, '') from orders where id = $1`, ord.ID).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "cancelada" || reason != "El cliente se arrepintió" {
		t.Fatalf("quedó %s / %q", status, reason)
	}
}

// El pedido entrante del pedido del POS se lee con RLS: otra empresa, conexión reciclada y sin
// empresa no lo alcanzan, y entonces el pedido no existe para ellas.
func TestTheAcceptedIncomingOfAnOrderIsIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "aislado-cancela", fixedNow)
	_, id := e.aceptadoDeUber(t, "AC-1")
	otra := makeCompany(t, e.owner, "ciclo-aislado-cancela-otra")
	inTheThreeCases(t, e.empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		if _, err := st.QC(ctx).GetAcceptedIncomingByOrder(ctx, &id); err == nil {
			t.Fatal("vio el pedido entrante de otra empresa")
		}
	})
}

// CABLEADO: cancelar sigue detrás de orders.cancel y el handler pasa el motivo de Uber.
func TestCancellingAnUberOrderOverHTTP(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "http-cancela", fixedNow)
	_, id := e.aceptadoDeUber(t, "HC-1")
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	svc := app.NewPedidosDePlataformaService(e.owner, fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": e.decisor}},
		signingKeyCipher, "sandbox", func() time.Time { return fixedNow })
	orders := app.NewOrdersService(e.owner, func() time.Time { return fixedNow })
	svc.WithOrderCanceller(orders.CancelarConDevolucion)
	r := httpapi.Router(config.Config{}, jm, httpapi.NewHandlers(httpapi.Deps{JWT: jm, Orders: orders, PedidosPlataforma: svc, Broker: realtime.NewBroker()}), e.owner)
	token := func(username, role string) string {
		uid := makeUserIn(t, e.owner, e.empresa, username, role)
		tok, err := jm.Issue(domain.User{ID: uid, CompanyID: e.empresa, Name: username, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	body, _ := json.Marshal(map[string]any{"devolver": true, "platformReason": "out_of_items"})
	path := fmt.Sprintf("/api/v1/orders/%d/cancel", id)
	if rr := do(t, r, http.MethodPost, path, token("cajera-http-cancela", "cajero"), body, "application/json"); rr.Code != http.StatusForbidden {
		t.Fatalf("sin permiso respondió %d", rr.Code)
	}
	if n := e.decisor.cancelaciones.Load(); n != 0 {
		t.Fatalf("sin permiso llegó a Uber %d veces", n)
	}
	if rr := do(t, r, http.MethodPost, path, token("gerente-http-cancela", "gerente"), body, "application/json"); rr.Code != http.StatusNoContent {
		t.Fatalf("con permiso respondió %d: %s", rr.Code, rr.Body)
	}
	if e.decisor.ultimaCancelacion[0] != "OUT_OF_ITEMS" {
		t.Fatalf("Uber recibió %v", e.decisor.ultimaCancelacion)
	}
}

// avisoDeTipo manda un aviso firmado de cancelación con el tipo dado: `orders.cancel` (la versión de
// avisos de hoy) u `orders.failure` (la 1.0.0).
func (e cicloEscenario) avisoDeTipo(t *testing.T, tipo, evento, folio string) app.AvisoRecibido {
	t.Helper()
	cuerpo, _ := json.Marshal(map[string]any{
		"event_type": tipo, "event_id": evento,
		"meta": map[string]any{"user_id": e.tienda, "resource_id": folio, "status": "pos"},
	})
	r, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
	})
	if err != nil {
		t.Fatalf("%s de %s respondió error (la plataforma lo reintentaría): %v", tipo, folio, err)
	}
	return r
}
