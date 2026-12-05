package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// CompanyService gestiona la empresa (tenant) del usuario autenticado. Bajo RLS (policy
// company_self) el store solo ve/edita la fila de la propia empresa: no puede tocar otra.
type CompanyService struct {
	store *store.Store
}

func NewCompanyService(s *store.Store) *CompanyService { return &CompanyService{store: s} }

func (s *CompanyService) Get(ctx context.Context, companyID int64) (domain.Company, error) {
	co, err := s.store.QC(ctx).GetCompany(ctx, companyID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Company{}, domain.ErrNotFound
		}
		return domain.Company{}, err
	}
	return domain.Company{ID: co.ID, Slug: co.Slug, Name: co.Name, IsActive: co.IsActive}, nil
}

// Name returns the company's name read under that company's own session (RLS «solo mi fila»).
// Lo usa el aviso de un 500 (spec 070), que corre fuera del request: abre su propia transacción con
// la empresa del aviso en vez de depender de lo que traiga el contexto.
func (s *CompanyService) Name(ctx context.Context, companyID int64) (string, error) {
	var name string
	err := s.store.WithTenant(ctx, companyID, func(q *db.Queries) error {
		co, err := q.GetCompany(ctx, companyID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		name = co.Name
		return err
	})
	return name, err
}

// Update cambia nombre y slug de la empresa. Valida el formato del slug y mapea el choque de
// unicidad (otra empresa ya lo usa) a ErrConflict. RLS with-check impide editar otra empresa.
func (s *CompanyService) Update(ctx context.Context, companyID int64, name, slug string) (domain.Company, error) {
	if name == "" || !domain.ValidSlug(slug) {
		return domain.Company{}, domain.ErrValidation
	}
	co, err := s.store.QC(ctx).UpdateCompany(ctx, db.UpdateCompanyParams{ID: companyID, Name: name, Slug: slug})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
			return domain.Company{}, domain.ErrConflict
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Company{}, domain.ErrNotFound
		}
		return domain.Company{}, err
	}
	return domain.Company{ID: co.ID, Slug: co.Slug, Name: co.Name, IsActive: co.IsActive}, nil
}

// BranchCodeView es una sucursal con su código, como la muestra Ajustes del negocio.
type BranchCodeView struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Code           string `json:"code"`
	IsHeadquarters bool   `json:"isHeadquarters"`
	IsActive       bool   `json:"isActive"`
}

// BranchCodes lista las sucursales de la empresa de la sesión con su código (spec 104).
func (s *CompanyService) BranchCodes(ctx context.Context) ([]BranchCodeView, error) {
	rows, err := s.store.QC(ctx).ListBranchCodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BranchCodeView, 0, len(rows))
	for _, r := range rows {
		out = append(out, BranchCodeView{ID: r.ID, Name: r.Name, Code: r.Code, IsHeadquarters: r.IsHeadquarters, IsActive: r.IsActive})
	}
	return out, nil
}

// SetBranchCode cambia el código de una sucursal. La forma la valida el dominio antes de tocar la
// base (el check de la 0136 es la red de abajo); otra sucursal de la empresa con el mismo código es
// un conflicto, y una sucursal ajena «no existe» (RLS).
func (s *CompanyService) SetBranchCode(ctx context.Context, branchID int64, code string) (BranchCodeView, error) {
	c, err := domain.ValidBranchCode(code)
	if err != nil {
		return BranchCodeView{}, err
	}
	q := s.store.QC(ctx)
	// Antes que el único de la base: un prefijo repetido no lo ve, y con dos altas a la vez gana uno
	// (cambiar un código es raro y lo hace quien configura el negocio).
	taken, err := q.BranchCodePrefixTaken(ctx, db.BranchCodePrefixTakenParams{ID: branchID, Code: c})
	if err != nil {
		return BranchCodeView{}, err
	}
	if taken {
		return BranchCodeView{}, fmt.Errorf("%w: otra sucursal ya empieza sus referencias con %s", domain.ErrConflict, c+strings.Repeat("0", 6-len(c)))
	}
	row, err := q.SetBranchCode(ctx, db.SetBranchCodeParams{ID: branchID, Code: c})
	if err != nil {
		var pgErr *pgconn.PgError
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return BranchCodeView{}, domain.ErrNotFound
		case errors.As(err, &pgErr) && pgErr.Code == "23505":
			return BranchCodeView{}, fmt.Errorf("%w: otra sucursal ya usa el código %s", domain.ErrConflict, c)
		}
		return BranchCodeView{}, err
	}
	return BranchCodeView{ID: row.ID, Name: row.Name, Code: row.Code, IsHeadquarters: row.IsHeadquarters, IsActive: row.IsActive}, nil
}
