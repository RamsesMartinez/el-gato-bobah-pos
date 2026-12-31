package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/alerts"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// Router assembles the HTTP API. st es el store de SERVICIO (rol app, sujeto a RLS): lo usa el
// middleware WithTenant para atar la conexión del tenant a cada request autenticado.
func Router(cfg config.Config, jm *auth.Manager, h *Handlers, st *store.Store) http.Handler {
	// Lo que puede cada usuario se lee de la base en cada petición (roles por empresa, spec 068),
	// una sola vez por petición.
	if h.roles == nil {
		h.roles = app.NewRolesService(st)
	}
	if h.stockOut == nil {
		h.stockOut = app.NewStockOutService(st, nil)
	}
	if h.notifications == nil {
		h.notifications = app.NewNotificationsService(st, nil)
	}
	if h.permissions == nil {
		roles := h.roles
		h.permissions = func(ctx context.Context, u AuthUser) ([]domain.Permission, error) {
			return roles.EffectivePermissions(ctx, u.ID)
		}
	}
	h.permissions = MemoizedPermissions(h.permissions)
	if h.passwordCheck == nil {
		h.passwordCheck = func(ctx context.Context, u AuthUser) (bool, error) {
			return app.MustChangePassword(ctx, st, u.CompanyID, u.ID)
		}
	}
	mustHaveChangedPassword := RequirePasswordChanged(h.passwordCheck)
	h.store = st

	r := chi.NewRouter()
	baseMiddlewares(r, cfg, h.alerts)

	// LA PUERTA PARA AGENTES (spec 072), fuera de /api/v1 y fuera de RequireAuth: se autentica con
	// su propio token, y cada herramienta vuelve a entrar a este mismo router con esa identidad.
	// El límite por IP va antes de autenticar: cada intento con un token falso cuesta una lectura.
	if h.apiTokens != nil {
		r.With(rateLimit(h.mcpIPs, cfg.Env == "production")).Handle("/mcp", h.newMCPHandler(r))
	}

	// Ops (unversioned)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		// Una copia que se apaga deja de anunciarse lista: si algo le vuelve a mandar tráfico, se ve.
		if h.shuttingDown.Load() {
			JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "shutting_down"})
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := st.Pool.Ping(ctx); err != nil {
			JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db_down"})
			return
		}
		JSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	r.Route("/api/v1", func(r chi.Router) {
		// LA PUERTA PÚBLICA DE LAS PLATAFORMAS (spec 021), y está aquí arriba a propósito: FUERA
		// del grupo de RequireAuth y FUERA de WithTenant.
		//
		// No es un descuido ni una excepción cómoda. Quien llama es la plataforma, no una persona:
		// no hay sesión que exigir, y no puede haber empresa en el contexto porque LA EMPRESA ES EL
		// RESULTADO de autenticar el cuerpo con la firma. Montarla dentro del grupo de tenant haría
		// que todo aviso fuera rechazado antes de poder verificarlo.
		//
		// Lo único que la protege es la firma, y por eso lleva su propio límite por IP: es la única
		// ruta del negocio que cualquiera puede alcanzar.
		if h.pedidosPlataforma != nil {
			r.With(rateLimit(h.webhookIPs, cfg.Env == "production")).
				Post("/webhooks/{plataforma}", h.WebhookDePlataforma)
		}

		// EL MENÚ PÚBLICO (spec 097), también fuera de RequireAuth y de WithTenant: quien lo abre no
		// tiene sesión, y la empresa es el RESULTADO de leer el nombre. El servicio la fija después y
		// todo lo demás corre bajo RLS. Su propio límite por IP, con la IP del visitante que reenvía
		// la Function del borde cuando trae el secreto.
		if h.publicMenu != nil {
			r.Group(func(r chi.Router) {
				r.Use(rateLimitPublicMenu(h.publicMenuIPs, cfg.Env == "production", h.menuEdgeKey))
				r.Get("/public/menus/q/{token}", h.PublicMenuByToken)
				r.Get("/public/menus/{name}", h.PublicMenu)
			})
		}

		// LA CONSOLA DE PLATAFORMA (spec 016), y ni una de sus rutas dentro del grupo del negocio.
		//
		// No se monta si falta el manager o el servicio: una consola a medias respondería 500 en un
		// subdominio público, y un 500 ya dice que la ruta está ahí. Sin ellos, no existe.
		if h.platformJWT != nil && h.platform != nil {
			r.Route("/platform", func(r chi.Router) {
				// Mismo throttle por IP que el login del negocio: es la misma superficie de flood.
				r.With(rateLimit(h.authIPs, cfg.Env == "production")).
					Post("/auth/login", h.PlatformLogin)
				r.Group(func(r chi.Router) {
					// RequireOperador, no RequireAuth: otra firma y otra identidad. Y sin
					// WithTenant — la consola no tiene empresa, y atarla a una sería el primer
					// paso para tratarla como una superficie más del POS.
					r.Use(RequireOperador(h.platformJWT, h.platform))
					r.Get("/companies", h.PlatformCompanies)
					r.Get("/usage", h.PlatformUsage)
					r.Get("/touches", h.PlatformTouches)
					// El registro de avisos de plataformas (spec 106): solo lectura.
					r.Get("/webhooks", h.PlatformWebhooks)
					r.Get("/webhooks/branches", h.PlatformWebhookBranches)
					r.Get("/webhooks/{id}", h.PlatformWebhook)
				})
			})
		}

		r.Route("/auth", func(r chi.Router) {
			// per-IP throttle solo en los endpoints sensibles a flood; pin-switch/me
			// (frecuentes en el POS) no se limitan por IP — pin-switch ya está protegido
			// por el limiter per-usuario. behindProxy=true en prod (detrás de Caddy).
			ipThrottle := rateLimit(h.authIPs, cfg.Env == "production")
			r.With(ipThrottle).Post("/login", h.Login)
			r.With(ipThrottle).Post("/refresh", h.Refresh)
			r.Post("/logout", h.Logout)
			// Recuperación de contraseña (pública). Throttle per-IP: enviar correos y probar
			// tokens son superficies de abuso/flood.
			r.With(ipThrottle).Post("/forgot", h.ForgotPassword)
			r.With(ipThrottle).Post("/reset", h.ResetPassword)
			r.Group(func(r chi.Router) {
				r.Use(RequireAuth(jm))
				r.Use(WithTenant(st)) // pin-switch corre bajo el tenant del dispositivo
				// Leer la propia cuenta pasa aunque falte el cambio obligatorio de contraseña (#311):
				// es como la pantalla sabe, tras recargar, que tiene que pedirlo.
				r.Get("/me", h.Me)
				r.Group(func(r chi.Router) {
					r.Use(mustHaveChangedPassword)
					r.Post("/pin-switch", h.PinSwitch)
					// Quiénes pueden desbloquear la estación. Autenticado: es la sesión del dispositivo la
					// que pregunta, no un anónimo — de otro modo sería la plantilla del negocio en abierto.
					r.Get("/unlock-options", h.UnlockOptions)
				})
			})
		})

		r.Group(func(r chi.Router) {
			r.Use(RequireAuth(jm))

			// SSE fuera del middleware de tenant: mantiene la respuesta abierta y acapararía una
			// conexión del pool. El aislamiento por empresa lo da el broker, que suscribe por
			// company_id del JWT (realtime.Broker + handlers_sse.go), no una conexión de tenant.
			r.With(mustHaveChangedPassword).Get("/events", h.Events)

			// Versión del backend (build SHA/fecha) para el pie de sistema del front. Autenticado
			// pero sin tenant: es info global de despliegue, no toca datos de empresa.
			r.With(mustHaveChangedPassword).Get("/version", h.Version)

			// Cambiar la propia contraseña es lo único del negocio que pasa con el cambio obligatorio
			// pendiente (#311). Va en su propio grupo, y no como excepción dentro del de abajo, para
			// que ninguna ruta nueva nazca sin el control.
			r.Group(func(r chi.Router) {
				r.Use(WithTenant(st))
				r.With(rateLimit(h.authIPs, cfg.Env == "production")).Post("/me/password", h.ChangeOwnPassword)
			})

			r.Group(func(r chi.Router) {
				r.Use(WithTenant(st)) // todo lo demás: conexión atada al tenant → RLS aísla cada query
				r.Use(mustHaveChangedPassword)

				// LA MEDICIÓN DE USO (spec 017). Va dentro del grupo del negocio, con tenant y
				// autenticación, porque la empresa y el rol los pone el SERVIDOR desde el token:
				// dejar que el cliente los mande sería dejarlo decir de qué rol es.
				//
				// Sin `RequireRole`: la mide cualquiera que esté trabajando, que es justo el punto.
				r.Post("/usage", h.RegistrarUso)

				// ASISTENCIA (spec 033). Cualquier rol: checa quien llega, desde la sesión de la
				// estación y sin cambiarla. El PIN comparte el bloqueo del desbloqueo, y además se
				// limita por IP: es una superficie para probar PINs.
				if h.attendance != nil {
					r.Get("/attendance/roster", h.AttendanceRoster)
					r.With(rateLimit(h.authIPs, cfg.Env == "production")).Post("/attendance/clock", h.ClockAttendance)
				}

				r.Get("/pos/menu", h.PosMenu)
				r.Get("/pos/menu/sold-out", h.PosSoldOut)
				r.Get("/pos/popular", h.PosPopular)
				r.Get("/pos/modifier-defaults", h.ModifierDefaults)
				// Los nombres con los que se cantan los pedidos. Es estático dentro de un
				// despliegue, así que la pantalla lo pide una vez por carga; vive aquí y no en
				// una copia del front para que la lista tenga un solo dueño.
				r.Get("/pos/folio-names", h.FolioNames)
				// LA CUENTA EN CAPTURA (spec 030). Sin RequireRole: es el mismo gate que crear un
				// pedido —quien levanta el pedido puede capturarlo— (contracts/api.md). Montadas solo
				// con el servicio: sin él, mejor 404 que un 500 por puntero nulo.
				if h.drafts != nil {
					r.Post("/pos/drafts", h.CreateDraft)
					r.Post("/pos/drafts/import", h.ImportDrafts)
					r.Post("/pos/drafts/quote", h.QuoteDraft)
					r.Get("/pos/drafts/{id}", h.GetDraft)
					r.Post("/pos/drafts/{id}/lines", h.AddDraftLine)
					r.Patch("/pos/drafts/{id}/lines/{lineId}", h.ChangeDraftLine)
					r.Delete("/pos/drafts/{id}/lines/{lineId}", h.RemoveDraftLine)
					r.Post("/pos/drafts/{id}/send", h.SendDraft)
					r.Post("/pos/drafts/{id}/discard", h.DiscardDraft)
					// La cabecera lleva el tope por usuario del descuento: es un camino nuevo para poner un
					// descuento, y no nace sin el control del viejo (PUT /orders/{id}/discount).
					r.With(rateLimitUser(h.descuentoWrites)).Patch("/pos/drafts/{id}", h.PatchDraft)
				}
				// La fila de cuentas vivas: reemplaza a GET /orders/open (la barra de «Pedidos por
				// cobrar»). Sin gate de rol: quien está en la caja es quien tiene que poder saldarlas.
				if h.accounts != nil {
					r.Get("/pos/accounts", h.LiveAccounts)
				}
				// costo/margen es información de gestión, no operativa del POS
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Get("/products/{id}/costing", h.ProductCosting)

				// preferencias del usuario autenticado (p. ej. orden de categorías del POS), sincronizadas entre tablets
				r.Get("/me/preferences/{key}", h.MeGetPreference)
				r.Put("/me/preferences/{key}", h.MeSetPreference)

				// Cuenta propia (cualquier empleado autenticado): su PIN. La contraseña va arriba, fuera
				// del control del cambio obligatorio.
				r.Post("/me/pin", h.SetOwnPIN)

				// Empresa (tenant): lectura para cualquier autenticado; editar nombre/slug solo admin/gerente.
				r.Get("/company", h.GetCompany)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Patch("/company", h.UpdateCompany)
				// La sección «Venta en web» de Ajustes (spec 092).
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Get("/admin/web-sales/summary", h.WebSalesSummary)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Get("/admin/public-menu", h.GetPublicMenuSettings)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Patch("/admin/public-menu", h.UpdatePublicMenuSettings)

				r.Route("/orders", func(r chi.Router) {
					r.Post("/", h.CreateOrder)
					r.Get("/", h.ListOrders)
					r.Get("/{id}", h.GetOrder)
					r.Post("/{id}/status", h.SetOrderStatus)
					// Agregar a un pedido en curso: la libreta vuelve de la mesa con "pidieron dos
					// más". Mismo gate que crear — quien puede levantar el pedido puede ampliarlo.
					r.Post("/{id}/lines", h.AddOrderLines)
					// Entregar. Mismo gate que cobrar: quien atiende el mostrador es quien pone la
					// comida en el mostrador, y pedir un rol distinto para marcarlo obligaría a
					// buscar al gerente en la hora pico — que es cuando el tablero importa.
					r.Post("/{id}/deliver", h.DeliverOrder)
					r.Post("/{id}/lines/{lineId}/deliver", h.DeliverOrderLine)
					// Cobrar un pedido que se mandó a cocina sin cobrar. Mismo gate que cobrar
					// uno nuevo: es la misma operación, movida en el tiempo.
					r.Post("/{id}/pay", h.ChargeOrder)
					// Cuánto cobraría /pay por una selección, sin cobrarla. Mismo gate: quien puede
					// cobrar puede preguntar cuánto.
					r.Post("/{id}/quote", h.QuoteOrder)
					// Historial del pedido (spec 033): quién hizo qué, con IP y aparato.
					if h.audit != nil {
						r.With(RequirePermission(h.permissions, domain.PermAuditView)).Get("/{id}/history", h.OrderHistory)
					}
					// PEDIDOS ENTRANTES (spec 093): permiso propio, que llega por herencia a los cuatro
					// sugeridos. Las rutas viejas de la 021 llevan el mismo permiso y se conservan esta
					// subida para las tabletas con el front anterior en caché.
					if h.pedidosPlataforma != nil {
						r.With(RequirePermission(h.permissions, domain.PermOrdersAcceptIncoming)).Get("/platform/pending", h.PlatformPendingOrders)
						r.With(RequirePermission(h.permissions, domain.PermOrdersAcceptIncoming)).Post("/platform/{id}/accept", h.AcceptPlatformOrder)
					}
					// El sonido del aviso (spec 112): lo lee quien oye la alarma y quien lo configura; lo
					// cambia solo quien configura el negocio.
					if h.incomingSound != nil {
						r.With(RequireAnyPermission(h.permissions, domain.PermOrdersAcceptIncoming, domain.PermBusinessConfigure)).Get("/incoming/sound", h.IncomingSound)
						r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Put("/incoming/sound", h.SetIncomingSound)
					}
					if h.incomingOrders != nil {
						r.With(RequirePermission(h.permissions, domain.PermOrdersAcceptIncoming)).Get("/incoming", h.IncomingOrders)
						r.With(RequirePermission(h.permissions, domain.PermOrdersAcceptIncoming)).Post("/incoming/{source}/{id}/accept", h.AcceptIncomingOrder)
						r.With(RequirePermission(h.permissions, domain.PermOrdersAcceptIncoming)).Post("/incoming/{source}/{id}/reject", h.RejectIncomingOrder)
					}
					// Mismo alcance que el reembolso: desde que cancelar un pedido cobrado DEVUELVE
					// dinero, es una salida de caja como la otra. Sin esto quedaba el único camino
					// que mueve dinero sin la barrera que su gemelo sí exige. Por permiso y no por
					// rol: la tarjeta del tablero pregunta lo mismo para ofrecer «Cancelar pedido».
					r.With(RequirePermission(h.permissions, domain.PermOrdersCancel)).Post("/{id}/cancel", h.CancelOrder)
					// «Cancelar lo que falta» (2026-10-09): mismo permiso que cancelar el pedido.
					r.With(RequirePermission(h.permissions, domain.PermOrdersCancel)).Post("/{id}/write-off", h.WriteOffOrder)
					// Ver los entregados del día es del mostrador: desde ahí se reimprime el ticket de un
					// pedido que cerró otro usuario (068). Devolver dinero de uno es la misma capacidad
					// que devolver un pago: saca dinero cobrado del corte.
					r.With(RequirePermission(h.permissions, domain.PermOrdersDeliveredView)).Get("/delivered", h.DeliveredOrders)
					// Vive en la misma pestaña que los entregados, con el mismo permiso.
					r.With(RequirePermission(h.permissions, domain.PermOrdersDeliveredView)).Get("/platform-not-delivered", h.PlatformOrdersNotDelivered)
					r.With(RequirePermission(h.permissions, domain.PermPaymentsVoid)).Post("/{id}/refund", h.RefundOrder)
					r.With(RequirePermission(h.permissions, domain.PermPaymentsVoid)).Get("/{id}/refund-info", h.RefundInfo) // mismo gate que /refund
					// Cancelar UN renglón no mueve dinero por sí solo —baja el total de un pedido que
					// todavía no se cobró—, así que no pide el rol que exige la salida de caja.
					r.Post("/{id}/lines/{lineId}/cancel", h.CancelOrderLine)
					// Toca un pedido ya cerrado, así que pide la capacidad de cancelar pedidos y no la de
					// cancelar un renglón pendiente, que es de todos.
					r.With(RequirePermission(h.permissions, domain.PermOrdersCancel)).
						Post("/{id}/lines/{lineId}/void-unpaid", h.VoidUnpaidOrderLine)
					// Quitar lo que falta por entregar, de un jalón. Hoy lo tienen todos los roles:
					// es también la única salida de un pedido que se quedó sin productos, y negárselo
					// a quien atiende el mostrador lo deja en el tablero sin nada que lo cierre.
					r.With(RequirePermission(h.permissions, domain.PermOrdersCancelPending)).
						Post("/{id}/lines/cancel-pending", h.CancelPendingLines)
					// Escribir o corregir el folio de la plataforma. Alcanza al cajero porque es el
					// mismo dato que captura al levantar el pedido, movido en el tiempo, y mandarlo
					// a buscar un gerente para teclear un identificador cuesta más de lo que
					// protege. La mitigación es el rastro (platform_ref_set_by) y el evento con el
					// folio anterior.
					//
					// OJO: NO es el mismo gate que crear. `POST /orders` no tiene RequireRole, así
					// que un MESERO puede poner un folio al crear el pedido aunque este PATCH le
					// rebote con 403. Es una asimetría heredada de que crear un pedido nunca pidió
					// rol; el riesgo es que ocupe un folio ajeno y alguien con rol tenga que
					// sobrescribirlo. Se dice aquí para que no se descubra al leer el 403.
					//
					// El tope por usuario va DESPUÉS del permiso: cuenta al que sí tenía
					// permiso, que es de quien hay que acotar la ráfaga (el resto ya rebota en 403).
					r.With(RequirePermission(h.permissions, domain.PermOrdersPlatformRef),
						rateLimitUser(h.platformRefWrites)).
						Patch("/{id}/platform-ref", h.SetOrderPlatformRef)

					// El descuento NO lleva RequireRole, y es una decisión, no un olvido: un pedido
					// de plataforma con promoción llega a cualquier hora y exigir a alguien con rol
					// dejaría la captura detenida con el repartidor esperando. El control es el
					// rastro —`discount_set_by`, que el check de la tabla vuelve obligatorio— y el
					// mismo gate que ya tiene crear un pedido, que tampoco pide rol.
					// Sí lleva tope por usuario, aunque no lleve rol: el endpoint escribe dinero y
					// deja un evento de seguridad por llamada, así que un bucle costaría locks de
					// fila y bitácora. El tope cuenta al usuario, que aquí es siempre alguien
					// autenticado.
					r.With(rateLimitUser(h.descuentoWrites)).Put("/{id}/discount", h.SetOrderDiscount)
					// Devolver un pago (spec 027). Por permiso y no por rol: los roles serán de cada
					// empresa. Tope por usuario porque es una escritura de dinero.
					r.With(RequirePermission(h.permissions, domain.PermPaymentsVoid), rateLimitUser(h.splitWrites)).
						Post("/{id}/payments/{paymentId}/void", h.VoidOrderPayment)
					// Cambiar las opciones de un renglón ya guardado (spec 100). Sin permiso en la ruta: sin pagos
					// es la misma captura que levantar el pedido; con pagos el servicio exige corregir cobros.
					r.With(rateLimitUser(h.splitWrites)).Post("/{id}/lines/{lineId}/modifiers/preview", h.PreviewLineModifiers)
					r.With(rateLimitUser(h.splitWrites)).Put("/{id}/lines/{lineId}/modifiers", h.SetLineModifiers)
					// Corregir lo cobrado en un pedido de plataforma (spec 100): mueve un pago ya cobrado y, con
					// el turno cerrado, la foto de su corte. Permiso propio (solo el sugerido de administración)
					// también en la vista previa, que corre la operación entera. Tope por usuario.
					r.With(RequirePermission(h.permissions, domain.PermOrdersCorrectCharges), rateLimitUser(h.splitWrites)).
						Post("/{id}/charge-correction/preview", h.PreviewChargeCorrection)
					r.With(RequirePermission(h.permissions, domain.PermOrdersCorrectCharges), rateLimitUser(h.splitWrites)).
						Post("/{id}/charge-correction", h.CorrectCharge)
					// Pago rebotado (spec 102): marca un pago que nunca llegó, aunque su turno haya cerrado, y da
					// por perdido lo que queda. El permiso de corregir lo cobrado, también en la vista previa.
					r.With(RequirePermission(h.permissions, domain.PermOrdersCorrectCharges), rateLimitUser(h.splitWrites)).
						Post("/{id}/payments/{paymentId}/bounce/preview", h.PreviewPaymentBounce)
					r.With(RequirePermission(h.permissions, domain.PermOrdersCorrectCharges), rateLimitUser(h.splitWrites)).
						Post("/{id}/payments/{paymentId}/bounce", h.BouncePayment)
					// Corregir en qué terminal se cobró (spec 036): mueve dinero entre terminales del corte.
					r.With(RequirePermission(h.permissions, domain.PermPaymentsChangeTerminal), rateLimitUser(h.splitWrites)).
						Post("/{id}/payments/{paymentId}/terminal", h.ChangePaymentTerminal)
					// Pasar productos a otro pedido. Hoy todos los roles: es corregir dónde se
					// capturó, no mover dinero (rechaza lo pagado).
					r.With(RequirePermission(h.permissions, domain.PermOrdersMoveLines), rateLimitUser(h.splitWrites)).
						Post("/{id}/lines/move", h.MoveOrderLines)
				})

				// Backoffice. Role gates reflejan segregación de funciones; ajusta los
				// roles a tu operación real (p. ej. si un mesero también cobra).
				r.Get("/payment-methods", h.PaymentMethods)
				// auto_declare (config de negocio): solo admin/gerente elige qué métodos se
				// declaran solos al cerrar caja.
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Get("/payment-methods/all", h.AllPaymentMethods)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Patch("/payment-methods/{id}", h.UpdatePaymentMethod)
				// Ajustes de negocio: GET lo necesita el cobro (costo de envío por defecto); PUT solo
				// admin/gerente (es dinero autoritativo del negocio).
				r.Get("/business-settings", h.BusinessSettings)
				// El binario del logo va aparte de los ajustes: son hasta 256 KB con su propio
				// caché, y el GET de ajustes corre en cada cobro.
				r.Get("/business-settings/ticket-logo", h.TicketLogo)
				// Escritura del ticket: identidad, textos y logo. Detrás del permiso en el servidor — el
				// front no muestra la opción, pero eso es UX, no la barrera.
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).
					Put("/business-settings/ticket-logo", h.UploadTicketLogo)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).
					Delete("/business-settings/ticket-logo", h.DeleteTicketLogo)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Put("/business-settings", h.UpdateBusinessSettings)
				// Costeo y palabra del almacén (spec 038): por permiso y aparte de los datos fiscales.
				r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/settings/inventory", h.UpdateInventorySettings)
				// La merma general la decide quien configura el menú, no quien configura el almacén (spec 096).
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Put("/settings/expected-waste", h.PutGeneralExpectedWaste)
				// Que la merma descuente del almacén lo decide quien configura el almacén (spec 096, subida 2).
				r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/settings/expected-waste-deducts", h.PutExpectedWasteDeducts)
				r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/settings/waste-threshold", h.SetWasteThreshold)
				// Límites del conteo (spec 044): los lee quien cuenta (el aviso del máximo), los cambia
				// solo quien configura el almacén.
				r.With(RequireAnyPermission(h.permissions, domain.PermInventoryCount, domain.PermInventoryConfigure)).
					Get("/settings/count-limits", h.CountLimits)
				r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/settings/count-limits", h.SetCountLimits)
				// ¿hay caja abierta? aviso del POS — cualquier rol autenticado (incl. mesero); no es dato sensible
				r.Get("/cash-status", h.CashStatus)
				// caja: la opera el cajero; excluye al mesero para que no cierre cortes ajenos
				r.With(RequirePermission(h.permissions, domain.PermCashOperate)).Route("/cash-sessions", func(r chi.Router) {
					r.Post("/", h.OpenCashSession)
					r.Get("/", h.CashHistory)
					r.Get("/current", h.CurrentCashSession)
					r.Get("/attendance", h.CashSessionAttendance) // asistencia para abrir o cerrar (spec 046)
					r.Get("/pending-expenses", h.PendingExpenses) // gastos sin corte de la caja (spec 048)
					r.Get("/{id}", h.CashSessionDetail)
					r.Get("/{id}/sales", h.CashSessionSales)
					r.Post("/close", h.CloseCashSession)
					r.Post("/movements", h.CreateCashMovement)
					r.Get("/tips", h.PendingTips)         // propina por entregar del turno (spec 032)
					r.Post("/tips/payouts", h.PayoutTips) // repartirla entre una o varias personas
					r.Post("/transfer", h.CashTransfer)   // traspaso entre dos cajas abiertas
					// Corregir un corte cerrado y revertir una corrección (#290, fase 3): mueven la
					// diferencia de un corte, como ajustar el arqueo.
					r.With(RequirePermission(h.permissions, domain.PermCashAdjustCount)).Post("/{id}/adjustments", h.AdjustCashSession)
					r.With(RequirePermission(h.permissions, domain.PermCashAdjustCount)).Post("/{id}/adjustments/{adjId}/reverse", h.ReverseCashSessionAdjustment)
				})
				// Listar cajas (para elegir dónde abrir/operar/pagar): el cajero la necesita.
				r.With(RequirePermission(h.permissions, domain.PermCashOperate)).Get("/cash-registers", h.CashRegisters)
				// Conceptos de salida (spec 032): quien captura la salida los lee y agrega uno nuevo
				// ahí mismo; editarlos, archivarlos y juntarlos es configuración.
				r.With(RequirePermission(h.permissions, domain.PermCashOperate)).Get("/cash-concepts", h.ListCashConcepts)
				r.With(RequirePermission(h.permissions, domain.PermCashOperate)).Post("/cash-concepts", h.CreateCashConcept)
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Patch("/cash-concepts/{id}", h.UpdateCashConcept)
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Post("/cash-concepts/{id}/merge", h.MergeCashConcept)
				// Terminales (spec 032): quien cobra las lee; agregarlas, renombrarlas, archivarlas y el
				// modo de arqueo por sucursal son configuración.
				r.With(RequirePermission(h.permissions, domain.PermCashOperate)).Get("/card-terminals", h.ListCardTerminals)
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Post("/card-terminals", h.CreateCardTerminal)
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Patch("/card-terminals/{id}", h.UpdateCardTerminal)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Get("/branches/card-count-modes", h.CardCountModes)
				// Correos del resumen diario del cierre (spec 032): configuración del negocio.
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Get("/settings/daily-summary-emails", h.SummaryEmails)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Put("/settings/daily-summary-emails", h.SetSummaryEmails)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Put("/branches/{id}/card-count-mode", h.SetCardCountMode)
				// Código de sucursal (spec 104): con él empieza la referencia de cada pedido nuevo.
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Get("/branches", h.ListBranchCodes)
				r.With(RequirePermission(h.permissions, domain.PermBusinessConfigure)).Patch("/branches/{id}/code", h.SetBranchCode)
				// Tolerancia de diferencia (#290, fase 4): la lee quien opera la caja; cambiarla es configurarla.
				// La lee el cierre (operar) y Caja → Administrar (configurar): un rol propio puede tener solo uno.
				r.With(RequireAnyPermission(h.permissions, domain.PermCashOperate, domain.PermCashConfigure)).Get("/settings/cash-close", h.CashCloseSettings)
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Put("/settings/cash-close", h.SetCashCloseSettings)
				// Qué hace el cierre si quien abrió no marcó su salida (spec 101): configurar la caja.
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Put("/settings/cash-close/opener-clock-out", h.SetCashCloseOpenerMode)
				// Cobrar sin abrir caja (spec 110): configurar la caja.
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Put("/settings/charge-without-register", h.SetChargeWithoutRegister)
				// Corregir una salida: reverso + salida nueva. Gerente o admin.
				r.With(RequirePermission(h.permissions, domain.PermCashAdjustCount)).Post("/cash-movements/{id}/correct", h.CorrectCashOut)
				// El catálogo de denominaciones: lo pide la hoja de conteo, que abre el mismo que
				// abre o cierra la caja.
				r.With(RequirePermission(h.permissions, domain.PermCashOperate)).Get("/cash/denominations", h.CashDenominations)

				// Precios por plataforma: los captura quien vende, desde la pantalla de venta. El
				// pedido de la plataforma ya llegó y hay que imprimirlo; mandar al cajero a buscar
				// un gerente cuesta más de lo que protege. La mitigación es el rastro de quién lo
				// cambió (updated_by, not null) y que la captura equivocada se pueda quitar.
				// El tope por usuario va DESPUÉS del permiso: cuenta al que sí tenía permiso,
				// que es de quien hay que acotar la ráfaga (el resto ya rebota en 403).
				r.With(RequirePermission(h.permissions, domain.PermPlatformPricesCapture),
					rateLimitUser(h.platformPriceWrites)).Group(func(r chi.Router) {
					r.Put("/platform-prices/product", h.SetProductPlatformPrice)
					r.Delete("/platform-prices/product", h.DeleteProductPlatformPrice)
					r.Put("/platform-prices/modifier-option", h.SetOptionPlatformPrice)
					r.Delete("/platform-prices/modifier-option", h.DeleteOptionPlatformPrice)
				})
				// Pantalla de Ventas: análisis de lo que ya pasó, con dinero del negocio a la
				// vista. Admin y gerente; el cajero tiene su tablero de pedidos, que es la
				// operación del turno y no el histórico del mes.
				r.With(RequirePermission(h.permissions, domain.PermSalesView)).Group(func(r chi.Router) {
					r.Get("/sales", h.ListSales)
					r.Get("/sales/summary", h.SalesSummary)
					r.Get("/cash-alerts", h.CashAlerts) // avisos de Ventas del día (spec 032)
					// La liquidación de un pedido de plataforma. MISMO gate que la pantalla de
					// Ventas y no el de crear pedidos: es dinero que NO pasó por la caja —lo que la
					// plataforma se quedó— y se captura con el estado de cuenta en la mano, días
					// después, no en la hora pico.
					r.With(RequirePermission(h.permissions, domain.PermPlatformSettlementsCapture)).Put("/orders/{id}/settlement", h.UpsertSettlement)
					r.Get("/orders/{id}/settlement", h.GetSettlement)
					// Las tres cifras del periodo. Endpoint propio y no un campo de /sales/summary:
					// mezclarlas ahí pondría la comisión al lado del total de ventas, que es
					// exactamente la invitación a restarlas que esta feature evita.
					r.Get("/platform-settlements/summary", h.PlatformSettlementSummary)
					// La lista de Liquidaciones del módulo de Plataformas (spec 107): mismo gate que las
					// cifras, porque es el mismo dinero visto renglón por renglón.
					r.Get("/platform-settlements", h.ListPlatformSettlements)
				})
				// Gestión del catálogo de cajas (alta/renombrar/activar) = configuración → admin/gerente.
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Group(func(r chi.Router) {
					r.Get("/cash-registers/all", h.AllCashRegisters)
					r.Post("/cash-registers", h.CreateCashRegister)
					r.Patch("/cash-registers/{id}", h.UpdateCashRegister)
				})
				// El fondo fijo (spec 035) cambia cuánto se retira en cada cierre: por permiso, no por rol.
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Put("/cash-registers/{id}/fixed-float", h.SetFixedFloat)
				// Qué caja vende (spec 049): por permiso, como el fondo fijo.
				r.With(RequirePermission(h.permissions, domain.PermCashConfigure)).Post("/cash-registers/{id}/sells", h.MoveSales)
				// Lista de categorías (para el formulario de gasto): cualquier autenticado.
				r.Get("/expense-categories", h.ExpenseCategories)
				// Gastos, proveedores y catálogo de categorías: «capturar gastos». Recibir y corregir lo
				// que llegó van con su propio permiso y FUERA del grupo: anidados, un rol propio con solo
				// el de recibir rebotaría en el de capturar.
				r.Route("/expenses", func(r chi.Router) {
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Post("/{id}/receive", h.ReceiveExpense)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Put("/{id}/stock-lines", h.SaveStockLines)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Post("/{id}/items", h.AddArrivedItem)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Post("/{id}/items/{itemId}/receive", h.ReceiveItem)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Post("/{id}/items/{itemId}/not-coming", h.MarkNotComing)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Patch("/{id}/items/{itemId}", h.SetExpenseItemExcluded)
					// Editar un gasto guardado y registrar una entrega con su fecha (spec 053): por permiso,
					// fuera del grupo por rol. Agregar algo que «ya llegó» revalida el de recibir en el handler.
					r.With(RequirePermission(h.permissions, domain.PermExpensesEdit)).Post("/{id}/edit", h.EditExpense)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Post("/{id}/deliveries", h.DeliverExpense)
					// La casilla del arqueo de un pago ya registrado (spec 048): por permiso, fuera del grupo por rol.
					r.With(RequirePermission(h.permissions, domain.PermCashAdjustCount)).Patch("/{id}/payments/{paymentId}", h.SetPaymentInCount)
					// Anular un gasto capturado por error, aunque esté pagado (#216): por permiso.
					r.With(RequirePermission(h.permissions, domain.PermExpensesCancel)).Post("/{id}/cancel", h.CancelExpense)
					r.With(RequirePermission(h.permissions, domain.PermExpensesCapture)).Group(func(r chi.Router) {
						r.Get("/", h.ListExpenses)
						r.Post("/", h.CreateExpense)
						// La vista previa de una compra (spec 073): la captura en una transacción que se
						// revierte. Con el límite de la captura: toma los mismos candados que ella.
						r.With(rateLimitUser(h.purchasePreviews)).Post("/purchase-preview", h.PurchasePreview)
						r.Get("/{id}", h.ExpenseDetail)
						r.Post("/{id}/pay", h.PayExpense) // agrega UN pago (el "+1 nuevo pago")
						// Extracción del documento (ticket/factura/pedido) → borrador. NO escribe nada:
						// devuelve las líneas para que el operador las confirme.
						r.Post("/parse-doc", h.ExtractPurchaseDoc)
					})
				})
				r.With(RequirePermission(h.permissions, domain.PermExpensesCapture)).Group(func(r chi.Router) {
					r.Post("/expense-categories", h.CreateExpenseCategory)
					r.Patch("/expense-categories/{id}", h.UpdateExpenseCategory)
					r.Get("/suppliers", h.Suppliers)
					r.Post("/suppliers", h.CreateSupplier)
					r.Patch("/suppliers/{id}", h.UpdateSupplier)
					// Catálogo de insumos y buscador de artículos: sin esto el detalle del gasto no
					// tiene contra qué buscar (los ingredientes solo entraban por el importador).
					r.Get("/units", h.Units)
					r.Get("/ingredients", h.ListIngredients)
					r.Get("/articles", h.SearchArticles)
					// Sugerencias de mapeo proveedor→inventario. Solo sugiere.
					r.Get("/articles/suggest", h.SuggestArticles)
					// Catálogo aprendido: revisar qué mapeó el sistema y deshacer un mapeo equivocado.
					r.Get("/supplier-items", h.SupplierItems)
					r.Delete("/supplier-items/{id}", h.ForgetSupplierItem)
				})
				// Lo que se echó a perder (spec 039): por permiso y fuera de todo grupo por rol. Registrar
				// lo hace cualquiera del local; aprobar, quien revisa; los motivos y el tope, quien configura.
				r.Route("/waste", func(r chi.Router) {
					r.With(RequirePermission(h.permissions, domain.PermInventoryWriteOff)).Group(func(r chi.Router) {
						r.Get("/reasons", h.WasteReasons)
						r.Get("/items", h.WasteItems)
						r.Post("/reasons", h.CreateWasteReason)
						r.Post("/", h.RecordWaste)
						r.Get("/today", h.WasteToday)
						// Deshacer la propia; la de otro la decide el servicio con el permiso de configurar.
						r.Post("/{id}/undo", h.UndoWaste)
					})
					// La pestaña de Almacén y el reporte por motivo: quien ve la salud del inventario.
					r.With(RequirePermission(h.permissions, domain.PermInventoryHealthView)).Get("/", h.ListWaste)
					r.With(RequirePermission(h.permissions, domain.PermInventoryHealthView)).Get("/by-reason", h.WasteByReason)
					// Administrar motivos: quien configura el almacén.
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Group(func(r chi.Router) {
						r.Get("/reasons/all", h.AllWasteReasons)
						r.Put("/reasons/{id}", h.UpdateWasteReason)
						r.Post("/reasons/{id}/merge", h.MergeWasteReason)
					})
					r.With(RequirePermission(h.permissions, domain.PermInventoryWriteOffApprove)).Group(func(r chi.Router) {
						r.Get("/pending", h.PendingWaste)
						r.Post("/{id}/approve", h.ApproveWaste)
						r.Post("/{id}/reject", h.RejectWaste)
					})
				})
				// «Se acabó» y «No lo encuentro» (spec 084): por permiso propio, que no deja ajustar
				// existencias. Lo tienen los cuatro sugeridos: quien vende es quien ve que se acabó.
				r.With(RequirePermission(h.permissions, domain.PermInventoryReportOut)).Group(func(r chi.Router) {
					r.Get("/stock/out-reports/search", h.SearchOutArticles)
					r.Get("/stock/out-reports/suggestions", h.OutSuggestions)
					r.Post("/stock/out-reports", h.ReportOut)
					// Deshacer el propio; el de otro lo decide el servicio con el permiso de configurar.
					r.Post("/stock/out-reports/{id}/undo", h.UndoOut)
					r.Post("/stock/not-found", h.ReportNotFound)
					// Platillos publicados en las tiendas a cargo del POS (spec 123): el mismo permiso, para
					// que quien vende los agote desde la misma pantalla.
					r.Get("/stock/platform-items", h.PublishedDishes)
					r.With(rateLimitUser(h.platformMenuCalls)).Put("/stock/platform-items", h.SetPublishedDishes)
					// La campana: quien reporta ve los avisos de existencia; «No lo encuentro» y cerrar a
					// mano los filtra el servicio con el permiso de cada caso.
					r.Get("/notifications", h.ListNotifications)
					r.Get("/notifications/unread-count", h.UnreadNotifications)
					r.Post("/notifications/read", h.ReadNotifications)
					r.Post("/notifications/{id}/banner-seen", h.NotificationBannerSeen)
					r.Post("/notifications/{id}/resolve", h.ResolveNotification)
				})
				// Reenviar un reporte por correo (spec 103): manda datos del negocio a un correo cualquiera,
				// así que tiene permiso propio, límite y bitácora.
				r.With(RequirePermission(h.permissions, domain.PermReportsResend)).Post("/reports/resend", h.ResendReport)
				// El estado de las tiendas de Uber Eats (spec 115). Lo ve cualquiera que vea Pedidos (la
				// franja de pausa es para todos); pausar es operación del turno y el tiempo de preparación
				// es configuración, cada uno con su permiso.
				r.Get("/platform-stores/status", h.PlatformStoresStatus)
				r.With(RequirePermission(h.permissions, domain.PermPlatformsStorePause)).Post("/platform-stores/{id}/pause", h.PausePlatformStore)
				r.With(RequirePermission(h.permissions, domain.PermPlatformsStorePause)).Post("/platform-stores/{id}/reopen", h.ReopenPlatformStore)
				r.With(RequirePermission(h.permissions, domain.PermPlatformsConfigure)).Put("/platform-stores/{id}/prep-time", h.SetPlatformStorePrepTime)
				// Alertas de stock bajo (spec 084): leer con «ver el almacén», cambiar con «configurar».
				r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Group(func(r chi.Router) {
					r.Get("/stock/articles/{id}/low-stock", h.GetLowStock("ingrediente"))
					r.Get("/stock/products/{id}/low-stock", h.GetLowStock("producto"))
					r.Get("/stock/shopping-list", h.ShoppingList)
					r.Post("/stock/shopping-list/email", h.EmailShoppingList)
				})
				r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Group(func(r chi.Router) {
					r.Put("/stock/articles/{id}/low-stock", h.PutLowStock("ingrediente"))
					r.Put("/stock/products/{id}/low-stock", h.PutLowStock("producto"))
					r.Post("/stock/articles/{id}/low-stock/asked", h.LowStockAsked)
					r.Get("/stock/low-stock", h.ListLowStock)
					r.Post("/stock/low-stock/batch", h.LowStockBatch)
					r.Get("/settings/notification-recipients", h.NotificationRecipients)
					r.Put("/settings/notification-recipients", h.SetNotificationRecipients)
				})
				r.Route("/stock", func(r chi.Router) {
					// Artículos del almacén (spec 042): leer con «ver el almacén», cambiar con «configurar».
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/articles", h.ListArticles)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles", h.CreateArticle)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/articles/{id}", h.GetArticle)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/articles/{id}/cost-history", h.ArticleCostHistory)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/articles/{id}/real-waste", h.ArticleRealWaste)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/articles/{id}/audit", h.ArticleAudit)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Patch("/articles/{id}", h.UpdateArticle)
					// La merma del artículo es decisión del menú (spec 096): menu.configure, aparte de la ficha.
					r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Put("/articles/{id}/expected-waste", h.PutArticleExpectedWaste)
					r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Get("/articles/{id}/expected-waste/preview", h.ArticleExpectedWastePreview)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/{id}/cost", h.CorrectArticleCost)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/articles/{id}/archive-check", h.ArticleArchiveCheck)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/{id}/archive", h.ArchiveArticle)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/{id}/reactivate", h.ReactivateArticle)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/{id}/unit/preview", h.PreviewUnitChange)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/{id}/unit", h.ChangeUnit)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/articles/{id}/density", h.SetDensity)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Delete("/articles/{id}/density", h.ClearDensity)
					// Nombres alternativos (spec 063): los edita quien edita la ficha; sin permiso nuevo.
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/articles/{id}/alt-names", h.PutArticleAltNames)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Get("/articles/{id}/alt-names/similar", h.SimilarArticleAltNames)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/{id}/merge", h.MergeIngredients)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Get("/articles/duplicate-groups", h.DuplicateGroups)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/articles/distinct-pairs", h.MarkDistinct)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Get("/articles/similar", h.SimilarArticles)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/presentation-suggestions", h.PresentationSuggestions)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/ingredient-categories", h.ArticleCategories)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/ingredient-categories", h.CreateArticleCategory)
					r.With(RequirePermission(h.permissions, domain.PermInventoryHealthView)).Get("/health", h.GetInventoryHealth)
					r.With(RequirePermission(h.permissions, domain.PermInventoryHealthView)).Get("/health.csv", h.ExportInventoryHealth)
					// El faltante de un conteo (spec 039): lo lee quien ve la salud del inventario.
					r.With(RequirePermission(h.permissions, domain.PermInventoryHealthView)).Get("/counts/{id}/loss", h.CountLoss)
					r.With(RequirePermission(h.permissions, domain.PermInventoryHealthView)).Get("/counts/{id}/vs-sales", h.CountVsSales)
					// Lo esperado solo para quien configura el almacén: el conteo de quien cuenta es a ciegas (spec 096).
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Get("/counts/{id}/expected", h.CountExpected)
					// Empaques de compra (spec 038): por permiso y fuera del grupo por rol, igual que la salud.
					// Leerlos es de quien registra compras; cambiarlos, de quien configura el almacén.
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Get("/presentations", h.ListPresentations)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Get("/pending-receipts", h.PendingReceipts)
					// Conteo (spec 038): por permiso. El último cierre lo lee la captura de compras.
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Get("/counts/last-closed", h.LastClosedCount)
					r.With(RequirePermission(h.permissions, domain.PermInventoryCount)).Group(func(r chi.Router) {
						r.Get("/counts/current", h.CurrentCount)
						r.Post("/counts", h.OpenCount)
						r.Put("/counts/{id}/lines/{ingredientId}", h.CaptureCount)
						r.Delete("/counts/{id}/lines/{ingredientId}", h.UncaptureCount)
						r.Put("/counts/{id}/product-lines/{productId}", h.CaptureCountProduct)
						r.Delete("/counts/{id}/product-lines/{productId}", h.UncaptureCountProduct)
						r.Get("/counts/{id}/preview", h.PreviewCount)
						r.Post("/counts/{id}/close", h.CloseCount)
						r.Post("/counts/{id}/discard", h.DiscardCount)
					})
					// El lugar se pone al contar (FR-015f): lo decide quien cuenta, no quien configura el almacén.
					r.With(RequirePermission(h.permissions, domain.PermInventoryCount)).Put("/ingredients/{id}/place", h.SetCountPlace)
					// Ubicaciones del recorrido (spec 040): elegir desde el artículo es de quien cuenta; darlas de
					// alta (desde la 043), renombrar, ordenar y archivar, de quien configura. Leer, de los dos.
					r.With(RequireAnyPermission(h.permissions, domain.PermInventoryCount, domain.PermInventoryConfigure)).Get("/count-places", h.ListCountPlaces)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/count-places", h.CreateCountPlace)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/count-places/{id}", h.RenameCountPlace)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/count-places/{id}/move", h.MoveCountPlace)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/count-places/{id}/archive", h.ArchiveCountPlace)
					// Almacenes (spec 094): los ve quien ve el almacén; darlos de alta, renombrar, archivar y
					// reactivar, quien los administra.
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/warehouses", h.ListWarehouses)
					// Solo los nombres, para elegir dónde se registra: quien cuenta, registra merma o «se
					// acabó» o configura mínimos no necesita ver el inventario para eso.
					r.With(RequireAnyPermission(h.permissions, domain.PermInventoryView, domain.PermInventoryWriteOff,
						domain.PermInventoryReportOut, domain.PermInventoryCount, domain.PermInventoryConfigure)).Get("/warehouses/names", h.WarehouseNames)
					r.With(RequirePermission(h.permissions, domain.PermInventoryWarehouseManage)).Post("/warehouses", h.CreateWarehouse)
					r.With(RequirePermission(h.permissions, domain.PermInventoryWarehouseManage)).Patch("/warehouses/{id}", h.RenameWarehouse)
					r.With(RequirePermission(h.permissions, domain.PermInventoryWarehouseManage)).Post("/warehouses/{id}/archive", h.ArchiveWarehouse)
					r.With(RequirePermission(h.permissions, domain.PermInventoryWarehouseManage)).Post("/warehouses/{id}/restore", h.RestoreWarehouse)
					// Traspasos entre almacenes (spec 094): los ve quien ve el almacén; los hace quien traspasa.
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/transfers", h.ListTransfers)
					r.With(RequirePermission(h.permissions, domain.PermInventoryTransfer)).Post("/transfers", h.CreateTransfer)
					r.With(RequirePermission(h.permissions, domain.PermInventoryReceive)).Get("/ingredients/{id}/presentations", h.ListIngredientPresentations)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/ingredients/{id}/presentations", h.CreatePresentation)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/presentations/{id}", h.UpdatePresentation)
					// Existencias y movimientos: verlos es «ver el almacén»; un ajuste a mano reemplaza lo que el
					// sistema creía tener, como un conteo. Los insumos preparados se capturan en Almacén.
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/levels", h.StockLevels)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/expiries", h.Expiries)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/expiries/summary", h.ExpirySummary)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/movements", h.StockMovements)
					r.With(RequirePermission(h.permissions, domain.PermInventoryCount)).Post("/movements", h.CreateStockMovement)
					r.With(RequirePermission(h.permissions, domain.PermInventoryView)).Get("/ingredients/{id}/composition", h.GetIngredientComposition)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Put("/ingredients/{id}/composition", h.PutIngredientComposition)
					r.With(RequirePermission(h.permissions, domain.PermInventoryConfigure)).Post("/ingredients/{id}/composition/confirm", h.ConfirmIngredientComposition)
				})
				r.With(RequirePermission(h.permissions, domain.PermReportsView)).Route("/reports", func(r chi.Router) {
					r.Get("/sales", h.ReportSales)
					r.Get("/margins", h.ReportMargins)
					r.Get("/products-sold", h.ReportProductsSold)
					r.Get("/tips", h.ReportTips)
				})

				// Categorías (para filtro y alta de productos): admin/gerente.
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Get("/admin/categories", h.AdminCategories)
				// Menú › Recetas: lo que gasta cada producto, extra y preparado.
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Get("/admin/recipes", h.ListRecipes)
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Post("/admin/recipes/confirm", h.ConfirmRecipes)
				// Decidir qué resta un producto o un extra (spec 037) mueve existencias al salir de la
				// existencia propia: por permiso y FUERA de los grupos por rol, para que un rol propio de
				// una empresa con `menu.configure` pueda (constitución, «Roles: modelo híbrido»). Leer la
				// receta sigue en el grupo de siempre.
				menuConfigure := RequirePermission(h.permissions, domain.PermMenuConfigure)
				// Fotos del catálogo (spec 091): por permiso, con tope de escrituras por persona.
				mediaWrite := rateLimitUser(h.mediaWrites)
				r.With(menuConfigure).Post("/admin/categories", h.CreateCategory)
				r.With(menuConfigure).Patch("/admin/categories/{id}", h.PatchCategory)
				r.With(menuConfigure).Get("/admin/categories/{id}/image", h.GetCategoryImage)
				r.With(menuConfigure, mediaWrite).Put("/admin/categories/{id}/image", h.PutCategoryImage)
				r.With(menuConfigure, mediaWrite).Delete("/admin/categories/{id}/image", h.DeleteCategoryImage)
				r.Route("/admin/products", func(r chi.Router) {
					r.With(menuConfigure).Get("/{id}/image", h.GetProductImage)
					r.With(menuConfigure, mediaWrite).Put("/{id}/image", h.PutProductImage)
					r.With(menuConfigure, mediaWrite).Delete("/{id}/image", h.DeleteProductImage)
					r.With(menuConfigure).Put("/{id}/composition", h.PutProductComposition)
					r.With(menuConfigure).Put("/{id}/expected-waste", h.PutProductExpectedWaste)
					r.With(menuConfigure).Post("/{id}/composition/confirm", h.ConfirmProductComposition)
					// Nombres alternativos (spec 063): por permiso, fuera del grupo por rol. `menu.configure`
					// lo tienen los roles que hoy editan un producto; no hay permiso nuevo.
					r.With(menuConfigure).Put("/{id}/alt-names", h.PutProductAltNames)
					r.With(menuConfigure).Get("/{id}/alt-names/similar", h.SimilarProductAltNames)
					r.Group(func(r chi.Router) {
						r.Use(menuConfigure)
						r.Get("/", h.AdminListProducts)
						r.Post("/", h.AdminCreateProduct)                  // alta de producto (gerente y admin)
						r.Post("/{id}/duplicate", h.AdminDuplicateProduct) // clon con todas sus relaciones
						r.Patch("/{id}", h.AdminUpdateProduct)
						// grupos de modificadores asignados a un producto (min/max/obligatorio por producto)
						r.Get("/{id}/composition", h.GetProductComposition)
						r.Get("/{id}/groups", h.AdminProductGroups)
						r.Post("/{id}/groups", h.AdminAttachProductGroup)
						r.Delete("/{id}/groups/{groupId}", h.AdminDetachProductGroup)
					})
				})

				r.Route("/admin/modifier-options", func(r chi.Router) {
					r.With(menuConfigure).Put("/{id}/composition", h.PutOptionComposition)
					r.With(menuConfigure).Post("/{id}/composition/confirm", h.ConfirmOptionComposition)
					r.Group(func(r chi.Router) {
						r.Use(menuConfigure)
						r.Get("/", h.AdminListModifierOptions)
						r.Get("/{id}", h.AdminGetOption)
						r.Patch("/{id}", h.AdminUpdateOption)
						r.Get("/{id}/composition", h.GetOptionComposition)
					})
				})

				// catálogo global de grupos + sus opciones
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Route("/admin/groups", func(r chi.Router) {
					r.Get("/", h.AdminListGroups)
					r.Post("/", h.AdminCreateGroup)
					r.Patch("/{id}", h.AdminUpdateGroup)
					r.Get("/{id}/options", h.AdminGroupOptions)
					r.Post("/{id}/options", h.AdminCreateOption)
					r.Post("/{id}/options/reorder", h.AdminReorderOptions)
					r.Get("/{id}/products", h.AdminGroupProducts)
				})

				// MENÚS DE PLATAFORMA (spec 020): leer lo publicado y decir en qué difiere.
				//
				// Admin y gerente, como el resto de `/admin/*`: esto administra el catálogo, no
				// cobra. El cajero tiene su tablero de pedidos.
				//
				// De estas rutas, solo `menu-uploads` escribe el menú de la plataforma (spec 123), y solo
				// si la tienda está a cargo del POS: lo revisa el servicio. Los DELETE borran filas
				// nuestras. Lo demás lo cierra el transporte de internal/uber, que rechaza antes del
				// socket toda escritura fuera de su lista de rutas exactas.
				r.With(RequirePermission(h.permissions, domain.PermPlatformsConfigure)).Route("/admin/platform-menus", func(r chi.Router) {
					r.Get("/connections", h.ListPlatformConnections)
					// Va limitado con el mismo contador que la lectura de menú: también habla con
					// un tercero, aunque baje mucho menos.
					r.With(rateLimitUser(h.platformMenuReads)).Get("/available-stores", h.ListAvailablePlatformStores)
					r.Post("/connections", h.CreatePlatformConnection)
					// Conectar una tienda de Uber desde el POS (spec 116). Solo quien tiene las
					// credenciales: conectar decide qué pedidos entran al negocio. El regreso es la
					// única ruta que recibe lo que trae una URL de afuera: limitado por IP y por usuario.
					r.Route("/uber/connect", func(r chi.Router) {
						r.Use(RequirePermission(h.permissions, domain.PermPlatformsCredentials))
						r.With(rateLimitUser(h.platformAuthLinks)).Post("/start", h.StartUberConnect)
						r.With(rateLimit(h.uberConnectReturns, cfg.Env == "production"), rateLimitUser(h.uberConnectReturns)).
							Post("/return", h.UberConnectReturn)
						r.With(rateLimitUser(h.uberIntegrationWrites)).Post("/activate", h.ActivateUberStore)
					})
					r.Route("/connections/{id}", func(r chi.Router) {
						r.Delete("/", h.DeletePlatformConnection)
						// La configuración de la integración (spec 116): ver, con configurar plataformas;
						// cambiar y desconectar, con las credenciales.
						r.Get("/integration", h.PlatformIntegration)
						r.With(RequirePermission(h.permissions, domain.PermPlatformsCredentials), rateLimitUser(h.uberIntegrationWrites)).
							Patch("/integration", h.UpdatePlatformIntegration)
						r.With(RequirePermission(h.permissions, domain.PermPlatformsCredentials), rateLimitUser(h.uberIntegrationWrites)).
							Delete("/integration", h.DisconnectPlatformIntegration)
						r.Get("/links/count", h.CountPlatformLinks)
						r.Get("/prices", h.PlatformStorePrices)
						// Limitado por usuario con su PROPIO contador: cada lectura baja 211 KB de
						// un tercero y escribe 222 filas, y el menú de un restaurante cambia en
						// semanas. Una ráfaga solo puede ser un bucle en la pantalla.
						r.With(rateLimitUser(h.platformMenuReads)).Post("/read", h.ReadPlatformMenu)
						r.Get("/reads", h.ListPlatformMenuReads)
						// El menú desde el POS (spec 123).
						r.Put("/menu-manager", h.SetMenuManager)
						r.With(rateLimitUser(h.platformMenuCalls)).Get("/published-menu", h.PublishedMenu)
						r.With(rateLimitUser(h.platformMenuCalls)).Put("/menu-changes", h.SaveMenuChange)
						r.Delete("/menu-changes/{changeId}", h.DiscardMenuChange)
						r.Get("/menu-uploads", h.ListMenuUploads)
						r.Group(func(r chi.Router) {
							r.Use(rateLimitUser(h.platformMenuUploads))
							r.Post("/menu-review", h.ReviewMenu)
							r.Post("/menu-uploads", h.UploadMenu)
							r.Post("/menu-uploads/{uploadId}/check", h.CheckMenuUpload)
						})
						r.Get("/pairing", h.PlatformMenuPairing)
						r.Get("/differences", h.PlatformMenuDifferences)
						r.Put("/links/{externalId}", h.SetPlatformItemLink)
						r.Delete("/links/{externalId}", h.DeletePlatformItemLink)
						// El rediseño (spec 026): la pantalla agrupada, candidatos, lote y decisiones.
						r.Get("/board", h.PlatformPairingBoard)
						r.Get("/candidates", h.PlatformPairingCandidates)
						r.Post("/links/batch", h.ConfirmPlatformLinksBatch)
						r.Put("/exclusions/{externalId}", h.SetPlatformItemExclusion)
						r.Delete("/exclusions/{externalId}", h.DeletePlatformItemExclusion)
						r.Put("/local-exclusions", h.SetLocalItemExclusion)
						r.Delete("/local-exclusions", h.DeleteLocalItemExclusion)
						// La tienda de DiDi se liga con un enlace (spec 105). El enlace lleva su propio
						// contador por usuario (habla con DiDi). El estado no lleva contador: la pantalla
						// lo pide al abrir, y a DiDi no le llega más de una petición de token cada 30 s
						// por tienda porque el cliente guarda el token vigente.
						if h.credentials != nil {
							r.With(rateLimitUser(h.platformAuthLinks)).Post("/authorization-link", h.PlatformAuthorizationLink)
							r.Get("/authorization", h.PlatformAuthorizationState)
						}
					})
					// La llave con la que se verifica la firma de los pedidos que llegan (spec 021).
					// Va por plataforma y no por conexión: es de la aplicación registrada en la
					// plataforma, y todas las tiendas de la empresa la comparten.
					// Las credenciales de la app (0075). Escribirlas es SOLO del administrador: con
					// ellas se aceptan pedidos a nombre del negocio. Y cada escritura habla con la
					// plataforma, así que va limitada con el mismo contador que las lecturas.
					if h.credentials != nil {
						r.Route("/credentials/{platformId}", func(r chi.Router) {
							r.Get("/", h.GetPlatformCredentials)
							r.With(RequirePermission(h.permissions, domain.PermPlatformsCredentials), rateLimitUser(h.platformMenuReads)).Put("/", h.PutPlatformCredentials)
						})
					}
					if h.pedidosPlataforma != nil {
						// Cambiarla y retirar la anterior es SOLO del administrador, igual que las
						// credenciales: con esta llave se decide qué entra a la cocina, y dos PUT
						// seguidos dejaban fuera la llave real. El gerente ve el estado.
						r.Route("/webhook-keys/{platformId}", func(r chi.Router) {
							r.Get("/", h.GetWebhookKeyState)
							r.With(RequirePermission(h.permissions, domain.PermPlatformsCredentials)).Put("/", h.PutWebhookKey)
							r.With(RequirePermission(h.permissions, domain.PermPlatformsCredentials)).Delete("/previous", h.DeletePreviousWebhookKey)
						})
					}
				})

				// Recarga cachés en memoria/Redis sin reiniciar (menú, popular, recomendador).
				r.With(RequirePermission(h.permissions, domain.PermMenuConfigure)).Post("/admin/reload", h.AdminReload)
				// Bitácora general (spec 033): por permiso, no por rol.
				if h.audit != nil {
					r.With(RequirePermission(h.permissions, domain.PermAuditView)).Get("/admin/audit", h.ListAudit)
					r.With(RequirePermission(h.permissions, domain.PermAuditView)).Get("/admin/audit/actors", h.AuditActors)
				}
				if h.attendance != nil {
					configure := RequirePermission(h.permissions, domain.PermAttendanceConfigure)
					r.With(configure).Get("/admin/attendance/settings", h.AttendanceSettings)
					r.With(configure).Put("/admin/attendance/settings", h.SetAttendanceSettings)
					r.With(configure).Put("/admin/attendance/people/{userId}/tracks", h.SetTracksAttendance)
					r.With(configure).Get("/admin/attendance/schedules/{userId}", h.AttendanceSchedules)
					r.With(configure).Post("/admin/attendance/schedules/{userId}", h.SetAttendanceSchedule)
					r.With(RequirePermission(h.permissions, domain.PermAttendanceReport)).Get("/admin/attendance/report", h.AttendanceReport)
					r.Post("/admin/attendance/entries/{id}/corrections", h.CorrectAttendance)
					r.Post("/admin/attendance/entries", h.ManualAttendanceEntry)
				}

				// Roles por empresa (spec 068). Empleados lee la lista para asignar un rol; el resto es
				// de quien administra roles.
				r.With(RequireAnyPermission(h.permissions, domain.PermRolesManage, domain.PermEmployeesManage)).Get("/roles", h.ListRoles)
				r.With(RequirePermission(h.permissions, domain.PermRolesManage)).Group(func(r chi.Router) {
					r.Get("/permissions", h.PermissionCatalog)
					r.Post("/roles", h.CreateRole)
					r.Patch("/roles/{id}", h.UpdateRole)
					r.Post("/roles/{id}/reset", h.ResetRole)
					r.Post("/roles/{id}/deactivate", h.DeactivateRole)
					r.Post("/roles/{id}/reactivate", h.ReactivateRole)
					r.Delete("/roles/{id}", h.DeleteRole)
				})
				// Integraciones (spec 072): crear y revocar los tokens del servidor MCP. El límite por
				// usuario va después del permiso: acota a quien sí puede, que es de quien hay que
				// acotar una ráfaga de altas.
				if h.apiTokens != nil {
					r.With(RequirePermission(h.permissions, domain.PermIntegrationsManage)).Route("/integrations/tokens", func(r chi.Router) {
						r.Get("/", h.ListAPITokens)
						r.With(rateLimitUser(h.tokenWrites)).Post("/", h.CreateAPIToken)
						r.With(rateLimitUser(h.tokenWrites)).Post("/{id}/revoke", h.RevokeAPIToken)
					})
				}
				r.With(RequirePermission(h.permissions, domain.PermEmployeesManage)).Route("/users", func(r chi.Router) {
					r.Get("/", h.ListUsers)
					r.Post("/", h.CreateUser)
					r.Patch("/{id}", h.UpdateUser)               // nombre/rol/alta-baja/email de recuperación
					r.Post("/{id}/password", h.AdminSetPassword) // reset de contraseña por admin
					r.Post("/{id}/pin", h.AdminSetPIN)           // set/reset de PIN por admin
				})
			}) // cierra el grupo WithTenant
		})
	})

	return r
}

