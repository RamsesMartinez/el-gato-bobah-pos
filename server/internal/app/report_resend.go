package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// ReportResendService reenvía por correo el resumen del cierre, el de la mañana o los avisos de
// inventario de un día (spec 103). Arma el correo con los datos guardados de ese día, no con los de
// hoy, y no toca la contabilidad de los envíos automáticos.
type ReportResendService struct {
	store   *store.Store
	now     func() time.Time
	send    SendMail
	stock   *NotificationMailer
	baseURL string
}

// NewReportResendService construye el servicio. `stock` arma los correos de avisos igual que el
// envío automático.
func NewReportResendService(st *store.Store, now func() time.Time, send SendMail, stock *NotificationMailer, baseURL string) *ReportResendService {
	if now == nil {
		now = time.Now
	}
	return &ReportResendService{store: st, now: now, send: send, stock: stock, baseURL: baseURL}
}

// ResendResult dice a quién llegó y cuántos rebotaron.
type ResendResult struct {
	SentTo []string `json:"sentTo"`
	Failed int      `json:"failed"`
}

// Today es el día de negocio de hoy de la empresa de la sesión, para validar el día pedido.
func (s *ReportResendService) Today(ctx context.Context) time.Time {
	loc := businessLocation(ctx, s.store.QC(ctx))
	n := s.now().In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// Resend arma y manda el reporte. El evento de la bitácora se escribe en la transacción que lee los
// datos y ANTES de mandar: si no se puede registrar, no sale nada. Se manda dentro de esa misma
// transacción para que, si el servidor de correo rechaza a todos, el evento se deshaga: la bitácora no
// dice que se reenvió algo que no llegó a nadie. `admit` (puede ser nil) decide si este envío cabe en
// los topes: se llama cuando ya se sabe que hay algo que mandar, y si responde un error no se registra
// ni se manda nada.
func (s *ReportResendService) Resend(ctx context.Context, r domain.ResendRequest, admit func() error) (*ResendResult, error) {
	// Con el correo apagado no se registra un reenvío que no va a salir. MailSender con una lista
	// vacía no manda nada y solo dice si el correo está encendido.
	if err := s.send(nil, mailtpl.Message{}); err != nil {
		return nil, err
	}
	res := &ResendResult{SentTo: []string{}}
	// Sin la cancelación del request: si el cliente corta mientras corre el SMTP, los correos ya
	// salieron y el COMMIT tiene que pasar; con el contexto cancelado se perdía el evento, se soltaba
	// el candado y el reintento volvía a mandar a todos. El envío tiene sus propios plazos (mailer.go).
	ctx = context.WithoutCancel(ctx)
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		jobs, err := s.build(ctx, q, r)
		if err != nil {
			return err
		}
		if admit != nil {
			if err := admit(); err != nil {
				return err
			}
		}
		// El día como número (20261128): entity_id es not null y así se filtra por fecha sin abrir el json.
		day := int64(r.Date.Year()*10000 + int(r.Date.Month())*100 + r.Date.Day())
		if err := recordAudit(ctx, q, domain.AuditEvent{Action: domain.AuditReportResent, EntityType: "report", EntityID: day,
			After: map[string]any{"report": r.Report, "date": r.Date.Format("2006-01-02"), "requestedTo": recipientsOf(jobs)}}); err != nil {
			return err
		}
		var last error
		for _, to := range recipientsOf(jobs) {
			if err := s.send([]string{to}, jobs[to]); err != nil {
				if errors.Is(err, ErrMailDisabled) {
					return err
				}
				last = err
				res.Failed++
				continue
			}
			res.SentTo = append(res.SentTo, to)
		}
		if len(res.SentTo) == 0 {
			// Solo el tipo: el texto del rechazo trae la dirección y esto termina en la bitácora.
			return fmt.Errorf("%w (%T)", domain.ErrMailRejected, last)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// build arma un correo por destinatario. Un día sin datos no arma nada: no sale un correo vacío.
func (s *ReportResendService) build(ctx context.Context, q *db.Queries, r domain.ResendRequest) (map[string]mailtpl.Message, error) {
	loc := businessLocation(ctx, q)
	today := s.now().In(loc).Format("2006-01-02") == r.Date.Format("2006-01-02")
	switch r.Report {
	case domain.ReportDailyClose:
		day := pgtype.Date{Time: r.Date, Valid: true}
		money, err := q.DaySummaryMoney(ctx, day)
		if err != nil {
			return nil, err
		}
		if money.Shifts == 0 {
			return nil, domain.ErrNoCloseThatDay
		}
		to := []string{r.To}
		if r.To == "" {
			if to, err = q.GetSummaryEmails(ctx); err != nil {
				return nil, err
			}
		}
		if len(to) == 0 {
			return nil, domain.ErrNoResendRecipients
		}
		msg, err := dailyCloseMessage(ctx, q, day, s.baseURL)
		if err != nil {
			return nil, err
		}
		out := map[string]mailtpl.Message{}
		for _, e := range to {
			out[e] = msg
		}
		return out, nil

	case domain.ReportMorning:
		at, err := morningInstant(ctx, q, r.Date, loc)
		if err != nil {
			return nil, err
		}
		rows, err := q.NotificationsOpenAt(ctx, at)
		if err != nil {
			return nil, err
		}
		items := make([]mailItem, 0, len(rows))
		for _, n := range rows {
			items = append(items, mailItem{kind: n.Kind, name: n.ItemName, unit: n.UnitCode, query: n.QueryText, at: n.OpenedAt.In(loc),
				by: n.OpenedByName, onHand: n.OnHandSeen.String(), min: n.MinSeen.String(), needsCount: n.NeedsCount, key: n.ItemKey,
				warehouse: n.WarehouseLabel, warehouseID: n.WarehouseID})
		}
		if len(items) == 0 {
			return nil, domain.ErrNoMorningAlerts
		}
		subject := fmt.Sprintf("Resumen de la mañana del %s: %d %s", r.Date.Format("02/01/2006"), len(items),
			plural(len(items), "aviso abierto", "avisos abiertos"))
		return s.stockJobs(ctx, q, items, stockMail{subject: subject, morning: true, withBuy: today, to: r.To,
			period: mailtpl.LongDate(r.Date) + " · resumen de la mañana"})

	default: // domain.ReportStockAlerts
		from := time.Date(r.Date.Year(), r.Date.Month(), r.Date.Day(), 0, 0, 0, 0, loc)
		rows, err := q.NotificationsOpenedBetween(ctx, db.NotificationsOpenedBetweenParams{FromAt: from, ToAt: from.AddDate(0, 0, 1)})
		if err != nil {
			return nil, err
		}
		items := make([]mailItem, 0, len(rows))
		for _, n := range rows {
			items = append(items, mailItem{kind: n.Kind, name: n.ItemName, unit: n.UnitCode, query: n.QueryText, at: n.OpenedAt.In(loc),
				by: n.OpenedByName, onHand: n.OnHandSeen.String(), min: n.MinSeen.String(), needsCount: n.NeedsCount, key: n.ItemKey,
				warehouse: n.WarehouseLabel, warehouseID: n.WarehouseID})
		}
		subject := fmt.Sprintf("Avisos de inventario del %s: %d", r.Date.Format("02/01/2006"), len(items))
		return s.stockJobs(ctx, q, items, stockMail{subject: subject, withBuy: today, to: r.To,
			period: mailtpl.LongDate(r.Date) + " · todos los avisos del día"})
	}
}

func (s *ReportResendService) stockJobs(ctx context.Context, q *db.Queries, items []mailItem, o stockMail) (map[string]mailtpl.Message, error) {
	if len(items) == 0 {
		return nil, domain.ErrNoAlertsThatDay
	}
	out, err := s.stock.bodies(ctx, q, items, o)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, domain.ErrNoResendRecipients
	}
	return out, nil
}

// morningInstant es cuándo salió el resumen de la mañana de ese día; si no salió (o salió vacío),
// la hora configurada de ese día en la zona del negocio.
func morningInstant(ctx context.Context, q *db.Queries, day time.Time, loc *time.Location) (time.Time, error) {
	sent, err := q.MorningSentAt(ctx, day.Format("2006-01-02"))
	if err != nil {
		return time.Time{}, err
	}
	if len(sent) > 0 {
		return sent[0], nil
	}
	at, err := q.NotificationsMorningAt(ctx)
	if err != nil {
		return time.Time{}, err
	}
	var h, m int
	if _, err := fmt.Sscanf(at, "%d:%d", &h, &m); err != nil {
		return time.Time{}, err
	}
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc), nil
}

func recipientsOf(m map[string]mailtpl.Message) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
