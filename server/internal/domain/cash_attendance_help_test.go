package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// El 1-dic un turno lo abrió una cuenta de servicio que lleva asistencia, y el cierre quedó
// esperando una salida que nadie podía marcar. La consulta respondía stage: close, ready: false,
// isSelf: false, y quien la leyó no supo que existía el cierre autorizado ni quién podía hacerlo.
// Estos casos exigen que el bloqueo traiga su porqué y su salida, en palabras de quien opera.

func helpCtx() (now time.Time, since func(time.Duration) *time.Time) {
	now = at("2026-12-01 22:00")
	return now, func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
}

func joined(h CashGateHelp) string { return h.Reason + " | " + strings.Join(h.Steps, " | ") }

func TestExplainCashGateOpening(t *testing.T) {
	now, since := helpCtx()
	me := CashPerson{ID: 7, Name: "Claude (finanzas)", Active: true}
	cases := []struct {
		name   string
		a      CashAttendance
		reason string
		steps  []string
	}{
		{name: "asistencia del negocio apagada: nada que explicar", a: CashAttendance{Enabled: false, Tracks: true, Active: true}},
		{name: "no lleva asistencia: nada que explicar", a: CashAttendance{Enabled: true, Tracks: false, Active: true}},
		{name: "con entrada vigente: nada que explicar", a: CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(time.Hour)}},
		{name: "sin entrada: marcarla, o apagar «Lleva asistencia» si la cuenta no es de una persona",
			a:      CashAttendance{Enabled: true, Tracks: true, Active: true},
			reason: "primero marca tu entrada", steps: []string{"Marca tu entrada con tu PIN", "«Lleva asistencia»", "cuenta de servicio o compartida"}},
		{name: "entrada de más de 16 h: no cuenta, se marca otra",
			a:      CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(StaleOpenAfter + time.Minute)},
			reason: "más de 16 horas", steps: []string{"Marca tu entrada con tu PIN", "queda «sin salida»"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := CashOpenAttendance(c.a, now)
			h := ExplainCashGate(CashGateHelpInput{Stage: CashStageOpen, Gate: g, Person: me, Viewer: me.ID})
			if h.Steps == nil || h.Authorizers == nil {
				t.Fatalf("steps y authorizers viajan como arreglo aunque estén vacíos: %+v", h)
			}
			if c.reason == "" {
				if h.Reason != "" || len(h.Steps) != 0 {
					t.Fatalf("la caja no está bloqueada y la ayuda dice %q", joined(h))
				}
				return
			}
			if !strings.Contains(h.Reason, c.reason) {
				t.Fatalf("porqué = %q; quiere que diga %q", h.Reason, c.reason)
			}
			for _, s := range c.steps {
				if !strings.Contains(strings.Join(h.Steps, " "), s) {
					t.Fatalf("pasos = %q; falta %q", h.Steps, s)
				}
			}
			if len(h.Authorizers) != 0 {
				t.Fatalf("abrir no tiene cierre autorizado; nombró a %v", h.Authorizers)
			}
		})
	}
}

