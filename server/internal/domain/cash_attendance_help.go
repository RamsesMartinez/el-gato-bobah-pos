package domain

import (
	"fmt"
	"slices"
	"strings"
)

// ExplainCashGate no decide nada: lee la CashGate que ya calcularon CashOpenAttendance /
// CashCloseGate, así que nunca ofrece lo que el servidor rechaza.

const (
	CashStageOpen  = "open"
	CashStageClose = "close"
)

// maxNamedAuthorizers: más nombres que esto en un aviso de la caja ya no se leen.
const maxNamedAuthorizers = 5

// CashPerson es alguien de quien depende la caja: quien abre o abrió, o quien puede autorizar.
type CashPerson struct {
	ID     int64
	Name   string
	Active bool
}

// CashGateHelpInput es la puerta ya decidida y lo que hace falta para nombrar a las personas.
type CashGateHelpInput struct {
	Stage string
	Gate  CashGate
	// Person: de quien depende la acción (quien abre, o quien abrió el turno).
	Person CashPerson
	// Viewer: quien consulta.
	Viewer int64
	// Authorizers: las personas activas con el permiso de cerrar sin la salida. Solo se lee al
	// cerrar sin que quien consulta pueda autorizar.
	Authorizers []CashPerson
}

// CashGateHelp es lo que se le dice a quien opera. Vacío cuando la puerta deja pasar.
type CashGateHelp struct {
	Reason string
	Steps  []string
	// Authorizers: a quién pedirle el cierre autorizado, cuando quien consulta no puede.
	Authorizers []string
}

// ExplainCashGate traduce la puerta a su porqué y sus salidas.
func ExplainCashGate(in CashGateHelpInput) CashGateHelp {
	h := CashGateHelp{Steps: []string{}, Authorizers: []string{}}
	g := in.Gate
	if g.Warn {
		return explainWarn(h, in)
	}
	if !g.Applies || g.Ready {
		return h
	}
	if in.Stage == CashStageOpen {
		return explainOpen(h, g)
	}
	return explainClose(h, in)
}

func explainOpen(h CashGateHelp, g CashGate) CashGateHelp {
	h.Reason = "Para abrir la caja, primero marca tu entrada."
	mark := "Marca tu entrada con tu PIN y vuelve a abrir la caja."
	if g.Stale {
		h.Reason = "Para abrir la caja, primero marca tu entrada: la que tienes abierta es de hace más de 16 horas y ya no cuenta como el turno de hoy."
		mark = "Marca tu entrada con tu PIN (la de hace más de 16 horas queda «sin salida») y vuelve a abrir la caja."
	}
	h.Steps = append(h.Steps, mark,
		"Si esta cuenta no es de una sola persona (una cuenta de servicio o compartida), quien administra el personal "+
			"le apaga «Lleva asistencia» en Personal › Empleados; mientras esté encendido, esta cuenta no puede abrir ni cerrar la caja.")
	return h
}

func explainClose(h CashGateHelp, in CashGateHelpInput) CashGateHelp {
	g, p := in.Gate, in.Person
	// Lo que cambia entre «tu» y «su» salida.
	your, Your := "su", "Su"
	if g.IsSelf {
		your, Your = "tu", "Tu"
		h.Reason = "Abriste esta caja y no has marcado tu salida."
	} else {
		h.Reason = CashOpenerClockedIn{Name: p.Name}.Error() + "."
	}
	if g.Stale {
		h.Reason += " " + Your + " entrada es de hace más de 16 horas."
	}

	switch {
	case !p.Active && !g.IsSelf:
		h.Steps = append(h.Steps, fmt.Sprintf("%s ya no está en el personal activo y no puede marcar su salida.", nameOr(p.Name)))
	case g.Stale:
		// Con más de 16 h, checar no cierra esa entrada: la deja «sin salida» y abre otra, y el cierre
		// seguiría esperando. Por eso no se ofrece el PIN.
		h.Steps = append(h.Steps, "Con una entrada tan vieja, solo se puede cerrar sin "+your+" salida.")
	case g.IsSelf:
		h.Steps = append(h.Steps, "Marca tu salida con tu PIN y cierra la caja.")
	default:
		h.Steps = append(h.Steps, fmt.Sprintf("%s marca su salida con su PIN y se cierra la caja.", nameOr(p.Name)))
	}

	if g.CanAuthorize {
		h.Steps = append(h.Steps, fmt.Sprintf("Puedes cerrar sin %s salida y escribir el motivo. %s entrada queda «sin salida».", your, Your))
		return h
	}
	for _, a := range in.Authorizers {
		// Quien abrió solo puede autorizarse con una entrada vieja (CashCloseGate); quien consulta no
		// está aquí porque, si pudiera, CanAuthorize lo habría dicho.
		if a.ID == in.Viewer || (a.ID == p.ID && !g.Stale) {
			continue
		}
		h.Authorizers = append(h.Authorizers, a.Name)
	}
	if len(h.Authorizers) == 0 {
		h.Steps = append(h.Steps, fmt.Sprintf("Nadie en el personal activo tiene el permiso «%s»: quien administra el "+
			"personal se lo da a un rol en Personal › Empleados › Roles.", PermissionLabel(PermCashCloseWithoutClockOut)))
		return h
	}
	h.Steps = append(h.Steps, fmt.Sprintf("Pueden cerrar sin %s salida: %s.", your, nameList(h.Authorizers)))
	return h
}

