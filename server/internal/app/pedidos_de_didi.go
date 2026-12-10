package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// DiDiConfirmWindow es la ventana para confirmar un pedido de DiDi (5 minutos, sección Confirm Order) menos
// un margen: después DiDi lo cancela sola y confirmar ya no sirve.
const DiDiConfirmWindow = 4*time.Minute + 30*time.Second

// DiDiCancelledReason es el motivo con el que se cancela en el POS lo que DiDi canceló. El aviso
// orderCancel no trae el motivo detallado.
const DiDiCancelledReason = "Cancelado en DiDi"

// DiDiWebhook es lo que la puerta pública entrega: los bytes crudos y sus cabeceras.
type DiDiWebhook struct {
	Raw         []byte
	Signature   string
	ContentType string
}

// DiDiWebhookResult dice qué dejó el aviso, para que quien lo recibió avise a las tabletas y arranque
// la aceptación automática.
type DiDiWebhookResult struct {
	CompanyID int64
	// IncomingID > 0: llegó un pedido nuevo que hay que aceptar.
	IncomingID int64
	// Changed: lo que pinta la tableta cambió (llegó un pedido o se canceló uno).
	Changed bool
	// CancelledOrderID: el id del pedido del POS que se canceló, si había.
	CancelledOrderID int64

	// Para el registro de avisos (spec 106); vienen llenos también cuando hay error.
	ConnectionID  int64
	EventType     string
	StoreID       string
	KnownStore    bool
	Authenticated bool
	Duplicate     bool
	FailureKind   string
}

// WithOrderCanceller conecta la cancelación de pedidos del POS (OrdersService.CancelarConDevolucion).
func (s *PedidosDePlataformaService) WithOrderCanceller(fn func(ctx context.Context, cmd CancelacionCmd) error) {
	s.cancelOrder = fn
}

// ReceiveDiDiWebhook es el camino completo de un aviso de DiDi: leer el sobre sin creerle, autenticar
// con la llave de la tienda, guardarlo y hacer lo que su tipo pida. NO confirma el pedido ante DiDi:
// eso no cabe en los 6 s del aviso y lo hace AutoAccept después de responder.
func (s *PedidosDePlataformaService) ReceiveDiDiWebhook(ctx context.Context, in DiDiWebhook) (DiDiWebhookResult, error) {
	notice, err := domain.ParseDiDiNotice(in.Raw, in.ContentType)
	if err != nil {
		return DiDiWebhookResult{}, err
	}
	out := DiDiWebhookResult{EventType: notice.Type, StoreID: notice.AppShopID}
	if !domain.ValidExternalStoreID(notice.AppShopID) {
		return out, fmt.Errorf("%w: el aviso no trae una tienda válida", domain.ErrValidation)
	}
	connID, company, known, err := s.resolverTienda(ctx, domain.DiDiPlatformName, notice.AppShopID, func(l domain.LlavesDeFirma) bool {
		return l.VerifyDiDi(in.Raw, in.Signature)
	})
	out.KnownStore = known
	if err != nil {
		return out, err
	}

	ctx, release, err := s.store.AcquireTenant(ctx, company)
	if err != nil {
		return out, fmt.Errorf("tomar la conexión de la empresa: %w", err)
	}
	defer release()

	// El app_id del aviso tiene que ser el de la app que capturó ESTA empresa. La firma ya lo
	// autentica; esto cierra el caso de un secreto repetido entre dos apps.
	cred, err := s.store.QC(ctx).GetPlatformCredentialByName(ctx, domain.DiDiPlatformName)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		// La base, no un ataque: se reintenta.
		return out, fmt.Errorf("leer las credenciales de DiDi: %w", err)
	}
	if err != nil || cred.ClientID != notice.AppID {
		logging.SecurityEvent(ctx, "webhook_app_ajena", "platform", domain.DiDiPlatformName)
		return out, domain.ErrFirmaInvalida
	}
	// La empresa se anota hasta aquí: un aviso con la app de otra empresa no es de ésta.
	out.CompanyID, out.ConnectionID, out.Authenticated = company, connID, true

	eventID, duplicate, err := s.recordWebhookEvent(ctx, notice.EventKey(), notice.Type, connID, in.Raw)
	if err != nil {
		return out, err
	}
	if duplicate {
		out.Duplicate = true
		return out, nil
	}

	outcome := "procesado"
	var failKind domain.ClaseDeFallo
	switch notice.Type {
	case domain.DiDiOrderNew:
		out.IncomingID, failKind, err = s.saveDiDiOrder(ctx, connID, notice)
		out.Changed = out.IncomingID > 0
	case domain.DiDiOrderCancel:
		out.Changed, out.CancelledOrderID, failKind, err = s.cancelDiDiOrder(ctx, connID, notice.OrderID)
	default:
		// Solicitudes de cancelación o reembolso, pedido terminado, reparto y lo que DiDi agregue:
		// se guardan crudas y se confirman. No confirmarlas haría que DiDi las reintente.
		outcome = "ignorado"
	}
	var failure *string
	if err != nil {
		outcome, failure = "fallido", ptr(string(failKind))
		out.FailureKind = string(failKind)
	}
	if e := s.store.QC(ctx).MarkWebhookEventDone(ctx, db.MarkWebhookEventDoneParams{
		ID: eventID, Outcome: &outcome, FailureKind: failure,
	}); e != nil {
		return out, fmt.Errorf("cerrar el aviso: %w", e)
	}
	if err != nil {
		return out, err
	}
	return out, nil
}

