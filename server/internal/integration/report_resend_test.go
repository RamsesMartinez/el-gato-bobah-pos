//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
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

	res, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13")}, nil)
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
		_, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-10")}, nil)
		if !errors.Is(err, domain.ErrNoAlertsThatDay) || len(k.box.sent) != before {
			t.Fatalf("err %v, correos %d → %d", err, before, len(k.box.sent))
		}
	})

	t.Run("a un correo escrito, solo a ese", func(t *testing.T) {
		res, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13"), To: "contador@ejemplo.mx"}, nil)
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

	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportMorning, Date: resendDay("2026-11-13")}, nil); !errors.Is(err, domain.ErrNoMorningAlerts) {
		t.Fatalf("la mañana del 13 trajo un aviso que se abrió en la noche: %v", err)
	}
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportMorning, Date: resendDay("2026-11-14")}, nil); err != nil {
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
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportMorning, Date: resendDay("2026-11-14"), To: "x@ejemplo.mx"}, nil); !errors.Is(err, domain.ErrNoMorningAlerts) {
		t.Fatalf("un aviso cerrado antes de la mañana salió en el resumen: %v", err)
	}
}

func TestResendDailyCloseOfADayWithoutClose(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	svc := resendService(k, k.app)
	ctx := resendCtx(t, k.app, defaultCompanyID)
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportDailyClose, Date: resendDay("2026-11-13")}, nil); !errors.Is(err, domain.ErrNoCloseThatDay) {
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
		_, err := resendService(k, s).Resend(c, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13"), To: "fuga@ejemplo.mx"}, nil)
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
	// Un día sin cierre no deja el candado puesto: el reintento vuelve a decir lo mismo, no «ya se mandó».
	sinCierre := `{"report":"daily_close","date":"2026-11-13","to":"dueno@ejemplo.mx"}`
	for range 2 {
		if c := post(gerente, sinCierre); c != http.StatusUnprocessableEntity {
			t.Fatalf("día sin cierre: %d, quería 422 las dos veces", c)
		}
	}
	if c := post(gerente, ok); c != http.StatusOK {
		t.Fatalf("reenvío: %d", c)
	}
	if c := post(gerente, ok); c != http.StatusConflict {
		t.Fatalf("toque doble: %d, quería 409", c)
	}
	// El tope por persona (10 por hora) cuenta solo lo que salió: los dos 422 y el 409 de arriba no
	// gastaron cupo, así que caben 9 más y el siguiente responde 429 con cuánto esperar.
	for i := range 9 {
		if c := post(gerente, fmt.Sprintf(`{"report":"stock_alerts","date":"2026-11-13","to":"otro%d@ejemplo.mx"}`, i)); c != http.StatusOK {
			t.Fatalf("envío %d dentro del tope: %d", i+2, c)
		}
	}
	rec := do(t, r, http.MethodPost, "/api/v1/reports/resend", gerente, []byte(`{"report":"stock_alerts","date":"2026-11-13","to":"once@ejemplo.mx"}`), "application/json")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("el envío 11 en una hora: %d (Retry-After %q), quería 429 con espera", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Rebotado por el tope, no deja candado: no es «ya se mandó».
	if c := post(gerente, `{"report":"stock_alerts","date":"2026-11-13","to":"once@ejemplo.mx"}`); c != http.StatusTooManyRequests {
		t.Fatalf("reintento tras el tope: %d, quería 429 otra vez", c)
	}
}

// Con el correo apagado no queda en la bitácora un reenvío que no salió (revisión de código de la 103).
func TestResendWithMailOffLeavesNoAuditEvent(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Pan reenvío", k.block)
	now := func() time.Time { return resendNow }
	off := app.MailSender(func() bool { return false }, func(string, mailtpl.Message) error { return nil })
	svc := app.NewReportResendService(k.app, now, off, app.NewNotificationMailer(k.app, now, off, "https://app.ejemplo.mx"), "https://app.ejemplo.mx")
	ctx := resendCtx(t, k.app, defaultCompanyID)
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13")}, nil); !errors.Is(err, app.ErrMailDisabled) {
		t.Fatalf("correo apagado: %v", err)
	}
	var n int
	if err := k.st.Pool.QueryRow(context.Background(), `select count(*) from audit_events where action = 'report.resent'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quedaron %d reenvíos en la bitácora sin que saliera nada (%v)", n, err)
	}
}

// closeShiftOn cobra `amount` en efectivo en la caja principal, cierra el turno y lo mueve a `day`.
func closeShiftOn(t *testing.T, st *store.Store, cashier int64, day, amount string) {
	t.Helper()
	ctx := context.Background()
	sess := abrirCajaPrincipal(t, st, cashier)
	cobrarConPropina(t, ctx, st, app.NewOrdersService(st, clock), "cierre "+day, amount, "0", cashier, paymentMethodID(t, st, "Efectivo"))
	entregarPendientes(t, st)
	total := dec(amount)
	if _, err := app.NewBackofficeService(st, clock).CloseSession(ctx, principalRegister(t, st), cashier,
		app.CierreCmd{Total: &total, Motivo: "prueba", Propinas: "quedan_en_caja"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `update register_sessions set business_date = $2 where id = $1`, sess, day); err != nil {
		t.Fatal(err)
	}
}

// El cierre de un día pasado se rearma con las cifras guardadas de ESE día (FR-014): con un turno
// cerrado el 13 y otro hoy, el reenvío del 13 trae lo cobrado el 13 y no lo de hoy, y viceversa.
func TestResendDailyCloseUsesThatDaysFigures(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	sinArqueoPorTerminal(t, k.st)
	cashier := makeUser(t, k.st, "cajero_reenvio_cierre", "admin")
	closeShiftOn(t, k.st, cashier, "2026-11-13", "137")
	closeShiftOn(t, k.st, cashier, resendNow.Format("2006-01-02"), "989")
	svc := resendService(k, k.app)
	ctx := resendCtx(t, k.app, defaultCompanyID)

	for _, c := range []struct{ day, want, notWant string }{
		{"2026-11-13", "$137.00", "$989.00"},
		{resendNow.Format("2006-01-02"), "$989.00", "$137.00"},
	} {
		res, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportDailyClose, Date: resendDay(c.day), To: "contador@ejemplo.mx"}, nil)
		if err != nil || len(res.SentTo) != 1 {
			t.Fatalf("reenvío del cierre del %s: %v %v", c.day, res, err)
		}
		html := k.box.sent[len(k.box.sent)-1].html
		if !strings.Contains(html, c.want) || strings.Contains(html, c.notWant) {
			t.Fatalf("el cierre del %s no trae lo cobrado ese día (%s) o trae lo de otro día (%s)", c.day, c.want, c.notWant)
		}
		if !strings.Contains(html, "desde="+c.day) {
			t.Fatalf("el botón del cierre del %s no lleva a ese día en el Histórico", c.day)
		}
	}
}

// El resumen de la mañana y el del cierre tampoco salen de su empresa (T025): ni el reenvío ni las
// consultas que lo arman (MorningSentAt, NotificationsOpenAt, DaySummaryMoney) alcanzan los datos de
// la dueña desde otra empresa, una conexión reciclada o una sin empresa.
func TestResendMorningAndCloseStayInTheirCompany(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Avena ajena", k.block)
	sinArqueoPorTerminal(t, k.st)
	closeShiftOn(t, k.st, makeUser(t, k.st, "cajero_reenvio_ajeno", "admin"), "2026-11-13", "250")
	morningAt := time.Date(2026, 11, 14, 14, 0, 0, 0, time.UTC)
	if _, err := k.st.Pool.Exec(context.Background(), `insert into notification_email_sends (company_id, kind, period_key, status, sent_at)
		values ($1, 'morning', '2026-11-14', 'sent', $2)`, defaultCompanyID, morningAt); err != nil {
		t.Fatal(err)
	}
	// La dueña sí lo ve: si no, las aserciones de abajo pasarían sin probar nada.
	owner := resendCtx(t, k.app, defaultCompanyID)
	if sent, err := k.app.QC(owner).MorningSentAt(owner, "2026-11-14"); err != nil || len(sent) != 1 {
		t.Fatalf("la dueña no ve su resumen de la mañana: %v %v", sent, err)
	}
	other := makeCompany(t, k.st, "reenvio-manana-otra")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, s *store.Store, c context.Context) {
		if sent, err := s.QC(c).MorningSentAt(c, "2026-11-14"); err == nil && len(sent) > 0 {
			t.Fatalf("MorningSentAt vio el envío de otra empresa: %v", sent)
		}
		if open, err := s.QC(c).NotificationsOpenAt(c, morningAt); err == nil && len(open) > 0 {
			t.Fatalf("NotificationsOpenAt vio %d avisos de otra empresa", len(open))
		}
		if money, err := s.QC(c).DaySummaryMoney(c, pgtype.Date{Time: resendDay("2026-11-13"), Valid: true}); err == nil && money.Shifts > 0 {
			t.Fatalf("DaySummaryMoney vio %d turnos de otra empresa", money.Shifts)
		}
		before := k.box.count()
		for _, r := range []domain.ResendRequest{
			{Report: domain.ReportMorning, Date: resendDay("2026-11-14"), To: "fuga@ejemplo.mx"},
			{Report: domain.ReportDailyClose, Date: resendDay("2026-11-13"), To: "fuga@ejemplo.mx"},
		} {
			if _, err := resendService(k, s).Resend(c, r, nil); err == nil || k.box.count() != before {
				t.Fatalf("el reenvío de %s alcanzó los datos de otra empresa: err %v, correos %d → %d", r.Report, err, before, k.box.count())
			}
		}
	})
}

// resendRouter arma el router real con el reenvío y da tokens de usuarios nuevos de la empresa.
func resendRouter(t *testing.T, k *mailerKit, send app.SendMail) (http.Handler, func(username, role string) string) {
	t.Helper()
	jm := auth.NewManager("secreto-de-pruebas-suficientemente-largo-para-el-manager", nil)
	now := func() time.Time { return resendNow }
	st := appRoleStore(t)
	h := httpapi.NewHandlers(httpapi.Deps{
		JWT: jm, MenuCache: cache.NewMenuCache(""), Broker: realtime.NewBroker(),
		Permissions: porRol(domain.PermissionsFor),
		ReportResend: app.NewReportResendService(st, now, send,
			app.NewNotificationMailer(st, now, send, "https://app.ejemplo.mx"), "https://app.ejemplo.mx"),
	})
	token := func(username, role string) string {
		id := makeUser(t, k.st, username, role)
		tok, err := jm.Issue(domain.User{ID: id, CompanyID: defaultCompanyID, Name: username, Role: domain.Role(role)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	return httpapi.Router(config.Config{}, jm, h, k.st), token
}

// El tope por empresa (30 por hora) junta a todas sus personas: tres gerentes con 10 cada uno lo
// agotan y el primero de un cuarto gerente, que no ha mandado nada, responde 429 con cuánto esperar.
func TestResendCompanyLimitSpansPeople(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Arroz tope", k.block)
	r, token := resendRouter(t, k, k.box.send)
	post := func(tok string, i int) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"report":"stock_alerts","date":"2026-11-13","to":"tope%d@ejemplo.mx"}`, i)
		return do(t, r, http.MethodPost, "/api/v1/reports/resend", tok, []byte(body), "application/json")
	}
	i := 0
	for p := range 3 {
		tok := token(fmt.Sprintf("gerente_tope_%d", p), "gerente")
		for range 10 {
			if rec := post(tok, i); rec.Code != http.StatusOK {
				t.Fatalf("envío %d de la empresa (gerente %d): %d", i+1, p+1, rec.Code)
			}
			i++
		}
	}
	rec := post(token("gerente_tope_nuevo", "gerente"), i)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("el envío 31 de la empresa en una hora: %d (Retry-After %q), quería 429 con espera", rec.Code, rec.Header().Get("Retry-After"))
	}
	if n := k.box.to(fmt.Sprintf("tope%d@ejemplo.mx", i)); n != 0 {
		t.Fatalf("el envío rebotado por el tope sí salió: %d correos", n)
	}
}

