package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// WebhookDelivery es lo que se sabe de un aviso que llegó a la puerta pública de una plataforma,
// aceptado o no (spec 106). El handler lo arma con la lista permitida de encabezados; la firma no
// viaja aquí, solo si venía.
type WebhookDelivery struct {
	Platform     string
	EventType    string
	StoreID      string
	CompanyID    int64
	ConnectionID int64
	KnownStore   bool
	// Authenticated: la firma validó. Lo pone quien procesó el aviso; de él dependen los topes.
	Authenticated      bool
	Outcome            domain.WebhookOutcome
	Reason             domain.WebhookReason // vacío si se aceptó
	FailureKind        string
	StatusCode         int
	EnvironmentHeader  string
	EnvironmentUnknown bool
	ContentType        string
	UserAgent          string
	HasSignature       bool
	Body               []byte // lo leído, hasta el tope del handler
	BodyTooLarge       bool
}

// WebhookAuditService guarda cada aviso en platform_webhook_deliveries.
type WebhookAuditService struct {
	store  *store.Store
	budget *webhookBudget
}

func NewWebhookAuditService(st *store.Store, now func() time.Time) *WebhookAuditService {
	return &WebhookAuditService{store: st, budget: newWebhookBudget(now)}
}

// Record guarda el aviso. NUNCA devuelve error: la auditoría no puede cambiar lo que se le responde
// a la plataforma. Un fallo va al log con su SQLSTATE y nunca con el detalle de Postgres, que en un
// check violado repite la fila entera —cuerpo y datos del cliente incluidos—.
func (s *WebhookAuditService) Record(ctx context.Context, d WebhookDelivery) {
	if s == nil {
		return
	}
	if dropped := s.budget.takeDropped(); len(dropped) > 0 {
		slog.WarnContext(ctx, "webhook_audit_dropped", "counts", dropped)
	}
	decision := s.budget.admit(d.Platform, d.Reason, d.Authenticated, d.KnownStore, d.StoreID, len(d.Body))
	if !decision.write {
		return
	}
	p := deliveryParams(d, decision.keepBody)
	if err := s.insert(ctx, d, &p); err != nil {
		code := ""
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			code = pg.Code
		}
		slog.ErrorContext(ctx, "webhook_audit_failed", "platform", d.Platform, "outcome", string(d.Outcome), "sqlstate", code)
	}
}

func (s *WebhookAuditService) insert(ctx context.Context, d WebhookDelivery, p *db.InsertWebhookDeliveryParams) error {
	if d.CompanyID == 0 {
		// Sin empresa, por el pool y sin tenant: la política de inserción admite company_id nulo.
		return s.store.Q.InsertWebhookDelivery(ctx, *p)
	}
	ctx, release, err := s.store.AcquireTenant(ctx, d.CompanyID)
	if err != nil {
		return err
	}
	defer release()
	p.CompanyID = &d.CompanyID
	if d.ConnectionID != 0 {
		p.ConnectionID = &d.ConnectionID
		// La sucursal es una copia de cortesía: si no se lee, el aviso se guarda igual.
		if b, err := s.store.QC(ctx).GetConnectionBranch(ctx, d.ConnectionID); err == nil {
			p.BranchID, p.BranchName = &b.ID, &b.Name
		}
	}
	return s.store.QC(ctx).InsertWebhookDelivery(ctx, *p)
}

func deliveryParams(d WebhookDelivery, keepBody bool) db.InsertWebhookDeliveryParams {
	read := d.Body
	if len(read) > domain.MaxAuthenticatedBody {
		read = read[:domain.MaxAuthenticatedBody]
	}
	limit := domain.MaxUnauthenticatedBody
	if d.Authenticated {
		limit = domain.MaxAuthenticatedBody
	}
	var body []byte
	truncated := d.BodyTooLarge
	if keepBody {
		body = read
		if len(body) > limit {
			body, truncated = body[:limit], true
		}
	}
	p := db.InsertWebhookDeliveryParams{
		Platform:           domain.CleanText(d.Platform, 32),
		EventType:          optionalText(d.EventType, 64),
		ExternalStoreID:    optionalText(d.StoreID, 128),
		Outcome:            string(d.Outcome),
		FailureKind:        optionalText(d.FailureKind, 64),
		StatusCode:         int16(d.StatusCode), // #nosec G115 -- un código HTTP cabe en int16
		EnvironmentHeader:  optionalText(d.EnvironmentHeader, 128),
		EnvironmentUnknown: d.EnvironmentUnknown,
		ContentType:        optionalText(d.ContentType, 256),
		UserAgent:          optionalText(d.UserAgent, 256),
		HasSignature:       d.HasSignature,
		BodyBytes:          int32(len(read)), // #nosec G115 -- acotado a 64 KB arriba
		BodyTruncated:      truncated,
		BodyOmitted:        !keepBody,
		Body:               body,
	}
	if d.Reason != "" {
		p.Reason = new(string(d.Reason))
	}
	return p
}

func optionalText(s string, max int) *string {
	if s == "" {
		return nil
	}
	return new(domain.CleanText(s, max))
}
