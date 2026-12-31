package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/alerts"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/cache"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

const refreshCookie = "refresh_token"

// authFailMax/Window: account-targeted lockout. 10 wrong secrets lock that
// username/user for the rest of a short window (self-healing, no permanent lock).
// This is the real brute-force gate for passwords and the 4-digit PIN. The window is
// deliberately short so a mistyped-PIN operator (or someone maliciously locking a
// colleague on shared café WiFi) recovers fast; brute force is still bounded to
// ~2880 tries/day/account, which bcrypt + the weak-PIN blocklist make impractical.
const (
	authFailMax    = 10
	authFailWindow = 5 * time.Minute
	// authIPMax: peticiones por minuto y por IP al grupo de autenticación (el del negocio y el de
	// la consola). Es el tope que acota el FLOOD —adivinación a ciegas, DoS por CPU de bcrypt—,
	// distinto del lockout por cuenta de arriba, que acota los intentos contra UNA credencial.
	authIPMax = 60
	// usoMax: lotes de medición por minuto y por usuario. El cliente manda uno cada 10 segundos en
	// el peor caso, así que 30 deja margen de sobra para una tableta ocupada y corta en seco un
	// bucle. Lo que pasa del tope se tira sin avisar: es una medición, no un cobro.
	usoMax = 30
	// docExtractMax: extracciones de documento por hora y por usuario. Cada una es una llamada
	// pagada a un modelo, así que el tope protege el presupuesto, no la seguridad: un local
	// captura unas cuantas compras al día, y 60/hora deja margen de sobra para reintentar una
	// foto borrosa sin que un bucle accidental en el front cueste dinero.
	docExtractMax = 60
	// platformPriceMax/Window: escrituras de precio de plataforma por usuario. No es un tope de
	// presupuesto como el de arriba, es de amplificación: cada escritura invalida el menú cacheado
	// y publica un `menu.updated` que hace refetch a TODAS las tablets conectadas, así que un bucle
	// convierte un request en una tormenta en todo el local. 120 en 5 minutos deja capturar una
	// lista completa a mano —un producto cada dos segundos y medio, sostenido— y acota el script.
	platformPriceMax    = 120
	platformPriceWindow = 5 * time.Minute

	// Lectura de menú de plataforma: 12 por hora y por usuario.
	//
	// El número no sale del límite de tokens de Uber (100/hora): de eso se encarga el caché, que
	// reusa el mismo token 30 días. Sale de lo que cuesta CADA lectura — 211 KB bajados de un
	// tercero y 222 filas escritas— y de para qué sirve: el menú de un restaurante cambia en
	// semanas, no en minutos, así que doce al día ya es generoso y una ráfaga solo puede ser un
	// bucle en la pantalla.
	platformMenuReadMax    = 12
	platformMenuReadWindow = time.Hour
	// platformRefMax/Window: correcciones de folio de plataforma por usuario. Mismo criterio que
	// los precios —es una escritura que alcanza al rol cajero— y el mismo orden de magnitud: quien
	// se sienta con el estado de cuenta a completar los pendientes del mes hace decenas seguidas,
	// no miles. Por debajo de eso, el tope estorbaría el trabajo que la feature viene a habilitar.
	platformRefMax    = 120
	platformRefWindow = 5 * time.Minute
	// descuentoMax/Window: cambios de descuento por usuario. Mismo orden de magnitud que las
	// correcciones de folio, y por el mismo motivo: es una escritura de dinero que alcanza a
	// cualquiera que capture pedidos, y este endpoint NO pide rol a propósito. Un turno con muchas
	// promociones son decenas de capturas, no miles; lo que el tope corta es el bucle que llenaría
	// la bitácora de eventos y pelearía por el lock de la fila.
	descuentoMax    = 120
	descuentoWindow = 5 * time.Minute
	// splitWritesMax/Window: devolver pagos y pasar productos, por usuario (spec 027). Son
	// escrituras de dinero y de pedidos que en un turno se cuentan por decenas; el tope corta el
	// bucle, no el uso.
	splitWritesMax    = 120
	splitWritesWindow = 5 * time.Minute
	// purchasePreviewMax/Window: la vista previa de una compra corre la captura entera y toma sus
	// candados (spec 073). Un agente en bucle no debe poder tener tomado el almacén de las ventas.
	purchasePreviewMax    = 30
	purchasePreviewWindow = time.Minute
)

