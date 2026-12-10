//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// EL AVISO DE «LISTO» Y EL SEGUIMIENTO DEL REPARTIDOR (spec 109).
//
// El dueño entregó y cobró un pedido de prueba de Uber y en la app del cliente seguía «Preparando
// tu pedido…»: el POS nunca le decía nada a la plataforma después de aceptar. Estas pruebas fijan
// que el aviso sale una vez por pedido, sin trabar la entrega, y que el seguimiento se guarda.

// reloj es un reloj que la prueba adelanta. Arranca en la hora real: la entrega marca
// `completed_at` con el reloj de la base, y el barrido mira los últimos 15 minutos.
type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) now() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *reloj) avanza(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

type alertasCapturadas struct {
	mu    sync.Mutex
	todas []domain.ServerAlert
}

func (a *alertasCapturadas) report(x domain.ServerAlert) {
	a.mu.Lock()
	a.todas = append(a.todas, x)
	a.mu.Unlock()
}
func (a *alertasCapturadas) n() int { a.mu.Lock(); defer a.mu.Unlock(); return len(a.todas) }

type escenarioListo struct {
	cicloEscenario
	reloj   *reloj
	svc     *app.PlatformFulfillmentService
	alertas *alertasCapturadas
}

func nuevoListo(t *testing.T, nombre string) escenarioListo {
	t.Helper()
	r := &reloj{t: time.Now()}
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "listo-"+nombre)
	usuario := makeUserIn(t, owner, empresa, "cajera-listo-"+nombre, "cajero")
	llave := "llave-listo-" + nombre + "-suficientemente-larga"
	tienda := "tienda-listo-" + nombre
	conexion := tiendaConLlave(t, owner, empresa, tienda, llave)
	st := appRoleStore(t)
	dec := &decisorFalso{detalle: []byte(detalleDeUnPedido)}
	clients := fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": dec}}
	pedidos := app.NewPedidosDePlataformaService(st, clients, signingKeyCipher, "sandbox", r.now)
	orders := app.NewOrdersService(st, r.now)
	pedidos.WithOrderCanceller(orders.CancelarConDevolucion)
	alertas := &alertasCapturadas{}
	svc := app.NewPlatformFulfillmentService(st, clients, "pruebas", r.now)
	svc.WithAlerts(alertas.report)
	return escenarioListo{
		cicloEscenario: cicloEscenario{owner, st, empresa, usuario, conexion, llave, tienda, pedidos, orders, dec},
		reloj:          r, svc: svc, alertas: alertas,
	}
}

