package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// SendMail manda un correo. Es una función y no una interfaz: hay un solo cartero (internal/mailer)
// y las pruebas pasan uno de mentiras.
type SendMail func(to []string, m mailtpl.Message) error

// DailySummaryService manda al dueño el resumen del cierre de cada día (spec 032, punto 7).
type DailySummaryService struct {
	store   *store.Store
	now     func() time.Time
	send    SendMail
	baseURL string
}

// NewDailySummaryService construye el servicio. baseURL es la dirección del POS (para el botón).
func NewDailySummaryService(s *store.Store, now func() time.Time, send SendMail, baseURL string) *DailySummaryService {
	if now == nil {
		now = time.Now
	}
	return &DailySummaryService{store: s, now: now, send: send, baseURL: strings.TrimRight(baseURL, "/")}
}

// Emails devuelve los correos del resumen.
func (s *DailySummaryService) Emails(ctx context.Context) ([]string, error) {
	e, err := s.store.QC(ctx).GetSummaryEmails(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{}, nil
	}
	if e == nil {
		e = []string{}
	}
	return e, err
}

// SetEmails guarda los correos, validados (decisión del dueño del 2026-10-09).
func (s *DailySummaryService) SetEmails(ctx context.Context, emails []string) error {
	clean, err := domain.NormalizeSummaryEmails(emails)
	if err != nil {
		return err
	}
	n, err := s.store.QC(ctx).SetSummaryEmails(ctx, clean)
	if err == nil && n == 0 {
		return domain.ErrNotFound // sin fila de ajustes no hay dónde guardar: no se finge que se guardó
	}
	return err
}

// summaryLookback: hasta cuántos días atrás se busca un cierre sin resumen. Cubre un servidor que
// estuvo apagado un fin de semana sin mandar resúmenes de hace meses.
const summaryLookback = 7

// SendPending manda el resumen de cada día ya cerrado de UNA empresa que no lo tenga. Un fallo del
// correo se registra y se reintenta en la siguiente pasada; nunca afecta al cierre.
func (s *DailySummaryService) SendPending(ctx context.Context, companyID int64) error {
	var emails []string
	var dias []pgtype.Date
	since := s.now().AddDate(0, 0, -summaryLookback)
	if err := s.store.WithTenant(ctx, companyID, func(q *db.Queries) error {
		e, err := q.GetSummaryEmails(ctx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		emails = e
		if len(emails) == 0 {
			return nil
		}
		dias, err = q.DaysReadyForSummary(ctx, pgtype.Date{Time: since, Valid: true})
		return err
	}); err != nil {
		return err
	}
	if len(emails) == 0 {
		if len(dias) > 0 {
			slog.InfoContext(ctx, "daily_summary_no_recipients", "company_id", companyID)
		}
		return nil
	}
	for _, d := range dias {
		if err := s.sendDay(ctx, companyID, emails, d); err != nil {
			slog.WarnContext(ctx, "daily_summary_failed", "company_id", companyID, "business_date", d.Time.Format("2006-01-02"), "error", err.Error())
		}
	}
	return nil
}

func (s *DailySummaryService) sendDay(ctx context.Context, companyID int64, emails []string, day pgtype.Date) error {
	var id int64
	var msg mailtpl.Message
	err := s.store.WithTenant(ctx, companyID, func(q *db.Queries) error {
		var err error
		if id, err = q.ClaimSummarySend(ctx, day); err != nil {
			return err
		}
		msg, err = dailyCloseMessage(ctx, q, day, s.baseURL)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // otra pasada ya lo tomó o ya se mandó
	}
	if err != nil {
		return err
	}
	sendErr := s.send(emails, msg)
	// La marca va en su propia transacción y se confirma aunque el envío haya fallado: devolver el
	// error del correo desde aquí desharía la marca y el día quedaría «pendiente» sin reintento.
	if err := s.store.WithTenant(ctx, companyID, func(q *db.Queries) error {
		if sendErr != nil {
			return q.MarkSummaryFailed(ctx, db.MarkSummaryFailedParams{ID: id, Left: sendErr.Error()})
		}
		return q.MarkSummarySent(ctx, id)
	}); err != nil {
		return err
	}
	return sendErr
}

// dailyCloseMessage arma el resumen del cierre de `day` con `q`, la transacción de la empresa. Lo
// usan el envío automático y el reenvío: los dos dicen las cifras vigentes de ese día de negocio. Sin
// datos de clientes: solo cifras del día y conceptos de salida.
func dailyCloseMessage(ctx context.Context, q *db.Queries, day pgtype.Date, baseURL string) (mailtpl.Message, error) {
	money, err := q.DaySummaryMoney(ctx, day)
	if err != nil {
		return mailtpl.Message{}, err
	}
	outs, err := q.DaySummaryCashOuts(ctx, day)
	if err != nil {
		return mailtpl.Message{}, err
	}
	byMethod, err := q.DaySummaryByMethod(ctx, day)
	if err != nil {
		return mailtpl.Message{}, err
	}
	d := day.Time.Format("2006-01-02")
	in := mailtpl.DailyClose{
		Brand: MailBrand(ctx, q), Day: day.Time, Shifts: int(money.Shifts),
		Sales: money.Sales.StringFixed(2), Tips: money.Tips.StringFixed(2), TipsPaidOut: money.TipsPaidOut.StringFixed(2),
		TipsPending: money.TipsPending.StringFixed(2), DrawerDifference: money.DrawerDifference.StringFixed(2),
		TerminalDifference: money.TerminalDifference.StringFixed(2), CashOutsWithoutConcept: int(money.CashOutsWithoutConcept),
		URL: baseURL + "/caja/historico?desde=" + d + "&hasta=" + d,
	}
	for _, o := range outs {
		in.CashOuts = append(in.CashOuts, mailtpl.CashOut{Concept: o.Concept, Total: o.Total.StringFixed(2)})
	}
	for _, m := range byMethod {
		label := m.Method
		if m.Terminal != "" {
			label += " · " + m.Terminal
		}
		in.ByMethod = append(in.ByMethod, mailtpl.CashOut{Concept: label, Total: m.Total.StringFixed(2)})
	}
	return mailtpl.RenderDailyClose(in)
}

// SendSummariesPeriodically corre SendPending para cada empresa cada `every`. La lista de empresas
// la da quien llama (la conexión de plataforma, que es la única que las ve todas).
func SendSummariesPeriodically(ctx context.Context, every time.Duration, svc *DailySummaryService, companies func(context.Context) ([]int64, error)) {
	// La pasada no hereda la cancelación del ciclo: el apagado detiene el ciclo, pero una pasada a
	// medio envío termina. Cortada después de mandar el correo y antes de marcarlo, la fila quedaba
	// «pending» y a los 10 minutos se volvía a mandar (spec 041).
	passCtx := context.WithoutCancel(ctx)
	pass := func() {
		ctx := passCtx
		ids, err := companies(ctx)
		if err != nil {
			slog.WarnContext(ctx, "daily_summary_companies_failed", "error", err.Error())
			return
		}
		for _, id := range ids {
			if err := svc.SendPending(ctx, id); err != nil {
				slog.WarnContext(ctx, "daily_summary_failed", "company_id", id, "error", err.Error())
			}
		}
	}
	pass()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pass()
		}
	}
}
