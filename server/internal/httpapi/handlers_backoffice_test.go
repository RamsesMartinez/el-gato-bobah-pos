package httpapi

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// EL PERIODO DE GASTOS SE RECHAZA COMO EL DE VENTAS (spec 103).
//
// Un `from` mal escrito que cayera a «todos los gastos» devolvería una lista que se ve correcta y
// contesta otro periodo; uno invertido, cero gastos sin error. Las reglas son las de ResolveRange.
func TestExpenseDateRangeRejectsWhatSalesRejects(t *testing.T) {
	loc, _ := time.LoadLocation("America/Mexico_City")
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC) // 5 dic, 12:00 en la Ciudad de México
	casos := []struct {
		nombre   string
		from, to string
		quiere   *domain.Range
		malo     bool
	}{
		{"sin fechas son todos", "", "", nil, false},
		{"el mes en curso pasa", "2026-12-01", "2026-12-05", &domain.Range{
			From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)}, false},
		{"malformado se rechaza", "2026-12-1", "2026-12-05", nil, true},
		{"un día que no existe se rechaza", "2026-02-31", "2026-03-05", nil, true},
		{"invertido se rechaza", "2026-12-05", "2026-12-01", nil, true},
		{"futuro se rechaza", "2026-12-01", "2026-12-06", nil, true},
		{"más de 366 días se rechaza", "2025-01-01", "2026-12-05", nil, true},
		{"solo una fecha se rechaza", "2026-12-01", "", nil, true},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			q := url.Values{}
			if c.from != "" {
				q.Set("from", c.from)
			}
			if c.to != "" {
				q.Set("to", c.to)
			}
			got, err := expenseDateRange(q, now, loc)
			if c.malo {
				if !errors.Is(err, domain.ErrValidation) {
					t.Fatalf("from=%q to=%q: err = %v, quiere ErrValidation", c.from, c.to, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("from=%q to=%q: %v", c.from, c.to, err)
			}
			if (got == nil) != (c.quiere == nil) || (got != nil && (!got.From.Equal(c.quiere.From) || !got.To.Equal(c.quiere.To))) {
				t.Fatalf("from=%q to=%q: rango = %+v, quiere %+v", c.from, c.to, got, c.quiere)
			}
		})
	}
}