func (s *PedidosDePlataformaService) saveDiDiOrder(ctx context.Context, connID int64, notice domain.DiDiNotice) (int64, domain.ClaseDeFallo, error) {
	o, err := domain.ParseDiDiOrder(notice.Data)
	if err != nil {
		return 0, domain.FalloDetalleIlegible, fmt.Errorf("interpretar el pedido de DiDi: %w", err)
	}
	if notice.OrderID != "" && notice.OrderID != o.Order.ID {
		return 0, domain.FalloDetalleIlegible, fmt.Errorf("%w: el sobre y el pedido traen folios distintos", domain.ErrPedidoIlegible)
	}
	if o.CashCapped {
		slog.WarnContext(ctx, "didi_cash_capped", "order_ref", o.Order.ID)
	}
	if o.OrderPriceMismatch {
		slog.WarnContext(ctx, "didi_order_price_mismatch", "order_ref", o.Order.ID)
	}
	if o.Order.Colocado.IsZero() {
		// La fila exige hora del pedido; sin create_time vale la de llegada.
		o.Order.Colocado = s.ahora()
	}
	id, isNew, err := s.saveIncomingOrder(ctx, connID, o.Order, notice.Data, DiDiConfirmWindow)
	if err != nil {
		return 0, domain.FalloMapeoImposible, err
	}
	if !isNew {
		// Ya estaba. Si sigue PENDIENTE (un intento anterior lo guardó y murió antes de aceptarlo,
		// o el aviso falló al cerrarse), se vuelve a intentar aceptar: sin esto, el reintento de DiDi
		// lo dejaba esperando a mano hasta que DiDi lo cancelara. Cancelado o ya decidido: nada.
		ent, err := s.store.QC(ctx).GetIncomingOrderByExternalID(ctx, db.GetIncomingOrderByExternalIDParams{
			ConnectionID: connID, ExternalOrderID: o.Order.ID,
		})
		if err != nil || ent.State != db.PlatformOrderStatePendiente {
			return 0, "", nil
		}
		return ent.ID, "", nil
	}
	return id, "", nil
}

