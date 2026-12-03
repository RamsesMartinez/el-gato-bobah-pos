package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// cashPerson es la asistencia de una persona al abrir o cerrar caja (spec 046).
type cashPerson struct {
	Attendance domain.CashAttendance
	Name       string
	// EntryID: su entrada abierta; 0 si no tiene.
	EntryID int64
}

// cashAttendanceOf lee la asistencia de `userID` con su fila tomada `for share`. Todo con el MISMO
// `q`: una lectura por otra conexión no la protege el candado, y una entrada o salida que confirma
// en otra tableta se colaría entre la lectura y la decisión.
func cashAttendanceOf(ctx context.Context, q *db.Queries, userID int64) (cashPerson, error) {
	u, err := q.LockUserAttendanceForCash(ctx, userID)
	if err != nil {
		// Nunca «no aplica»: una persona que RLS no deja ver es de otra empresa, y tratarla como
		// alguien sin asistencia abriría la puerta que la regla cierra.
		if errors.Is(err, pgx.ErrNoRows) {
			return cashPerson{}, domain.ErrNotFound
		}
		return cashPerson{}, err
	}
	// Sin fila de ajustes la asistencia está apagada, igual que para checar (`Clock`) y para la
	// pantalla de Asistencia (`Roster`): la columna nace en `false` y una empresa sin fila nunca la
	// encendió.
	cfg, err := q.GetAttendanceSettings(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return cashPerson{}, err
	}
	p := cashPerson{Name: u.Name, Attendance: domain.CashAttendance{
		Enabled: cfg.AttendanceEnabled, Tracks: u.TracksAttendance, Active: u.IsActive,
	}}
	open, err := q.GetOpenAttendance(ctx, userID)
	switch {
	case err == nil:
		since := open.ClockInAt
		p.Attendance.OpenSince, p.EntryID = &since, open.ID
	case !errors.Is(err, pgx.ErrNoRows):
		return cashPerson{}, err
	}
	return p, nil
}

// cashCloseAuthorizers son las personas que pueden hacer el cierre autorizado: el permiso de cerrar
// sin la salida Y el de operar la caja, que exige toda la ruta del cierre (sin él, la persona
// nombrada recibiría 403). Con el mismo `q`: RLS de la sesión, así que solo nombra a gente activa de
// esta empresa.
func cashCloseAuthorizers(ctx context.Context, q *db.Queries) ([]domain.CashPerson, error) {
	operators, err := q.UsersWithPermission(ctx, string(domain.PermCashOperate))
	if err != nil {
		return nil, err
	}
	operates := make(map[int64]bool, len(operators))
	for _, r := range operators {
		operates[r.ID] = true
	}
	rows, err := q.UsersWithPermission(ctx, string(domain.PermCashCloseWithoutClockOut))
	if err != nil {
		return nil, err
	}
	var out []domain.CashPerson
	for _, r := range rows {
		if operates[r.ID] {
			out = append(out, domain.CashPerson{ID: r.ID, Name: r.Name, Active: true})
		}
	}
	return out, nil
}

// CashAttendancePerson es la persona de la que depende la acción.
type CashAttendancePerson struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// CashAttendanceView es lo que la hoja de la caja necesita antes de contar. Sin IP, aparato ni
// historial: solo lo que decide qué ofrecer.
type CashAttendanceView struct {
	Stage string `json:"stage"`
	// Mode es lo que hace la empresa al cerrar si quien abrió no marcó su salida («warn» o
	// «block», spec 101). Warning: se puede cerrar, pero quien abrió sigue con su entrada abierta.
	Mode         string               `json:"mode"`
	Warning      bool                 `json:"warning"`
	Applies      bool                 `json:"applies"`
	Ready        bool                 `json:"ready"`
	Person       CashAttendancePerson `json:"person"`
	OpenSince    *time.Time           `json:"openSince,omitempty"`
	Stale        bool                 `json:"stale"`
	IsSelf       bool                 `json:"isSelf"`
	CanAuthorize bool                 `json:"canAuthorize"`
	// Reason, NextSteps y Authorizers dicen por qué está bloqueado y cómo se destraba, en palabras
	// de quien opera (domain.ExplainCashGate). Vacíos cuando no hay bloqueo; nunca null.
	Reason      string   `json:"reason"`
	NextSteps   []string `json:"nextSteps"`
	Authorizers []string `json:"authorizers"`
}

// CashAttendanceState dice si la acción que toca en la caja —abrirla si está cerrada, cerrarla si
// está abierta— necesita algo de asistencia. Sale de las mismas funciones de `domain` que aplican
// abrir y cerrar, así que la hoja nunca promete lo que el servidor va a rechazar.
func (s *BackofficeService) CashAttendanceState(ctx context.Context, registerID, userID int64, perms []domain.Permission) (*CashAttendanceView, error) {
	var view *CashAttendanceView
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		if _, err := q.GetCashRegister(ctx, registerID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		stage, personID := domain.CashStageOpen, userID
		sess, err := q.GetOpenSessionByRegister(ctx, registerID)
		switch {
		case err == nil:
			stage, personID = domain.CashStageClose, sess.OpenedBy
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		p, err := cashAttendanceOf(ctx, q, personID)
		if err != nil {
			return err
		}
		mode, err := q.GetCashCloseOpenerMode(ctx)
		if err != nil {
			return err
		}
		now := s.now()
		var g domain.CashGate
		if stage == domain.CashStageOpen {
			g = domain.CashOpenAttendance(p.Attendance, now)
		} else {
			g = domain.CashCloseGate(domain.CashCloseInput{Mode: domain.CashCloseMode(mode), Opener: p.Attendance, OpenerID: personID,
				OpenerName: p.Name, CloserID: userID, Perms: perms}, now)
		}
		person := domain.CashPerson{ID: personID, Name: p.Name, Active: p.Attendance.Active}
		var authorizers []domain.CashPerson
		if stage == domain.CashStageClose && !g.Ready && !g.CanAuthorize {
			authorizers, err = cashCloseAuthorizers(ctx, q)
			if err != nil {
				return err
			}
		}
		help := domain.ExplainCashGate(domain.CashGateHelpInput{Stage: stage, Gate: g, Person: person,
			Viewer: userID, Authorizers: authorizers})
		view = &CashAttendanceView{Stage: stage, Mode: mode, Warning: g.Warn, Applies: g.Applies, Ready: g.Ready, Stale: g.Stale,
			IsSelf: g.IsSelf, CanAuthorize: g.CanAuthorize, OpenSince: p.Attendance.OpenSince,
			Person: CashAttendancePerson{ID: personID, Name: p.Name, Active: p.Attendance.Active},
			Reason: help.Reason, NextSteps: help.Steps, Authorizers: help.Authorizers}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}