// cors resuelve el header Access-Control-Allow-Origin. Con credentials NO se puede
// usar "*" literal (el browser lo rechaza), así que:
//   - uno o varios orígenes exactos separados por coma (https://app…,https://staff…) → se refleja
//     el que coincida COMPLETO con el Origin del request, y nada si ninguno coincide.
//   - "" (vacío) → NO se emiten headers CORS = solo mismo origen (fail-closed).
//   - "*" → SOLO en desarrollo reflejamos el Origin; en prod se ignora (config.Validate
//     ya rechaza "*" en producción, esto es defensa en profundidad).
//
// La lista existe porque el producto tiene dos frentes en dominios distintos contra la MISMA API:
// el POS en `app.…` y la consola de plataforma en `staff.…`. Con un solo origen permitido, el
// navegador bloquea al otro entero y el síntoma es un error de red que no menciona CORS.
//
// La comparación es por igualdad y nunca por prefijo o sufijo:
// "https://app.elgatobobah.com.atacante.com" contiene al origen bueno.
func cors(allowed string, dev bool) func(http.Handler) http.Handler {
	var permitidos []string
	for _, o := range strings.Split(allowed, ",") {
		if o = strings.TrimSpace(o); o != "" {
			permitidos = append(permitidos, o)
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			allow := ""
			switch {
			case allowed == "*":
				if dev && origin != "" {
					allow = origin // conveniencia de desarrollo
				}
			case origin != "":
				for _, p := range permitidos {
					if p == origin {
						allow = p
						break
					}
				}
			}
			if allow != "" {
				w.Header().Set("Access-Control-Allow-Origin", allow)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PATCH,PUT,DELETE,OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization,Content-Type,"+RequestIDHeader+","+DeviceKeyHeader+","+DeviceInfoHeader)
				w.Header().Set("Access-Control-Expose-Headers", RequestIDHeader+",Retry-After")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// baseMiddlewares es la pila que corre en toda petición. Vive aparte para que el test del aviso de
// errores pruebe exactamente la misma cadena con rutas que truenan a propósito.
func baseMiddlewares(r chi.Router, cfg config.Config, n *alerts.Notifier) {
	r.Use(RequestID)                                     // X-Request-Id (del front o generado), trazabilidad
	r.Use(reportServerErrors(n, cfg.AlertEnvironment())) // recupera panics y avisa de cada 500 (spec 070)
	r.Use(maxBody(1 << 20))                              // 1 MiB: acota el cuerpo antes de leerlo (anti-DoS)
	r.Use(RequestLogger)                                 // captura request/response (redactado) en todos los ambientes
	r.Use(cors(cfg.CORSOrigin, cfg.Env != "production"))
	r.Use(withRequestOrigin(cfg.Env == "production"))
}