// cancelDiDiOrder aplica la cancelación de DiDi:
//   - pendiente → cancelado (deja de sonar en las tabletas);
//   - desconocido → fila cancelada sin datos, para que su orderNew tardío no se confirme;
//   - aceptado → se cancela el pedido del POS con devolución por método. Si el POS no lo deja
//     (entregado, entregas parciales, efectivo sin caja abierta), se queda como está y el log lo dice:
//     reintentar no lo arregla.
func (s *PedidosDePlataformaService) cancelDiDiOrder(ctx context.Context, connID int64, orderRef string) (changed bool, order int64, _ domain.ClaseDeFallo, _ error) {
	if orderRef == "" {
		return false, 0, "", nil
	}
	q := s.store.QC(ctx)
	n, err := q.CancelIncomingOrder(ctx, db.CancelIncomingOrderParams{ConnectionID: connID, ExternalOrderID: orderRef})
	if err != nil {
		return false, 0, domain.FalloRespuestaInvalida, fmt.Errorf("cancelar el pedido entrante: %w", err)
	}
	if n > 0 {
		return true, 0, "", nil
	}
	ent, err := q.GetIncomingOrderByExternalID(ctx, db.GetIncomingOrderByExternalIDParams{ConnectionID: connID, ExternalOrderID: orderRef})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := q.InsertCancelledIncomingOrder(ctx, db.InsertCancelledIncomingOrderParams{ConnectionID: connID, ExternalOrderID: orderRef}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, 0, domain.FalloRespuestaInvalida, fmt.Errorf("registrar la cancelación adelantada: %w", err)
		}
		return false, 0, "", nil
	}
	if err != nil {
		return false, 0, domain.FalloRespuestaInvalida, fmt.Errorf("leer el pedido entrante: %w", err)
	}
	if ent.State != db.PlatformOrderStateAceptado || ent.OrderID == nil {
		return false, 0, "", nil
	}
	if s.cancelOrder == nil {
		return false, 0, domain.FalloMapeoImposible, errors.New("sin cancelación de pedidos conectada")
	}
	actor, err := s.configuredActor(ctx, domain.DiDiPlatformName)
	if err != nil {
		return false, 0, domain.FalloSinCredenciales, err
	}
	err = s.cancelOrder(ctx, CancelacionCmd{OrderID: *ent.OrderID, Motivo: DiDiCancelledReason, ActorID: actor, Devolver: true})
	switch {
	case err == nil:
		return true, *ent.OrderID, "", nil
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrValidation):
		// Determinista: entregado, con entregas, efectivo sin caja, ya cancelado. Reintentar no lo
		// cambia; queda en el log para quien administra.
		slog.WarnContext(ctx, "didi_cancel_not_applied", "order_id", *ent.OrderID, "reason", err.Error())
		return false, 0, "", nil
	default:
		return false, 0, domain.FalloRespuestaInvalida, fmt.Errorf("cancelar el pedido del POS: %w", err)
	}
}

// configuredActor es quien capturó las credenciales de la plataforma: responde por lo que se
// acepta o cancela solo (research R3). Si ya no está activa, el pedido se procesa igual —perderlo
// es peor— y queda el log.
func (s *PedidosDePlataformaService) configuredActor(ctx context.Context, platform string) (int64, error) {
	a, err := s.store.QC(ctx).GetPlatformCredentialActor(ctx, platform)
	if err != nil {
		return 0, fmt.Errorf("%w: sin credenciales de %s", domain.ErrPlataformaSinCredenciales, platform)
	}
	if !a.IsActive {
		slog.WarnContext(ctx, "didi_auto_accept_actor_inactive", "user_id", a.UpdatedBy)
	}
	return a.UpdatedBy, nil
}

// --- Aceptación automática ---

// autoAcceptor lleva los reintentos de fondo. `stop` deja de agendar intentos al apagar; el intento
// en curso termina con su propio plazo, para no cortar una confirmación que DiDi ya aceptó.
type autoAcceptor struct {
	wg      sync.WaitGroup
	stop    chan struct{}
	once    sync.Once
	delays  []time.Duration
	onDone  func(empresa, entranteID int64, p PedidoAceptado)
	attempt time.Duration
}

func newAutoAcceptor() autoAcceptor {
	return autoAcceptor{
		stop: make(chan struct{}),
		// El primero de inmediato; el último cabe dentro de DiDiConfirmWindow con el tiempo de las llamadas.
		delays:  []time.Duration{0, 5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second, 180 * time.Second},
		attempt: 20 * time.Second,
	}
}

