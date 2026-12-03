package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// El modo del cierre (spec 101) llega del cliente al guardarse: ausente o desconocido se rechaza,
// nunca cae a «avisar» en silencio (principio V).
func TestParseCashCloseMode(t *testing.T) {
	s := func(v string) *string { return &v }
	cases := []struct {
		name string
		in   *string
		want CashCloseMode
		ok   bool
	}{
		{"avisar", s("warn"), CashCloseWarn, true},
		{"bloquear", s("block"), CashCloseBlock, true},
		{"ausente", nil, "", false},
		{"vacío", s(""), "", false},
		{"mayúsculas", s("WARN"), "", false},
		{"en español", s("avisar"), "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseCashCloseMode(c.in)
			if c.ok {
				if err != nil || got != c.want {
					t.Fatalf("ParseCashCloseMode = %q, %v; quiere %q", got, err, c.want)
				}
				return
			}
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("error = %v; quiere ErrValidation", err)
			}
		})
	}
}

// La puerta del cierre por modo. En «avisar» con la entrada abierta, la puerta deja pasar con
// Warn; el modo cero se comporta como «bloquear»: un camino que olvide pasar el modo falla del lado
// estricto, nunca abre el cierre.
func TestCashCloseGateByMode(t *testing.T) {
	now := at("2026-12-02 22:00")
	since := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	const ana, gina = int64(12), int64(20)
	gerente := []Permission{PermCashCloseWithoutClockOut}
	inside := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(7 * time.Hour)}
	old := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(StaleOpenAfter + time.Minute)}
	gone := CashAttendance{Enabled: true, Tracks: true, Active: false, OpenSince: since(time.Hour)}

	type want struct{ applies, ready, warn, stale, isSelf, canAuthorize bool }
	cases := []struct {
		name string
		mode CashCloseMode
		in   CashCloseInput
		want want
	}{
		{"avisar, asistencia apagada", CashCloseWarn, CashCloseInput{Opener: CashAttendance{Tracks: true, OpenSince: since(time.Hour)}, OpenerID: ana, CloserID: gina}, want{ready: true}},
		{"avisar, no lleva asistencia", CashCloseWarn, CashCloseInput{Opener: CashAttendance{Enabled: true, OpenSince: since(time.Hour)}, OpenerID: ana, CloserID: gina}, want{ready: true}},
		{"avisar, ya marcó su salida", CashCloseWarn, CashCloseInput{Opener: CashAttendance{Enabled: true, Tracks: true, Active: true}, OpenerID: ana, CloserID: gina}, want{applies: true, ready: true}},
		{"avisar, entrada de hoy", CashCloseWarn, CashCloseInput{Opener: inside, OpenerID: ana, CloserID: gina, Perms: gerente}, want{applies: true, ready: true, warn: true}},
		{"avisar, entrada de más de 16 h", CashCloseWarn, CashCloseInput{Opener: old, OpenerID: ana, CloserID: gina}, want{applies: true, ready: true, warn: true, stale: true}},
		{"avisar, quien abrió es quien cierra", CashCloseWarn, CashCloseInput{Opener: inside, OpenerID: gina, CloserID: gina, Perms: gerente}, want{applies: true, ready: true, warn: true, isSelf: true}},
		{"avisar, dada de baja", CashCloseWarn, CashCloseInput{Opener: gone, OpenerID: ana, CloserID: gina}, want{applies: true, ready: true, warn: true}},
		{"bloquear, entrada de hoy", CashCloseBlock, CashCloseInput{Opener: inside, OpenerID: ana, CloserID: gina, Perms: gerente}, want{applies: true, canAuthorize: true}},
		{"bloquear, entrada de más de 16 h", CashCloseBlock, CashCloseInput{Opener: old, OpenerID: ana, CloserID: gina}, want{applies: true, stale: true}},
		{"bloquear, ya marcó su salida", CashCloseBlock, CashCloseInput{Opener: CashAttendance{Enabled: true, Tracks: true, Active: true}, OpenerID: ana, CloserID: gina}, want{applies: true, ready: true}},
		{"modo cero se comporta como bloquear", "", CashCloseInput{Opener: inside, OpenerID: ana, CloserID: gina, Perms: gerente}, want{applies: true, canAuthorize: true}},
		{"modo desconocido se comporta como bloquear", "avisar", CashCloseInput{Opener: inside, OpenerID: ana, CloserID: gina}, want{applies: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.in.Mode = c.mode
			g := CashCloseGate(c.in, now)
			got := want{g.Applies, g.Ready, g.Warn, g.Stale, g.IsSelf, g.CanAuthorize}
			if got != c.want {
				t.Fatalf("gate = %+v; quiere %+v", got, c.want)
			}
		})
	}
}

