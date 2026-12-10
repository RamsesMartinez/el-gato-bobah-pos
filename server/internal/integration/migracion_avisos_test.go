//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// webhookDeliveriesVersion es la migración del registro de avisos (spec 106).
const webhookDeliveriesVersion = 139

func insertDelivery(ctx context.Context, pool *pgxpool.Pool, cols string, args ...any) error {
	_, err := pool.Exec(ctx, "insert into platform_webhook_deliveries "+cols, args...)
	return err
}

// LA 0139 CON DOS EMPRESAS: sus checks atrapan lo que el código nunca debería escribir, cada
// constante de domain entra (una razón nueva sin su check perdería justo el aviso raro: el insert
// truena con 23514 y la auditoría solo lo loguea), y el Down la quita.
func TestMigrationWebhookDeliveries(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	b := makeCompany(t, st, "mig-avisos-b")

	base := `(platform, outcome, reason, status_code, has_signature, body_bytes, body_truncated, body_omitted, company_id, branch_id, connection_id, body)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	type fila struct {
		name    string
		args    []any
		rechazo bool
	}
	ok := func(outcome domain.WebhookOutcome, reason any, company any) []any {
		return []any{"Uber Eats", string(outcome), reason, 200, true, 3, false, false, company, nil, nil, []byte("abc")}
	}
	filas := []fila{
		{"razón en un aceptado", ok(domain.OutcomeAccepted, "invalid", nil), true},
		{"rechazado sin razón", ok(domain.OutcomeRejected, nil, nil), true},
		{"resultado desconocido", ok("maybe", nil, nil), true},
		{"razón desconocida", ok(domain.OutcomeRejected, "porque sí", nil), true},
		{"código imposible", []any{"Uber Eats", "accepted", nil, 99, true, 0, false, false, nil, nil, nil, nil}, true},
		{"cuerpo mayor que lo recibido", []any{"Uber Eats", "accepted", nil, 200, true, 2, false, false, nil, nil, nil, []byte("abc")}, true},
		{"sucursal sin empresa", []any{"Uber Eats", "accepted", nil, 200, true, 0, false, false, nil, int64(1), nil, nil}, true},
		{"conexión sin empresa", []any{"Uber Eats", "accepted", nil, 200, true, 0, false, false, nil, nil, int64(1), nil}, true},
		{"omitido con cuerpo", []any{"Uber Eats", "rejected", "unauthenticated", 401, false, 3, false, true, nil, nil, nil, []byte("abc")}, true},
		{"plataforma vacía", []any{"", "accepted", nil, 200, true, 0, false, false, nil, nil, nil, nil}, true},
		{"aceptado con empresa", ok(domain.OutcomeAccepted, nil, b), false},
	}
	for _, f := range filas {
		err := insertDelivery(ctx, st.Pool, base, f.args...)
		var pg *pgconn.PgError
		if f.rechazo && !(errors.As(err, &pg) && (pg.Code == "23514" || pg.Code == "22P02")) {
			t.Errorf("%s: se esperaba que un check lo rechazara, err = %v", f.name, err)
		}
		if !f.rechazo && err != nil {
			t.Errorf("%s: %v", f.name, err)
		}
	}

	for _, o := range domain.AllWebhookOutcomes() {
		reasons := []any{nil}
		if o == domain.OutcomeRejected || o == domain.OutcomeFailed {
			reasons = nil
			for _, r := range domain.AllWebhookReasons() {
				reasons = append(reasons, string(r))
			}
		}
		for _, r := range reasons {
			if err := insertDelivery(ctx, st.Pool, base, ok(o, r, nil)...); err != nil {
				t.Errorf("la combinación %s/%v de domain no entra a la tabla: %v", o, r, err)
			}
		}
	}

	migrarAbajoHasta(t, st.Pool, webhookDeliveriesVersion-1)
	var existe bool
	if err := st.Pool.QueryRow(ctx, `select to_regclass('platform_webhook_deliveries') is not null`).Scan(&existe); err != nil {
		t.Fatal(err)
	}
	if existe {
		t.Fatal("el Down no quitó platform_webhook_deliveries")
	}
	migrarArriba(t, st.Pool)
}

// LA MISMA MIGRACIÓN SOBRE UN RESPALDO REAL (constitución IV). Se salta sin
// TEST_RESTORED_DATABASE_URL: la tabla es nueva y no mueve datos, así que lo que esta prueba
// vigila es que suba y baje sobre un esquema de producción y que el rol del negocio pueda insertar.
func TestMigrationWebhookDeliveriesOnRestoredBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	migrarAbajoHasta(t, st.Pool, webhookDeliveriesVersion-1)
	migrarArriba(t, st.Pool)
	app := restoredAppRoleStore(t)
	if _, err := app.Pool.Exec(ctx, `insert into platform_webhook_deliveries
		(platform, outcome, reason, status_code, has_signature, body_bytes, body_truncated, body_omitted)
		values ('Uber Eats', 'rejected', 'unauthenticated', 401, false, 0, false, false)`); err != nil {
		t.Fatalf("el rol del negocio no puede registrar un aviso rechazado: %v", err)
	}
	migrarAbajoHasta(t, st.Pool, webhookDeliveriesVersion-1)
	migrarArriba(t, st.Pool)
}
