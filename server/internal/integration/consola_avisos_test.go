//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
)

// LOS AVISOS EN LA CONSOLA (spec 106, US3), por el router real y con el rol de plataforma.
func TestTheConsoleListsAndShowsWebhookDeliveries(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	prepararRolDePlataforma(t, st)
	plataforma := platformRoleStore(t)
	a := makeCompany(t, st, "consola-avisos-a")
	b := makeCompany(t, st, "consola-avisos-b")

	ins := func(platform, outcome string, reason any, company any, branch any, branchName any, body []byte, when string) {
		t.Helper()
		if _, err := st.Pool.Exec(ctx, `insert into platform_webhook_deliveries
			(platform, outcome, reason, status_code, has_signature, body_bytes, body_truncated, body_omitted,
			 company_id, branch_id, branch_name, body, received_at, environment_header, content_type, user_agent)
			values ($1, $2, $3, 200, true, $4, false, false, $5, $6, $7, $8, $9::timestamptz, 'Sandbox-v2', 'application/json', 'ua')`,
			platform, outcome, reason, len(body), company, branch, branchName, body, when); err != nil {
			t.Fatal(err)
		}
	}
	ins("Uber Eats", "accepted", nil, a, int64(11), "Centro", []byte(`{"event_id":"1"}`), "2026-12-09 18:00:00+00")
	ins("Didi", "accepted", nil, b, int64(21), "Matriz", []byte(`{"cliente":"Ana"}`), "2026-12-09 18:01:00+00")
	ins("Uber Eats", "rejected", "unauthenticated", nil, nil, nil, []byte("<img src=x onerror=alert(1)>\xff"), "2026-12-09 18:02:00+00")
	ins("Uber Eats", "accepted", nil, a, int64(12), "Sur", []byte(`{}`), "2026-11-01 18:00:00+00")

	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	pjm := auth.NewManagerDePlataforma(secretoDeLaConsolaEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{JWT: jm, PlatformJWT: pjm, Platform: app.NewPlatformService(plataforma, pjm, clock)})
	r := httpapi.Router(config.Config{}, jm, h, st)
	crearOperador(t, st, "soporte_avisos", "Contrasena-De-Plataforma-1!", true)
	tok := tokenDeOperador(t, st, pjm, "soporte_avisos")

	type lista struct {
		Items []struct {
			ID        int64 `json:"id"`
			Platform  string
			Outcome   string
			Reason    *string
			Company   *struct{ ID int64 }
			Branch    *struct{ Name string }
			Body      *string `json:"body"`
			BodyBytes int     `json:"bodyBytes"`
		} `json:"items"`
		Total int `json:"total"`
	}
	get := func(q string) (lista, string, int) {
		w := do(t, r, http.MethodGet, "/api/v1/platform/webhooks"+q, tok, nil, "")
		var l lista
		_ = json.Unmarshal(w.Body.Bytes(), &l)
		return l, w.Body.String(), w.Code
	}

	rango := "from=2026-12-01&to=2026-12-31"
	if l, raw, code := get("?" + rango); code != 200 || l.Total != 3 || len(l.Items) != 3 || strings.Contains(raw, `"body"`) {
		t.Fatalf("lista del mes: code=%d total=%d items=%d (sin body en la lista): %s", code, l.Total, len(l.Items), raw)
	}
	if l, _, _ := get("?company=" + itoa(int(a)) + "&" + rango); l.Total != 1 || l.Items[0].Company == nil || l.Items[0].Company.ID != a || l.Items[0].Branch == nil {
		t.Fatalf("filtro por empresa: %+v", l)
	}
	if l, _, _ := get("?company=none&" + rango); l.Total != 1 || l.Items[0].Company != nil || l.Items[0].Outcome != "rejected" {
		t.Fatalf("sin empresa: %+v", l)
	}
	if l, _, _ := get("?platform=didi&outcome=accepted&" + rango); l.Total != 1 {
		t.Fatalf("plataforma y resultado: %+v", l)
	}
	if l, _, _ := get("?company=" + itoa(int(a)) + "&branch=12&from=2026-11-01&to=2026-11-30"); l.Total != 1 {
		t.Fatalf("filtro por sucursal: %+v", l)
	}
	if _, raw, code := get("?from=2025-01-01&to=2025-01-02"); code != 200 || !strings.Contains(raw, `"items":[]`) {
		t.Fatalf("sin resultados, items debe ser [] y no null: %d %s", code, raw)
	}
	for _, q := range []string{"?outcome=maybe", "?from=2026-13-01", "?branch=5", "?platform=rappi", "?page=0"} {
		if _, _, code := get(q); code != http.StatusBadRequest {
			t.Errorf("%s: code = %d, se esperaba 400", q, code)
		}
	}

	// Sucursales del filtro, salidas del registro (la consola no lee `branches`).
	w := do(t, r, http.MethodGet, "/api/v1/platform/webhooks/branches?company="+itoa(int(a)), tok, nil, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Centro") || !strings.Contains(w.Body.String(), "Sur") {
		t.Fatalf("sucursales: %d %s", w.Code, w.Body.String())
	}
	if w := do(t, r, http.MethodGet, "/api/v1/platform/webhooks/branches", tok, nil, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("sucursales sin empresa = %d, se esperaba 400", w.Code)
	}

	// Detalle: encabezados, cuerpo con los bytes inválidos reemplazados, y si es JSON.
	l, _, _ := get("?company=none&" + rango)
	w = do(t, r, http.MethodGet, "/api/v1/platform/webhooks/"+itoa(int(l.Items[0].ID)), tok, nil, "")
	var det struct {
		Headers struct {
			Environment  *string `json:"environment"`
			HasSignature bool    `json:"hasSignature"`
		} `json:"headers"`
		Body       *string `json:"body"`
		BodyIsJSON bool    `json:"bodyIsJson"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &det); err != nil || w.Code != 200 {
		t.Fatalf("detalle: %d %v %s", w.Code, err, w.Body.String())
	}
	if det.Body == nil || !strings.HasPrefix(*det.Body, "<img") || !strings.HasSuffix(*det.Body, "�") || det.BodyIsJSON ||
		det.Headers.Environment == nil || *det.Headers.Environment != "Sandbox-v2" {
		t.Fatalf("detalle del rechazado: %+v", det)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/platform/webhooks/999999", tok, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("aviso inexistente = %d", w.Code)
	}

	// Sin token, o con uno del POS: fuera.
	if w := do(t, r, http.MethodGet, "/api/v1/platform/webhooks", "", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("sin token = %d", w.Code)
	}
	id := makeUserIn(t, st, a, "admin-consola-avisos", "admin")
	pos, err := jm.Issue(domain.User{ID: id, CompanyID: a, Name: "a", Role: domain.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/platform/webhooks", pos, nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("token del POS en la consola = %d, se esperaba 401", w.Code)
	}
}
