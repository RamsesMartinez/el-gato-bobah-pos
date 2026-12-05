//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// El aviso de mailerKit se abre el 13 de noviembre a las 20:35 en el centro de México (02:35 UTC del
// 14). El reenvío se pide una semana después: es un día pasado.
var resendNow = time.Date(2026, 11, 20, 18, 0, 0, 0, time.UTC)

func resendService(k *mailerKit, st *store.Store) *app.ReportResendService {
	now := func() time.Time { return resendNow }
	return app.NewReportResendService(st, now, k.box.send,
		app.NewNotificationMailer(st, now, k.box.send, "https://app.ejemplo.mx"), "https://app.ejemplo.mx")
}

func resendCtx(t *testing.T, st *store.Store, company int64) context.Context {
	t.Helper()
	ctx, release, err := st.AcquireTenant(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return ctx
}

func resendDay(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }

// Los avisos de un día pasado se reenvían con lo que se vio entonces, a los destinatarios de siempre,
// sin «qué comprar» (depende de las existencias de hoy) y sin tocar los envíos automáticos.
func TestResendStockAlertsOfAPastDay(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	_, notif := k.openAt(t, "Harina reenvío", k.block)
	svc := resendService(k, k.app)
	ctx := resendCtx(t, k.app, defaultCompanyID)

	res, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13")})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.SentTo) != 1 || res.SentTo[0] != "gerente084m@ejemplo.mx" {
		t.Fatalf("destinatarios %v", res.SentTo)
	}
	sent := k.box.sent[len(k.box.sent)-1]
	if !strings.Contains(sent.html, "Harina reenvío") || !strings.Contains(sent.subject, "13/11/2026") {
		t.Fatalf("el correo no trae el aviso del día: %s", sent.subject)
	}
	if strings.Contains(sent.html, "Se compra en") || strings.Contains(sent.html, " × ") {
		t.Fatal("un día pasado trae «qué comprar», que sale de las existencias de hoy")
	}
	var state string
	if err := k.st.Pool.QueryRow(context.Background(), `select email_state from notifications where id = $1`, notif).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("el reenvío tocó la marca del envío automático: %q %v", state, err)
	}
	var after string
	if err := k.st.Pool.QueryRow(context.Background(), `select after::text from audit_events
		where action = 'report.resent' and entity_type = 'report' and entity_id = 20261113`).Scan(&after); err != nil {
		t.Fatalf("el reenvío no quedó en la bitácora: %v", err)
	}
	if !strings.Contains(after, `"stock_alerts"`) || !strings.Contains(after, "gerente084m@ejemplo.mx") {
		t.Fatalf("la bitácora no dice qué ni a quién: %s", after)
	}

	t.Run("un día sin avisos no manda nada", func(t *testing.T) {
		before := len(k.box.sent)
		_, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-10")})
		if !errors.Is(err, domain.ErrNoAlertsThatDay) || len(k.box.sent) != before {
			t.Fatalf("err %v, correos %d → %d", err, before, len(k.box.sent))
		}
	})

	t.Run("a un correo escrito, solo a ese", func(t *testing.T) {
		res, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13"), To: "contador@ejemplo.mx"})
		if err != nil || len(res.SentTo) != 1 || res.SentTo[0] != "contador@ejemplo.mx" {
			t.Fatalf("%v %v", res, err)
		}
	})
}