// aceptado siembra un pedido de Uber con un platillo de dos piezas y lo acepta. Devuelve el id del
// pedido entrante y el del pedido del POS.
func (e escenarioListo) aceptado(t *testing.T, folio string) (entrante, pedido int64) {
	t.Helper()
	entrante = pendienteDirecto(t, e.owner, e.empresa, e.conexion, folio, e.reloj.now().Add(5*time.Minute))
	sembrarRenglonEntrante(t, e.cicloEscenario, entrante, nil, folio+"-x", "Bubble tea", "2", "60", nil, nil)
	// La conexión se suelta al terminar: una prueba que acepta muchos agotaría el pool.
	ctx, soltar, err := e.app.AcquireTenant(context.Background(), e.empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()
	a, err := e.cicloEscenario.svc.Aceptar(ctx, entrante, e.usuario)
	if err != nil {
		t.Fatalf("aceptar %s: %v", folio, err)
	}
	return entrante, a.ID
}

// sinEntranteAceptado deja un pedido del POS sin pedido entrante aceptado: lo que tiene un pedido
// del mostrador o uno de plataforma capturado a mano. (Armar uno de mostrador aquí exige caja y
// catálogo de esta empresa; para lo que se prueba basta que no haya fila `aceptado`.)
func (e escenarioListo) sinEntranteAceptado(t *testing.T, folio string) int64 {
	t.Helper()
	entrante, pedido := e.aceptado(t, folio)
	if _, err := e.owner.Pool.Exec(context.Background(), `update platform_incoming_orders
		set state = 'cancelado', decided_by = null where id = $1`, entrante); err != nil {
		t.Fatal(err)
	}
	return pedido
}

func (e escenarioListo) pasada(t *testing.T) {
	t.Helper()
	if err := e.svc.Pass(context.Background(), e.empresa); err != nil {
		t.Fatalf("pasada: %v", err)
	}
}

type estadoListo struct {
	state    string
	attempts int
	sent     bool
	next     *time.Time
}

func (e escenarioListo) listo(t *testing.T, entrante int64) estadoListo {
	t.Helper()
	var s estadoListo
	var sentAt *time.Time
	if err := e.owner.Pool.QueryRow(context.Background(), `
		select coalesce(ready_state::text, ''), ready_attempts, ready_sent_at, ready_next_at
		  from platform_incoming_orders where id = $1`, entrante).Scan(&s.state, &s.attempts, &sentAt, &s.next); err != nil {
		t.Fatal(err)
	}
	s.sent = sentAt != nil
	return s
}

func TestDeliveringAnAPIOrderTellsThePlatformItIsReadyOnce(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "una-vez")
	entrante, pedido := e.aceptado(t, "LS-1")

	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 0 {
		t.Fatalf("se avisó «listo» de un pedido que sigue en preparación (%d avisos)", n)
	}
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 1 {
		t.Fatalf("entregar el pedido mandó %d avisos de listo; quería 1", n)
	}
	if s := e.listo(t, entrante); s.state != "sent" || !s.sent || s.attempts != 1 {
		t.Fatalf("el aviso quedó %+v", s)
	}
	// La siguiente pasada, otra tableta que entrega de nuevo (no-op) o un reinicio: no se repite.
	_ = e.orders.DeliverAll(e.tenant(t), pedido)
	e.reloj.avanza(time.Minute)
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 1 {
		t.Fatalf("el aviso salió %d veces", n)
	}
}

func TestAPartialDeliveryIsNotReadyUntilTheLastPiece(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "parcial")
	_, pedido := e.aceptado(t, "LS-2")
	ctx := e.tenant(t)
	view, err := e.orders.Detail(ctx, pedido)
	if err != nil || len(view.Lines) != 1 {
		t.Fatalf("detalle: %v (%d renglones)", err, len(view.Lines))
	}
	linea := view.Lines[0].ID
	if err := e.orders.DeliverLine(ctx, pedido, linea, decimal.NewFromInt(1)); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 0 {
		t.Fatalf("salió una de dos piezas y ya se avisó «listo» (%d)", n)
	}
	if err := e.orders.DeliverLine(ctx, pedido, linea, decimal.NewFromInt(1)); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 1 {
		t.Fatalf("con la última pieza salieron %d avisos; quería 1", n)
	}
}

func TestOnlyOrdersThatCameThroughTheAPIAreAnnounced(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "solo-api")
	ctx := e.tenant(t)
	local := e.sinEntranteAceptado(t, "LS-LOCAL")
	if err := e.orders.DeliverAll(ctx, local); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 0 {
		t.Fatalf("se le avisó a la plataforma de un pedido que no vino de ella (%d)", n)
	}
}

func TestAnOrderThePlatformCancelledIsNeitherAnnouncedNorTracked(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "cancelado")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	entrante, _ := e.aceptado(t, "LS-3")
	// Uber cancela el pedido ya aceptado: su fila entrante SIGUE `aceptado`; lo que cambia es el pedido del POS.
	e.cancelar(t, "evt-ls-3", "LS-3")
	e.pasada(t)
	if n := e.decisor.consultas.Load(); n != 0 {
		t.Fatalf("se consultó el repartidor de un pedido cancelado (%d)", n)
	}
	if s := e.listo(t, entrante); s.state != "" {
		t.Fatalf("un pedido cancelado quedó con aviso %q", s.state)
	}
}