// OnAutoAccepted avisa de cada pedido aceptado solo (httpapi lo conecta al canal de las tabletas).
func (s *PedidosDePlataformaService) OnAutoAccepted(fn func(empresa, entranteID int64, p PedidoAceptado)) {
	s.auto.onDone = fn
}

// AutoAccept confirma ante DiDi y mete al POS el pedido que acaba de llegar, en segundo plano y con
// reintentos dentro del plazo de DiDi. Mientras no se logre, el pedido sigue en «por aceptar» y
// quien opera puede aceptarlo o rechazarlo con el flujo de siempre: si lo hace, el siguiente
// intento encuentra el pedido decidido y termina.
func (s *PedidosDePlataformaService) AutoAccept(company, incomingID int64) {
	s.auto.wg.Go(func() {
		deadline := time.NewTimer(DiDiConfirmWindow)
		defer deadline.Stop()
		for i, wait := range s.auto.delays {
			if wait > 0 {
				t := time.NewTimer(wait)
				select {
				case <-s.auto.stop:
					t.Stop()
					return
				case <-deadline.C:
					t.Stop()
					return
				case <-t.C:
				}
			}
			done := s.tryAutoAccept(company, incomingID, i+1)
			if done {
				return
			}
		}
	})
}

// tryAutoAccept hace un intento con la empresa fijada (sin ella RLS no deja ver el pedido y el
// intento no haría nada sin avisar). Devuelve true si ya no hay nada que intentar.
func (s *PedidosDePlataformaService) tryAutoAccept(company, incomingID int64, n int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), s.auto.attempt)
	defer cancel()
	ctx, release, err := s.store.AcquireTenant(ctx, company)
	if err != nil {
		slog.WarnContext(ctx, "didi_auto_accept_failed", "incoming_id", incomingID, "attempt", n, "failure", "db")
		return false
	}
	defer release()
	actor, err := s.configuredActor(ctx, domain.DiDiPlatformName)
	if err != nil {
		slog.WarnContext(ctx, "didi_auto_accept_failed", "incoming_id", incomingID, "attempt", n, "failure", "sin_credenciales")
		return false
	}
	p, err := s.accept(ctx, incomingID, actor, true)
	switch {
	case err == nil:
		if s.auto.onDone != nil {
			s.auto.onDone(company, incomingID, p)
		}
		return true
	case errors.Is(err, domain.ErrPedidoYaDecidido), errors.Is(err, domain.ErrNotFound):
		// Una tableta lo decidió, DiDi lo canceló o venció: ya no hay nada que hacer.
		return true
	default:
		slog.WarnContext(ctx, "didi_auto_accept_failed", "incoming_id", incomingID, "attempt", n,
			"failure", failureLabel(err))
		return false
	}
}

// failureLabel nombra la falla sin el mensaje crudo: el de una API ajena puede traer datos.
func failureLabel(err error) string {
	switch {
	case errors.Is(err, domain.ErrConflict):
		return "plataforma_no_confirmo"
	case errors.Is(err, domain.ErrValidation):
		return "configuracion"
	case errors.Is(err, context.DeadlineExceeded):
		return "tiempo_agotado"
	default:
		return "otro"
	}
}

// WaitAutoAccepts deja de agendar reintentos y espera los intentos en curso (apagado).
func (s *PedidosDePlataformaService) WaitAutoAccepts(ctx context.Context) error {
	s.auto.once.Do(func() { close(s.auto.stop) })
	done := make(chan struct{})
	go func() {
		s.auto.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("aceptaciones de DiDi sin terminar al apagar: %w", ctx.Err())
	}
}

// SetAutoAcceptSchedule cambia las esperas entre intentos. Solo para pruebas: en producción manda
// newAutoAcceptor, que está pensado contra la ventana de 5 minutos de DiDi.
func (s *PedidosDePlataformaService) SetAutoAcceptSchedule(delays []time.Duration) {
	s.auto.delays = delays
}
