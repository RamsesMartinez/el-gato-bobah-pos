package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// Lo que la consola de plataforma lee del registro de avisos (spec 106). Corre con el rol
// gatobobah_platform, que ve todas las empresas y lo sin empresa, y no puede escribir nada.

// NamedRef es una empresa o sucursal: id y nombre.
type NamedRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// WebhookDeliveryItem es un renglón de la lista. Sin cuerpo: una página de 50 cuerpos de hasta
// 64 KB sería la respuesta más pesada de la consola.
type WebhookDeliveryItem struct {
	ID                 int64     `json:"id"`
	ReceivedAt         time.Time `json:"receivedAt"`
	Platform           string    `json:"platform"`
	EventType          *string   `json:"eventType"`
	ExternalStoreID    *string   `json:"externalStoreId"`
	Company            *NamedRef `json:"company"`
	Branch             *NamedRef `json:"branch"`
	Outcome            string    `json:"outcome"`
	Reason             *string   `json:"reason"`
	StatusCode         int16     `json:"statusCode"`
	EnvironmentHeader  *string   `json:"environmentHeader"`
	EnvironmentUnknown bool      `json:"environmentUnknown"`
	BodyBytes          int32     `json:"bodyBytes"`
}

// WebhookDeliveryPage es una página de la lista con el total del filtro.
type WebhookDeliveryPage struct {
	Items    []WebhookDeliveryItem `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"pageSize"`
}

// WebhookDeliveryHeaders son los encabezados que se guardaron (la lista permitida).
type WebhookDeliveryHeaders struct {
	Environment  *string `json:"environment"`
	ContentType  *string `json:"contentType"`
	UserAgent    *string `json:"userAgent"`
	HasSignature bool    `json:"hasSignature"`
}

// WebhookDeliveryDetail es un aviso completo, cuerpo incluido.
type WebhookDeliveryDetail struct {
	WebhookDeliveryItem
	Headers       WebhookDeliveryHeaders `json:"headers"`
	FailureKind   *string                `json:"failureKind"`
	BodyTruncated bool                   `json:"bodyTruncated"`
	BodyOmitted   bool                   `json:"bodyOmitted"`
	// Body como texto UTF-8, con lo inválido reemplazado: una puerta pública recibe cualquier byte.
	Body       *string `json:"body"`
	BodyIsJSON bool    `json:"bodyIsJson"`
}

// WebhookDeliveries lists the notices that match the filter.
func (s *PlatformService) WebhookDeliveries(ctx context.Context, f domain.WebhookDeliveryFilter) (WebhookDeliveryPage, error) {
	from, to := f.Window(domain.LoadBusinessLocation(domain.DefaultTimezone))
	p := db.ListWebhookDeliveriesParams{
		Platform: nonEmpty(f.Platform), Outcome: nonEmpty(string(f.Outcome)),
		FromTs: from, ToTs: to,
		Lim: domain.WebhookDeliveryPageSize, Off: int32((f.Page - 1) * domain.WebhookDeliveryPageSize), // #nosec G115 -- página ≤ 10,000
	}
	if f.CompanyID != 0 {
		p.CompanyID = &f.CompanyID
	}
	if f.NoCompany {
		p.NoCompany = new(true)
	}
	if f.BranchID != 0 {
		p.BranchID = &f.BranchID
	}
	rows, err := s.store.Q.ListWebhookDeliveries(ctx, p)
	if err != nil {
		return WebhookDeliveryPage{}, fmt.Errorf("listar avisos: %w", err)
	}
	total, err := s.store.Q.CountWebhookDeliveries(ctx, db.CountWebhookDeliveriesParams{
		Platform: p.Platform, CompanyID: p.CompanyID, NoCompany: p.NoCompany, BranchID: p.BranchID,
		Outcome: p.Outcome, FromTs: from, ToTs: to,
	})
	if err != nil {
		return WebhookDeliveryPage{}, fmt.Errorf("contar avisos: %w", err)
	}
	items := make([]WebhookDeliveryItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, WebhookDeliveryItem{
			ID: r.ID, ReceivedAt: r.ReceivedAt, Platform: platformSlug(r.Platform), EventType: r.EventType,
			ExternalStoreID: r.ExternalStoreID, Company: ref(r.CompanyID, r.CompanyName),
			Branch: ref(r.BranchID, r.BranchName), Outcome: r.Outcome, Reason: r.Reason,
			StatusCode: r.StatusCode, EnvironmentHeader: r.EnvironmentHeader,
			EnvironmentUnknown: r.EnvironmentUnknown, BodyBytes: r.BodyBytes,
		})
	}
	return WebhookDeliveryPage{Items: items, Total: total, Page: f.Page, PageSize: domain.WebhookDeliveryPageSize}, nil
}

// WebhookDelivery returns one notice with its body.
func (s *PlatformService) WebhookDelivery(ctx context.Context, id int64) (WebhookDeliveryDetail, error) {
	r, err := s.store.Q.GetWebhookDelivery(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebhookDeliveryDetail{}, domain.ErrNotFound
	}
	if err != nil {
		return WebhookDeliveryDetail{}, fmt.Errorf("leer el aviso: %w", err)
	}
	d := WebhookDeliveryDetail{
		WebhookDeliveryItem: WebhookDeliveryItem{
			ID: r.ID, ReceivedAt: r.ReceivedAt, Platform: platformSlug(r.Platform), EventType: r.EventType,
			ExternalStoreID: r.ExternalStoreID, Company: ref(r.CompanyID, r.CompanyName),
			Branch: ref(r.BranchID, r.BranchName), Outcome: r.Outcome, Reason: r.Reason,
			StatusCode: r.StatusCode, EnvironmentHeader: r.EnvironmentHeader,
			EnvironmentUnknown: r.EnvironmentUnknown, BodyBytes: r.BodyBytes,
		},
		Headers: WebhookDeliveryHeaders{Environment: r.EnvironmentHeader, ContentType: r.ContentType,
			UserAgent: r.UserAgent, HasSignature: r.HasSignature},
		FailureKind: r.FailureKind, BodyTruncated: r.BodyTruncated, BodyOmitted: r.BodyOmitted,
	}
	if r.Body != nil {
		d.Body = new(strings.ToValidUTF8(string(r.Body), "�"))
		d.BodyIsJSON = json.Valid(r.Body)
	}
	return d, nil
}

// WebhookBranches lists the branches that appear in a company's notices.
func (s *PlatformService) WebhookBranches(ctx context.Context, companyID int64) ([]NamedRef, error) {
	rows, err := s.store.Q.ListWebhookDeliveryBranches(ctx, &companyID)
	if err != nil {
		return nil, fmt.Errorf("listar sucursales de los avisos: %w", err)
	}
	out := make([]NamedRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, NamedRef{ID: r.ID, Name: r.Name})
	}
	return out, nil
}

func platformSlug(name string) string {
	if name == domain.DiDiPlatformName {
		return "didi"
	}
	return "uber-eats"
}

func ref(id *int64, name *string) *NamedRef {
	if id == nil {
		return nil
	}
	r := &NamedRef{ID: *id}
	if name != nil {
		r.Name = *name
	}
	return r
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