// Deps agrupa las dependencias de los handlers (crece por fase).
type Deps struct {
	// Media guarda las fotos del catálogo (spec 091); con el almacenamiento apagado responde 503.
	Media *app.CatalogMediaService
	Cfg   config.Config
	// Alerts manda por correo cada 500 (spec 070); nil = avisos apagados.
	Alerts  *alerts.Notifier
	Version string // SHA del build (ldflags); "dev" en local
	BuiltAt string // timestamp del build (ldflags); "" en local
	JWT     *auth.Manager
	Auth    *app.AuthService
	Users   *app.UsersService
	Menu    *app.MenuService
	// WebSales: la regla única de la venta en web (spec 092).
	WebSales *app.WebSalesService
	// PublicMenu: el menú público de cada negocio (spec 097).
	PublicMenu *app.PublicMenuService
	MenuCache  *cache.MenuCache
	Suggest    *app.SuggestService
	Costing    *app.CostingService
	Orders     *app.OrdersService
	// Drafts es la cuenta en captura (spec 030).
	Drafts *app.DraftsService
	// Accounts es la fila de cuentas vivas del POS (spec 030).
	Accounts     *app.AccountsService
	Backoffice   *app.BackofficeService
	Tips         *app.TipsService
	CashConcepts *app.CashConceptsService
	Terminals    *app.TerminalsService
	DailySummary *app.DailySummaryService
	Admin        *app.AdminService
	Settings     *app.SettingsService
	Company      *app.CompanyService
	Reset        *app.ResetService
	Broker       *realtime.Broker
	// PurchaseDoc puede ser nil: la extracción de tickets es opcional (sin ANTHROPIC_API_KEY el
	// POS opera capturando las líneas a mano).
	PurchaseDoc    *app.PurchaseDocService
	PlatformPrices *app.PlatformPricesService
	// MenusPlataforma siempre se construye (ver main.go): el servicio existe aunque no haya ninguna
	// plataforma configurada, y en ese caso `DispararLectura` responde 412 «no está conectada»
	// porque su mapa de lectores viene vacío. No es lo mismo que un servicio nil, que reventaría.
	MenusPlataforma   *app.MenusDePlataformaService
	PedidosPlataforma *app.PedidosDePlataformaService
	// WebhookAudit registra cada aviso de plataforma (spec 106); nil = no se registra.
	WebhookAudit *app.WebhookAuditService
	// IncomingOrders es el módulo común de pedidos entrantes (spec 093).
	IncomingOrders *app.IncomingOrdersService
	// Credenciales de la app de cada plataforma, capturadas en pantalla (0075).
	Credentials *app.PlatformCredentialsService
	Sales       *app.SalesService
	Settlements *app.SettlementsService
	// PlatformJWT y Platform son la consola de plataforma (spec 016). Van juntas o no van: el
	// router no monta el grupo /platform sin las dos, y montarlo a medias respondería 500 donde
	// debe no existir nada.
	PlatformJWT *auth.ManagerDePlataforma
	Platform    *app.PlatformService
	// Usage es la medición de uso (spec 017). Escribe con la conexión del negocio y se lee desde
	// la consola; el mismo servicio atiende las dos puntas porque la regla de anonimato vive en una.
	Usage *app.UsageService
	// UsageConsola es el MISMO servicio sobre OTRA conexión: la de plataforma, que solo puede leer
	// el agregado. Son dos campos y no uno porque son dos permisos distintos, y confundirlos es
	// exactamente lo que las tres barreras de la spec 016 existen para impedir.
	UsageConsola *app.UsageService
	// PasswordCheck dice si la persona de la petición tiene pendiente el cambio obligatorio de
	// contraseña. Nil = el de producción, que Router arma con el store y lee la base (#311).
	PasswordCheck PasswordChangeCheck
	// Permissions resuelve lo que puede el usuario de la petición. Nil = el de producción, que Router
	// arma con el store y lee la base (spec 068); las pruebas inyectan uno fijo para ver un 403.
	Permissions PermissionResolver
	// Roles: roles por empresa (spec 068). Sin él, Router arma uno con el store.
	Roles      *app.RolesService
	Attendance *app.AttendanceService
	// IncomingSound es cómo suena el aviso de pedido entrante (spec 112).
	IncomingSound *app.IncomingSoundService
	Audit         *app.AuditService
	// InventoryHealth es «Salud del inventario» (spec 037).
	InventoryHealth *app.InventoryHealthService
	// APITokens: los tokens del servidor MCP (spec 072). Sin él no se monta ni /mcp ni Integraciones.
	APITokens *app.APITokensService
	// StockOut: «Se acabó» y «No lo encuentro» (spec 084). Sin él, Router arma uno con el store.
	StockOut *app.StockOutService
	// Notifications: la campana, la configuración de alertas y los destinatarios (spec 084).
	Notifications *app.NotificationsService
	// ReportResend reenvía reportes por correo (spec 103). nil = la ruta responde 400 («no disponible»).
	ReportResend *app.ReportResendService
	// PlatformStoreStatus: el estado de las tiendas de Uber Eats (spec 115). nil = la lista responde
	// vacía y las acciones 400 («no disponible»).
	PlatformStoreStatus *app.PlatformStoreStatusService
	// UberIntegration: conectar, consultar, cambiar y desconectar la tienda de Uber (spec 116).
	UberIntegration *app.UberIntegrationService
	// PlatformMenu y PlatformAvailability: el menú de la tienda desde el POS y lo que se agota (spec 123).
	PlatformMenu         *app.PlatformMenuService
	PlatformAvailability *app.PlatformAvailabilityService
}

