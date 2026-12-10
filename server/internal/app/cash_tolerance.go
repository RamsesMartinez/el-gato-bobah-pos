package app

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// CloseExplanation es la explicación de la diferencia que deja quien cierra viendo el esperado
// (#290, fase 4). Se guarda como una nota del corte en la misma transacción del cierre.
type CloseExplanation struct {
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

// CashTolerance es la tolerancia de diferencia de la empresa de la sesión.
func (s *CashReportService) CashTolerance(ctx context.Context) (decimal.Decimal, error) {
	return s.store.QC(ctx).GetCashTolerance(ctx)
}

// SetCashTolerance guarda la tolerancia. Vacía, negativa o absurda es ErrValidation: ausente no es $0.
// Va a la bitácora con el valor anterior: cambiarla reclasifica todos los cortes pasados.
func (s *CashReportService) SetCashTolerance(ctx context.Context, actor int64, v *decimal.Decimal) error {
	t, err := domain.ValidTolerance(v)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		before, err := q.GetCashTolerance(ctx)
		if err != nil {
			return err
		}
		n, err := q.SetCashTolerance(ctx, db.SetCashToleranceParams{Tolerance: t, UpdatedBy: &actor})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return auditEntity(ctx, q, domain.AuditSettingsCashTolerance, "business_settings", 0, nil, &actor,
			map[string]any{"tolerance": before}, map[string]any{"tolerance": t})
	})
}

// CashCloseOpenerMode es lo que hace el cierre si quien abrió no marcó su salida (spec 101).
func (s *CashReportService) CashCloseOpenerMode(ctx context.Context) (domain.CashCloseMode, error) {
	m, err := s.store.QC(ctx).GetCashCloseOpenerMode(ctx)
	return domain.CashCloseMode(m), err
}

// SetCashCloseOpenerMode guarda el modo. Ausente o desconocido es ErrValidation. Va a la bitácora
// con el valor anterior: cambia lo que pasa en todos los cierres de la empresa.
func (s *CashReportService) SetCashCloseOpenerMode(ctx context.Context, actor int64, v *string) error {
	mode, err := domain.ParseCashCloseMode(v)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		before, err := q.GetCashCloseOpenerMode(ctx)
		if err != nil {
			return err
		}
		// Guardar lo que ya tiene no es un cambio, y en la bitácora se leería como uno.
		if before == string(mode) {
			return nil
		}
		n, err := q.SetCashCloseOpenerMode(ctx, db.SetCashCloseOpenerModeParams{Mode: string(mode), UpdatedBy: &actor})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		// La llave no es «mode»: en la bitácora esa ya nombra qué resta un producto.
		return auditEntity(ctx, q, domain.AuditSettingsCashCloseOpenerMode, "business_settings", 0, nil, &actor,
			map[string]any{"openerClockOutMode": before}, map[string]any{"openerClockOutMode": mode})
	})
}

// SetChargeWithoutRegister enciende o apaga «Cobrar sin abrir caja» (spec 110).
//
// La fila de ajustes se toma `for update` ANTES de mirar las cajas abiertas: la apertura toma ese
// mismo ajuste `for share` después de la caja, así que o confirmó antes y aquí se ve su turno, o
// espera y ve el ajuste encendido. Nunca quedan los dos. Apagar no revisa nada: lo cobrado sin caja
// ya tiene su día y se queda fuera de todo corte.
func (s *CashReportService) SetChargeWithoutRegister(ctx context.Context, actor int64, enabled bool) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		before, err := q.LockChargeWithoutRegisterForUpdate(ctx)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if before == enabled {
			return nil
		}
		if enabled {
			abiertas, err := q.ListOpenSessions(ctx)
			if err != nil {
				return err
			}
			nombres := make([]string, len(abiertas))
			for i, a := range abiertas {
				nombres[i] = a.RegisterName
			}
			if err := domain.CanEnableChargeWithoutRegister(nombres); err != nil {
				return err
			}
		}
		// Sin `where`: RLS lo acota a la fila de la empresa. Cero filas es una sesión sin empresa, y la
		// bitácora no puede decir que algo cambió.
		n, err := q.SetChargeWithoutRegister(ctx, db.SetChargeWithoutRegisterParams{Enabled: enabled, UpdatedBy: &actor})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return auditEntity(ctx, q, domain.AuditSettingsChargeWithoutRegister, "business_settings", 0, nil, &actor,
			map[string]any{"chargeWithoutRegister": before}, map[string]any{"chargeWithoutRegister": enabled})
	})
}

// needsExplanation calcula la marca «por explicar» de un corte con la tolerancia de hoy. Nil para
// quien no configura la caja: la marca dice que hubo diferencia.
func needsExplanation(canSee bool, diff *domain.CutDiff, tolerance decimal.Decimal, adjs []domain.Adjustment, next *NextOpeningView) *bool {
	if !canSee || diff == nil {
		return nil
	}
	nota := false
	revertida := map[int64]bool{}
	for _, a := range adjs {
		if a.ReversesID != nil {
			revertida[*a.ReversesID] = true
		}
	}
	for _, a := range adjs {
		if a.Kind == domain.AdjustmentNote && !revertida[a.ID] {
			nota = true
		}
	}
	v := domain.CutNeedsExplanation(diff.Total, tolerance, nota, next != nil)
	return &v
}
