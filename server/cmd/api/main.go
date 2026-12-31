package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/alerts"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/didi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/hibp"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailer"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/objstore"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/secrets"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/uber"

	"github.com/jackc/pgx/v5"
	"golang.org/x/term"

	// La base de zonas horarias, DENTRO del binario.
	//
	// Sin ella `time.LoadLocation` falla y toda zona cae a UTC — el mismo corrimiento de seis horas
	// que el fallback de la fecha de negocio vino a quitar, pero por la otra puerta y sin nada que
	// lo delate. La imagen de producción es distroless y hoy la trae; eso es una propiedad de la
	// imagen base que cambia en cualquier bump. Embeberla cuesta ~450KB y quita la dependencia.
	_ "time/tzdata"
)

// Inyectadas por ldflags en el build de producción (server/Dockerfile: -X main.version / main.builtAt).
// En dev quedan con estos defaults.
var (
	version = "dev"
	builtAt = ""
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "ping local /healthz and exit (for Docker HEALTHCHECK)")
	readycheck := flag.Bool("readycheck", false, "ping local /readyz (incluye la base) and exit (despliegue azul/verde)")
	resetAdmin := flag.Bool("reset-admin", false, "actualiza/crea el admin (ADMIN_USERNAME; contraseña y PIN se piden al momento) y sale, sin borrar datos")
	createCompany := flag.Bool("create-company", false, "provisiona una empresa nueva (COMPANY_SLUG/NAME) + su admin (contraseña y PIN se piden al momento) y sale")
	resetPassword := flag.String("reset-password", "", "resetea la contraseña de username@slug (prompt interactivo, oculto) y sale")
	resetOperador := flag.Bool("reset-platform-operator", false, "crea/actualiza al operador de la consola con PLATFORM_OPERATOR_* y sale")
	flag.Parse()

	config.LoadEnvFile() // carga deploy/.env de forma literal (soporta # $ espacios, sin expansión de shell)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "error", err)
		os.Exit(1)
	}

	if *healthcheck {
		os.Exit(runHealthcheck(cfg.Port, "/healthz"))
	}
	if *readycheck {
		os.Exit(runHealthcheck(cfg.Port, "/readyz"))
	}

	logger, err := logging.Setup(cfg.LogDir, cfg.LogLevel)
	if err != nil {
		slog.Error("logging", "error", err)
		os.Exit(1)
	}
	slog.SetDefault(logger)

	ctx := context.Background()
	// Dual-pool multi-tenant: el store ADMIN (owner/superuser, DATABASE_URL) migra y hace
	// bootstrap — salta RLS, necesario para DDL/backfills/provisioning. El store de SERVICIO
	// (rol gatobobah_app, APP_DATABASE_URL) atiende requests SUJETO a RLS (un superuser la
	// saltaría). Si no hay APP_DATABASE_URL, cae a DATABASE_URL, sin aislamiento: dev-api.sh siempre
	// lo define para que local niegue lo mismo que producción.
	admin, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("store", "error", err)
		os.Exit(1)
	}

	if err := store.Migrate(ctx, admin.Pool); err != nil {
		slog.Error("migrate", "error", err)
		admin.Close()
		os.Exit(1)
	}
	if err := ensureAppRolePassword(ctx, admin, cfg.AppDBPassword); err != nil {
		slog.Error("app role password", "error", err)
		admin.Close()
		os.Exit(1)
	}
	if err := ensurePlatformRolePassword(ctx, admin, cfg.PlatformDBPassword); err != nil {
		slog.Error("platform role password", "error", err)
		admin.Close()
		os.Exit(1)
	}

	if *resetAdmin {
		if err := resetAdminUser(ctx, admin, cfg); err != nil {
			slog.Error("reset admin", "error", err)
			admin.Close()
			os.Exit(1)
		}
		slog.Info("admin actualizado")
		admin.Close()
		return
	}

	if *resetOperador {
		if err := resetPlatformOperator(ctx, admin); err != nil {
			slog.Error("reset platform operator", "error", err)
			admin.Close()
			os.Exit(1)
		}
		slog.Info("operador de plataforma actualizado")
		admin.Close()
		return
	}

	if *createCompany {
		if err := provisionCompany(ctx, admin, cfg.PinPepper); err != nil {
			slog.Error("create company", "error", err)
			admin.Close()
			os.Exit(1)
		}
		admin.Close()
		return
	}

	if err := warnWhenNoUsers(ctx, admin); err != nil {
		slog.Error("contar usuarios al arrancar", "error", err)
		admin.Close()
		os.Exit(1)
	}
	admin.Close() // ya no se usa: servir va por el rol de app bajo RLS

	st, err := store.New(ctx, cfg.AppDatabaseURLOrDefault())
	if err != nil {
		slog.Error("serving store", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	// Verificación en runtime de que el aislamiento multi-tenant ES real (no solo config). Solo
	// cuando servimos con el rol de app dedicado (APP_DATABASE_URL), que dev-api.sh también define.
	// Aborta si el rol saltaría RLS → jamás servir sin aislar.
	if cfg.AppDatabaseURL != "" {
		if err := assertRLSEnforced(ctx, st); err != nil {
			slog.Error("aislamiento multi-tenant no garantizado", "error", err)
			os.Exit(1)
		}
	}

	// Tercer pool: la consola de plataforma (spec 016). Su rol solo puede LEER companies y las
	// tablas de plataforma, y ese grant —no un `if` del código— es lo que la separa del negocio.
	// Sin PLATFORM_DATABASE_URL cae al mismo rol con el que ya se sirve; dev-api.sh lo define para
	// que la consola local choque con los mismos GRANT que en producción.
	plataforma, err := store.New(ctx, cfg.PlatformDatabaseURLOrDefault())
	if err != nil {
		slog.Error("platform store", "error", err)
		os.Exit(1)
	}
	defer plataforma.Close()

	// Solo cuando hay conexión propia: un PLATFORM_DATABASE_URL copiado de DATABASE_URL o de
	// APP_DATABASE_URL serviría la consola con bypass total y la única señal sería una auditoría a
	// mano. En producción Validate ya exige que exista.
	if cfg.PlatformDatabaseURL != "" {
		if err := store.AssertPlatformGrants(ctx, plataforma); err != nil {
			slog.Error("la consola de plataforma no está acotada por sus grants", "error", err)
			os.Exit(1)
		}
	}

	// Corre sobre `st` (rol de servicio, RLS-enforced en prod): el GetUserByUsername de abajo
	// depende de RLS para acotar a la empresa correcta — hacerlo como owner (admin) vería
	// usernames repetidos entre empresas y podría resetear el usuario equivocado.
	if *resetPassword != "" {
		if err := runResetPassword(ctx, cfg, st, *resetPassword); err != nil {
			slog.Error("reset password", "error", err)
			os.Exit(1)
		}
		slog.Info("password actualizado", "identifier", *resetPassword)
		return
	}

	jm := auth.NewManager(cfg.JWTSecret, nil)
	// La firma de la consola es OTRA, y config.Validate ya se negó a arrancar si fuera la misma.
	// Con dos secretos, "usar el token de allá acá" no se rechaza: no se puede construir.
	pjm := auth.NewManagerDePlataforma(cfg.PlatformJWTSecret, nil)
	hibpClient := hibp.New(&http.Client{Timeout: 5 * time.Second})
	mail := mailer.New(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPass, cfg.MailFrom)
	// Un solo servicio de credenciales para los dos consumidores: guarda el cliente armado de cada
	// empresa, y ese cliente guarda su token. Dos copias pedirían dos tokens por empresa.
	cipher := credentialsCipher(cfg)
	credentials := app.NewPlatformCredentialsService(st, cipher, platformClientFactories(cfg), map[string]string{
		nombreDeUberEnElCatalogo: cfg.UberEatsEnv, domain.DiDiPlatformName: cfg.DiDiEnv,
	})
	// La cuenta en captura se convierte en pedido por el MISMO servicio de pedidos que atiende la API.
	orders := app.NewOrdersService(st, nil)
	// EL RESUMEN DIARIO DEL CIERRE (spec 032, punto 7), cada 15 minutos. Las empresas las lista la
	// conexión de plataforma (la única que las ve todas); cada resumen se arma bajo RLS de su empresa.
	resumen := app.NewDailySummaryService(st, nil, app.MailSender(mail.Enabled, mail.Send), cfg.AppBaseURL)
	// Los avisos de inventario por correo (spec 084): bloques de 5 minutos y resumen de la mañana.
	avisosMail := app.NewNotificationMailer(st, nil, app.MailSender(mail.Enabled, mail.Send), cfg.AppBaseURL)
	companies := app.NewCompanyService(st)
	notifier := serverAlerts(cfg, mail, companies)
	broker := realtime.NewBroker()
	costing := app.NewCostingService(st)
	menusPlataforma := app.NewMenusDePlataformaService(st, credentials, nil)
	pedidosPlataforma := app.NewPedidosDePlataformaService(st, credentials, cipher, cfg.UberEatsEnv, nil)
	pedidosPlataforma.WithOrderCanceller(orders.CancelarConDevolucion)
	if cfg.PlatformOrdersSimulated {
		// Solo desarrollo: config.Validate no deja arrancar con esto en producción.
		pedidosPlataforma.SimulateDecisions()
		slog.Warn("platform_orders_simulated", "detail", "aceptar y rechazar pedidos de plataforma no hablan con la plataforma")
	}
	// El aviso de «listo» y el seguimiento del repartidor (spec 109).
	fulfillment := app.NewPlatformFulfillmentService(st, credentials, cfg.AlertEnvironment(), nil)
	if notifier != nil {
		fulfillment.WithAlerts(notifier.Report)
	}
	if cfg.PlatformOrdersSimulated {
		fulfillment.SimulateDecisions()
	}
	// El estado de las tiendas de Uber Eats (spec 115).
	storeStatus := app.NewPlatformStoreStatusService(st, credentials, nil)
	if cfg.PlatformOrdersSimulated {
		storeStatus.Simulate()
	}
	// El menú desde el POS y lo que se agota solo (spec 123). Sin simulación aparte: en local el cliente ya
	// es el Uber en memoria.
	platformMenu := app.NewPlatformMenuService(st, credentials, menusPlataforma, nil)
	availability := app.NewPlatformAvailabilityService(st, credentials, cfg.AlertEnvironment(), nil)
	if notifier != nil {
		availability.WithAlerts(notifier.Report)
	}
	// Conectar, consultar, cambiar y desconectar la tienda de Uber (spec 116).
	uberIntegration := app.NewUberIntegrationService(st, credentials, cfg.AppBaseURL, nil)
	if cfg.PlatformOrdersSimulated {
		uberIntegration.Simulate()
	}
	logMenuConfig(cfg)
	media, err := catalogMedia(cfg, st)
	if err != nil {
		slog.Error("fotos del catálogo", "error", err)
		os.Exit(1)
	}
	handlers := httpapi.NewHandlers(httpapi.Deps{
		Media:                media,
		Cfg:                  cfg,
		Alerts:               notifier,
		Version:              version,
		BuiltAt:              builtAt,
		JWT:                  jm,
		Auth:                 app.NewAuthServiceConPepper(st, jm, nil, cfg.PinPepper),
		Users:                app.NewUsersService(st, hibpClient, cfg.HIBPEnabled, cfg.PinPepper),
		Menu:                 app.NewMenuService(st, nil),
		WebSales:             app.NewWebSalesService(st),
		PublicMenu:           app.NewPublicMenuService(st, cfg.MenuBaseURLOrDefault()),
		MenuCache:            cache.NewMenuCache(cfg.RedisURL),
		Suggest:              app.NewSuggestService(st, nil),
		Costing:              costing,
		Orders:               orders,
		Drafts:               app.NewDraftsService(st, orders),
		Accounts:             app.NewAccountsService(st, orders),
		Backoffice:           app.NewBackofficeService(st, nil),
		Tips:                 app.NewTipsService(st, nil),
		CashConcepts:         app.NewCashConceptsService(st),
		Terminals:            app.NewTerminalsService(st),
		DailySummary:         resumen,
		Admin:                app.NewAdminService(st),
		InventoryHealth:      app.NewInventoryHealthService(st),
		APITokens:            app.NewAPITokensService(st),
		Settings:             app.NewSettingsService(st, cfg.PinPepper),
		Company:              companies,
		Reset:                app.NewResetService(st, mail, hibpClient, cfg.HIBPEnabled, cfg.AppBaseURL, nil),
		Notifications:        app.NewNotificationsService(st, nil).WithMail(avisosMail),
		ReportResend:         app.NewReportResendService(st, nil, app.MailSender(mail.Enabled, mail.Send), avisosMail, cfg.AppBaseURL),
		PlatformStoreStatus:  storeStatus,
		UberIntegration:      uberIntegration,
		PlatformMenu:         platformMenu,
		PlatformAvailability: availability,
		Broker:               broker,
		// nil cuando no hay ANTHROPIC_API_KEY: la extracción de tickets es opcional y el POS
		// funciona capturando las líneas del gasto a mano (el handler responde 501).
		PurchaseDoc:       app.NewPurchaseDocService(cfg.AnthropicAPIKey, cfg.AnthropicModel),
		PlatformPrices:    app.NewPlatformPricesService(st),
		MenusPlataforma:   menusPlataforma,
		PedidosPlataforma: pedidosPlataforma,
		WebhookAudit:      app.NewWebhookAuditService(st, nil),
		IncomingOrders:    app.NewIncomingOrdersService(pedidosPlataforma),
		Credentials:       credentials,
		Sales:             app.NewSalesService(st, nil),
		Settlements:       app.NewSettlementsService(st),
		// La consola, sobre su propio pool: es la conexión la que le impide leer la operación de
		// un cliente, no una decisión de este servicio.
		PlatformJWT: pjm,
		Platform:    app.NewPlatformService(plataforma, pjm, nil),
		// Medición de uso (spec 017): el POS escribe con la conexión del negocio y la consola lee
		// con la de plataforma, que solo alcanza el agregado. Dos servicios sobre dos conexiones,
		// no uno compartido: son dos permisos distintos.
		Usage:         app.NewUsageService(st),
		Attendance:    app.NewAttendanceService(st, nil),
		IncomingSound: app.NewIncomingSoundService(st),
		Audit:         app.NewAuditService(st),
		UsageConsola:  app.NewUsageService(plataforma),
	})
	router := httpapi.Router(cfg, jm, handlers, st)

	// EL RECORTE DEL USO, dentro de este mismo binario: la VM tiene 300 MB de RAM libres y un cron
	// aparte es otra pieza que se puede olvidar.
	//
	// Corre AL ARRANCAR y luego cada 24 h. Lo primero no es un detalle: un ticker de 24 horas se
	// reinicia con el proceso y aquí se redespliega en cada merge, así que sin la pasada de
	// arranque un binario que no vive un día entero no recortaría NUNCA, en silencio.
	//
	// Con conexión de DUEÑO y no con la de servicio: el rol de la app está bajo RLS y solo borraría
	// lo de su empresa, dejando el recorte a medias sin que nada fallara.
	// La conexión de dueño se abre y se cierra EN CADA PASADA: sostenerla todo el día sería un asa
	// que salta RLS viviendo junto a los handlers, para correr un `delete` una vez cada 24 horas.
	ctxRecorte, detenerRecorte := context.WithCancel(ctx)
	defer detenerRecorte()
	// El apagado los detiene y los espera (spec 041): una pasada del resumen a medio envío termina.
	var fondo sync.WaitGroup
	fondo.Go(func() {
		app.RecortarPeriodicamente(ctxRecorte, 24*time.Hour, func(c context.Context) (*store.Store, error) {
			return store.New(c, cfg.DatabaseURL)
		})
	})

	activeCompanies := func(c context.Context) ([]int64, error) {
		rows, err := plataforma.QC(c).ListCompaniesForPlatform(c)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, 0, len(rows))
		for _, r := range rows {
			if r.IsActive {
				ids = append(ids, r.ID)
			}
		}
		return ids, nil
	}
	fondo.Go(func() {
		app.SendSummariesPeriodically(ctxRecorte, 15*time.Minute, resumen, activeCompanies)
	})
	// Cada 10 s: el aviso de «listo» sale a lo más 10 s después de entregar, y cada pedido se consulta
	// a lo más una vez por minuto (el servicio lleva la cuenta por pedido).
	fondo.Go(func() {
		app.RunPlatformFulfillmentPeriodically(ctxRecorte, 10*time.Second, fulfillment, activeCompanies)
	})
	// Lo que se acabó se agota en la plataforma en menos de 30 s (spec 123).
	fondo.Go(func() {
		app.RunPlatformAvailabilityPeriodically(ctxRecorte, 10*time.Second, availability, activeCompanies)
	})
	// Los avisos de inventario en vivo (spec 084): lo que abre el trigger de existencias llega a la
	// campana sin recargar. Con la conexión de la aplicación: LISTEN no lee tablas.
	fondo.Go(func() {
		app.NewNotificationListener(cfg.AppDatabaseURLOrDefault(), broker).Run(ctxRecorte)
	})
	// Sin correo configurado no corre: cada bloque fallaría, gastaría sus intentos y escribiría un
	// aviso en la bitácora cada minuto.
	if mail.Enabled() {
		fondo.Go(func() {
			app.SendNotificationsPeriodically(ctxRecorte, time.Minute, avisosMail, activeCompanies)
		})
	}
	// Una vez por arranque, el costo vigente de cada empresa se recalcula desde sus recetas: corrige
	// lo que quedó mal antes de que guardar una receta lo recalculara (issue #145) y lo que deje
	// cualquier script. Solo escribe lo que cambió. En segundo plano: un costo de margen no es razón
	// para tardar en atender, y si falla el negocio sigue operando con el costo anterior.
	fondo.Go(func() {
		ids, err := activeCompanies(ctxRecorte)
		if err == nil {
			err = costing.RecomputeCompanies(ctxRecorte, ids)
		}
		if err != nil {
			slog.Error("cost_recompute_on_boot_failed", "error", err)
			return
		}
		slog.Info("cost_recompute_on_boot", "companies", len(ids))
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second, // cuerpo completo: corta slowloris/slow-body
		IdleTimeout:       120 * time.Second,
		// Sin WriteTimeout global: SSE (/events) mantiene la respuesta abierta.
	}

	srv.RegisterOnShutdown(broker.Close)

	go func() {
		slog.Info("listening", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("serve", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	// EL ORDEN DEL APAGADO (spec 041). /readyz deja de decir «lista»; Shutdown deja de aceptar y,
	// por RegisterOnShutdown, cierra los avisos en vivo, que si no lo esperarían el plazo completo
	// (net/http no cancela el contexto de las peticiones); y al final las lecturas de menú que
	// corren fuera de una petición. El plazo queda debajo del `stop -t 30` del despliegue: la API
	// decide antes de que Docker la mate. Solo es ERROR si de verdad venció.
	// Cada etapa tiene su presupuesto: con uno solo, una petición lenta se comía los 25 s y las
	// lecturas se cerraban sin esperarlas. Peticiones hasta 15 s; lecturas y procesos de fondo
	// hasta los 20 (al menos 3 s propios); el cierre de lo que no terminó, 5 más.
	slog.Info("shutting down")
	started := time.Now()
	handlers.BeginShutdown()
	detenerRecorte()
	srvCtx, cancelSrv := context.WithTimeout(context.Background(), requestsTimeout)
	defer cancelSrv()
	srvErr := srv.Shutdown(srvCtx)
	tail := max(time.Until(started.Add(backgroundDeadline)), minBackgroundWait)
	tailCtx, cancelTail := context.WithTimeout(context.Background(), tail)
	defer cancelTail()
	readsErr := menusPlataforma.Esperar(tailCtx)
	// Deja de agendar reintentos de aceptación de DiDi; un pedido que quedó pendiente sigue en «por
	// aceptar» de las tabletas.
	acceptErr := pedidosPlataforma.WaitAutoAccepts(tailCtx)
	bgErr := waitGroupCtx(tailCtx, &fondo)
	// Al final, los resúmenes de avisos de error pendientes: el último 500 de esta copia también
	// cuenta. 5 s propios, dentro de los 30 que da el despliegue.
	alertsCtx, cancelAlerts := context.WithTimeout(context.Background(), alertsCloseTimeout)
	defer cancelAlerts()
	alertsErr := notifier.Close(alertsCtx)
	if err := errors.Join(srvErr, readsErr, acceptErr, bgErr, alertsErr); err != nil {
		slog.Error("shutdown", "error", err, "duration_ms", time.Since(started).Milliseconds())
		return
	}
	slog.Info("shutdown complete", "duration_ms", time.Since(started).Milliseconds())
}

// alertsCloseTimeout es lo que el apagado espera a que salgan los resúmenes de avisos pendientes.
const alertsCloseTimeout = 5 * time.Second

// serverAlerts arma el aviso por correo de cada 500 (spec 070), o nil si no hay destinatario o
// SMTP. Apagado se dice al arrancar: un despliegue sin ALERT_EMAIL_TO callaría los 500 sin aviso.
func serverAlerts(cfg config.Config, mail *mailer.Mailer, companies *app.CompanyService) *alerts.Notifier {
	if !cfg.ServerAlertsEnabled() {
		slog.Warn("server_alerts_disabled", "alert_email_to_set", strings.TrimSpace(cfg.AlertEmailTo) != "", "smtp_set", cfg.EmailEnabled())
		return nil
	}
	slog.Info("server_alerts_enabled", "environment", cfg.AlertEnvironment(), "redis", cfg.RedisURL != "")
	return alerts.New(alerts.Options{
		To:          strings.TrimSpace(cfg.AlertEmailTo),
		Send:        mail.Send,
		CompanyName: companies.Name,
		RedisURL:    cfg.RedisURL,
	})
}

// assertRLSEnforced verifica en runtime que el rol de servicio NO puede saltar RLS: (1) no es
// superuser ni bypassrls; (2) prueba funcional — sin contexto de tenant, `users` (que tras el
// bootstrap tiene ≥1 fila) debe verse VACÍA por RLS. Si se ven filas, el rol está saltando RLS
// (es owner/superuser) y servir así filtraría datos entre empresas → abortar.
func assertRLSEnforced(ctx context.Context, st *store.Store) error {
	var bypass bool
	if err := st.Pool.QueryRow(ctx,
		"select coalesce(bool_or(rolsuper or rolbypassrls), false) from pg_roles where rolname = current_user").Scan(&bypass); err != nil {
		return err
	}
	if bypass {
		return fmt.Errorf("el rol de servicio (%s) es superuser/bypassrls: RLS no aislaría los tenants", "current_user")
	}
	var n int
	if err := st.Pool.QueryRow(ctx, "select count(*) from users").Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("RLS no aísla: sin contexto de tenant se ven %d usuarios (el rol de servicio no debe ser el owner de las tablas)", n)
	}
	return nil
}

// ensureAppRolePassword le fija el password al rol gatobobah_app (creado sin password en la
// migración 0024 para no versionar secretos). Corre como owner (admin store). No-op si no se
// definió APP_DB_PASSWORD (dev que sirve como owner). El password de un rol NO admite parámetro
// en DDL → se escapa como literal SQL; viene de env de confianza (deploy/.env).
func ensureAppRolePassword(ctx context.Context, st *store.Store, pw string) error {
	if pw == "" {
		return nil
	}
	lit := "'" + strings.ReplaceAll(pw, "'", "''") + "'"
	_, err := st.Pool.Exec(ctx, "alter role gatobobah_app with login password "+lit)
	return err
}

// ensurePlatformRolePassword le fija el password al rol gatobobah_platform, igual que su gemela
// hace con el rol de la aplicación: la migración 0068 crea el rol SIN password para no versionar
// secretos, y sin password el rol no puede conectarse. No-op si no se definió PLATFORM_DB_PASSWORD
// (dev, donde la consola se sirve con la misma conexión que el negocio).
func ensurePlatformRolePassword(ctx context.Context, st *store.Store, pw string) error {
	if pw == "" {
		return nil
	}
	lit := "'" + strings.ReplaceAll(pw, "'", "''") + "'"
	_, err := st.Pool.Exec(ctx, "alter role gatobobah_platform with login password "+lit)
	return err
}

// defaultCompany resuelve (o crea) la empresa de arranque por COMPANY_SLUG (default 'gatobobah',
// sembrada en la migración 0022) y devuelve su id. Provisioning de plataforma → corre como owner.
func defaultCompany(ctx context.Context, st *store.Store) (int64, error) {
	slug := envOr("COMPANY_SLUG", "gatobobah")
	id, err := st.Q.ResolveCompanyBySlug(ctx, slug)
	if err != nil {
		return 0, err
	}
	if id != 0 {
		return id, nil
	}
	co, err := st.Q.CreateCompany(ctx, db.CreateCompanyParams{Slug: slug, Name: envOr("COMPANY_NAME", slug)})
	if err != nil {
		return 0, err
	}
	// Su producto genérico de plataforma (0077): un pedido de plataforma sin pareja va a él.
	if _, err := st.Q.EnsurePlatformUnpairedProduct(ctx, co.ID); err != nil {
		return 0, err
	}
	return co.ID, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// provisionCompany crea una empresa NUEVA (COMPANY_SLUG/COMPANY_NAME) y su admin inicial
// (ADMIN_USERNAME; contraseña y PIN se piden al momento), para onboarding de un tenant adicional. Operación de plataforma → corre como owner.
// Falla si el slug ya existe.
func provisionCompany(ctx context.Context, st *store.Store, pepper string) error {
	slug := os.Getenv("COMPANY_SLUG")
	name := envOr("COMPANY_NAME", slug)
	username := os.Getenv("ADMIN_USERNAME")
	if !domain.ValidSlug(slug) {
		return fmt.Errorf("COMPANY_SLUG inválido (2-40, minúsculas/dígitos/guiones): %q", slug)
	}
	if username == "" {
		return fmt.Errorf("define ADMIN_USERNAME para el admin de la empresa")
	}
	password, pin, err := askAdminSecrets(secretPrompt())
	if err != nil {
		return err
	}
	if existing, err := st.Q.ResolveCompanyBySlug(ctx, slug); err != nil {
		return err
	} else if existing != 0 {
		return fmt.Errorf("el slug %q ya está en uso", slug)
	}
	co, err := st.Q.CreateCompany(ctx, db.CreateCompanyParams{Slug: slug, Name: name})
	if err != nil {
		return err
	}
	if _, err := st.Q.EnsurePlatformUnpairedProduct(ctx, co.ID); err != nil {
		return err
	}
	pwHash, err := auth.HashSecret(password)
	if err != nil {
		return err
	}
	pinHash, pinLookup, err := pinDeAdmin(pin, pepper)
	if err != nil {
		return err
	}
	params := newAdminParams(username, pwHash, pinHash, pinLookup)
	if err := st.WithTenant(ctx, co.ID, func(q *db.Queries) error {
		// CreateCompany ya sembró los cuatro sugeridos: el admin nace con el suyo (spec 068).
		adminRole, err := q.SuggestedRoleID(ctx, string(domain.RoleAdmin))
		if err != nil {
			return err
		}
		params.RoleID = adminRole
		if _, err := q.CreateUser(ctx, params); err != nil {
			return err
		}
		// Sin esto la empresa nace sin poder cobrar: desde 0037 payment_methods es per-tenant y ya
		// no se heredan por ser una tabla global. Los de plataforma NO se siembran — ese negocio
		// tiene que hacer su propia vinculación con Uber/DiDi/Rappi antes de cobrar por ahí.
		if err := q.SeedBasePaymentMethods(ctx, co.ID); err != nil {
			return err
		}
		// Y sin fila de ajustes nace sin zona horaria, así que sus fechas se calcularían en UTC y
		// la cena caería en el día siguiente (el bug que arregló 0038).
		if err := q.SeedBusinessSettings(ctx, name); err != nil {
			return err
		}
		// Las plataformas de reparto son etiquetas: sin ellas la venta no puede registrar por dónde
		// entró. Nacen con margen 0 — el margen llega con la vinculación de ese negocio.
		return q.SeedDeliveryPlatforms(ctx)
	}); err != nil {
		return err
	}
	slog.Info("empresa provisionada", "slug", slug, "company_id", co.ID, "admin", username)
	return nil
}

// warnWhenNoUsers avisa cuando la base no tiene un solo usuario y dice cómo crear el primero.
//
// Antes el arranque lo creaba con ADMIN_PASSWORD y ADMIN_PIN del .env, y por eso esos dos valores
// vivían para siempre en el disco de cada servidor y cada laptop aunque solo se usaran una vez. Una
// base sin usuarios no es un riesgo —no hay con qué entrar—, así que se arranca y se avisa.
func warnWhenNoUsers(ctx context.Context, st *store.Store) error {
	n, err := st.Q.CountUsers(ctx) // owner: RLS bypassed → cuenta global
	if err != nil {
		return err
	}
	if n == 0 {
		slog.Warn("no hay usuarios: crea el admin con `api -reset-admin` (en local, make reset-admin)")
	}
	return nil
}

// askAdminSecrets pide la contraseña y el PIN del admin, cada uno con confirmación. Un PIN vacío es
// válido: el admin entra con usuario y contraseña.
func askAdminSecrets(ask func(label string) (string, error)) (password, pin string, err error) {
	if password, err = askConfirmed(ask, "Contraseña del admin: "); err != nil {
		return "", "", err
	}
	if password == "" {
		return "", "", fmt.Errorf("la contraseña del admin no puede ir vacía")
	}
	if err := checkAdminSecrets(password, ""); err != nil {
		return "", "", err
	}
	// La misma vara que cualquier contraseña del producto. Solo -create-company la pasaba; -reset-admin
	// —el camino con el que nace el primer admin— aceptaba «aaaaaaaa».
	if err := domain.ValidatePassword(password); err != nil {
		return "", "", err
	}
	if pin, err = ask("PIN del admin (vacío = sin PIN): "); err != nil {
		return "", "", err
	}
	if pin != "" {
		confirm, err := ask("Confirma el PIN: ")
		if err != nil {
			return "", "", err
		}
		if pin != confirm {
			return "", "", fmt.Errorf("los PIN no coinciden")
		}
	}
	if err := checkAdminSecrets(password, pin); err != nil {
		return "", "", err
	}
	return password, pin, nil
}

func askConfirmed(ask func(string) (string, error), label string) (string, error) {
	v, err := ask(label)
	if err != nil {
		return "", err
	}
	confirm, err := ask("Confirma: ")
	if err != nil {
		return "", err
	}
	if v != confirm {
		return "", fmt.Errorf("las contraseñas no coinciden")
	}
	return v, nil
}

// secretPrompt pide por terminal sin eco; sin terminal, lee un renglón por respuesta. Lo segundo
// es lo que deja a un script crear el admin de un ambiente nuevo pasándolo por la entrada, sin
// escribirlo en un archivo, en argv ni en el historial.
func secretPrompt() func(string) (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		return promptPassword
	}
	return linePrompt(os.Stdin)
}

// linePrompt lee una respuesta por renglón. Se queda sin renglones → error: devolver vacío dejaría
// al admin sin PIN sin que nadie lo hubiera pedido.
func linePrompt(r io.Reader) func(string) (string, error) {
	br := bufio.NewReader(r)
	return func(string) (string, error) {
		line, err := br.ReadString('\n')
		if err != nil && (err != io.EOF || line == "") {
			return "", fmt.Errorf("faltan respuestas en la entrada: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
}

// newAdminParams son los datos con que nace un admin. Es la única forma de armarlos: cuando cada
// camino los armaba a mano, el de -reset-admin olvidó la huella del PIN y su admin no podía
// desbloquear en modo solo-PIN.
func newAdminParams(username, pwHash string, pinHash, pinLookup *string) db.CreateUserParams {
	return db.CreateUserParams{
		// El rol (admin de la empresa) lo pone ResetCompanyAdmin con la empresa ya fijada (spec 068).
		Name: "Administrador", Username: &username,
		PasswordHash: &pwHash, PinHash: pinHash, PinLookup: pinLookup,
	}
}

// pinDeAdmin prepara el PIN del admin como lo hace la pantalla: valida y calcula su huella.
//
// Los tres caminos de arranque hasheaban el PIN a pelo, sin validar y sin huella, así que el índice
// único que impide dos PINs iguales no veía esas filas y —con el modo de solo-PIN encendido— el
// admin quedaba con un PIN que no podía desbloquear, en silencio. Es el mismo defecto que se
// corrigió en UsersService.Create y que quedó vivo en los hermanos que no se movieron.
//
// El largo se exige contra el modo BÁSICO (cuatro dígitos): estos caminos corren al arrancar, antes
// de que el negocio exista o pueda haber elegido modo. Encender solo-PIN después borra todos los
// PINs y obliga a recapturarlos, así que ninguno de cuatro sobrevive al cambio.
func pinDeAdmin(pin, pepper string) (*string, *string, error) {
	if pin == "" {
		return nil, nil, nil // sin PIN: se entra con usuario y contraseña
	}
	if err := domain.ValidarPin(pin, false); err != nil {
		return nil, nil, err
	}
	hash, err := auth.HashSecret(pin)
	if err != nil {
		return nil, nil, err
	}
	// Sin secreto no se guarda huella: un HMAC con clave vacía sería invertible por cualquiera.
	if pepper == "" {
		return &hash, nil, nil
	}
	l := domain.PinLookup(pin, pepper)
	return &hash, &l, nil
}

// checkAdminSecrets refuses to create/reset the admin with shipped example values or
// a trivially guessable PIN. This runs even when the operator does `docker compose up`
// directly (bypassing scripts/check-env.sh), so the guard must live in code.
func checkAdminSecrets(password, pin string) error {
	if config.IsPlaceholder(password) {
		return fmt.Errorf("la contraseña del admin es un valor de ejemplo; usa una real")
	}
	if pin == "" {
		return nil // sin PIN: el admin entra con usuario y contraseña, que es válido
	}
	// El de ejemplo pasaba: `IsWeakPin` mira secuencias y repeticiones, no valores publicados, y
	// "cambia-esto" no es ninguna de las dos. El PIN se revisa contra lo mismo que la contraseña.
	if config.IsPlaceholder(pin) {
		return fmt.Errorf("el PIN del admin es un valor de ejemplo; usa uno real")
	}
	// El PIN se teclea en un teclado numérico: uno con letras no se puede escribir en la pantalla
	// de bloqueo, así que aceptarlo dejaba al admin sin desbloqueo y sin nada que lo dijera.
	if strings.IndexFunc(pin, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return fmt.Errorf("el PIN del admin solo lleva números: se teclea en un teclado numérico")
	}
	if auth.IsWeakPin(pin) {
		return fmt.Errorf("el PIN del admin es demasiado débil (evita 1234/0000/secuencias)")
	}
	return nil
}

// resetPlatformOperator crea (o le cambia la contraseña a) el operador de la consola de
// plataforma, leyendo PLATFORM_OPERATOR_USERNAME/PASSWORD/NAME del entorno.
//
// Es el ÚNICO camino para que nazca el primer operador, y por eso la tabla nace vacía: una
// credencial sembrada por una migración vive en el repositorio —que es público— con su hash, para
// siempre.
//
// Corre como DUEÑO de la base a propósito: el rol de la consola no puede escribir en su propia
// tabla, y abrirle ese permiso por comodidad sería deshacer media feature.
//
// NO se copia la forma de -reset-admin: aquél filtra solo por username con un `ponytail` que
// advierte que no está resuelto para multi-empresa. Aquí no hay empresa, el username es único
// global y el problema no existe.
func resetPlatformOperator(ctx context.Context, st *store.Store) error {
	usuario := domain.NormalizarUsuario(os.Getenv("PLATFORM_OPERATOR_USERNAME"))
	password := os.Getenv("PLATFORM_OPERATOR_PASSWORD")
	if usuario == "" || password == "" {
		return fmt.Errorf("define PLATFORM_OPERATOR_USERNAME/PLATFORM_OPERATOR_PASSWORD")
	}
	if !domain.UsuarioValido(usuario) {
		return fmt.Errorf("PLATFORM_OPERATOR_USERNAME inválido: sin espacios, sin '@' y de 1 a 64 caracteres")
	}
	if config.IsPlaceholder(password) {
		return fmt.Errorf("PLATFORM_OPERATOR_PASSWORD es un valor de ejemplo; define una contraseña real")
	}
	// La misma vara que para cualquier contraseña del producto: quien entra aquí ve el catálogo de
	// clientes, así que no hay razón para pedirle menos que a un cajero.
	if err := domain.ValidatePassword(password); err != nil {
		return fmt.Errorf("PLATFORM_OPERATOR_PASSWORD: %w", err)
	}
	hash, err := auth.HashSecret(password)
	if err != nil {
		return err
	}
	nombre := os.Getenv("PLATFORM_OPERATOR_NAME")
	if nombre == "" {
		nombre = usuario
	}
	_, err = st.Q.UpsertPlatformOperator(ctx, db.UpsertPlatformOperatorParams{
		Username: usuario, Name: nombre, PasswordHash: hash,
	})
	return err
}

// resetAdminUser actualiza la contraseña/PIN del admin (por ADMIN_USERNAME) de la empresa
// COMPANY_SLUG, pidiéndolos al momento, o lo crea si no existe. No borra datos. Es el camino con el
// que nace el primer admin de una instalación nueva.
//
// La empresa se resuelve como dueño (puede tener que crearla), pero el admin se escribe con el ROL
// DE LA APLICACIÓN: ver app.ResetCompanyAdmin, que como dueño reescribía el admin de todas las
// empresas.
func resetAdminUser(ctx context.Context, owner *store.Store, cfg config.Config) error {
	username := os.Getenv("ADMIN_USERNAME")
	if username == "" {
		return fmt.Errorf("define ADMIN_USERNAME")
	}
	password, pin, err := askAdminSecrets(secretPrompt())
	if err != nil {
		return err
	}
	pwHash, err := auth.HashSecret(password)
	if err != nil {
		return err
	}
	pinHash, pinLookup, err := pinDeAdmin(pin, cfg.PinPepper)
	if err != nil {
		return err
	}
	companyID, err := defaultCompany(ctx, owner)
	if err != nil {
		return err
	}
	// Sin el rol de la aplicación no hay RLS que acote a la empresa, y caer en silencio a la conexión
	// del dueño es justo lo que reescribía el admin de todas.
	if cfg.AppDatabaseURL == "" {
		return fmt.Errorf("define APP_DATABASE_URL: el admin se escribe con el rol de la aplicación")
	}
	st, err := store.New(ctx, cfg.AppDatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := assertRLSEnforced(ctx, st); err != nil {
		return err
	}
	return app.ResetCompanyAdmin(ctx, st, companyID, newAdminParams(username, pwHash, pinHash, pinLookup))
}

// runResetPassword resetea la contraseña de username@slug pidiéndola por terminal (oculta, con
// confirmación) — misma política que el reset por admin vía HTTP (fuerza + HIBP,
// must_change_password=true tras el reset): no es un atajo que bypasee esas reglas.
func runResetPassword(ctx context.Context, cfg config.Config, st *store.Store, identifier string) error {
	username, slug, ok := strings.Cut(identifier, "@")
	if !ok || username == "" || slug == "" {
		return fmt.Errorf("formato inválido: usa username@slug")
	}
	companyID, err := st.Q.ResolveCompanyBySlug(ctx, slug)
	if err != nil {
		return err
	}
	if companyID == 0 {
		return fmt.Errorf("no existe la empresa %q", slug)
	}

	tenantCtx, release, err := st.AcquireTenant(ctx, companyID)
	if err != nil {
		return err
	}
	defer release()

	u, err := st.QC(tenantCtx).GetUserByUsername(tenantCtx, &username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("no existe el usuario %q en la empresa %q", username, slug)
		}
		return err
	}

	pw, err := promptPassword("Nuevo password: ")
	if err != nil {
		return err
	}
	confirm, err := promptPassword("Confirma: ")
	if err != nil {
		return err
	}
	if pw != confirm {
		return fmt.Errorf("los passwords no coinciden")
	}

	users := app.NewUsersService(st, hibp.New(nil), cfg.HIBPEnabled, cfg.PinPepper)
	return users.AdminSetPassword(tenantCtx, u.ID, pw)
}

// promptPassword pide un valor por terminal sin hacer eco (no queda en el scrollback ni en
// grabaciones de pantalla, y nunca pasa por argv/shell history).
func promptPassword(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// El apagado completo cabe en 25 s, debajo del `stop -t 30` del despliegue: la API decide antes
// de que Docker la mate.
const (
	requestsTimeout    = 15 * time.Second
	backgroundDeadline = 20 * time.Second
	minBackgroundWait  = 3 * time.Second
)

// waitGroupCtx espera wg o hasta que venza ctx.
func waitGroupCtx(ctx context.Context, wg *sync.WaitGroup) error {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("procesos de fondo sin terminar al apagar: %w", ctx.Err())
	}
}

func runHealthcheck(port, path string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+port+path, nil)
	if err != nil {
		return 1
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// platformClientFactories arma, por plataforma, cómo se construye un cliente con las credenciales que
// capturó cada empresa. Un mapa vacío es un estado normal: un negocio que no vende por plataformas
// arranca igual y la pantalla dice que esa app no se puede conectar desde aquí.
//
// El cliente de Uber es de SOLO LECTURA salvo una lista cerrada de rutas exactas: su transporte
// rechaza lo demás antes de abrir el socket (ver internal/uber/solo_lectura.go). Y el
// servicio de menús lo recibe como `app.LectorDeMenu`, que no declara ninguna escritura.
func platformClientFactories(cfg config.Config) map[string]app.PlatformClientFactory {
	factories := map[string]app.PlatformClientFactory{}
	if cfg.UberEatsEnabled() {
		factories[nombreDeUberEnElCatalogo] = func(c domain.AppCredentials) (app.PlatformClient, error) {
			if cfg.PlatformOrdersSimulated {
				// Solo desarrollo: en local no se habla con Uber, ni para verificar las credenciales
				// que se capturan para probar (spec 116).
				return simulatedUber{}, nil
			}
			cl, err := uber.New(c.ClientID, c.ClientSecret, cfg.UberEatsEnv)
			if err != nil {
				return nil, err
			}
			return uberClient{c: cl}, nil
		}
	}
	if cfg.DiDiEnabled() {
		factories[domain.DiDiPlatformName] = func(c domain.AppCredentials) (app.PlatformClient, error) {
			if cfg.PlatformOrdersSimulated {
				// Solo desarrollo (Validate no lo deja con DIDI_ENV=production): en local no hay app
				// de DiDi ni tienda de prueba, y sin esto la pantalla no se puede probar.
				return simulatedDiDi{}, nil
			}
			cl, err := didi.New(c.ClientID, c.ClientSecret)
			if err != nil {
				return nil, err
			}
			return didiClient{cl}, nil
		}
	}
	return factories
}

// didiClient adapta el cliente de DiDi a lo que piden los servicios. La tienda es el app_shop_id
// que generó el POS (external_store_id de la conexión).
type didiClient struct{ c *didi.Client }

// La aserción en compilación existe porque el servicio pide el autorizador con una aserción de tipo
// en tiempo de ejecución: un método renombrado dejaría a DiDi sin enlace sin que nada truene.
var (
	_ app.StoreAuthorizer = didiClient{}
	_ app.StoreAuthorizer = simulatedDiDi{}
)

func (d didiClient) LeerMenu(ctx context.Context, shopID string) ([]domain.ItemDePlataforma, error) {
	return d.c.Menu(ctx, shopID)
}

// ListarTiendas no aplica: en DiDi la tienda se liga con el enlace de autorización, no se elige.
func (d didiClient) ListarTiendas(context.Context) ([]domain.TiendaDePlataforma, error) {
	return []domain.TiendaDePlataforma{}, nil
}

// TraerDetalleDePedido no aplica: el aviso de DiDi trae el pedido completo.
func (d didiClient) TraerDetalleDePedido(context.Context, string) ([]byte, error) {
	return nil, errors.New("didi: el aviso trae el pedido completo")
}

func (d didiClient) AceptarPedido(ctx context.Context, shopID, orderID, _ string) error {
	return d.c.Confirm(ctx, shopID, orderID)
}

func (d didiClient) RechazarPedido(ctx context.Context, shopID, orderID, reason, explanation string) error {
	return d.c.Cancel(ctx, shopID, orderID, domain.DiDiCancelReason(reason), explanation)
}

func (d didiClient) ClaseDeFallo(err error) domain.ClaseDeFallo { return didi.FailureKind(err) }

// MarkReady y FetchTracking no están conectados para DiDi (spec 109 lo deja fuera): el aviso queda
// como «no aplica» y la tarjeta sin seguimiento. Enchufarlo es implementar estos dos.
func (d didiClient) MarkReady(context.Context, string, string) error {
	return domain.ErrPlatformFeatureUnsupported
}
func (d didiClient) FetchTracking(context.Context, string, string) ([]byte, error) {
	return nil, domain.ErrPlatformFeatureUnsupported
}

// CancelOrder: cancelar hacia DiDi no es parte de la spec 114; el pedido se cancela solo en el POS.
func (d didiClient) CancelOrder(context.Context, string, string, string, string) error {
	return domain.ErrPlatformFeatureUnsupported
}

func (d didiClient) AuthorizationLink(ctx context.Context, shopID string) (string, error) {
	u, err := d.c.AuthorizationURL(ctx, shopID)
	return u, didiError(err)
}

func (d didiClient) StoreAccess(ctx context.Context, shopID string) (bool, time.Time, error) {
	_, exp, err := d.c.Token(ctx, shopID)
	switch {
	case err == nil:
		return true, exp, nil
	case errors.Is(err, didi.ErrShopNotAuthorized):
		return false, time.Time{}, nil
	default:
		return false, time.Time{}, didiError(err)
	}
}

// Verify traduce el rechazo de DiDi a lo que la pantalla le dice a quien captura.
func (d didiClient) Verify(ctx context.Context) error { return didiError(d.c.Verify(ctx)) }

func didiError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, didi.ErrCredentialsRejected):
		return domain.ErrCredentialsRejected
	case errors.Is(err, didi.ErrUnavailable), errors.Is(err, didi.ErrTokenCooldown), errors.Is(err, context.DeadlineExceeded):
		return domain.ErrPlatformUnavailable
	default:
		return fmt.Errorf("%w: %w", domain.ErrPlatformUnavailable, err)
	}
}

// simulatedDiDi: SOLO DESARROLLO con PLATFORM_ORDERS_SIMULATED. Acepta cualquier credencial, da un
// enlace y un acceso de mentira; aceptar y rechazar ya los simula el servicio de pedidos.
type simulatedDiDi struct{}

func (simulatedDiDi) LeerMenu(context.Context, string) ([]domain.ItemDePlataforma, error) {
	return []domain.ItemDePlataforma{}, nil
}
func (simulatedDiDi) ListarTiendas(context.Context) ([]domain.TiendaDePlataforma, error) {
	return []domain.TiendaDePlataforma{}, nil
}
func (simulatedDiDi) TraerDetalleDePedido(context.Context, string) ([]byte, error) {
	return nil, errors.New("didi simulado: sin detalle")
}
func (simulatedDiDi) AceptarPedido(context.Context, string, string, string) error { return nil }
func (simulatedDiDi) RechazarPedido(context.Context, string, string, string, string) error {
	return nil
}
func (simulatedDiDi) ClaseDeFallo(error) domain.ClaseDeFallo { return domain.FalloRespuestaInvalida }
func (simulatedDiDi) MarkReady(context.Context, string, string) error {
	return domain.ErrPlatformFeatureUnsupported
}
func (simulatedDiDi) FetchTracking(context.Context, string, string) ([]byte, error) {
	return nil, domain.ErrPlatformFeatureUnsupported
}
func (simulatedDiDi) CancelOrder(context.Context, string, string, string, string) error {
	return domain.ErrPlatformFeatureUnsupported
}
func (simulatedDiDi) Verify(context.Context) error { return nil }

// simulatedLinked: la tienda simulada queda ligada al pedir su enlace, para que en local se vea el
// paso de «Falta autorizar» antes de «Ligada».
var simulatedLinked sync.Map

func (simulatedDiDi) AuthorizationLink(_ context.Context, shopID string) (string, error) {
	simulatedLinked.Store(shopID, true)
	return "https://didi-food.com/es-MX/store", nil
}
func (simulatedDiDi) StoreAccess(_ context.Context, shopID string) (bool, time.Time, error) {
	if _, ok := simulatedLinked.Load(shopID); !ok {
		return false, time.Time{}, nil
	}
	return true, time.Now().Add(30 * 24 * time.Hour), nil
}

// simulatedUber: SOLO DESARROLLO con PLATFORM_ORDERS_SIMULATED (spec 116). Acepta cualquier
// credencial y lista dos tiendas de mentira; decidir, el estado de la tienda y la integración ya los
// simulan sus servicios. Así nada de lo que se prueba en local llega a Uber.
type simulatedUber struct {
	simulatedDiDi
	uberMenuEditor
}

func (simulatedUber) ListarTiendas(context.Context) ([]domain.TiendaDePlataforma, error) {
	return []domain.TiendaDePlataforma{{ID: "simulated-centro", Nombre: "Tienda de prueba Centro", Ciudad: "Centro"}}, nil
}
func (simulatedUber) TraerDetalleDePedido(context.Context, string) ([]byte, error) {
	return nil, errors.New("uber simulado: sin detalle")
}

// credentialsCipher elige KMS o la llave local según la configuración, que ya exigió
// exactamente una (y solo KMS en producción). La memoria va encima: un aviso de la plataforma no
// puede ser un viaje a Google, y Google caído no debe tumbar lo que ya funcionaba.
func credentialsCipher(cfg config.Config) *secrets.Cache {
	if cfg.CredentialsKMSKey != "" {
		return secrets.WithCache(secrets.NewKMS(cfg.CredentialsKMSKey), 15*time.Minute, 24*time.Hour)
	}
	local, err := secrets.NewLocal(cfg.LocalKey())
	if err != nil {
		// config.Validate ya revisó los 32 bytes: llegar aquí es que las dos validaciones se separaron.
		slog.Error("llave local de cifrado", "error", err)
		os.Exit(1)
	}
	return secrets.WithCache(local, 15*time.Minute, 24*time.Hour)
}

// nombreDeUberEnElCatalogo es cómo se llama la plataforma en `delivery_platforms`, que es la llave
// con la que el servicio encuentra su fábrica. Si se renombra la fila, esto deja de empatar y la
// pantalla dice «no configurada» sin que nada falle — por eso está nombrado y no interpolado.
const nombreDeUberEnElCatalogo = "Uber Eats"

// uberClient adapta el cliente a lo que los servicios necesitan. El paquete `uber` no conoce el
// vocabulario del negocio y `app` no conoce los errores de Uber: la traducción vive en el borde.
type uberClient struct {
	uberMenuEditor
	c *uber.Client
}

func (u uberClient) LeerMenu(ctx context.Context, storeID string) ([]domain.ItemDePlataforma, error) {
	return u.c.LeerMenu(ctx, storeID)
}

func (u uberClient) ListarTiendas(ctx context.Context) ([]domain.TiendaDePlataforma, error) {
	return u.c.ListarTiendas(ctx)
}

func (u uberClient) TraerDetalleDePedido(ctx context.Context, liga string) ([]byte, error) {
	return u.c.TraerDetalleDePedido(ctx, liga)
}

func (u uberClient) AceptarPedido(ctx context.Context, _, pedidoID, ref string) error {
	return u.c.AceptarPedido(ctx, pedidoID, ref)
}

func (u uberClient) RechazarPedido(ctx context.Context, _, pedidoID, motivo, expl string) error {
	return u.c.RechazarPedido(ctx, pedidoID, motivo, expl)
}

func (u uberClient) ClaseDeFallo(err error) domain.ClaseDeFallo { return uber.ClaseDeFalloDe(err) }

// MarkReady traduce el rechazo que reintentar no arregla al vocabulario del negocio.
func (u uberClient) MarkReady(ctx context.Context, _, orderID string) error {
	err := u.c.MarkReady(ctx, orderID)
	if errors.Is(err, uber.ErrPermanentRejection) {
		return fmt.Errorf("%w: %w", domain.ErrPlatformRejectedPermanently, err)
	}
	return err
}

func (u uberClient) FetchTracking(ctx context.Context, _, orderID string) ([]byte, error) {
	return u.c.FetchOrder(ctx, orderID)
}

func (u uberClient) FetchSchedule(ctx context.Context, orderID string) ([]byte, error) {
	return u.c.FetchSchedule(ctx, orderID)
}

// CancelOrder traduce lo que responde Uber al vocabulario del negocio: 404 es «allá ya no se puede»
// y todo lo demás «no confirmó», que es lo que la tableta le dice a quien opera.
func (u uberClient) CancelOrder(ctx context.Context, _, orderID, code, details string) error {
	err := u.c.CancelOrder(ctx, orderID, code, details)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, uber.ErrPermanentRejection):
		return fmt.Errorf("%w: %w", domain.ErrPlatformCancelRefused, err)
	default:
		return fmt.Errorf("%w: %w", domain.ErrPlatformDidNotConfirm, err)
	}
}

// La aserción en compilación: el servicio pide el gestor de tienda con una aserción en tiempo de
// ejecución, y un método renombrado dejaría a Uber sin estado de tienda sin que nada truene.
var (
	_ app.StoreStatusManager = uberClient{}
	_ app.IntegrationManager = uberClient{}
	_ app.ScheduleReader     = uberClient{}
)

func (u uberClient) AuthorizeURL(redirectURI, state, challenge string) string {
	return u.c.AuthorizeURL(redirectURI, state, challenge)
}

func (u uberClient) ExchangeCode(ctx context.Context, code, redirectURI, verifier string) (string, error) {
	t, err := u.c.ExchangeCode(ctx, code, redirectURI, verifier)
	return t, integrationError(err)
}

func (u uberClient) MerchantStores(ctx context.Context, userToken string) ([]domain.MerchantStore, error) {
	s, err := u.c.MerchantStores(ctx, userToken)
	return s, integrationError(err)
}

func (u uberClient) ActivateIntegration(ctx context.Context, userToken, storeID, integratorStoreID, brandID string) error {
	return integrationError(u.c.ActivateIntegration(ctx, userToken, storeID, integratorStoreID, brandID))
}

func (u uberClient) IntegrationConfig(ctx context.Context, storeID string) (domain.PlatformIntegration, error) {
	r, err := u.c.IntegrationConfig(ctx, storeID)
	return r, integrationError(err)
}

func (u uberClient) UpdateIntegration(ctx context.Context, storeID string, ordersEnabled, deliveryNotices *bool) error {
	return integrationError(u.c.UpdateIntegration(ctx, storeID, ordersEnabled, deliveryNotices))
}

func (u uberClient) RemoveIntegration(ctx context.Context, storeID string) error {
	return integrationError(u.c.RemoveIntegration(ctx, storeID))
}

// integrationError traduce los fallos de la configuración de integración (spec 116). Un código que
// Uber no acepta (vencido, ya usado) es «empieza de nuevo»; un 404 de pos_data, «esta tienda ya no
// está conectada»; lo demás, como el resto de la tienda.
func integrationError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, uber.ErrGrantRejected):
		return fmt.Errorf("%w: %w", domain.ErrConnectAttemptInvalid, err)
	case errors.Is(err, uber.ErrStoreNotConnected):
		return fmt.Errorf("%w: %w", domain.ErrPlatformStoreNotConnected, err)
	case errors.Is(err, uber.ErrStoreRoleRequired):
		return fmt.Errorf("%w: %w", domain.ErrPlatformStoreRoleRequired, err)
	default:
		return storeError(err)
	}
}