type Handlers struct {
	// media pone y quita las fotos del catálogo (spec 091).
	media *app.CatalogMediaService
	// mediaWrites acota las subidas por persona: cada una son dos escrituras en R2. Cuenta también lo
	// que despacha el MCP (corre por el mismo router), y 120 por minuto suben un lote de 200 fotos en
	// menos de dos minutos.
	mediaWrites *rateLimiter
	// listEmails acota «Enviarme por correo» de la lista de compra (spec 084): 5 por hora y persona.
	listEmails *rateLimiter
	// El reenvío de reportes (spec 103) se acota tres veces: por persona y por empresa (manda datos
	// del negocio a un correo cualquiera), y un candado de 5 minutos por reporte, día y destino contra
	// el toque doble y las dos tabletas. Dura más que el peor envío (hasta 10 destinatarios en serie, y
	// cada uno puede tardar 30 s con un SMTP lento): con 30 s, un segundo toque repetía el correo a
	// quien ya lo había recibido. Si el envío falla, el candado se suelta.
	reportResend                                       *app.ReportResendService
	platformStoreStatus                                *app.PlatformStoreStatusService
	uberIntegration                                    *app.UberIntegrationService
	platformMenu                                       *app.PlatformMenuService
	platformAvailability                               *app.PlatformAvailabilityService
	reportResendUser, reportResendCompany, resendLocks *rateLimiter
	stockOut                                           *app.StockOutService
	notifications                                      *app.NotificationsService
	cfg                                                config.Config
	version                                            string
	builtAt                                            string
	jwt                                                *auth.Manager
	auth                                               *app.AuthService
	users                                              *app.UsersService
	menu                                               *app.MenuService
	webSales                                           *app.WebSalesService
	publicMenu                                         *app.PublicMenuService
	// publicMenuIPs limita la puerta pública del menú (spec 097), con su propio contador: un abuso
	// del menú no le quita cupo al login ni al webhook.
	publicMenuIPs     *rateLimiter
	menuEdgeKey       string
	menuCache         *cache.MenuCache
	suggest           *app.SuggestService
	costing           *app.CostingService
	orders            *app.OrdersService
	drafts            *app.DraftsService
	accounts          *app.AccountsService
	backoffice        *app.BackofficeService
	tips              *app.TipsService
	cashConcepts      *app.CashConceptsService
	terminals         *app.TerminalsService
	dailySummary      *app.DailySummaryService
	admin             *app.AdminService
	settings          *app.SettingsService
	company           *app.CompanyService
	reset             *app.ResetService
	broker            *realtime.Broker
	shuttingDown      atomic.Bool
	purchaseDoc       *app.PurchaseDocService
	platformPrices    *app.PlatformPricesService
	menusPlataforma   *app.MenusDePlataformaService
	pedidosPlataforma *app.PedidosDePlataformaService
	webhookAudit      *app.WebhookAuditService
	incomingOrders    *app.IncomingOrdersService
	credentials       *app.PlatformCredentialsService
	sales             *app.SalesService
	settlements       *app.SettlementsService
	platformJWT       *auth.ManagerDePlataforma
	platform          *app.PlatformService
	usage             *app.UsageService
	usageConsola      *app.UsageService
	// usoIngesta limita cuánto puede mandar una tableta. No protege la base —de eso se encargan la
	// lista blanca y los checks— sino el camino: un bucle en el front no puede costar una escritura
	// por vuelta.
	usoIngesta *rateLimiter
	// docExtract limita el endpoint de extracción: cada llamada cuesta dinero en la API del
	// modelo, así que un cliente con un bug (o malicioso) no puede vaciar el presupuesto.
	docExtract *rateLimiter
	// platformPrices limita las ESCRITURAS de precio por usuario (ver platformPriceMax).
	platformPriceWrites *rateLimiter
	// platformMenuReads limita cuántas lecturas de menú puede disparar un usuario.
	platformMenuReads *rateLimiter
	// platformAuthLinks limita los enlaces de autorización de DiDi por usuario. Contador PROPIO: la
	// pantalla lo pide al abrir una tienda sin autorizar, y con el de lecturas (12 por hora) cuatro
	// visitas agotaban leer el menú y guardar credenciales sin relación aparente.
	platformAuthLinks *rateLimiter
	// uberConnectReturns limita el regreso de Uber (spec 116), por usuario Y por IP: es la única ruta
	// que recibe lo que trae una URL de afuera. 30 por hora sobra para conectar unas tiendas.
	uberConnectReturns *rateLimiter
	// uberIntegrationWrites: activar, cambiar y desconectar (spec 116), con su propio contador para
	// no compartir el de las lecturas de menú.
	uberIntegrationWrites *rateLimiter
	// platformMenuUploads: revisar, comprobar y subir bajan el menú completo de la plataforma cada vez.
	platformMenuUploads *rateLimiter
	// platformMenuCalls: preparar cambios y agotar a mano. Holgado para quien trabaja; corta un bucle, que
	// con la plataforma fallando le pegaría una vez por petición.
	platformMenuCalls *rateLimiter
	// webhookIPs limita la puerta pública de las plataformas. Es la única ruta del negocio sin
	// sesión, así que es la única que cualquiera puede alcanzar sin credenciales.
	webhookIPs *rateLimiter
	// platformRefWrites limita las correcciones de folio por usuario (ver platformRefMax).
	platformRefWrites *rateLimiter
	// descuentoWrites limita los cambios de descuento por usuario (ver descuentoMax).
	descuentoWrites *rateLimiter
	// splitWrites limita devolver pagos y pasar productos por usuario (ver splitWritesMax).
	splitWrites *rateLimiter
	// purchasePreviews limita la vista previa de una compra por usuario (ver purchasePreviewMax).
	purchasePreviews *rateLimiter
	authFails        *rateLimiter // account-targeted brute-force lockout (per username / user id)
	authIPs          *rateLimiter // per-IP request throttle for the /auth group
	permissions      PermissionResolver
	passwordCheck    PasswordChangeCheck
	roles            *app.RolesService
	attendance       *app.AttendanceService
	incomingSound    *app.IncomingSoundService
	audit            *app.AuditService
	health           *app.InventoryHealthService
	alerts           *alerts.Notifier
	// apiTokens, store, mcpIPs y mcpTokens son la puerta para agentes (spec 072). store es el del
	// negocio: /mcp no pasa por WithTenant y lee los permisos con una conexión que suelta enseguida.
	apiTokens *app.APITokensService
	store     *store.Store
	mcpIPs    *rateLimiter
	mcpTokens *rateLimiter
	// tokenWrites acota altas y revocaciones de tokens por usuario: son raras, y una ráfaga es un
	// script o alguien probando contraseñas.
	tokenWrites *rateLimiter
}

