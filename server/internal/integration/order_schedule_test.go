//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

const scheduledV1 = `{"order":{"id":"ped-alergia","scheduled_order_target_delivery_time_range":
  {"start_time":"2026-09-17T14:15:00-06:00","end_time":"2026-09-17T14:45:00-06:00"}}}`

func receiveOrder(t *testing.T, e cicloEscenario, event string) app.PedidoPendiente {
	t.Helper()
	body := avisoDePedido(event, e.tienda)
	if _, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: body, Firma: domain.FirmarParaPrueba(body, e.llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("recibir: %v", err)
	}
	p, err := e.svc.Pendientes(e.tenant(t))
	if err != nil || len(p) != 1 {
		t.Fatalf("pendientes = %d, %v", len(p), err)
	}
	return p[0]
}

// La hora de un pedido programado llega a la tarjeta por aceptar, al tablero y a la comanda. Uber lo
// manda con el MISMO aviso que uno normal (medido el 2026-12-30), así que no basta con el tipo de aviso.
func TestScheduledTimeReachesTheCardTheBoardAndTheKitchen(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "hora-programada", fixedNow)
	e.decisor.detalle, e.decisor.horario = []byte(detalleConAlergia), []byte(scheduledV1)
	from := time.Date(2026, 9, 17, 20, 15, 0, 0, time.UTC)
	to := from.Add(30 * time.Minute)
	is := func(f, u *time.Time) bool { return f != nil && u != nil && f.Equal(from) && u.Equal(to) }

	p := receiveOrder(t, e, "evt-hora")
	ctx := e.tenant(t)
	common, err := app.NewIncomingOrdersService(e.svc).Pending(ctx)
	if err != nil || len(common) != 1 || !is(common[0].ScheduledFrom, common[0].ScheduledTo) {
		t.Fatalf("la tarjeta por aceptar no dice la hora: %+v %v", common, err)
	}
	accepted, err := e.svc.Aceptar(ctx, p.ID, e.usuario)
	if err != nil {
		t.Fatal(err)
	}
	orders := e.orders
	board, err := orders.Board(ctx)
	if err != nil || len(board) != 1 || !is(board[0].ScheduledFrom, board[0].ScheduledTo) {
		t.Errorf("el tablero no dice la hora: %+v %v", board, err)
	}
	view, err := orders.Detail(ctx, accepted.ID)
	if err != nil || !is(view.ScheduledFrom, view.ScheduledTo) {
		t.Errorf("la comanda no dice la hora: %+v %v", view, err)
	}
}

// Sin hora programada el campo no viaja, y si Uber no contesta la hora el pedido entra igual: perder un
// pedido ya cobrado es peor que no saber su hora.
func TestAnOrderWithoutScheduleStillComesIn(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*decisorFalso){
		"normal": func(d *decisorFalso) { d.horario = []byte(`{"order":{"id":"x"}}`) },
		"falla":  func(d *decisorFalso) { d.horarioFalla = errors.New("429") },
		"ilegible": func(d *decisorFalso) {
			d.horario = []byte(`{"order":{"scheduled_order_target_delivery_time_range":{"start_time":"x"}}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := nuevoCiclo(t, "sin-hora-"+name, fixedNow)
			e.decisor.detalle = []byte(detalleConAlergia)
			set(e.decisor)
			receiveOrder(t, e, "evt-sin-"+name)
			common, err := app.NewIncomingOrdersService(e.svc).Pending(e.tenant(t))
			raw, _ := json.Marshal(common)
			if err != nil || strings.Contains(string(raw), "scheduled") {
				t.Fatalf("%v %s", err, raw)
			}
		})
	}
}