func TestAnOldDeliveryIsNotAnnouncedAfterTheUpgrade(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "viejo")
	entrante, pedido := e.aceptado(t, "LS-4")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	// Como si se hubiera entregado antes de subir la versión: hace 20 minutos.
	if _, err := e.owner.Pool.Exec(context.Background(),
		`update orders set completed_at = now() - interval '20 minutes' where id = $1`, pedido); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if s := e.listo(t, entrante); s.state != "" || e.decisor.listos.Load() != 0 {
		t.Fatalf("un pedido entregado antes de subir recibió aviso: %+v", s)
	}
}

func TestAFailingPlatformIsRetriedAndThenReportedToUs(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "reintento")
	e.decisor.listoFalla = errors.New("uber: la plataforma no respondió")
	entrante, pedido := e.aceptado(t, "LS-5")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatalf("una plataforma caída trabó la entrega en el POS: %v", err)
	}
	e.pasada(t)
	s := e.listo(t, entrante)
	if s.state != "pending" || s.attempts != 1 || s.next == nil || !s.next.After(e.reloj.now()) {
		t.Fatalf("tras el primer fallo el aviso quedó %+v; quería pendiente con reintento futuro", s)
	}
	// Antes de su turno no se reintenta.
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 1 {
		t.Fatalf("se reintentó antes de tiempo (%d llamadas)", n)
	}
	for i := 0; i < 20 && e.listo(t, entrante).state == "pending"; i++ {
		e.reloj.avanza(11 * time.Minute)
		e.pasada(t)
	}
	if s := e.listo(t, entrante); s.state != "failed" || s.attempts != 8 {
		t.Fatalf("el aviso terminó %+v; quería failed tras 8 intentos", s)
	}
	if e.alertas.n() != 1 {
		t.Fatalf("al rendirse salieron %d correos; quería 1", e.alertas.n())
	}
	e.reloj.avanza(time.Hour)
	e.pasada(t)
	if n := e.decisor.listos.Load(); n != 8 || e.alertas.n() != 1 {
		t.Fatalf("después de rendirse siguió intentando (%d) o avisando (%d)", n, e.alertas.n())
	}
}

func TestAPermanentRejectionStopsAtOnce(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "definitivo")
	e.decisor.listoFalla = domain.ErrPlatformRejectedPermanently
	entrante, pedido := e.aceptado(t, "LS-6")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if s := e.listo(t, entrante); s.state != "failed" || e.alertas.n() != 1 {
		t.Fatalf("un rechazo definitivo quedó %+v con %d correos", s, e.alertas.n())
	}
}

func TestAPlatformWithoutTheFeatureIsNotAFailure(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "sin-funcion")
	e.decisor.listoFalla = domain.ErrPlatformFeatureUnsupported
	entrante, pedido := e.aceptado(t, "LS-7")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	e.reloj.avanza(time.Hour)
	e.pasada(t)
	if s := e.listo(t, entrante); s.state != "unsupported" || e.alertas.n() != 0 || e.decisor.listos.Load() != 1 {
		t.Fatalf("una plataforma sin la función quedó %+v, %d correos, %d llamadas", s, e.alertas.n(), e.decisor.listos.Load())
	}
}

// DOS PROCESOS DE LA API (subida azul/verde) NO MANDAN EL MISMO AVISO DOS VECES.
func TestTwoProcessesSendTheReadyNoticeOnce(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "dos-procesos")
	e.decisor.mientrasListo = func() { time.Sleep(300 * time.Millisecond) }
	_, pedido := e.aceptado(t, "LS-8")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	otro := app.NewPlatformFulfillmentService(appRoleStore(t),
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": e.decisor}}, "pruebas", e.reloj.now)
	var wg sync.WaitGroup
	for _, s := range []*app.PlatformFulfillmentService{e.svc, otro} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Pass(context.Background(), e.empresa); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := e.decisor.listos.Load(); n != 1 {
		t.Fatalf("dos procesos mandaron %d avisos de listo; quería 1", n)
	}
}

