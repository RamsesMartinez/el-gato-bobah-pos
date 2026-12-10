package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// PlatformFulfillmentService le avisa a la plataforma que un pedido está listo y sigue al repartidor
// (spec 109). Corre de fondo, por empresa; quien opera no espera nada de esto ni ve sus errores.
type PlatformFulfillmentService struct {
	store   *store.Store
	clients PlatformClients
	// environment es el host de la app, para el correo de alerta (config.AlertEnvironment).
	environment string
	now         func() time.Time
	alert       func(domain.ServerAlert)
	simulated   bool
}

const (
	// readySweepWindow: solo se pide el aviso de lo entregado hace poco. Al subir esta versión, los
	// pedidos históricos no reciben un «listo» que ya no le sirve a nadie.
	readySweepWindow = 15 * time.Minute
	// readyLease es el candado de un aviso reclamado: el lote de 5 por la llamada de 10 s (cliente de
	// Uber) cabe en él, así que otro proceso no lo reclama mientras la llamada sigue viva.
	readyLease = time.Minute
	// trackingEvery: una consulta por pedido por minuto. Uber no documenta su límite de tasa ni avisa
	// los cambios del repartidor; un minuto da información útil con pocas consultas (research R5).
	trackingEvery = 55 * time.Second
	// trackingFor: después de esto el pedido ya se entregó o nadie lo cerró; no se sigue consultando.
	trackingFor = 3 * time.Hour
)

// NewPlatformFulfillmentService arma el servicio; `now` nil es el reloj real.
func NewPlatformFulfillmentService(st *store.Store, clients PlatformClients, environment string, now func() time.Time) *PlatformFulfillmentService {
	if now == nil {
		now = time.Now
	}
	return &PlatformFulfillmentService{store: st, clients: clients, environment: environment, now: now}
}

// WithAlerts conecta el correo de errores de la spec 070. Sin él, un aviso perdido solo queda en el log.
func (s *PlatformFulfillmentService) WithAlerts(report func(domain.ServerAlert)) { s.alert = report }

// SimulateDecisions: solo desarrollo, igual que en PedidosDePlataformaService.
func (s *PlatformFulfillmentService) SimulateDecisions() { s.simulated = true }

// deciderFor devuelve el cliente de la plataforma para la empresa del contexto.
func (s *PlatformFulfillmentService) deciderFor(ctx context.Context, platform string) (DecisorDePedidos, error) {
	if s.simulated {
		return simulatedOrderDecider{}, nil
	}
	if s.clients == nil {
		return nil, fmt.Errorf("%w (%s)", domain.ErrPlataformaSinCredenciales, platform)
	}
	return s.clients.OrderDeciderFor(ctx, platform)
}

// Pass hace una vuelta para una empresa: pide los avisos que tocan, los manda y consulta el
// seguimiento. Toma la conexión de esa empresa para que RLS filtre y las credenciales se descifren
// con ella (la segunda barrera de store.CompanyFrom).
func (s *PlatformFulfillmentService) Pass(ctx context.Context, company int64) error {
	ctx, release, err := s.store.AcquireTenant(ctx, company)
	if err != nil {
		return err
	}
	defer release()
	q := s.store.QC(ctx)
	now := s.now()

	if _, err := q.RequestDuePlatformReady(ctx, db.RequestDuePlatformReadyParams{
		Now: now, Statuses: domain.PlatformReadyStatuses, Since: now.Add(-readySweepWindow),
	}); err != nil {
		return fmt.Errorf("pedir los avisos de listo: %w", err)
	}
	if _, err := q.CloseCancelledPlatformReady(ctx); err != nil {
		return fmt.Errorf("cerrar los avisos de pedidos cancelados: %w", err)
	}
	claims, err := q.ClaimDuePlatformReady(ctx, db.ClaimDuePlatformReadyParams{Now: now, LeaseUntil: now.Add(readyLease)})
	if err != nil {
		return fmt.Errorf("reclamar los avisos de listo: %w", err)
	}
	for _, c := range claims {
		s.sendReady(ctx, q, company, c)
	}

	tracks, err := q.ClaimDueTracking(ctx, db.ClaimDueTrackingParams{
		Now: now, PlacedSince: now.Add(-trackingFor), TrackedBefore: now.Add(-trackingEvery),
	})
	if err != nil {
		return fmt.Errorf("reclamar el seguimiento: %w", err)
	}
	for _, t := range tracks {
		s.track(ctx, q, company, t)
	}
	return nil
}