// BeginShutdown hace que /readyz responda 503 mientras la copia termina lo que trae.
func (h *Handlers) BeginShutdown() { h.shuttingDown.Store(true) }

// mediaWritesMax: subidas y borrados de fotos por persona y por minuto.
const mediaWritesMax = 120

func NewHandlers(d Deps) *Handlers {
	h := newHandlers(d)
	// La lectura del menú copia precios en una goroutine que no pasa por un handler (0077). El menú
	// guardado ya cambia de llave solo (0093); el aviso es para que las tabletas lo pidan al instante.
	if h.menusPlataforma != nil && h.broker != nil {
		h.menusPlataforma.OnPricesSynced(func(_ context.Context, companyID int64) {
			h.broker.Publish(companyID, realtime.Event{Type: "menu.updated"})
		})
	}
	// La aceptación automática de DiDi (spec 105) crea el pedido fuera de un handler: avisa a las
	// tabletas con los mismos eventos que la aceptación desde la tableta.
	if h.pedidosPlataforma != nil && h.broker != nil {
		h.pedidosPlataforma.OnAutoAccepted(func(empresa, entranteID int64, p app.PedidoAceptado) {
			h.broker.Publish(empresa, realtime.Event{Type: "order.created", Data: p})
			h.publishIncomingDecided(empresa, entranteID)
		})
	}
	return h
}

