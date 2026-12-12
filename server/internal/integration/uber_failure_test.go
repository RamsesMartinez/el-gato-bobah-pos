//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// EL AVISO DE PEDIDO FALLIDO (spec 114). Con webhooks_version 1.0.0 Uber deja de mandar
// `orders.cancel` y manda `orders.failure`; Uber exige soportarlo para verificar la integración. Hace
// exactamente lo mismo que la cancelación en sus cuatro casos.

func TestOrdersFailureDoesWhatOrdersCancelDoes(t *testing.T) {
	t.Parallel()
	t.Run("pendiente: deja de sonar", func(t *testing.T) {
		e := nuevoCiclo(t, "fallo-pend", fixedNow)
		pendienteDirecto(t, e.owner, e.empresa, e.conexion, "FP-1", fixedNow.Add(5*time.Minute))
		if r := e.avisoDeTipo(t, "orders.failure", "evt-fp-1", "FP-1"); !r.Cambio {
			t.Fatalf("el fallido de un pendiente no cambió «Por aceptar»: %+v", r)
		}
		if p, _ := e.svc.Pendientes(e.tenant(t)); len(p) != 0 {
			t.Fatal("el pedido fallido sigue sonando")
		}
	})
	t.Run("aceptado: se cancela con devolución", func(t *testing.T) {
		e := nuevoCiclo(t, "fallo-acep", fixedNow)
		_, id := e.aceptadoDeUber(t, "FA-1")
		r := e.avisoDeTipo(t, "orders.failure", "evt-fa-1", "FA-1")
		if r.CancelledOrderID != id {
			t.Fatalf("el fallido no canceló el pedido del POS: %+v", r)
		}
		if got := e.estadoDe(t, id); got.status != "cancelada" || got.reason != app.UberCancelledReason || got.refunds != 1 {
			t.Fatalf("quedó %+v", got)
		}
		// Repetido: Uber reintenta lo que no se le confirma; el segundo no hace nada.
		if r2 := e.avisoDeTipo(t, "orders.failure", "evt-fa-1", "FA-1"); r2.CancelledOrderID != 0 || !r2.Duplicate {
			t.Fatalf("el fallido repetido hizo algo: %+v", r2)
		}
		if got := e.estadoDe(t, id); got.refunds != 1 {
			t.Fatalf("quedaron %d devoluciones", got.refunds)
		}
	})
	t.Run("desconocido: su pedido tardío no suena", func(t *testing.T) {
		e := nuevoCiclo(t, "fallo-desc", fixedNow)
		e.decisor.detalle = []byte(detalleConAlergia)
		e.avisoDeTipo(t, "orders.failure", "evt-fd-1", "ped-alergia")
		cuerpo := avisoDePedido("evt-fd-2", e.tienda)
		if _, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
			Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
		}); err != nil {
			t.Fatal(err)
		}
		if p, _ := e.svc.Pendientes(e.tenant(t)); len(p) != 0 {
			t.Fatal("el pedido que Uber ya dio por fallido entró a sonar")
		}
	})
}

// Con 1.0.0 llegan los pedidos programados con su propio tipo: entran como cualquier pedido nuevo.
func TestAScheduledOrderNoticeComesInAsANewOrder(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "programado", fixedNow)
	e.decisor.detalle = []byte(detalleConAlergia)
	cuerpo, _ := json.Marshal(map[string]any{
		"event_type": "orders.scheduled.notification", "event_id": "evt-prog-1",
		"meta":          map[string]any{"user_id": e.tienda, "resource_id": "ped-alergia", "status": "pos"},
		"resource_href": "https://test-api.uber.com/v1/delivery/order/ped-alergia",
	})
	r, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
	})
	if err != nil || !r.PedidoNuevo {
		t.Fatalf("el pedido programado no entró: %+v %v", r, err)
	}
	if p, _ := e.svc.Pendientes(e.tenant(t)); len(p) != 1 || len(p[0].Lines) != 2 {
		t.Fatalf("pendientes: %+v", p)
	}
}