// sendReady manda un aviso reclamado y escribe su desenlace con el cerco del reclamo. Los logs llevan
// ids y la clase del fallo, nunca el cuerpo ni el texto del error de la plataforma.
func (s *PlatformFulfillmentService) sendReady(ctx context.Context, q *db.Queries, company int64, c db.ClaimDuePlatformReadyRow) {
	now := s.now()
	// finish devuelve si este proceso escribió el desenlace; si perdió el cerco, no avisa de nada.
	finish := func(state db.PlatformReadyState, next *time.Time) bool {
		p := db.FinishPlatformReadyParams{ID: c.ID, ReadyState: state, Now: now, ClaimedNext: c.ReadyNextAt.Time}
		if next != nil {
			p.NextAt = pgtype.Timestamptz{Time: *next, Valid: true}
		}
		n, err := q.FinishPlatformReady(ctx, p)
		if err != nil {
			slog.WarnContext(ctx, "platform_ready_finish_failed", "incoming_id", c.ID, "error_kind", fmt.Sprintf("%T", err))
			return false
		}
		if n == 0 {
			// Otro proceso lo reclamó cuando venció el candado y ya lo resolvió.
			slog.InfoContext(ctx, "platform_ready_lost_lease", "incoming_id", c.ID)
		}
		return n > 0
	}

	attempts := int(c.ReadyAttempts)
	// Un proceso que murió a media llamada lo vuelve a reclamar: pasado el tope se rinde sin llamar.
	if domain.ReadyExhausted(attempts, c.ReadyRequestedAt.Time, now) {
		s.giveUp(ctx, finish, company, c, attempts-1, false, domain.FalloTiempoAgotado)
		return
	}
	dec, err := s.deciderFor(ctx, c.PlatformName)
	if err == nil {
		err = dec.MarkReady(ctx, c.ExternalStoreID, c.ExternalOrderID)
	}
	kind := domain.FalloSinCredenciales
	if dec != nil && err != nil {
		kind = dec.ClaseDeFallo(err)
	}
	switch {
	case err == nil:
		if !finish(db.PlatformReadyStateSent, nil) {
			return
		}
		slog.InfoContext(ctx, "platform_ready_sent", "incoming_id", c.ID, "attempts", attempts)
	case errors.Is(err, domain.ErrPlatformFeatureUnsupported):
		if !finish(db.PlatformReadyStateUnsupported, nil) {
			return
		}
		slog.InfoContext(ctx, "platform_ready_unsupported", "incoming_id", c.ID, "platform", c.PlatformName)
	case errors.Is(err, domain.ErrPlatformRejectedPermanently):
		s.giveUp(ctx, finish, company, c, attempts, true, kind)
	default:
		next, giveUp := domain.NextReadyAttempt(attempts, c.ReadyRequestedAt.Time, now)
		if giveUp {
			s.giveUp(ctx, finish, company, c, attempts, false, kind)
			return
		}
		if !finish(db.PlatformReadyStatePending, &next) {
			return
		}
		slog.WarnContext(ctx, "platform_ready_retry", "incoming_id", c.ID, "attempts", attempts, "failure", string(kind))
	}
}

// giveUp da el aviso por perdido y nos manda el correo, solo si este proceso escribió el desenlace.
func (s *PlatformFulfillmentService) giveUp(ctx context.Context, finish func(db.PlatformReadyState, *time.Time) bool, company int64,
	c db.ClaimDuePlatformReadyRow, attempts int, permanent bool, kind domain.ClaseDeFallo) {
	if !finish(db.PlatformReadyStateFailed, nil) {
		return
	}
	slog.WarnContext(ctx, "platform_ready_failed", "incoming_id", c.ID, "attempts", attempts, "permanent", permanent, "failure", string(kind))
	if s.alert != nil {
		s.alert(domain.ReadyFailedAlert(domain.ReadyAlertInput{
			At: s.now(), Environment: s.environment, Platform: c.PlatformName, DisplayID: c.DisplayID,
			IncomingID: c.ID, CompanyID: company, Attempts: attempts, Permanent: permanent, Failure: kind,
		}))
	}
}