// Si el servidor de correo rechaza a todos los destinatarios, responde 502 MAIL_REJECTED y no deja en
// la bitácora un reenvío que no llegó a nadie (igual que con el correo apagado).
func TestResendRejectedByMailServerLeavesNoAuditEvent(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Sal rechazo", k.block)
	k.box.failFor = "rebota@ejemplo.mx"
	r, token := resendRouter(t, k, k.box.send)
	rec := do(t, r, http.MethodPost, "/api/v1/reports/resend", token("gerente_rechazo", "gerente"),
		[]byte(`{"report":"stock_alerts","date":"2026-11-13","to":"rebota@ejemplo.mx"}`), "application/json")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "MAIL_REJECTED") {
		t.Fatalf("rechazo del servidor de correo: %d %s, quería 502 MAIL_REJECTED", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "rebota@ejemplo.mx") {
		t.Fatalf("la respuesta trae el texto del rechazo con la dirección: %s", rec.Body.String())
	}
	var n int
	if err := k.st.Pool.QueryRow(context.Background(), `select count(*) from audit_events where action = 'report.resent'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quedaron %d reenvíos en la bitácora sin que llegara ninguno (%v)", n, err)
	}
}

// Si la petición se corta mientras corre el SMTP (el cliente cierra la pestaña), los correos ya
// salieron: el evento tiene que quedar. Sin eso, el candado se suelta, el reintento vuelve a mandar a
// todos y la bitácora no dice que salió ninguno (revisión de código del arreglo de arriba).
func TestResendCutMidSendKeepsTheAuditEvent(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Miel corte", k.block)
	ctx, cancel := context.WithCancel(resendCtx(t, k.app, defaultCompanyID))
	defer cancel()
	now := func() time.Time { return resendNow }
	send := func(to []string, m mailtpl.Message) error {
		err := k.box.send(to, m)
		if len(to) > 0 {
			cancel()
		}
		return err
	}
	svc := app.NewReportResendService(k.app, now, send, app.NewNotificationMailer(k.app, now, send, "https://app.ejemplo.mx"), "https://app.ejemplo.mx")
	if _, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13"), To: "corte@ejemplo.mx"}, nil); err != nil {
		t.Fatalf("el correo salió y el reenvío respondió error: %v", err)
	}
	var n int
	if err := k.st.Pool.QueryRow(context.Background(), `select count(*) from audit_events where action = 'report.resent'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("salió el correo y quedaron %d reenvíos en la bitácora (%v)", n, err)
	}
}