// UNA LLAMADA LENTA QUE PERDIÓ EL CANDADO NO PISA LO QUE OTRO PROCESO YA RESOLVIÓ.
func TestASlowCallThatLostTheLeaseDoesNotOverwriteTheOutcome(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "cerco")
	entrante, pedido := e.aceptado(t, "LS-9")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	bueno := &decisorFalso{}
	otro := app.NewPlatformFulfillmentService(appRoleStore(t),
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": bueno}}, "pruebas", e.reloj.now)
	// El proceso lento falla definitivamente, pero mientras «espera» a Uber pasa el candado y otro
	// proceso lo reclama y lo manda bien.
	e.decisor.listoFalla = domain.ErrPlatformRejectedPermanently
	e.decisor.mientrasListo = func() {
		e.reloj.avanza(61 * time.Second)
		if err := otro.Pass(context.Background(), e.empresa); err != nil {
			t.Error(err)
		}
	}
	e.pasada(t)
	if s := e.listo(t, entrante); s.state != "sent" {
		t.Fatalf("el desenlace tardío pisó el envío: quedó %q", s.state)
	}
	if e.alertas.n() != 0 {
		t.Fatalf("salió un correo de un aviso que sí se envió")
	}
}

// UNA PASADA RECLAMA A LO MÁS UN LOTE, Y LOS CANCELADOS NO TAPAN LA COLA (revisión de código). La
// subconsulta con `skip locked` se podía volver a ejecutar por cada fila y reclamar todos los
// pendientes de golpe: atendidos en serie, el candado de los últimos vencía antes de mandarlos y otro
// proceso los mandaba otra vez. Y un aviso cuyo pedido se canceló después se quedaba `pending` para
// siempre, primero en la fila: con un lote de ésos, ningún aviso bueno volvía a salir.
func TestClaimsAreBatchedAndCancelledOrdersDoNotClogTheQueue(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "lote")
	ahora := e.reloj.now()
	ctx := e.tenant(t)
	var cancelados []int64
	for i := range 6 {
		ent, ped := e.aceptado(t, "LT-C"+itoa(i))
		if _, err := e.owner.Pool.Exec(context.Background(), `update orders set status = 'cancelada', cancel_reason = 'prueba', cancelled_at = now(), cancelled_by = $2 where id = $1`, ped, e.usuario); err != nil {
			t.Fatal(err)
		}
		cancelados = append(cancelados, ent)
	}
	var buenos []int64
	for i := range 7 {
		ent, _ := e.aceptado(t, "LT-B"+itoa(i))
		buenos = append(buenos, ent)
	}
	// Todos pendientes; los cancelados, más viejos (primeros en la fila).
	for i, ent := range append(cancelados, buenos...) {
		if _, err := e.owner.Pool.Exec(context.Background(), `update platform_incoming_orders
			set ready_state = 'pending', ready_requested_at = $2, ready_next_at = $2 where id = $1`,
			ent, ahora.Add(-time.Hour+time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := e.app.QC(ctx).ClaimDuePlatformReady(ctx, db.ClaimDuePlatformReadyParams{Now: ahora, LeaseUntil: ahora.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) == 0 || len(claimed) > 5 {
		t.Fatalf("un reclamo tomó %d avisos; el lote es de 5 (y no cero: los cancelados no deben taparlo)", len(claimed))
	}
	for _, c := range claimed {
		for _, x := range cancelados {
			if c.ID == x {
				t.Fatal("se reclamó el aviso de un pedido cancelado")
			}
		}
	}
	// La pasada cierra los de pedidos cancelados para que dejen de ocupar la fila.
	e.pasada(t)
	for _, x := range cancelados {
		if s := e.listo(t, x); s.state != "cancelled" {
			t.Fatalf("el aviso de un pedido cancelado quedó %q", s.state)
		}
	}
}

// UN PROCESO QUE MUERE A MEDIA LLAMADA NO REINTENTA PARA SIEMPRE: el intento se contó al reclamar, y
// pasado el tope se rinde sin volver a llamar.
func TestAPoisonNoticeGivesUpWithoutCallingAgain(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "veneno")
	entrante, _ := e.aceptado(t, "LS-17")
	if _, err := e.owner.Pool.Exec(context.Background(), `update platform_incoming_orders
		set ready_state = 'pending', ready_requested_at = $2, ready_next_at = $2, ready_attempts = 8 where id = $1`,
		entrante, e.reloj.now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if s := e.listo(t, entrante); s.state != "failed" || e.decisor.listos.Load() != 0 || e.alertas.n() != 1 {
		t.Fatalf("un aviso con los intentos agotados quedó %+v tras %d llamadas y %d correos", s, e.decisor.listos.Load(), e.alertas.n())
	}
}

// UN ESTADO QUE EL POS NO CONOCE NO BORRA EL ÚLTIMO QUE SÍ CONOCÍA (revisión de código).
func TestAnUnknownDeliveryStateKeepsTheLastKnownOne(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "desconocido")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	entrante, _ := e.aceptado(t, "LS-18")
	e.pasada(t)
	e.decisor.seguimiento = mustFixture(t, "estado_desconocido")
	e.reloj.avanza(time.Minute)
	e.pasada(t)
	if s := e.seguimiento(t, entrante); s.state != "to_pickup" || s.courier != "Repartidor" || s.ended != nil {
		t.Fatalf("un estado desconocido dejó %+v", s)
	}
}

func mustFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../domain/testdata/uber_tracking_" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type estadoSeguimiento struct {
	state, courier, vehicle string
	eta, stateAt, ended     *time.Time
}

func (e escenarioListo) seguimiento(t *testing.T, entrante int64) estadoSeguimiento {
	t.Helper()
	var s estadoSeguimiento
	if err := e.owner.Pool.QueryRow(context.Background(), `
		select coalesce(delivery_state::text, ''), coalesce(courier_name, ''), coalesce(courier_vehicle, ''),
		       pickup_eta, delivery_state_at, tracking_ended_at
		  from platform_incoming_orders where id = $1`, entrante).Scan(
		&s.state, &s.courier, &s.vehicle, &s.eta, &s.stateAt, &s.ended); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTheCourierIsTrackedOncePerMinuteUntilTheDeliveryEnds(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "seguimiento")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	entrante, _ := e.aceptado(t, "LS-10")

	e.pasada(t)
	s := e.seguimiento(t, entrante)
	if s.state != "to_pickup" || s.courier != "Repartidor" || s.vehicle != "Marca Modelo rojo" || s.eta == nil || s.stateAt == nil {
		t.Fatalf("la pasada guardó %+v", s)
	}
	primero := *s.stateAt

	e.reloj.avanza(30 * time.Second)
	e.pasada(t)
	if n := e.decisor.consultas.Load(); n != 1 {
		t.Fatalf("se consultó %d veces en menos de un minuto", n)
	}
	e.reloj.avanza(30 * time.Second)
	e.pasada(t)
	if n := e.decisor.consultas.Load(); n != 2 {
		t.Fatalf("pasado el minuto no se volvió a consultar (%d)", n)
	}
	if s := e.seguimiento(t, entrante); !s.stateAt.Equal(primero) {
		t.Fatal("el mismo estado movió la hora del último cambio: se perdería cuándo llegó a ese estado")
	}

	// La plataforma deja de responder: se queda el último estado conocido.
	e.decisor.seguimientoFalla = errors.New("uber: la plataforma no respondió")
	e.reloj.avanza(time.Minute)
	e.pasada(t)
	if s := e.seguimiento(t, entrante); s.state != "to_pickup" {
		t.Fatalf("una falla de la plataforma borró el estado: %+v", s)
	}

	e.decisor.seguimientoFalla = nil
	e.decisor.seguimiento = mustFixture(t, "entregado")
	e.reloj.avanza(time.Minute)
	e.pasada(t)
	s = e.seguimiento(t, entrante)
	if s.state != "delivered" || s.ended == nil || !s.stateAt.After(primero) {
		t.Fatalf("la entrega terminada quedó %+v", s)
	}
	antes := e.decisor.consultas.Load()
	e.reloj.avanza(5 * time.Minute)
	e.pasada(t)
	if e.decisor.consultas.Load() != antes {
		t.Fatal("se siguió consultando una entrega terminada")
	}
}

// ACEPTADO AQUÍ, CANCELADO ALLÁ, SIN AVISO (medido en la tienda de prueba el 2026-12-10: 28 de 35
// pedidos aceptados aparecen DENIED después). El POS deja constancia y nos avisa una vez; no
// reescribe el pedido, su cobro ni el inventario por una lectura que todavía no se entiende.
func TestAnOrderThePlatformCancelledSilentlyIsReportedNotRewritten(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "cancelado-alla")
	e.decisor.seguimiento = []byte(`{"current_state":"DENIED","type":"DELIVERY_BY_UBER","deliveries":[]}`)
	entrante, pedido := e.aceptado(t, "LS-16")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	var totalAntes string
	if err := e.owner.Pool.QueryRow(context.Background(), `select total::text from orders where id = $1`, pedido).Scan(&totalAntes); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	var cancelledAt *time.Time
	var status, total string
	var pagos int
	if err := e.owner.Pool.QueryRow(context.Background(), `
		select i.platform_cancelled_at, o.status::text, o.total::text,
		       (select count(*) from order_refunds r where r.order_id = o.id)::int
		  from platform_incoming_orders i join orders o on o.id = i.order_id where i.id = $1`, entrante).Scan(
		&cancelledAt, &status, &total, &pagos); err != nil {
		t.Fatal(err)
	}
	if cancelledAt == nil {
		t.Fatal("no quedó constancia de que la plataforma lo tiene cancelado")
	}
	if status != "entregada" || total != totalAntes || pagos != 0 {
		t.Fatalf("una lectura de la plataforma reescribió el pedido: %s, total %s→%s, %d devoluciones", status, totalAntes, total, pagos)
	}
	cancelaciones := 0
	for _, a := range e.alertas.todas {
		if a.Kind == "platform_order_cancelled_upstream" {
			cancelaciones++
		}
	}
	if cancelaciones != 1 {
		t.Fatalf("salieron %d correos de pedido cancelado allá; quería 1", cancelaciones)
	}
	if s := e.seguimiento(t, entrante); s.ended == nil {
		t.Fatal("se seguiría consultando un pedido que la plataforma ya canceló")
	}
	board, _ := e.orders.DeliveredToday(e.tenant(t))
	for _, o := range board {
		if o.ID == pedido && (o.PlatformTracking == nil || !o.PlatformTracking.PlatformCancelled) {
			t.Fatalf("«Cerrados» no dice que la plataforma lo canceló: %+v", o.PlatformTracking)
		}
	}
}