func TestExplainCashGateClosing(t *testing.T) {
	now, since := helpCtx()
	ana := CashPerson{ID: 1, Name: "Ana", Active: true}
	gina := CashPerson{ID: 2, Name: "Gina", Active: true}
	caro := CashPerson{ID: 3, Name: "Caro", Active: true}
	luis := CashPerson{ID: 4, Name: "Luis", Active: true}
	inside := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(3 * time.Hour)}
	stale := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(StaleOpenAfter + time.Hour)}
	gone := CashAttendance{Enabled: true, Tracks: true, Active: false, OpenSince: since(3 * time.Hour)}
	withPerm := []Permission{PermCashOperate, PermCashCloseWithoutClockOut}
	withoutPerm := []Permission{PermCashOperate}
	// Quienes tienen el permiso en la empresa, Ana incluida: el dominio decide a quién nombrar.
	holders := []CashPerson{ana, gina, luis}

	cases := []struct {
		name        string
		opener      CashAttendance
		openerP     CashPerson
		viewer      CashPerson
		perms       []Permission
		holders     []CashPerson
		reason      string
		has, hasNot []string
		authorizers []string
	}{
		{name: "quien consulta puede autorizar: lo dice y nombra el camino",
			opener: inside, openerP: ana, viewer: gina, perms: withPerm, holders: holders,
			reason: "Ana abrió esta caja y no ha marcado su salida",
			has:    []string{"Ana marca su salida con su PIN", "Puedes cerrar sin su salida", "motivo", "queda «sin salida»"},
			hasNot: []string{"Pueden cerrar"}, authorizers: []string{}},
		{name: "quien consulta no puede: nombra a quién sí, sin la que abrió (su entrada es de hoy)",
			opener: inside, openerP: ana, viewer: caro, perms: withoutPerm, holders: holders,
			reason: "Ana abrió esta caja", has: []string{"Ana marca su salida con su PIN", "Pueden cerrar sin su salida: Gina, Luis"},
			hasNot: []string{"Puedes cerrar"}, authorizers: []string{"Gina", "Luis"}},
		{name: "entrada de más de 16 h: el PIN abriría otra entrada, así que no se ofrece; la que abrió sí puede autorizarse",
			opener: stale, openerP: ana, viewer: caro, perms: withoutPerm, holders: holders,
			reason: "más de 16 horas", has: []string{"Pueden cerrar sin su salida: Ana, Gina, Luis"},
			hasNot: []string{"PIN"}, authorizers: []string{"Ana", "Gina", "Luis"}},
		{name: "la persona fue dada de baja: no se le pide su PIN",
			opener: gone, openerP: CashPerson{ID: 1, Name: "Ana", Active: false}, viewer: caro, perms: withoutPerm, holders: holders,
			reason: "Ana abrió esta caja", has: []string{"Ana ya no está en el personal activo", "Pueden cerrar sin su salida: Gina, Luis"},
			hasNot: []string{"PIN"}, authorizers: []string{"Gina", "Luis"}},
		{name: "quien abrió es quien consulta, con entrada de hoy: marca su salida; autorizarse no",
			opener: inside, openerP: gina, viewer: gina, perms: withPerm, holders: holders,
			reason: "Abriste esta caja y no has marcado tu salida", has: []string{"Marca tu salida con tu PIN", "Pueden cerrar sin tu salida: Ana, Luis"},
			hasNot: []string{"Puedes cerrar"}, authorizers: []string{"Ana", "Luis"}},
		{name: "quien abrió es quien consulta, con entrada vieja y el permiso: puede autorizarse",
			opener: stale, openerP: gina, viewer: gina, perms: withPerm, holders: holders,
			reason: "Abriste esta caja", has: []string{"Puedes cerrar sin tu salida", "Tu entrada queda «sin salida»"},
			hasNot: []string{"PIN"}, authorizers: []string{}},
		{name: "nadie tiene el permiso: dice cuál falta y dónde se da",
			opener: inside, openerP: ana, viewer: caro, perms: withoutPerm, holders: []CashPerson{ana},
			reason: "Ana abrió esta caja", has: []string{"«Cerrar sin la salida de quien abrió»", "Roles"},
			authorizers: []string{}},
		{name: "muchos con el permiso: nombra cinco y cuenta el resto",
			opener: inside, openerP: ana, viewer: caro, perms: withoutPerm,
			holders: []CashPerson{{ID: 11, Name: "P1"}, {ID: 12, Name: "P2"}, {ID: 13, Name: "P3"}, {ID: 14, Name: "P4"},
				{ID: 15, Name: "P5"}, {ID: 16, Name: "P6"}, {ID: 17, Name: "P7"}},
			reason: "Ana abrió esta caja", has: []string{"Pueden cerrar sin su salida: P1, P2, P3, P4, P5 y 2 más"},
			authorizers: []string{"P1", "P2", "P3", "P4", "P5", "P6", "P7"}},
		{name: "sin nombre de quien abrió",
			opener: inside, openerP: CashPerson{ID: 1, Active: true}, viewer: gina, perms: withPerm, holders: holders,
			reason: "Quien abrió esta caja no ha marcado su salida", authorizers: []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := CashCloseGate(CashCloseInput{Opener: c.opener, OpenerID: c.openerP.ID, OpenerName: c.openerP.Name,
				CloserID: c.viewer.ID, Perms: c.perms}, now)
			h := ExplainCashGate(CashGateHelpInput{Stage: CashStageClose, Gate: g, Person: c.openerP,
				Viewer: c.viewer.ID, Authorizers: c.holders})
			if !strings.Contains(h.Reason, c.reason) {
				t.Fatalf("porqué = %q; quiere que diga %q", h.Reason, c.reason)
			}
			all := strings.Join(h.Steps, " ")
			for _, s := range c.has {
				if !strings.Contains(all, s) {
					t.Fatalf("pasos = %q; falta %q", h.Steps, s)
				}
			}
			for _, s := range c.hasNot {
				if strings.Contains(all, s) {
					t.Fatalf("pasos = %q; no debe decir %q", h.Steps, s)
				}
			}
			if !slices.Equal(h.Authorizers, c.authorizers) {
				t.Fatalf("authorizers = %v; quiere %v", h.Authorizers, c.authorizers)
			}
		})
	}
}