// explainWarn es el aviso de «avisar» (spec 101): el mismo porqué del bloqueo, pero se puede
// cerrar y la entrada sigue abierta. Sin autorizadores: no hay nada que autorizar.
func explainWarn(h CashGateHelp, in CashGateHelpInput) CashGateHelp {
	g, p := in.Gate, in.Person
	if g.IsSelf {
		h.Reason = "Abriste esta caja y no has marcado tu salida."
	} else {
		h.Reason = CashOpenerClockedIn{Name: p.Name}.Error() + "."
	}
	h.Steps = append(h.Steps, "Puedes cerrar la caja.")
	switch {
	case !p.Active && !g.IsSelf:
		h.Steps = append(h.Steps, fmt.Sprintf("%s ya no está en el personal activo: su entrada se corrige en Asistencia.", nameOr(p.Name)))
	case g.Stale:
		// Con más de 16 h checar no cierra esa entrada: la deja «sin salida» y abre otra. Por eso no se
		// ofrece el PIN.
		whose := "Su"
		if g.IsSelf {
			whose = "Tu"
		}
		h.Reason += " " + whose + " entrada es de hace más de 16 horas."
		h.Steps = append(h.Steps, whose+" entrada es de hace más de 16 horas: al checar quedará «sin salida», o se corrige en Asistencia.")
	case g.IsSelf:
		h.Steps = append(h.Steps, "Marca tu salida con tu PIN cuando termines tu turno.")
	default:
		h.Steps = append(h.Steps, fmt.Sprintf("%s marca su salida con su PIN cuando termine su turno.", nameOr(p.Name)))
	}
	return h
}

func nameOr(name string) string {
	if strings.TrimSpace(name) == "" {
		return "Quien abrió esta caja"
	}
	return name
}

// nameList nombra a los primeros y cuenta el resto.
func nameList(names []string) string {
	if len(names) <= maxNamedAuthorizers {
		return strings.Join(names, ", ")
	}
	shown := slices.Clone(names[:maxNamedAuthorizers])
	return fmt.Sprintf("%s y %d más", strings.Join(shown, ", "), len(names)-maxNamedAuthorizers)
}

// CashAttendanceAgentStep es el paso que solo aplica a un agente con el MCP. Por esa conexión no se
// marca entrada ni salida (quien tuviera el token marcaría horas de otros), y el cierre autorizado se
// ofrece solo cuando la puerta ya dijo que quien consulta puede. Con warn («avisar», spec 101) el
// cierre pasa sin el argumento, aunque la puerta esté lista.
func CashAttendanceAgentStep(stage string, ready, canAuthorize, warn bool) string {
	switch {
	case warn:
		return "Se puede cerrar con cash_session_close sin authorized_close_reason. Por esta conexión no se marca la salida: " +
			"la persona la marca con su PIN en la caja."
	case ready:
		return ""
	case stage == CashStageOpen:
		return "Por esta conexión no se marca la entrada: la persona la marca con su PIN en la caja."
	case canAuthorize:
		return "Para cerrar sin esa salida: cash_session_close con authorized_close_reason (por qué se cierra sin ella, " +
			"de 3 a 200 caracteres) y lo contado que dicte quien está frente a la caja."
	default:
		return "Por esta conexión no se marca la salida ni se puede cerrar sin ella: pide el cierre a quien tenga el permiso para cerrar sin la salida de quien abrió."
	}
}