func TestAnOrderOlderThanThreeHoursIsNotTracked(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "tres-horas")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	entrante, _ := e.aceptado(t, "LS-11")
	if _, err := e.owner.Pool.Exec(context.Background(),
		`update platform_incoming_orders set placed_at = $2 where id = $1`, entrante, e.reloj.now().Add(-3*time.Hour-time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.pasada(t)
	if n := e.decisor.consultas.Load(); n != 0 {
		t.Fatalf("se consultó un pedido de hace más de tres horas (%d)", n)
	}
}

func TestAPlatformWithoutTrackingStopsBeingAsked(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "sin-seguimiento")
	entrante, _ := e.aceptado(t, "LS-12") // decisor sin seguimiento: responde «no aplica»
	e.pasada(t)
	e.reloj.avanza(2 * time.Minute)
	e.pasada(t)
	if n := e.decisor.consultas.Load(); n != 1 {
		t.Fatalf("una plataforma sin seguimiento se consultó %d veces", n)
	}
	if s := e.seguimiento(t, entrante); s.ended == nil || s.state != "" {
		t.Fatalf("quedó %+v", s)
	}
}

// EL TABLERO TRAE EL SEGUIMIENTO, Y LO OMITE (no `null` con campos) EN UN PEDIDO DEL LOCAL. Sobre
// el JSON crudo: deserializar a Go borraría la diferencia.
func TestTheBoardCarriesTrackingOnlyForPlatformOrders(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "tablero")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	_, pedido := e.aceptado(t, "LS-13")
	ctx := e.tenant(t)
	local := e.sinEntranteAceptado(t, "LS-13L")
	e.pasada(t)

	board, err := e.orders.Board(ctx)
	if err != nil {
		t.Fatal(err)
	}
	crudo, _ := json.Marshal(board)
	var pedidos []map[string]json.RawMessage
	if err := json.Unmarshal(crudo, &pedidos); err != nil {
		t.Fatal(err)
	}
	vistos := 0
	for _, p := range pedidos {
		var id int64
		_ = json.Unmarshal(p["id"], &id)
		switch id {
		case pedido:
			vistos++
			var tr map[string]any
			if err := json.Unmarshal(p["platformTracking"], &tr); err != nil {
				t.Fatalf("el pedido de Uber no trae platformTracking: %s", crudo)
			}
			if tr["deliveryState"] != "to_pickup" || tr["courierName"] != "Repartidor" || tr["pickupEta"] == nil {
				t.Fatalf("platformTracking: %v", tr)
			}
			var display string
			_ = json.Unmarshal(p["platformDisplayId"], &display)
			if display != "LS-13" {
				t.Fatalf("el número de la plataforma es %q", display)
			}
		case local:
			vistos++
			if _, ok := p["platformTracking"]; ok {
				t.Fatalf("un pedido del local trae platformTracking: %s", p["platformTracking"])
			}
		}
	}
	if vistos != 2 {
		t.Fatalf("el tablero no trajo los dos pedidos: %s", crudo)
	}

	if err := e.orders.DeliverAll(ctx, pedido); err != nil {
		t.Fatal(err)
	}
	entregados, err := e.orders.DeliveredToday(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range entregados {
		if o.ID == pedido && (o.PlatformTracking == nil || o.PlatformTracking.DeliveryState != "to_pickup") {
			t.Fatalf("«Cerrados» perdió el seguimiento: %+v", o.PlatformTracking)
		}
	}
}