func (u uberClient) StoreStatus(ctx context.Context, storeID string) (domain.PlatformStoreReading, error) {
	r, err := u.c.StoreStatus(ctx, storeID)
	return r, storeError(err)
}

func (u uberClient) SetStoreStatus(ctx context.Context, storeID string, until *time.Time) error {
	return storeError(u.c.SetStoreStatus(ctx, storeID, until))
}

func (u uberClient) SetPrepTime(ctx context.Context, storeID string, seconds int) error {
	return storeError(u.c.SetPrepTime(ctx, storeID, seconds))
}

// storeError traduce los fallos de la Store API de Uber al vocabulario del negocio (spec 115). Lo
// que no se reconoce es «la plataforma no respondió»: la pantalla dice «intenta de nuevo», y el
// detalle queda envuelto para el log.
func storeError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, uber.ErrReopenBlocked):
		return domain.ErrPlatformStoreReopenBlocked
	case errors.Is(err, uber.ErrMissingScopes):
		return fmt.Errorf("%w: %w", domain.ErrCredentialsMissingScopes, err)
	case errors.Is(err, uber.ErrAuth):
		return fmt.Errorf("%w: %w", domain.ErrCredentialsRejected, err)
	default:
		return fmt.Errorf("%w: %w", domain.ErrPlatformUnavailable, err)
	}
}

