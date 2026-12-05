//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// EL CÓDIGO DE SUCURSAL SE CAMBIA DESDE AJUSTES (spec 104): forma de 3 a 6 en el servidor, único en la
// empresa y libre entre empresas, en mayúsculas aunque llegue en minúsculas; una sucursal ajena no
// existe para quien la pide.
func TestBranchCodeCanBeChangedWithinTheCompany(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	empresa := makeCompany(t, st, "empresa-codigos")
	otra := makeCompany(t, st, "empresa-codigos-otra")
	segunda, _ := addBranch(t, st, empresa, "NORTE")
	svc := app.NewCompanyService(st)
	ctx, soltar, err := st.AcquireTenant(context.Background(), empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()

	if hq := headquartersCode(t, st, empresa); !regexp.MustCompile(`^[A-Z0-9]{3,6}$`).MatchString(hq) {
		t.Fatalf("una empresa nueva nació con la matriz en el código %q, fuera de 3 a 6", hq)
	}
	v, err := svc.SetBranchCode(ctx, segunda, " nor ")
	if err != nil || v.Code != "NOR" {
		t.Fatalf("cambiar a « nor » dio %+v %v; quiere NOR", v, err)
	}
	for _, malo := range []string{"no-r", "AB", "ABCDEFG", "", "CAFÉ"} {
		if _, err := svc.SetBranchCode(ctx, segunda, malo); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("el código %q dio %v; quiere ErrValidation", malo, err)
		}
	}
	// «NOR» y «NOR000» son códigos distintos, pero completados a 6 dan el mismo prefijo: la referencia
	// dejaría de decir de qué sucursal es el pedido.
	tercera, _ := addBranch(t, st, empresa, "TERCE")
	if _, err := svc.SetBranchCode(ctx, tercera, "NOR000"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("NOR000 con NOR ya tomado dio %v; quiere ErrConflict (mismo prefijo de referencia)", err)
	}
	if _, err := svc.SetBranchCode(ctx, segunda, headquartersCode(t, st, empresa)); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("repetir el código de la matriz dio %v; quiere ErrConflict", err)
	}
	if _, err := svc.SetBranchCode(ctx, segunda, headquartersCode(t, st, otra)); err != nil && headquartersCode(t, st, otra) != headquartersCode(t, st, empresa) {
		t.Fatalf("el código de otra empresa debería poder usarse: %v", err)
	}
	// La lista como owner trae todas las empresas: el aislamiento lo prueba TestBranchCodesAreIsolated.
	lista, err := svc.BranchCodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range lista {
		if b.ID == segunda && b.Code == "NOR" && b.Name != "" {
			return
		}
	}
	t.Fatalf("la lista no trae la sucursal %d con su código nuevo", segunda)
}

// LISTAR Y CAMBIAR CÓDIGOS BAJO RLS EN LOS TRES CASOS DONDE YA FALLÓ: otra empresa, conexión reciclada
// y sin empresa no ven ni cambian las sucursales de la empresa dueña.
func TestBranchCodesAreIsolated(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	owner := makeCompany(t, st, "empresa-codigos-a")
	other := makeCompany(t, st, "empresa-codigos-b")
	branch := headquartersOf(t, st, owner)
	before := headquartersCode(t, st, owner)

	inTheThreeCases(t, owner, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewCompanyService(st)
		lista, err := svc.BranchCodes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range lista {
			if b.ID == branch {
				t.Fatalf("vio la sucursal %d de otra empresa", branch)
			}
		}
		if _, err := svc.SetBranchCode(ctx, branch, "ROBO"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("cambiar la sucursal de otra empresa dio %v; quiere ErrNotFound", err)
		}
	})
	if after := headquartersCode(t, st, owner); after != before {
		t.Fatalf("el código de la empresa dueña cambió de %q a %q desde otra sesión", before, after)
	}
}

// LAS RUTAS DEL CÓDIGO LAS DECIDE EL PERMISO business.configure, y el cuerpo malformado es 400.
func TestBranchCodeRoutesAreGatedByBusinessConfigure(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, Company: app.NewCompanyService(st), Broker: realtime.NewBroker(), Permissions: porRol(nil)})
	r := httpapi.Router(config.Config{}, jm, h, st)
	branch := headquartersOf(t, st, defaultCompanyID)
	path := "/api/v1/branches/" + itoa(int(branch)) + "/code"
	tok := func(role string) string {
		id := makeUser(t, st, "u_codigo_"+role, role)
		s, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: role, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	cajero, admin := tok("cajero"), tok("admin")
	if w := do(t, r, http.MethodPatch, path, cajero, []byte(`{"code":"CEN"}`), "application/json"); w.Code != http.StatusForbidden {
		t.Fatalf("el cajero cambió el código: %d", w.Code)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/branches", cajero, nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("el cajero listó las sucursales: %d", w.Code)
	}
	if w := do(t, r, http.MethodPatch, path, admin, []byte(`{"code":`), "application/json"); w.Code != http.StatusBadRequest {
		t.Fatalf("cuerpo malformado = %d; quiere 400", w.Code)
	}
	if w := do(t, r, http.MethodPatch, path, admin, []byte(`{"code":"c-n"}`), "application/json"); w.Code != http.StatusBadRequest {
		t.Fatalf("código inválido = %d; quiere 400", w.Code)
	}
	if w := do(t, r, http.MethodPatch, path, admin, []byte(`{"code":"cen"}`), "application/json"); w.Code != http.StatusOK {
		t.Fatalf("el admin no pudo cambiar el código: %d %s", w.Code, w.Body)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/branches", admin, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("el admin no pudo listar: %d", w.Code)
	} else if m := rawJSON(t, w.Body.Bytes()); m["items"] == nil {
		t.Fatalf("la lista no trae items: %s", w.Body)
	}
}