func newHandlers(d Deps) *Handlers {
	permissions := d.Permissions
	return &Handlers{
		permissions: permissions, roles: d.Roles, passwordCheck: d.PasswordCheck,
		media:                d.Media,
		mediaWrites:          newRateLimiter(d.Cfg.RedisURL, "ratelimit:media-writes:", mediaWritesMax, time.Minute),
		attendance:           d.Attendance,
		incomingSound:        d.IncomingSound,
		audit:                d.Audit,
		health:               d.InventoryHealth,
		alerts:               d.Alerts,
		apiTokens:            d.APITokens,
		stockOut:             d.StockOut,
		notifications:        d.Notifications,
		mcpIPs:               newRateLimiter(d.Cfg.RedisURL, "ratelimit:mcp-ip:", mcpMaxIPRequests, time.Minute),
		mcpTokens:            newRateLimiter(d.Cfg.RedisURL, "ratelimit:mcp-token:", mcpMaxTokenCalls, time.Minute),
		tokenWrites:          newRateLimiter(d.Cfg.RedisURL, "ratelimit:token-writes:", 30, time.Hour),
		listEmails:           newRateLimiter(d.Cfg.RedisURL, "ratelimit:shopping-list-email:", 5, time.Hour),
		reportResend:         d.ReportResend,
		platformStoreStatus:  d.PlatformStoreStatus,
		uberIntegration:      d.UberIntegration,
		platformMenu:         d.PlatformMenu,
		platformAvailability: d.PlatformAvailability,
		reportResendUser:     newRateLimiter(d.Cfg.RedisURL, "ratelimit:report-resend-user:", reportResendUserMax, time.Hour),
		reportResendCompany:  newRateLimiter(d.Cfg.RedisURL, "ratelimit:report-resend-company:", reportResendCompanyMax, time.Hour),
		resendLocks:          newRateLimiter(d.Cfg.RedisURL, "ratelimit:report-resend-lock:", 1, 5*time.Minute),
		cfg:                  d.Cfg, version: d.Version, builtAt: d.BuiltAt, jwt: d.JWT, auth: d.Auth, users: d.Users,
		menu: d.Menu, webSales: d.WebSales, publicMenu: d.PublicMenu, menuCache: d.MenuCache, suggest: d.Suggest, costing: d.Costing, orders: d.Orders, drafts: d.Drafts, accounts: d.Accounts,
		backoffice: d.Backoffice, tips: d.Tips, cashConcepts: d.CashConcepts, terminals: d.Terminals, dailySummary: d.DailySummary, admin: d.Admin, settings: d.Settings, company: d.Company, reset: d.Reset, broker: d.Broker,
		purchaseDoc:       d.PurchaseDoc,
		platformPrices:    d.PlatformPrices,
		menusPlataforma:   d.MenusPlataforma,
		pedidosPlataforma: d.PedidosPlataforma,
		webhookAudit:      d.WebhookAudit,
		incomingOrders:    d.IncomingOrders,
		credentials:       d.Credentials,
		sales:             d.Sales,
		settlements:       d.Settlements,
		platformJWT:       d.PlatformJWT,
		platform:          d.Platform,
		usage:             d.Usage,
		usageConsola:      d.UsageConsola,
		usoIngesta:        newRateLimiter(d.Cfg.RedisURL, "ratelimit:uso:", usoMax, time.Minute),
		docExtract:        newRateLimiter(d.Cfg.RedisURL, "ratelimit:doc-extract:", docExtractMax, time.Hour),
		// Redis-backed cuando REDIS_URL está definido (contadores compartidos entre réplicas y
		// que sobreviven un restart); si no, caen a in-memory (dev). Prefijos separados: los dos
		// limiters comparten la misma instancia de Redis sin pisarse las claves.
		authFails: newRateLimiter(d.Cfg.RedisURL, "ratelimit:auth-fails:", authFailMax, authFailWindow),
		authIPs:   newRateLimiter(d.Cfg.RedisURL, "ratelimit:auth-ips:", authIPMax, time.Minute),
		platformPriceWrites: newRateLimiter(d.Cfg.RedisURL, "ratelimit:platform-price:",
			platformPriceMax, platformPriceWindow),
		// Contador PROPIO y no el de precios: son dos acciones sin relación, y compartirlo hacía
		// que el doc-comment del otro dijera algo falso. Lo que acota aquí no es el límite de
		// tokens de la plataforma —de eso se encarga el caché, que dura 30 días— sino la ráfaga:
		// cada lectura baja 211 KB de un tercero y escribe 222 filas.
		platformAuthLinks:     newRateLimiter(d.Cfg.RedisURL, "ratelimit:platform-auth-link:", 60, time.Hour),
		uberConnectReturns:    newRateLimiter(d.Cfg.RedisURL, "ratelimit:uber-connect-return:", 30, time.Hour),
		uberIntegrationWrites: newRateLimiter(d.Cfg.RedisURL, "ratelimit:uber-integration-write:", 60, time.Hour),
		platformMenuUploads:   newRateLimiter(d.Cfg.RedisURL, "ratelimit:platform-menu-upload:", 120, time.Hour),
		platformMenuCalls:     newRateLimiter(d.Cfg.RedisURL, "ratelimit:platform-menu-call:", 1200, time.Hour),
		platformMenuReads: newRateLimiter(d.Cfg.RedisURL, "ratelimit:platform-menu-read:",
			platformMenuReadMax, platformMenuReadWindow),
		// EL LÍMITE DEL WEBHOOK ES POR IP y muy por encima del volumen real: lo que acota es una
		// ráfaga contra una puerta pública, no los pedidos. Dimensionarlo apretado sería peor que
		// no tenerlo — un rechazo a la plataforma es un pedido que no entra. Y como el limitador
		// de este repo es fail-open cuando Redis no contesta, un hiccup del caché nunca bloquea
		// un pedido.
		webhookIPs:    newRateLimiter(d.Cfg.RedisURL, "ratelimit:webhook:", webhookMax, time.Minute),
		publicMenuIPs: newRateLimiter(d.Cfg.RedisURL, "ratelimit:public-menu:", publicMenuMax, time.Minute),
		menuEdgeKey:   d.Cfg.MenuEdgeKey,
		platformRefWrites: newRateLimiter(d.Cfg.RedisURL, "ratelimit:platform-ref:",
			platformRefMax, platformRefWindow),
		descuentoWrites: newRateLimiter(d.Cfg.RedisURL, "ratelimit:descuento:",
			descuentoMax, descuentoWindow),
		splitWrites: newRateLimiter(d.Cfg.RedisURL, "ratelimit:split:", splitWritesMax, splitWritesWindow),
		purchasePreviews: newRateLimiter(d.Cfg.RedisURL, "ratelimit:purchase-preview:",
			purchasePreviewMax, purchasePreviewWindow),
	}
}