// Verify traduce el rechazo de Uber a lo que la pantalla le dice a quien captura.
func (u uberClient) Verify(ctx context.Context) error {
	err := u.c.Verify(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, uber.ErrMissingScopes):
		return domain.ErrCredentialsMissingScopes
	case errors.Is(err, uber.ErrCredentialsRejected):
		return domain.ErrCredentialsRejected
	case errors.Is(err, uber.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		return domain.ErrPlatformUnavailable
	default:
		// Cualquier otro rechazo (un 400 con un código que no conocemos) se trata como credencial
		// no aceptada: no guardarla es lo seguro, y el detalle queda en el error envuelto.
		return fmt.Errorf("%w: %w", domain.ErrCredentialsRejected, err)
	}
}

// logMenuConfig dice al arrancar cómo quedó el menú público (spec 097): sin MENU_EDGE_KEY el límite
// por IP cuenta la IP de Cloudflare y no la del visitante, y eso tiene que verse en el journal.
func logMenuConfig(cfg config.Config) {
	if cfg.MenuEdgeKey == "" {
		slog.Warn("menu_edge_key_missing", "detail", "el límite del menú público cuenta la IP de quien llama, no la del visitante")
	}
}

// catalogMedia arma el servicio de fotos (spec 091). Sin MEDIA_* las fotos quedan apagadas: subir
// responde 503 y el POS opera igual.
func catalogMedia(cfg config.Config, st *store.Store) (*app.CatalogMediaService, error) {
	if !cfg.MediaEnabled() {
		slog.Info("fotos del catálogo apagadas: MEDIA_* no definidas")
		return app.NewCatalogMediaService(st, nil, ""), nil
	}
	c, err := objstore.New(cfg.MediaS3Endpoint, cfg.MediaS3Bucket, cfg.MediaS3Region, cfg.MediaS3AccessKeyID, cfg.MediaS3SecretAccessKey)
	if err != nil {
		return nil, err
	}
	return app.NewCatalogMediaService(st, c, cfg.MediaPublicBaseURL), nil
}
