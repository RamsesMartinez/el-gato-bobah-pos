package domain

import (
	"errors"
	"testing"
	"time"
)

func TestValidateResend(t *testing.T) {
	today := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name, report, date, to string
		wantTo                 string
		wantDate               string
		wantErr                bool
	}{
		{name: "cierre a los de siempre", report: "daily_close", date: "2026-11-28", to: "configured", wantDate: "2026-11-28"},
		{name: "mañana de hoy a un correo", report: "morning", date: "2026-12-05", to: "dueno@ejemplo.com", wantTo: "dueno@ejemplo.com", wantDate: "2026-12-05"},
		{name: "el correo se limpia", report: "stock_alerts", date: "2026-12-04", to: "  Dueno@Ejemplo.COM ", wantTo: "dueno@ejemplo.com", wantDate: "2026-12-04"},
		{name: "a 366 días todavía", report: "daily_close", date: "2025-12-04", to: "configured", wantDate: "2025-12-04"},
		{name: "reporte que no existe", report: "weekly", date: "2026-12-04", to: "configured", wantErr: true},
		{name: "reporte vacío", report: "", date: "2026-12-04", to: "configured", wantErr: true},
		{name: "día malformado", report: "daily_close", date: "04/12/2026", to: "configured", wantErr: true},
		{name: "día que no existe", report: "daily_close", date: "2026-02-31", to: "configured", wantErr: true},
		{name: "día en el futuro", report: "daily_close", date: "2026-12-06", to: "configured", wantErr: true},
		{name: "más de 366 días atrás", report: "daily_close", date: "2025-12-03", to: "configured", wantErr: true},
		{name: "correo mal escrito", report: "daily_close", date: "2026-12-04", to: "dueno@ejemplo", wantErr: true},
		{name: "dos correos", report: "daily_close", date: "2026-12-04", to: "a@ejemplo.com, b@ejemplo.com", wantErr: true},
		{name: "destino vacío", report: "daily_close", date: "2026-12-04", to: "", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := ValidateResend(c.report, c.date, c.to, today)
			if c.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("quería ErrValidation, obtuve %v (%+v)", err, r)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.To != c.wantTo || r.Date.Format("2006-01-02") != c.wantDate || string(r.Report) != c.report {
				t.Fatalf("obtuve %+v", r)
			}
		})
	}
}

// El candado del toque doble distingue reporte, día y destino, y es por empresa: dos empresas que
// reenvían lo mismo no se estorban.
func TestResendLockKey(t *testing.T) {
	d := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	a := ResendRequest{Report: ReportDailyClose, Date: d}
	keys := map[string]bool{
		ResendLockKey(1, a): true,
		ResendLockKey(2, a): true,
		ResendLockKey(1, ResendRequest{Report: ReportMorning, Date: d}):                         true,
		ResendLockKey(1, ResendRequest{Report: ReportDailyClose, Date: d.AddDate(0, 0, 1)}):     true,
		ResendLockKey(1, ResendRequest{Report: ReportDailyClose, Date: d, To: "x@ejemplo.com"}): true,
	}
	if len(keys) != 5 {
		t.Fatalf("dos reenvíos distintos comparten candado: %v", keys)
	}
	same := ResendRequest{Report: ReportDailyClose, Date: d}
	if ResendLockKey(1, a) != ResendLockKey(1, same) {
		t.Fatal("el mismo reenvío no da el mismo candado")
	}
}