type sessionResponse struct {
	AccessToken string      `json:"accessToken"`
	User        sessionUser `json:"user"`
}

// sessionUser es el usuario de la sesión con sus permisos. La pantalla pregunta por permiso
// (`can()`), nunca por nombre de rol; por eso viajan con cada sesión y no se deducen del rol allá.
type sessionUser struct {
	domain.User
	RoleID      int64               `json:"roleId"`
	RoleName    string              `json:"roleName"`
	Permissions []domain.Permission `json:"permissions"`
}

func nonNilPerms(p []domain.Permission) []domain.Permission {
	if p == nil {
		return []domain.Permission{}
	}
	return p
}

// La cookie de refresh codifica el tenant como "cid.token": el /refresh necesita fijar la
// empresa (para RLS) ANTES de conocer al usuario. cid no es secreto (solo dice qué empresa);
// la autenticación real es el token aleatorio. Ver AuthService.Refresh.
func (h *Handlers) setRefreshCookie(w http.ResponseWriter, companyID int64, token string, vence time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookie,
		Value:    strconv.FormatInt(companyID, 10) + "." + token,
		Path:     "/api/v1/auth",
		HttpOnly: true,
		Secure:   h.cfg.Env == "production",
		SameSite: http.SameSiteStrictMode,
		// El vencimiento de la cookie es el del refresh que lleva dentro, no un plazo fijo: una
		// cookie que sobrevive a su credencial hace que cada arranque canjee algo muerto y el
		// operador vea "terminó el turno" en vez de la pantalla de entrar.
		Expires: vence,
	})
}

// parseRefreshCookie separa "cid.token". Devuelve (0,"") si el formato no calza.
func parseRefreshCookie(v string) (int64, string) {
	cid, token, ok := strings.Cut(v, ".")
	if !ok {
		return 0, ""
	}
	id, err := strconv.ParseInt(cid, 10, 64)
	if err != nil {
		return 0, ""
	}
	return id, token
}

func (h *Handlers) clearRefreshCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: refreshCookie, Value: "", Path: "/api/v1/auth",
		HttpOnly: true, Secure: h.cfg.Env == "production", SameSite: http.SameSiteStrictMode, MaxAge: -1,
	})
}

func (h *Handlers) writeSession(w http.ResponseWriter, s *app.Session, status int) {
	h.setRefreshCookie(w, s.CompanyID, s.RefreshToken, s.RefreshExpiresAt)
	JSON(w, status, sessionResponse{AccessToken: s.AccessToken,
		User: sessionUser{User: s.User, RoleID: s.Role.ID, RoleName: s.Role.Name, Permissions: nonNilPerms(s.Permissions)}})
}

// permissionsOf es lo que puede el usuario de la petición. Nunca devuelve nil (saldría `null` y la
// pantalla truena al preguntar). Si la base no responde, ninguno: falla cerrado.
func (h *Handlers) permissionsOf(ctx context.Context, u AuthUser) []domain.Permission {
	p, err := h.permissions(ctx, u)
	if err != nil {
		slog.ErrorContext(ctx, "permissions_resolve_failed", "user_id", u.ID, "err", err)
		return []domain.Permission{}
	}
	return nonNilPerms(p)
}