// Una sola regla: la ayuda nunca dice «bloqueado» cuando la puerta deja pasar, ni al revés. Recorre
// todas las combinaciones de asistencia, antigüedad, permisos y quién consulta.
func TestExplainCashGateFollowsTheGate(t *testing.T) {
	now, since := helpCtx()
	for _, enabled := range []bool{false, true} {
		for _, tracks := range []bool{false, true} {
			for _, active := range []bool{false, true} {
				for _, open := range []*time.Time{nil, since(time.Hour), since(StaleOpenAfter + time.Minute)} {
					for _, perms := range [][]Permission{nil, {PermCashCloseWithoutClockOut}} {
						for _, self := range []bool{false, true} {
							a := CashAttendance{Enabled: enabled, Tracks: tracks, Active: active, OpenSince: open}
							viewer := int64(2)
							if self {
								viewer = 1
							}
							p := CashPerson{ID: 1, Name: "Ana", Active: active}
							name := fmt.Sprintf("enc=%v lleva=%v activa=%v entrada=%v permiso=%v propia=%v", enabled, tracks, active, open != nil, perms != nil, self)
							og := CashOpenAttendance(a, now)
							oh := ExplainCashGate(CashGateHelpInput{Stage: CashStageOpen, Gate: og, Person: p, Viewer: 1})
							if og.Ready != (oh.Reason == "") {
								t.Fatalf("abrir %s: ready=%v y la ayuda dice %q", name, og.Ready, oh.Reason)
							}
							cg := CashCloseGate(CashCloseInput{Opener: a, OpenerID: 1, OpenerName: "Ana", CloserID: viewer, Perms: perms}, now)
							ch := ExplainCashGate(CashGateHelpInput{Stage: CashStageClose, Gate: cg, Person: p, Viewer: viewer,
								Authorizers: []CashPerson{{ID: 3, Name: "Gina", Active: true}}})
							if cg.Ready != (ch.Reason == "") || cg.Ready != (len(ch.Steps) == 0) {
								t.Fatalf("cerrar %s: ready=%v y la ayuda dice %q", name, cg.Ready, joined(ch))
							}
							// Ofrecer el cierre autorizado es exactamente lo que la puerta permite.
							if offers := strings.Contains(strings.Join(ch.Steps, " "), "Puedes cerrar sin"); offers != cg.CanAuthorize {
								t.Fatalf("cerrar %s: canAuthorize=%v y la ayuda lo ofrece=%v", name, cg.CanAuthorize, offers)
							}
						}
					}
				}
			}
		}
	}
}