// El resumen de la mañana de un día pasado trae los avisos abiertos a esa hora (08:00 por omisión):
// el de las 20:35 del 13 está en la mañana del 14, no en la del 13, y deja de estar si se cerró antes.
func TestResendMorningUsesWhatWasOpenThen(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	_, notif := k.openAt(t, "Leche reenvío", k.block)
	svc := resendService(k, k.app)
	ctx := resendCtx(t, k.app, defaultCompanyID)

	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportMorning, Date: resendDay("2026-11-13")}); !errors.Is(err, domain.ErrNoAlertsThatDay) {
		t.Fatalf("la mañana del 13 trajo un aviso que se abrió en la noche: %v", err)
	}
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportMorning, Date: resendDay("2026-11-14")}); err != nil {
		t.Fatalf("la mañana del 14 no trajo el aviso abierto: %v", err)
	}
	if !strings.Contains(k.box.sent[len(k.box.sent)-1].html, "Leche reenvío") {
		t.Fatal("el resumen no nombra el aviso")
	}
	// Cerrado a la 1:00 del 14 (07:00 UTC): ya no estaba abierto a las 8:00.
	if _, err := k.st.Pool.Exec(context.Background(), `update notifications set status = 'resolved', resolved_at = $2,
		resolved_reason = 'restocked' where id = $1`, notif, time.Date(2026, 11, 14, 7, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportMorning, Date: resendDay("2026-11-14"), To: "x@ejemplo.mx"}); !errors.Is(err, domain.ErrNoAlertsThatDay) {
		t.Fatalf("un aviso cerrado antes de la mañana salió en el resumen: %v", err)
	}
}

func TestResendDailyCloseOfADayWithoutClose(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	svc := resendService(k, k.app)
	ctx := resendCtx(t, k.app, defaultCompanyID)
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportDailyClose, Date: resendDay("2026-11-13")}); !errors.Is(err, domain.ErrNoCloseThatDay) {
		t.Fatalf("un día sin cierre: %v", err)
	}
}

// El reenvío solo ve la empresa de la sesión: otra empresa, una conexión reciclada o una sin empresa
// no alcanzan los avisos de la dueña, y no sale ningún correo.
func TestResendStaysInItsCompany(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Azúcar ajena", k.block)
	other := makeCompany(t, k.st, "reenvio-otra")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, s *store.Store, c context.Context) {
		before := len(k.box.sent)
		_, err := resendService(k, s).Resend(c, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13"), To: "fuga@ejemplo.mx"})
		if err == nil || len(k.box.sent) != before {
			t.Fatalf("el reenvío alcanzó los avisos de otra empresa: err %v, correos %d → %d", err, before, len(k.box.sent))
		}
	})
}

// Por el router real: permiso, validación y el candado del toque doble.
func TestResendReportHTTP(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Café reenvío", k.block)
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	h := httpapi.NewHandlers(httpapi.Deps{
		JWT: jm, MenuCache: cache.NewMenuCache(""), Broker: realtime.NewBroker(),
		Permissions:  porRol(domain.PermissionsFor),
		ReportResend: resendService(k, appRoleStore(t)),
	})
	r := httpapi.Router(config.Config{}, jm, h, k.st)
	token := func(username, role string) string {
		id := makeUser(t, k.st, username, role)
		tok, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: username, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	gerente, cajero := token("gerente_reenvio", "gerente"), token("cajero_reenvio", "cajero")
	post := func(tok, body string) int {
		return do(t, r, http.MethodPost, "/api/v1/reports/resend", tok, []byte(body), "application/json").Code
	}
	ok := `{"report":"stock_alerts","date":"2026-11-13","to":"dueno@ejemplo.mx"}`
	if c := post(cajero, ok); c != http.StatusForbidden {
		t.Fatalf("sin permiso: %d", c)
	}
	for _, bad := range []string{
		`{"report":"weekly","date":"2026-11-13","to":"configured"}`,
		`{"report":"stock_alerts","date":"13/11/2026","to":"configured"}`,
		`{"report":"stock_alerts","date":"2026-11-13","to":"dueno@ejemplo"}`,
		`{"report":"stock_alerts","date":"2026-11-13"}`,
	} {
		if c := post(gerente, bad); c != http.StatusBadRequest {
			t.Errorf("%s: %d, quería 400", bad, c)
		}
	}
	if c := post(gerente, ok); c != http.StatusOK {
		t.Fatalf("reenvío: %d", c)
	}
	if c := post(gerente, ok); c != http.StatusConflict {
		t.Fatalf("toque doble: %d, quería 409", c)
	}
}