// POST /auth/login  {username, slug, password}. El identificador es username@slug; también se
// acepta que venga junto en `username` ("nick@empresa") y aquí se separa.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Slug     string `json:"slug"`
		Password string `json:"password"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if body.Slug == "" {
		if nick, slug, ok := strings.Cut(body.Username, "@"); ok {
			body.Username, body.Slug = nick, slug
		}
	}
	// NORMALIZAR ANTES DE ARMAR LA LLAVE, o el lockout no sirve.
	//
	// `users.username` y `companies.slug` son citext: "admin" y "ADMIN" son el mismo usuario para
	// autenticar, pero eran llaves distintas para el limitador — 2^5 × 2^9 = 16,384 contadores
	// separados para `admin@gatobobah`, y quien adivina contraseñas desde varias IPs solo tenía que
	// alternar mayúsculas. Lo encontró una revisión adversarial, no producción.
	body.Username = domain.NormalizarUsuario(body.Username)
	body.Slug = domain.NormalizarUsuario(body.Slug)

	// Y la cota, antes de que esas cadenas toquen el limitador o el log: un usuario de 900 KB llena
	// el Redis de 128 MB —desalojando los contadores del POS, con el limitador fallando ABIERTO— y
	// se lleva la bitácora de intentos al rotar el archivo. Se rechaza como una credencial
	// equivocada cualquiera, con el bcrypt de descarte corrido, para no volver la FORMA del usuario
	// en un oráculo de cuáles existen.
	if !domain.UsuarioValido(body.Username) || !domain.UsuarioValido(body.Slug) {
		auth.CheckDummySecret(body.Password)
		logging.SecurityEvent(r.Context(), "login_failed", "slug", "(inválido)", "username", "(inválido)", "ip", clientIP(r))
		Error(w, fmt.Errorf("%w: revisa el usuario, la empresa y la contraseña", domain.ErrInvalidCredentials))
		return
	}

	// Lockout por cuenta = empresa+usuario: bloquea antes de tocar bcrypt tras demasiados fallos.
	key := "login:" + body.Slug + ":" + body.Username
	if h.authFails.blocked(r.Context(), key) {
		logging.SecurityEvent(r.Context(), "auth_lockout", "kind", "login", "slug", body.Slug, "username", body.Username, "ip", clientIP(r))
		tooManyRequests(w, h.authFails.retryAfter(r.Context(), key))
		return
	}
	s, err := h.auth.Login(r.Context(), body.Username, body.Slug, body.Password)
	if err != nil {
		h.authFails.record(r.Context(), key)
		if errors.Is(err, domain.ErrInvalidCredentials) {
			logging.SecurityEvent(r.Context(), "login_failed", "slug", body.Slug, "username", body.Username, "ip", clientIP(r))
			// Mensaje un poco más orientativo SIN revelar cuál de los tres falló (anti-enumeración):
			// el mismo texto para usuario/empresa/contraseña incorrectos.
			Error(w, fmt.Errorf("%w: revisa el usuario, la empresa y la contraseña", domain.ErrInvalidCredentials))
			return
		}
		Error(w, err)
		return
	}
	h.authFails.reset(r.Context(), key) // success: don't penalize the next legit login
	h.writeSession(w, s, http.StatusOK)
}

// POST /auth/pin-switch (requires a valid device session)
func (h *Handlers) PinSwitch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Puntero: con el modo de solo-PIN el cliente NO manda a quién, y el servidor lo deduce.
		// Con el modo apagado, su ausencia se rechaza — no se cae al modo permisivo en silencio,
		// que aquí significaría aceptar cualquier PIN sin saber de quién es.
		UserID *int64 `json:"userId"`
		PIN    string `json:"pin"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	actor, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	// El relevo conserva el reloj de ESTA estación, así que hace falta el refresh que la estación
	// viene presentando. Sin cookie no hay sesión de dispositivo que heredar, y arrancar una nueva
	// sería regalar un turno completo a cambio de un PIN.
	ck, err := r.Cookie(refreshCookie)
	if err != nil {
		Error(w, domain.ErrUnauthorized)
		return
	}
	_, refreshActual := parseRefreshCookie(ck.Value)
	if refreshActual == "" {
		Error(w, domain.ErrUnauthorized)
		return
	}
	// Sin userId, el negocio tiene que estar en modo de solo-PIN: ahí el PIN identifica y el
	// servidor deduce de quién es. Con el modo apagado se RECHAZA — caer al modo permisivo aquí
	// significaría aceptar cualquier PIN sin saber de quién, y con eso la atribución del arqueo
	// dejaría de valer.
	if body.UserID == nil {
		// El limitador cuelga de QUIEN PIDE, no de a quién se busca: en este modo no hay a quién
		// buscar, y sin llave la rama nacía sin ninguna protección. Como aquí el PIN IDENTIFICA,
		// cada intento se prueba contra toda la plantilla a la vez —con 8 personas la esperanza
		// baja a ~62,500 intentos— y si cae el del admin, quien ataca recibe rol de admin.
		llave := "pinsolo:" + strconv.FormatInt(actor.ID, 10)
		if h.authFails.blocked(r.Context(), llave) {
			logging.SecurityEvent(r.Context(), "auth_lockout", "kind", "pin_solo", "ip", clientIP(r))
			tooManyRequests(w, h.authFails.retryAfter(r.Context(), llave))
			return
		}
		opciones, err := h.auth.UnlockOptions(r.Context())
		if err != nil || !opciones.PinOnly {
			Error(w, fmt.Errorf("%w: falta indicar quién va a desbloquear", domain.ErrValidation))
			return
		}
		s, err := h.auth.PinSwitchSoloPin(r.Context(), body.PIN, actor.ID, refreshActual)
		if err != nil {
			h.authFails.record(r.Context(), llave)
			// El evento no puede decir a quién se intentó desbloquear: en este modo justamente no
			// se sabe. Lleva solo el origen.
			logging.SecurityEvent(r.Context(), "pin_failed", "modo", "solo_pin", "ip", clientIP(r))
			Error(w, err)
			return
		}
		h.authFails.reset(r.Context(), llave)
		h.writeSession(w, s, http.StatusOK)
		return
	}
	objetivo := *body.UserID
	// PIN keyspace is tiny (4 digits) — lock per target user id, which the caller
	// controls in the body, so guessing any operator's PIN is throttled.
	key := "pin:" + strconv.FormatInt(objetivo, 10)
	if h.authFails.blocked(r.Context(), key) {
		logging.SecurityEvent(r.Context(), "auth_lockout", "kind", "pin", "target_user_id", objetivo, "ip", clientIP(r))
		tooManyRequests(w, h.authFails.retryAfter(r.Context(), key))
		return
	}
	s, err := h.auth.PinSwitchEnEstacion(r.Context(), objetivo, body.PIN, actor.ID, refreshActual)
	if err != nil {
		h.authFails.record(r.Context(), key)
		if errors.Is(err, domain.ErrInvalidCredentials) {
			// El evento lleva a QUIÉN se intentó desbloquear, nunca el PIN: un secreto en un log
			// es peor que no tener el log.
			logging.SecurityEvent(r.Context(), "pin_failed", "target_user_id", objetivo, "ip", clientIP(r))
		}
		Error(w, err)
		return
	}
	h.authFails.reset(r.Context(), key)
	h.writeSession(w, s, http.StatusOK)
}