// En «avisar» el cierre pasa sin motivo ni permiso, y el motivo que mande un cliente viejo se
// conserva para el evento sin autorizar nada. En «bloquear», la regla de la spec 046 intacta.
func TestCashCloseAttendanceInWarnMode(t *testing.T) {
	now := at("2026-12-02 22:00")
	since := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	reason := func(s string) *string { return &s }
	const ana, gina = int64(12), int64(20)
	inside := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(7 * time.Hour)}
	long := strings.Repeat("ñ", 250)

	cases := []struct {
		name       string
		in         CashCloseInput
		warned     bool
		authorized bool
		reason     string
		err        error
	}{
		{name: "avisar sin motivo ni permiso: pasa con aviso", in: CashCloseInput{Mode: CashCloseWarn, Opener: inside, OpenerID: ana, CloserID: gina}, warned: true},
		{name: "avisar, quien abrió cierra con su entrada de hoy: pasa con aviso", in: CashCloseInput{Mode: CashCloseWarn, Opener: inside, OpenerID: gina, CloserID: gina}, warned: true},
		{name: "avisar con motivo de un cliente viejo: aviso, no autorización", in: CashCloseInput{Mode: CashCloseWarn, Opener: inside, OpenerID: ana, CloserID: gina, AuthorizedReason: reason("  Se fue sin checar  ")}, warned: true, reason: "Se fue sin checar"},
		{name: "avisar con motivo de puros espacios: aviso sin motivo", in: CashCloseInput{Mode: CashCloseWarn, Opener: inside, OpenerID: ana, CloserID: gina, AuthorizedReason: reason("   ")}, warned: true},
		{name: "avisar con motivo larguísimo: se recorta a 200 runas", in: CashCloseInput{Mode: CashCloseWarn, Opener: inside, OpenerID: ana, CloserID: gina, AuthorizedReason: reason(long)}, warned: true, reason: strings.Repeat("ñ", 200)},
		{name: "avisar sin entrada abierta: cierre normal, sin aviso", in: CashCloseInput{Mode: CashCloseWarn, Opener: CashAttendance{Enabled: true, Tracks: true, Active: true}, OpenerID: ana, CloserID: gina}},
		{name: "bloquear sin motivo: 409 con el nombre", in: CashCloseInput{Mode: CashCloseBlock, Opener: inside, OpenerID: ana, OpenerName: "Ana", CloserID: gina}, err: ErrCashOpenerClockedIn},
		{name: "bloquear con motivo sin permiso: 403", in: CashCloseInput{Mode: CashCloseBlock, Opener: inside, OpenerID: ana, CloserID: gina, AuthorizedReason: reason("Se fue")}, err: ErrForbidden},
		{name: "bloquear, propio con entrada de hoy: con PIN", in: CashCloseInput{Mode: CashCloseBlock, Opener: inside, OpenerID: gina, CloserID: gina, Perms: []Permission{PermCashCloseWithoutClockOut}, AuthorizedReason: reason("Se fue")}, err: ErrCashClockOutWithPIN},
		{name: "bloquear con permiso y motivo: autorizado", in: CashCloseInput{Mode: CashCloseBlock, Opener: inside, OpenerID: ana, CloserID: gina, Perms: []Permission{PermCashCloseWithoutClockOut}, AuthorizedReason: reason("Se fue sin checar")}, authorized: true, reason: "Se fue sin checar"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := CashCloseAttendance(c.in, now)
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("error = %v; quiere %v", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if d.Warned != c.warned || d.Authorized != c.authorized || d.Reason != c.reason {
				t.Fatalf("decisión = %+v (%d runas); quiere warned=%v authorized=%v reason=%q",
					d, utf8.RuneCountInString(d.Reason), c.warned, c.authorized, c.reason)
			}
		})
	}
}
