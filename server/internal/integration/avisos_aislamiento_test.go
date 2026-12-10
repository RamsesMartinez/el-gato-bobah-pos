//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

const deliveryCols = `(platform, outcome, reason, status_code, has_signature, body_bytes, body_truncated, body_omitted, company_id, body)`

// seedDeliveries siembra, como owner, un aviso de cada empresa y uno SIN empresa (el rechazado que
// nadie autenticó). El recorrido de TestEveryCompanyTableIsIsolated no siembra nulos: este sí.
func seedDeliveries(t *testing.T, st *store.Store, a, b int64) {
	t.Helper()
	for _, company := range []any{a, b, nil} {
		if _, err := st.Pool.Exec(context.Background(), "insert into platform_webhook_deliveries "+deliveryCols+
			` values ('Didi', 'accepted', null, 200, true, 15, false, false, $1, 'nombre: Cliente')`, company); err != nil {
			t.Fatalf("sembrar aviso de %v: %v", company, err)
		}
	}
}

// EL REGISTRO DE AVISOS NO SE CRUZA ENTRE EMPRESAS, Y LO SIN EMPRESA NO LO VE NINGUNA (spec 106,
// FR-007), en los tres casos donde RLS ya falló: otra empresa, conexión reciclada y sin empresa.
func TestWebhookDeliveriesAreIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	a := makeCompany(t, st, "avisos-a")
	b := makeCompany(t, st, "avisos-b")
	seedDeliveries(t, st, a, b)

	recycled := appRoleStoreWithOneConn(t)
	_, release, err := recycled.AcquireTenant(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	release()
	casos := map[string]interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}{
		"otra empresa":       conexionDeEmpresa(t, appRoleStore(t), b),
		"conexión reciclada": recycled.Pool,
		"sin empresa":        appRoleStore(t).Pool,
	}
	for nombre, q := range casos {
		var deA, sinEmpresa int
		if err := q.QueryRow(ctx, `select count(*) filter (where company_id = $1), count(*) filter (where company_id is null)
			from platform_webhook_deliveries`, a).Scan(&deA, &sinEmpresa); err != nil {
			t.Fatalf("%s: %v", nombre, err)
		}
		if deA != 0 || sinEmpresa != 0 {
			t.Errorf("%s: ve %d avisos de la empresa A y %d sin empresa", nombre, deA, sinEmpresa)
		}
	}
}

// INSERTAR, NO SOLO LEER. Un `insert … returning` falla para la fila sin empresa (exige pasar la
// política de select), y ninguna prueba de catálogo inserta: así es como la auditoría de los
// rechazados se habría perdido en silencio.
func TestTheAppRoleRecordsDeliveriesOnlyForItselfOrForNobody(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	a := makeCompany(t, st, "avisos-ins-a")
	b := makeCompany(t, st, "avisos-ins-b")
	insertar := func(st *store.Store, ctx context.Context, company *int64) error {
		return st.QC(ctx).InsertWebhookDelivery(ctx, db.InsertWebhookDeliveryParams{
			Platform: "Uber Eats", Outcome: "rejected", Reason: new("unauthenticated"), StatusCode: 401,
			CompanyID: company,
		})
	}

	inTheThreeCases(t, a, b, func(t *testing.T, st *store.Store, ctx context.Context) {
		if err := insertar(st, ctx, nil); err != nil {
			t.Fatalf("el rol del negocio no pudo registrar un aviso sin empresa: %v", err)
		}
		if err := insertar(st, ctx, &a); !esPermisoDenegado(err) {
			t.Fatalf("una sesión ajena registró un aviso a nombre de la empresa A: %v", err)
		}
	})

	app := appRoleStore(t)
	ctx, release, err := app.AcquireTenant(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := insertar(app, ctx, &a); err != nil {
		t.Fatalf("la empresa A no pudo registrar su propio aviso: %v", err)
	}
	asA := conexionDeEmpresa(t, app, a)
	for _, sql := range []string{`update platform_webhook_deliveries set status_code = 200`, `delete from platform_webhook_deliveries`} {
		if _, err := asA.Exec(context.Background(), sql); !esPermisoDenegado(err) {
			t.Fatalf("el rol del negocio pudo alterar la auditoría (%s): %v", sql, err)
		}
	}
}

// LA CONSOLA LO VE TODO, Y SOLO LO VE: todas las empresas y lo sin empresa, aunque la conexión
// traiga una empresa heredada (la lección de la 0069), y nada de escribir.
func TestTheConsoleReadsEveryDeliveryAndWritesNone(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	prepararRolDePlataforma(t, st)
	a := makeCompany(t, st, "avisos-con-a")
	b := makeCompany(t, st, "avisos-con-b")
	seedDeliveries(t, st, a, b)
	plataforma := platformRoleStore(t)
	ctx := context.Background()

	conn, err := plataforma.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `select set_config('app.company_id', $1, false)`, itoa(int(a))); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := conn.QueryRow(ctx, `select count(*) from platform_webhook_deliveries`).Scan(&n); err != nil {
		t.Fatalf("la consola no puede leer el registro de avisos: %v", err)
	}
	if n != 3 {
		t.Fatalf("la consola ve %d de 3 avisos con una empresa heredada en la conexión", n)
	}
	for _, sql := range []string{
		"insert into platform_webhook_deliveries " + deliveryCols + ` values ('Didi', 'accepted', null, 200, true, 0, false, false, null, null)`,
		`update platform_webhook_deliveries set status_code = 500`,
		`delete from platform_webhook_deliveries`,
	} {
		if _, err := conn.Exec(ctx, sql); !esPermisoDenegado(err) {
			t.Fatalf("la consola pudo alterar la auditoría (%s): %v", sql, err)
		}
	}

	// Sin el `to gatobobah_platform`, el `using (true)` se sumaría al rol del negocio y cada
	// empresa leería los avisos de todas.
	var roles []string
	if err := st.Pool.QueryRow(ctx, `select roles::text[] from pg_policies
		where tablename = 'platform_webhook_deliveries' and qual = 'true'`).Scan(&roles); err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 || roles[0] != "gatobobah_platform" {
		t.Fatalf("la política que lo deja ver todo aplica a %v; debe ser solo gatobobah_platform", roles)
	}
}
