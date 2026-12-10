package app

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// IncomingSoundService es cómo suena el aviso de pedido entrante de la empresa (spec 112).
type IncomingSoundService struct {
	store *store.Store
}

// NewIncomingSoundService arma el servicio.
func NewIncomingSoundService(s *store.Store) *IncomingSoundService {
	return &IncomingSoundService{store: s}
}

// Settings devuelve el ajuste de la empresa y el sonido de cada plataforma que puede traer pedidos.
// Sin fila de ajustes (empresa recién creada), el aviso de siempre.
func (s *IncomingSoundService) Settings(ctx context.Context) (domain.IncomingSoundSettings, error) {
	return incomingSoundSettings(ctx, s.store.QC(ctx))
}

func incomingSoundSettings(ctx context.Context, q *db.Queries) (domain.IncomingSoundSettings, error) {
	out := domain.DefaultIncomingSound()
	row, err := q.GetIncomingSoundSettings(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return out, fmt.Errorf("leer el sonido del aviso: %w", err)
	default:
		out.Sound, out.EverySeconds, out.Volume = row.IncomingSound, int(row.IncomingSoundEveryS), int(row.IncomingSoundVolume)
	}
	plats, err := q.ListIncomingSoundPlatforms(ctx)
	if err != nil {
		return out, fmt.Errorf("listar las plataformas del aviso: %w", err)
	}
	for _, p := range plats {
		out.Platforms = append(out.Platforms, domain.PlatformSound{PlatformID: int64(p.ID), Name: p.Name, Sound: p.IncomingSound})
	}
	return out, nil
}

// SetSettings guarda el sonido base, el intervalo, el volumen y el sonido de cada plataforma que venga
// (gana el último que guarda); una plataforma que no viene conserva el suyo. Deja el antes y el después
// en la bitácora. Una plataforma que no es de la empresa —RLS la oculta— rechaza todo el cambio.
func (s *IncomingSoundService) SetSettings(ctx context.Context, actor int64, v domain.IncomingSoundSettings) (domain.IncomingSoundSettings, error) {
	if err := v.Validate(); err != nil {
		return domain.IncomingSoundSettings{}, err
	}
	for _, p := range v.Platforms {
		// La columna es smallint: un id más grande respondería 500 desde pgx en vez de 400.
		if p.PlatformID <= 0 || p.PlatformID > math.MaxInt16 {
			return domain.IncomingSoundSettings{}, fmt.Errorf("%w: la plataforma %d no existe", domain.ErrValidation, p.PlatformID)
		}
	}
	var after domain.IncomingSoundSettings
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		before, err := incomingSoundSettings(ctx, q)
		if err != nil {
			return err
		}
		n, err := q.SetIncomingSoundSettings(ctx, db.SetIncomingSoundSettingsParams{Sound: v.Sound,
			EveryS: int16(v.EverySeconds), Volume: int16(v.Volume), UpdatedBy: &actor})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: primero captura los datos del negocio", domain.ErrValidation)
		}
		for _, p := range v.Platforms {
			n, err := q.SetPlatformIncomingSound(ctx, db.SetPlatformIncomingSoundParams{ID: int16(p.PlatformID), Sound: p.Sound})
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%w: la plataforma %d no existe", domain.ErrValidation, p.PlatformID)
			}
		}
		if after, err = incomingSoundSettings(ctx, q); err != nil {
			return err
		}
		return auditEntity(ctx, q, domain.AuditSettingsIncomingSound, "business_settings", 0, nil, &actor, before, after)
	})
	return after, err
}
