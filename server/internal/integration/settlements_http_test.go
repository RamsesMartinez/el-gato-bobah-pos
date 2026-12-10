//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
)

// LA FRONTERA DE LIQUIDACIONES POR EL ROUTER REAL (spec 107, revisión de seguridad): un valor
// presente y malformado es 400, nunca «todas» ni un truncado a otra plataforma. `platformId` es
// smallint: 65537 truncado a 1 respondería con el dinero de OTRA plataforma.
func TestLaFronteraDeLiquidacionesRechazaLoMalformado(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, Settlements: app.NewSettlementsService(st), Sales: app.NewSalesService(st, clock)})
	r := httpapi.Router(config.Config{}, jm, h, st)
	id := makeUser(t, st, "gerente_frontera_liq", "gerente")
	tok, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: "g", Role: domain.RoleGerente})
	if err != nil {
		t.Fatal(err)
	}
	uber := platformID(t, st, defaultCompanyID, "Uber Eats")

	for _, ruta := range []string{"/api/v1/platform-settlements", "/api/v1/platform-settlements/summary"} {
		for _, q := range []string{
			"platformId=65537", "platformId=abc", "platformId=0",
			fmt.Sprintf("platformId=%d&connectionId=-1", uber), "connectionId=9",
			fmt.Sprintf("platformId=%d&preset=quincena", uber),
		} {
			if w := do(t, r, http.MethodGet, ruta+"?"+q, tok, nil, ""); w.Code != http.StatusBadRequest && w.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s?%s = %d, quiere 4xx de validación", ruta, q, w.Code)
			}
		}
	}
	for _, q := range []string{"", "page=0", fmt.Sprintf("platformId=%d&page=2147483647", uber), fmt.Sprintf("platformId=%d&pageSize=0", uber)} {
		if w := do(t, r, http.MethodGet, "/api/v1/platform-settlements?"+q, tok, nil, ""); w.Code != http.StatusBadRequest && w.Code != http.StatusUnprocessableEntity {
			t.Errorf("lista ?%s = %d, quiere 4xx: sin plataforma o con página imposible", q, w.Code)
		}
	}
	if w := do(t, r, http.MethodGet, fmt.Sprintf("/api/v1/platform-settlements?platformId=%d", uber), tok, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("una petición bien formada = %d: %s", w.Code, w.Body.String())
	}
	if w := do(t, r, http.MethodGet, "/api/v1/platform-settlements/summary", tok, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("el resumen de todas las plataformas (Ventas) = %d", w.Code)
	}
}