// Por el MCP no se marca entrada ni salida (quien tuviera el token marcaría horas de otros), así que
// el agente necesita saber qué SÍ puede hacer con su conexión: el cierre autorizado solo si la
// puerta lo permite, y nunca un argumento que el servidor le va a negar.
func TestCashAttendanceAgentStep(t *testing.T) {
	cases := []struct {
		name                      string
		stage                     string
		ready, canAuthorize, warn bool
		has, hasNot               string
	}{
		{"sin bloqueo no dice nada", CashStageClose, true, false, false, "", "cash_session_close"},
		{"abrir: la entrada no se marca por aquí", CashStageOpen, false, false, false, "PIN en la caja", "authorized_close_reason"},
		{"cerrar pudiendo autorizar: herramienta y argumento", CashStageClose, false, true, false, "cash_session_close con authorized_close_reason", "PIN"},
		{"cerrar sin poder: no ofrece el argumento", CashStageClose, false, false, false, "pide el cierre", "authorized_close_reason"},
		// Cuando nadie tiene el permiso, los pasos ya lo dicen: remitir a «las que se nombran» contradice.
		// Spec 101: en «avisar» la puerta deja pasar (ready) pero el agente tiene que saber que cierra
		// sin el argumento y que la salida no se marca por aquí.
		{"avisar: se cierra sin el argumento", CashStageClose, true, false, true, "cash_session_close sin authorized_close_reason", "pide el cierre"},
		{"cerrar sin poder: no remite a una lista que puede venir vacía", CashStageClose, false, false, false, "pide el cierre", "se nombran"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := CashAttendanceAgentStep(c.stage, c.ready, c.canAuthorize, c.warn)
			if c.has == "" && got != "" {
				t.Fatalf("sin bloqueo dice %q", got)
			}
			if !strings.Contains(got, c.has) || (c.hasNot != "" && strings.Contains(got, c.hasNot)) {
				t.Fatalf("paso = %q; quiere %q y no %q", got, c.has, c.hasNot)
			}
		})
	}
}

// Spec 101: en «avisar» el cierre pasa y el aviso no puede repetir los pasos del bloqueo: nada de
// autorizadores ni de «primero hay que resolverlo». El porqué es el mismo de hoy; el paso dice que se
// puede cerrar y qué pasa con la entrada según el caso.
func TestExplainCashGateInWarnMode(t *testing.T) {
	now, since := helpCtx()
	ana := CashPerson{ID: 12, Name: "Ana", Active: true}
	gina := CashPerson{ID: 20, Name: "Gina", Active: true}
	inside := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(7 * time.Hour)}
	old := CashAttendance{Enabled: true, Tracks: true, Active: true, OpenSince: since(StaleOpenAfter + time.Minute)}
	gone := CashAttendance{Enabled: true, Tracks: true, Active: false, OpenSince: since(time.Hour)}
	cases := []struct {
		name   string
		opener CashPerson
		a      CashAttendance
		closer int64
		reason string
		step   string
	}{
		{"otra persona activa", ana, inside, gina.ID, "Ana abrió esta caja y no ha marcado su salida.", "Ana marca su salida con su PIN cuando termine su turno."},
		{"quien abrió es quien cierra", gina, inside, gina.ID, "Abriste esta caja y no has marcado tu salida.", "Marca tu salida con tu PIN cuando termines tu turno."},
		{"dada de baja", CashPerson{ID: 12, Name: "Ana"}, gone, gina.ID, "Ana abrió esta caja y no ha marcado su salida.", "Ana ya no está en el personal activo: su entrada se corrige en Asistencia."},
		{"entrada de más de 16 h", ana, old, gina.ID, "Ana abrió esta caja y no ha marcado su salida. Su entrada es de hace más de 16 horas.",
			"Su entrada es de hace más de 16 horas: al checar quedará «sin salida», o se corrige en Asistencia."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := CashCloseGate(CashCloseInput{Mode: CashCloseWarn, Opener: c.a, OpenerID: c.opener.ID, OpenerName: c.opener.Name,
				CloserID: c.closer, Perms: []Permission{PermCashCloseWithoutClockOut}}, now)
			h := ExplainCashGate(CashGateHelpInput{Stage: CashStageClose, Gate: g, Person: c.opener, Viewer: c.closer,
				Authorizers: []CashPerson{{ID: 99, Name: "Beto", Active: true}}})
			if h.Reason != c.reason {
				t.Fatalf("reason = %q; quiere %q", h.Reason, c.reason)
			}
			want := []string{"Puedes cerrar la caja.", c.step}
			if !slices.Equal(h.Steps, want) {
				t.Fatalf("steps = %q; quiere %q", h.Steps, want)
			}
			if len(h.Authorizers) != 0 {
				t.Fatalf("en «avisar» no se nombra a quién pedirle nada: %q", h.Authorizers)
			}
			if all := joined(h); strings.Contains(all, "resolver") || strings.Contains(all, "sin su salida") || strings.Contains(all, "sin tu salida") {
				t.Fatalf("el aviso repite el bloqueo: %q", all)
			}
		})
	}
}