// track consulta y guarda el seguimiento de un pedido reclamado. Una falla de la plataforma deja el
// último estado conocido: la tarjeta no se vacía porque Uber tardó en responder.
func (s *PlatformFulfillmentService) track(ctx context.Context, q *db.Queries, company int64, t db.ClaimDueTrackingRow) {
	now := s.now()
	dec, err := s.deciderFor(ctx, t.PlatformName)
	var raw []byte
	if err == nil {
		raw, err = dec.FetchTracking(ctx, t.ExternalStoreID, t.ExternalOrderID)
	}
	if errors.Is(err, domain.ErrPlatformFeatureUnsupported) {
		if err := q.EndTracking(ctx, db.EndTrackingParams{ID: t.ID, Now: now}); err != nil {
			slog.WarnContext(ctx, "platform_tracking_end_failed", "incoming_id", t.ID)
		}
		return
	}
	if err != nil {
		slog.WarnContext(ctx, "platform_tracking_failed", "incoming_id", t.ID, "platform", t.PlatformName)
		return
	}
	// Hoy solo Uber da seguimiento; la plataforma que se conecte después agrega aquí su intérprete.
	tr, err := domain.ParseUberTracking(raw)
	if err != nil {
		slog.WarnContext(ctx, "platform_tracking_unreadable", "incoming_id", t.ID)
		return
	}
	// Aceptado aquí y cancelado allá (FR-014): constancia y un correo, sin tocar el pedido del POS. Va
	// ANTES de guardar el seguimiento: guardarlo lo termina, y si la constancia fallara después ya no
	// se volvería a consultar ni a avisar.
	if tr.PlatformCancelled {
		n, err := q.MarkPlatformCancelled(ctx, db.MarkPlatformCancelledParams{ID: t.ID, Now: now})
		if err != nil {
			slog.WarnContext(ctx, "platform_cancelled_mark_failed", "incoming_id", t.ID)
			return
		}
		if n > 0 {
			slog.WarnContext(ctx, "platform_order_cancelled_upstream", "incoming_id", t.ID, "platform", t.PlatformName)
			if s.alert != nil {
				s.alert(domain.PlatformCancelledAlert(now, s.environment, t.PlatformName, t.DisplayID, t.ID, company))
			}
		}
	}
	// Un estado que el POS no conoce no borra el último que sí conocía: se deja todo como estaba.
	if tr.State == "" && !tr.Ended {
		slog.InfoContext(ctx, "platform_tracking_unknown_state", "incoming_id", t.ID)
		return
	}
	p := db.SaveTrackingParams{ID: t.ID, Now: now, Ended: tr.Ended}
	if tr.State != "" {
		st := db.PlatformDeliveryState(tr.State)
		p.DeliveryState = &st
	}
	if tr.CourierName != "" {
		p.CourierName = &tr.CourierName
	}
	if tr.CourierVehicle != "" {
		p.CourierVehicle = &tr.CourierVehicle
	}
	if tr.PickupETA != nil {
		p.PickupEta = pgtype.Timestamptz{Time: *tr.PickupETA, Valid: true}
	}
	if err := q.SaveTracking(ctx, p); err != nil {
		slog.WarnContext(ctx, "platform_tracking_save_failed", "incoming_id", t.ID)
	}
}

// RunPlatformFulfillmentPeriodically corre Pass para cada empresa cada `every`. La lista de empresas
// la da quien llama (la conexión de plataforma, la única que las ve todas), como el resumen diario.
func RunPlatformFulfillmentPeriodically(ctx context.Context, every time.Duration, svc *PlatformFulfillmentService, companies func(context.Context) ([]int64, error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ids, err := companies(ctx)
			if err != nil {
				slog.WarnContext(ctx, "platform_fulfillment_companies_failed", "error", err.Error())
				continue
			}
			for _, id := range ids {
				if err := svc.Pass(ctx, id); err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "platform_fulfillment_failed", "company_id", id, "error", err.Error())
				}
			}
		}
	}
}