// EL NOMBRE DEL REPARTIDOR, SU VEHÍCULO Y EL CLIENTE NO VAN A LA BITÁCORA (FR-011). Sin t.Parallel:
// cambia el logger global.
func TestFulfillmentLogsCarryNoPersonalData(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := nuevoListo(t, "bitacora")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	e.decisor.listoFalla = domain.ErrPlatformRejectedPermanently
	_, pedido := e.aceptado(t, "LS-14")
	e.pasada(t)
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	e.decisor.seguimientoFalla = errors.New(`uber: {"first_name":"Repartidor"}`)
	e.reloj.avanza(time.Minute)
	e.pasada(t)
	for _, prohibido := range []string{"Repartidor", "Marca Modelo", "Ana", "first_name"} {
		if strings.Contains(buf.String(), prohibido) {
			t.Fatalf("la bitácora del proceso de fondo trae %q:\n%s", prohibido, buf.String())
		}
	}
	if !strings.Contains(buf.String(), "platform_ready") {
		t.Fatalf("la pasada no dejó ni el renglón de su desenlace:\n%s", buf.String())
	}
}

// LAS CONSULTAS NUEVAS NO CRUZAN EMPRESAS (constitución IV, los tres casos donde RLS ya falló).
func TestFulfillmentQueriesAreIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "aislado")
	e.decisor.seguimiento = mustFixture(t, "en_camino_al_local")
	entrante, pedido := e.aceptado(t, "LS-15")
	if err := e.orders.DeliverAll(e.tenant(t), pedido); err != nil {
		t.Fatal(err)
	}
	// Deja el aviso pendiente y el seguimiento por consultar, sin dárselo a la empresa dueña.
	if _, err := e.owner.Pool.Exec(context.Background(), `update platform_incoming_orders
		set ready_state = 'pending', ready_requested_at = now(), ready_next_at = now() - interval '1 minute'
		where id = $1`, entrante); err != nil {
		t.Fatal(err)
	}
	otra := makeCompany(t, e.owner, "listo-aislado-otra")
	ahora := time.Now()
	inTheThreeCases(t, e.empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		q := st.QC(ctx)
		n, err := q.RequestDuePlatformReady(ctx, db.RequestDuePlatformReadyParams{
			Now: ahora, Statuses: []string{"entregada"}, Since: ahora.Add(-time.Hour)})
		if err == nil && n != 0 {
			t.Fatalf("pidió %d avisos de otra empresa", n)
		}
		claimed, err := q.ClaimDuePlatformReady(ctx, db.ClaimDuePlatformReadyParams{Now: ahora, LeaseUntil: ahora.Add(time.Minute)})
		if err == nil && len(claimed) != 0 {
			t.Fatalf("reclamó %d avisos de otra empresa", len(claimed))
		}
		tracked, err := q.ClaimDueTracking(ctx, db.ClaimDueTrackingParams{Now: ahora, PlacedSince: ahora.Add(-3 * time.Hour), TrackedBefore: ahora})
		if err == nil && len(tracked) != 0 {
			t.Fatalf("reclamó %d seguimientos de otra empresa", len(tracked))
		}
		_ = q.SaveTracking(ctx, db.SaveTrackingParams{ID: entrante, Now: ahora, Ended: true})
		_ = q.EndTracking(ctx, db.EndTrackingParams{ID: entrante, Now: ahora})
		_, _ = q.FinishPlatformReady(ctx, db.FinishPlatformReadyParams{ID: entrante, ReadyState: db.PlatformReadyStateFailed, Now: ahora})
		if n, err := q.MarkPlatformCancelled(ctx, db.MarkPlatformCancelledParams{ID: entrante, Now: ahora}); err == nil && n != 0 {
			t.Fatal("otra empresa marcó como cancelado allá un pedido que no es suyo")
		}
		if n, err := q.CloseCancelledPlatformReady(ctx); err == nil && n != 0 {
			t.Fatal("otra empresa cerró avisos que no son suyos")
		}
		svc := app.NewOrdersService(st, time.Now)
		if b, err := svc.Board(ctx); err == nil {
			for _, o := range b {
				if o.ID == pedido {
					t.Fatal("el tablero de otra empresa trae el pedido")
				}
			}
		}
		if d, err := svc.DeliveredToday(ctx); err == nil {
			for _, o := range d {
				if o.ID == pedido {
					t.Fatal("«Cerrados» de otra empresa trae el pedido")
				}
			}
		}
	})
	var state string
	var ended, cancelledAt *time.Time
	if err := e.owner.Pool.QueryRow(context.Background(),
		`select ready_state::text, tracking_ended_at, platform_cancelled_at from platform_incoming_orders where id = $1`, entrante).Scan(&state, &ended, &cancelledAt); err != nil {
		t.Fatal(err)
	}
	if state != "pending" || ended != nil || cancelledAt != nil {
		t.Fatalf("otra empresa escribió en el pedido: aviso %q, seguimiento terminado %v", state, ended)
	}
}