// Con un destinatario rechazado y otro que sí recibe, el reenvío cuenta: queda el evento, responde a
// quién llegó y cuántos rebotaron. Y si el correo se apaga a media lista, no queda evento.
func TestResendPartialRejectionAndMailOffMidList(t *testing.T) {
	t.Parallel()
	k := newMailerKit(t)
	k.openAt(t, "Canela parcial", k.block)
	setEmail(t, k.st, makeUser(t, k.st, "gerente_rebota", "gerente"), "rebota2@ejemplo.mx")
	k.box.failFor = "rebota2@ejemplo.mx"
	svc := resendService(k, k.app)
	ctx := resendCtx(t, k.app, defaultCompanyID)
	res, err := svc.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13")}, nil)
	if err != nil || res.Failed != 1 || len(res.SentTo) != 1 || res.SentTo[0] != "gerente084m@ejemplo.mx" {
		t.Fatalf("rechazo parcial: %+v %v", res, err)
	}
	count := func() int {
		var n int
		if err := k.st.Pool.QueryRow(context.Background(), `select count(*) from audit_events where action = 'report.resent'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 1 {
		t.Fatalf("con uno que sí recibió quedaron %d eventos; quería 1", n)
	}

	now := func() time.Time { return resendNow }
	off := func(to []string, _ mailtpl.Message) error {
		if len(to) == 0 {
			return nil // el pre-chequeo dice que está encendido
		}
		return app.ErrMailDisabled
	}
	svcOff := app.NewReportResendService(k.app, now, off, app.NewNotificationMailer(k.app, now, off, "https://app.ejemplo.mx"), "https://app.ejemplo.mx")
	if _, err := svcOff.Resend(ctx, domain.ResendRequest{Report: domain.ReportStockAlerts, Date: resendDay("2026-11-13"), To: "x@ejemplo.mx"}, nil); !errors.Is(err, app.ErrMailDisabled) {
		t.Fatalf("correo apagado a media lista: %v", err)
	}
	if n := count(); n != 1 {
		t.Fatalf("el correo se apagó a media lista y quedaron %d eventos; quería 1", n)
	}
}