// POST /auth/refresh (reads refresh cookie "cid.token")
func (h *Handlers) Refresh(w http.ResponseWriter, r *http.Request) {
	// La cookie se BORRA en cada rebote, no solo al salir.
	//
	// Sin esto, una credencial que el servidor ya no acepta sobrevive en la tableta hasta su
	// Max-Age —treinta días en las que se emitieron antes de 0050— y se vuelve a presentar en CADA
	// recarga. Cada intento cuesta un rebote más, y si alguna vez ese rebote clasifica como reuso,
	// arrastra con él las sesiones vivas de la misma cuenta en las otras estaciones.
	rebotar := func(err error) {
		h.clearRefreshCookie(w)
		Error(w, err)
	}
	c, err := r.Cookie(refreshCookie)
	if err != nil {
		rebotar(domain.ErrUnauthorized)
		return
	}
	companyID, token := parseRefreshCookie(c.Value)
	if companyID == 0 {
		rebotar(domain.ErrUnauthorized)
		return
	}
	s, err := h.auth.Refresh(r.Context(), companyID, token)
	if err != nil {
		rebotar(err)
		return
	}
	h.writeSession(w, s, http.StatusOK)
}

// POST /auth/logout
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(refreshCookie); err == nil {
		if companyID, token := parseRefreshCookie(c.Value); companyID != 0 {
			_ = h.auth.Logout(r.Context(), companyID, token)
		}
	}
	h.clearRefreshCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// POST /auth/forgot  {slug, username | username="nick@slug"} — solicita recuperación.
// Anti-enumeración: SIEMPRE responde 204 (no revela si la cuenta o su email existen).
func (h *Handlers) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Slug     string `json:"slug"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if body.Slug == "" {
		if nick, slug, ok := strings.Cut(body.Username, "@"); ok {
			body.Username, body.Slug = nick, slug
		}
	}
	// best-effort: ignoramos el error interno para no filtrar existencia por diferencias de
	// respuesta; los fallos reales quedan en el log/eventos de seguridad del servicio.
	_ = h.reset.Request(r.Context(), body.Slug, body.Username)
	w.WriteHeader(http.StatusNoContent)
}

// POST /auth/reset  {token, password} — confirma con el token del email (cid.token).
func (h *Handlers) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	companyID, token := parseRefreshCookie(body.Token) // mismo formato cid.token
	if companyID == 0 {
		Error(w, domain.ErrResetInvalid) // token malformado → mismo mensaje accionable
		return
	}
	if err := h.reset.Confirm(r.Context(), companyID, token, body.Password); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /auth/me
func (h *Handlers) Me(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	perms, err := h.permissions(r.Context(), u)
	if err != nil {
		Error(w, err)
		return
	}
	rol, err := h.roles.UserRole(r.Context(), u.ID)
	if err != nil {
		Error(w, err)
		return
	}
	// Del mismo lugar que el control (#311): la pantalla lo vuelve a pedir al recargar y al volver al
	// frente, y con eso manda a cambiar la contraseña aunque el login haya quedado atrás.
	mustChange, err := h.passwordCheck(r.Context(), u)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{
		"id": u.ID, "companyId": u.CompanyID, "name": u.Name, "role": rol.SystemCode,
		"roleId": rol.ID, "roleName": rol.Name, "permissions": nonNilPerms(perms),
		"mustChangePassword": mustChange,
	})
}

// GET /auth/unlock-options
//
// Qué debe pedir la pantalla de bloqueo, y a quiénes puede ofrecer. Solo id y nombre: la rejilla se
// pinta en una tableta a la vista del público.
func (h *Handlers) UnlockOptions(w http.ResponseWriter, r *http.Request) {
	opciones, err := h.auth.UnlockOptions(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, opciones)
}
