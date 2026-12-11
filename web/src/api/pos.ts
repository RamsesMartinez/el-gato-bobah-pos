import type { CardTerminal } from './backoffice';
import { api } from './client';

/** Cómo terminó un pedido de plataforma que no se entregó. */
export type NotDeliveredOutcome = 'expired' | 'rejected' | 'cancelled' | 'cancelled_after_accept';

export interface PlatformOrderNotDelivered {
  incomingId: number;
  orderId?: number;
  platform: string;
  /** El número que ve el cliente en la aplicación de la plataforma. */
  displayId: string;
  customerName?: string;
  total: string;
  outcome: NotDeliveredOutcome;
  reason?: string;
  closedAt: string;
}
import type {
  BoardOrder,
  CobroHecho,
  Menu,
  OrderView,
  PaymentMethod,
  RankedOption,
  ChargeShape,
  Quote,
  SelectedPieces,
  ChangeDraftLineBody,
  CreateDraftBody,
  DraftIntoLineInput,
  DraftLineInput,
  DraftView,
  ImportAccount,
  ImportResult,
  LiveAccounts,
  PatchDraftBody,
  SendResult,
} from '../types/pos';

import type { SessionUser } from '../stores/session';

let ultimoMenu: { etag: string; menu: Menu } | null = null;

// forgetMenu suelta el menú guardado para que la siguiente petición lo traiga completo.
export function forgetMenu(): void {
  ultimoMenu = null;
}

export const posApi = {
  // Login multi-empresa: un solo identificador usuario@empresa. El backend separa el @ y
  // resuelve la empresa por su slug.
  login: (identifier: string, password: string) =>
    api.post<{ accessToken: string; user: SessionUser }>('/auth/login', { username: identifier, password }),
  // userId va en null cuando el negocio usa solo-PIN: ahí el servidor deduce quién es. Con el
  // ajuste apagado, un userId ausente se RECHAZA — no se cae al modo permisivo en silencio.
  pinSwitch: (userId: number | null, pin: string) =>
    api.post<{ accessToken: string; user: SessionUser }>('/auth/pin-switch',
      userId === null ? { pin } : { userId, pin }),
  // Quiénes pueden desbloquear esta estación. Solo id y nombre: se pinta en un mostrador a la
  // vista del público.
  unlockOptions: () =>
    api.get<{ pinOnly: boolean; users: Array<{ id: number; name: string }> }>('/auth/unlock-options'),
  // Revoca el refresh token y borra la cookie en el server. Sin esto, "Salir" solo limpia
  // memoria y la sesión revive tras un reload (el arranque canjea la cookie que sobrevive).
  logout: () => api.post<void>('/auth/logout'),

  // Recuperación de contraseña. forgot: un solo identificador usuario@empresa; siempre 204
  // (anti-enumeración). reset: token del email.
  forgotPassword: (identifier: string) =>
    api.post<void>('/auth/forgot', { username: identifier }),
  resetPassword: (token: string, password: string) =>
    api.post<void>('/auth/reset', { token, password }),

  // Cuenta propia (cualquier empleado).
  changeOwnPassword: (currentPassword: string, newPassword: string) =>
    api.post<void>('/me/password', { currentPassword, newPassword }),
  setOwnPin: (pin: string) => api.post<void>('/me/pin', { pin }),

  // Precios por plataforma: solo las EXCEPCIONES. Quitar una devuelve el producto al calculado.
  // El servidor valida que el producto y la plataforma sean de la empresa antes de escribir, así
  // que aquí van ids pelones.
  setPlatformPrice: (productId: number, platformId: number, price: number) =>
    api.put<{ productId: number; platformId: number; price: string }>(
      '/platform-prices/product', { productId, platformId, price }),
  removePlatformPrice: (productId: number, platformId: number) =>
    api.del<void>(`/platform-prices/product?productId=${productId}&platformId=${platformId}`),

  // Lo mismo para el cargo de un extra. El delta SÍ admite 0 —"sin cebolla" es un extra normal sin
  // costo—, a diferencia del precio de un producto.
  setPlatformOptionPrice: (optionId: number, platformId: number, priceDelta: number) =>
    api.put<{ optionId: number; platformId: number; priceDelta: string }>(
      '/platform-prices/modifier-option', { optionId, platformId, priceDelta }),
  removePlatformOptionPrice: (optionId: number, platformId: number) =>
    api.del<void>(`/platform-prices/modifier-option?optionId=${optionId}&platformId=${platformId}`),

  // Empresa (tenant). GET cualquiera; PATCH solo admin/gerente (backend aplica el 403).
  company: () => api.get<Company>('/company'),
  updateCompany: (name: string, slug: string) => api.patch<Company>('/company', { name, slug }),

  // --- La cuenta en captura (spec 030). Vive en el servidor desde el primer producto. ---
  //
  // Agregar es idempotente por `opId` (uno por toque, el mismo en cada reintento) y se SUMA entre
  // tabletas; cambiar y quitar llevan la versión que la pantalla vio, y si otra tableta ya cambió
  // ese renglón el servidor lo rechaza sin aplicar nada.
  createDraft: (body: CreateDraftBody) => api.post<DraftView>('/pos/drafts', body),
  getDraft: (id: string) => api.get<DraftView>(`/pos/drafts/${id}`),
  addDraftLine: (id: string, body: DraftLineInput | DraftIntoLineInput) =>
    api.post<DraftView>(`/pos/drafts/${id}/lines`, body),
  changeDraftLine: (id: string, lineId: string, body: ChangeDraftLineBody) =>
    api.patch<DraftView>(`/pos/drafts/${id}/lines/${lineId}`, body),
  removeDraftLine: (id: string, lineId: string, expectedVersion: number) =>
    api.del<DraftView>(`/pos/drafts/${id}/lines/${lineId}?expectedVersion=${expectedVersion}`),
  patchDraft: (id: string, body: PatchDraftBody) => api.patch<DraftView>(`/pos/drafts/${id}`, body),
  // Lleva la versión de la cuenta que la pantalla vio: si otra tableta la cambió, el servidor no
  // descarta nada (DRAFT_CHANGED).
  discardDraft: (id: string, expectedVersion: number) =>
    api.post<void>(`/pos/drafts/${id}/discard`, { expectedVersion }),
  // Manda a cocina. Idempotente por la cuenta: el reintento devuelve el mismo pedido y no reimprime.
  sendDraft: (id: string) => api.post<SendResult>(`/pos/drafts/${id}/send`, {}),
  importDrafts: (accounts: ImportAccount[]) =>
    api.post<{ results?: ImportResult[] }>('/pos/drafts/import', { accounts }),
  // Todas las cuentas vivas de la empresa. La fila la pide cada 30 s SIN `olderDebts` (el servidor
  // mira 90 días); la hoja «+N» y el cierre lo piden con él, una vez por acción.
  liveAccounts: (olderDebts = false) =>
    api.get<LiveAccounts>(olderDebts ? '/pos/accounts?olderDebts=true' : '/pos/accounts'),

  // Condicional: la tableta lo revisa cada minuto y al volver al frente, y si no cambió el servidor
  // responde 304 sin el catálogo. El último menú vive aquí y no en la caché de React Query porque es
  // el que corresponde al ETag que se mandó.
  menu: async (): Promise<Menu> => {
    const r = await api.getConditional<Menu>('/pos/menu', ultimoMenu?.etag ?? null);
    if (r.notModified && ultimoMenu) return ultimoMenu.menu;
    if (r.notModified) {
      // Un 304 sin menú guardado no debería pasar (no se mandó ETag); se pide completo.
      forgetMenu();
      return posApi.menu();
    }
    ultimoMenu = r.etag ? { etag: r.etag, menu: r.data } : null;
    return r.data;
  },
  // IDs de producto más vendidos (read model aparte, refresca cada pocos minutos).
  popular: () => api.get<{ items: number[] }>('/pos/popular'),
  // Lo que sale «Agotado» ahora (spec 092). Va aparte del menú: la existencia cambia con cada venta.
  soldOut: () => api.get<{ productIds?: number[] }>('/pos/menu/sold-out'),
  // producto → grupo → [optionId rankeadas] por probabilidad contextual. Claves string (JSON).
  modifierDefaults: () => api.get<ModifierDefaults>('/pos/modifier-defaults'),
  // Los nombres con los que se cantan los pedidos. Es la única copia de la lista y es
  // estática dentro de un despliegue, así que se pide una vez por carga, no por cuenta.
  folioNames: () => api.get<{ items: string[] }>('/pos/folio-names'),
  paymentMethods: () => api.get<{ items: PaymentMethod[] }>('/payment-methods'),
  // La lista de AJUSTES trae también los apagados. Con la filtrada, apagar un método lo borraba de
  // la pantalla que tiene su propio interruptor y no quedaba forma de volver a encenderlo.
  allPaymentMethods: () => api.get<{ items: PaymentMethod[] }>('/payment-methods/all'),

  activeOrders: () => api.get<{ items: BoardOrder[] }>('/orders'),
  order: (id: number) => api.get<OrderView>(`/orders/${id}`),
  // Escribir o corregir el folio de la plataforma de un pedido que ya existe, incluido uno cobrado
  // o de un arqueo cerrado. No hay borrado: corregir un dedazo es sobrescribir, y el folio es el
  // único dato de esta feature que no se puede recuperar después.
  setPlatformRef: (id: number, platformOrderRef: string) =>
    api.patch<{ id: number; platformOrderRef: string }>(`/orders/${id}/platform-ref`, { platformOrderRef }),
  // Corregir el descuento de un pedido que YA existe. El cuerpo describe el descuento COMPLETO:
  // `{}` lo quita. El servidor rechaza el cambio si el pedido ya quedó cobrado —movería el total
  // contra pagos registrados— y devuelve el pedido entero, que es con lo que hay que repintar:
  // recalcular aquí sería una segunda implementación de la misma cifra.
  setOrderDiscount: (id: number, body: { discountAmount?: number; discountPercent?: number }) =>
    api.put<OrderView>(`/orders/${id}/discount`, body),
  setOrderStatus: (id: number, status: string) =>
    api.post<void>(`/orders/${id}/status`, { status }),
  // `devolver` confirma que el dinero se le regresa al cliente. Sin él, un pedido con cobros NO se
  // cancela: cancelarlo a secas lo sacaba de los reportes y dejaba el arqueo esperando ese dinero
  // en el cajón.
  // `platformReason` y su detalle solo viajan en un pedido de plataforma: la plataforma exige el suyo.
  cancelOrder: (id: number, reason: string, devolver = false, cardFolio?: string,
    platformReason?: string, platformReasonDetails?: string) =>
    api.post<void>(`/orders/${id}/cancel`, { reason, devolver, cardFolio, platformReason, platformReasonDetails }),
  // «Cancelar lo que falta» (2026-10-09): lo pagado se queda como venta y el resto se da por perdido.
  writeOffOrder: (id: number, reason: string) => api.post<void>(`/orders/${id}/write-off`, { reason }),
  // Cancelar UN renglón. Responde si repuso el inventario: el que ya salió a cocina baja el total
  // pero no devuelve el insumo, y la pantalla tiene que poder decirlo.
  // `qty` quita solo esas piezas pendientes (1 de 2); sin él, todas las pendientes.
  cancelOrderLine: (id: number, lineId: number, reason: string, qty?: number) =>
    api.post<{ repusoInventario: boolean }>(`/orders/${id}/lines/${lineId}/cancel`,
      qty === undefined ? { reason } : { reason, qty: String(qty) }),
  // Quitar todo lo que falta por entregar, en una sola petición, y dejar lo entregado. Sin productos
  // vivos va SIN cuerpo: el servidor cierra el pedido con el motivo fijo «Sin productos».
  cancelPendingLines: (id: number, reason?: string) =>
    api.post<{ removed: number; restocked: number }>(`/orders/${id}/lines/cancel-pending`,
      reason === undefined ? undefined : { reason }),
  // Entregadas del día + reembolso (solo admin/gerente; el backend aplica el 403).
  deliveredOrders: () => api.get<{ items: BoardOrder[] }>('/orders/delivered'),
  // Lo que entró de una plataforma y no se entregó (vencido, rechazado, cancelado), con la misma
  // ventana y el mismo permiso que los entregados.
  platformOrdersNotDelivered: () =>
    api.get<{ items?: PlatformOrderNotDelivered[] }>('/orders/platform-not-delivered').then((r) => r.items ?? []),
  // `amount` vacío = todo lo que queda por devolver, que es el caso de todos los días. Con monto,
  // devuelve una parte: un platillo de tres.
  refundOrder: (id: number, reason: string, amount?: number, lineId?: number, cardFolio?: string) =>
    api.post<void>(`/orders/${id}/refund`, { reason, amount, lineId, cardFolio }),
  // En qué terminal se devuelve y si se pedirá folio (spec 032, punto 10).
  refundInfo: (id: number) => api.get<{ cardTerminals: string[]; needsFolio: boolean }>(`/orders/${id}/refund-info`),
  // Entregar. Son dos caminos porque son dos gestos distintos: "ya se llevó todo" es un tap sobre
  // la tarjeta, y "salieron 3 de 5 alitas" es sobre un renglón.
  deliverOrder: (id: number) => api.post<void>(`/orders/${id}/deliver`, {}),
  deliverLine: (id: number, lineId: number, qty: number) =>
    api.post<void>(`/orders/${id}/lines/${lineId}/deliver`, { qty }),
  // Cobrar un pedido que se mandó a cocina sin cobrar. Cobra UN pedazo: dividir la cuenta son N
  // llamadas, una por comensal, cada una con su llave.
  //
  // `clientUuid` identifica ESTE cobro y se genera una sola vez, no por intento: es lo que vuelve
  // inocuo reintentar cuando la respuesta se perdió. El servidor la sella contra el método y el
  // monto, así que un renglón que se edita antes de reintentar se rechaza en vez de darse por hecho.
  //
  // Devuelve lo que queda del pedido. Restarlo en la pantalla sería una segunda implementación de
  // la misma cifra.
  chargeOrder: (id: number, body: { methodId: number; amount: number; tip?: number; clientUuid?: string; terminalId?: number }) =>
    api.post<CobroHecho>(`/orders/${id}/pay`, body),
  // Cobrar con productos, «todo lo que falta» o una parte (spec 027): el monto lo calcula el
  // servidor y viene en la respuesta. Las formas se excluyen entre sí y con `amount`.
  chargeOrderShape: (id: number, body: { methodId: number; tip?: number; clientUuid: string; terminalId?: number } & ChargeShape) =>
    api.post<CobroHecho>(`/orders/${id}/pay`, body),
  // Terminales de tarjeta (spec 032, punto 8). Ya no hay terminal del usuario (spec 036).
  cardTerminals: () => api.get<{ items: CardTerminal[] }>('/card-terminals'),
  // Cuánto cobraría /pay por una selección, sin cobrarla. La hoja no calcula el monto: si lo hiciera
  // habría dos reglas de dinero, y tarde o temprano dirían cosas distintas.
  quoteOrder: (id: number, shape: ChargeShape) => api.post<Quote>(`/orders/${id}/quote`, shape),
  // Devolver un pago de un turno abierto (permiso payments.void). Sus productos vuelven a quedar
  // por cobrar.
  voidPayment: (id: number, paymentId: number, reason: string) =>
    api.post<{ outstanding: string; paid: boolean }>(`/orders/${id}/payments/${paymentId}/void`, { reason }),
  // Corregir en qué terminal se cobró un pago con tarjeta (permiso payments.change_terminal).
  // `fromTerminalId` es la que vio la pantalla: si otro cambio llegó antes, el servidor responde 409.
  changePaymentTerminal: (id: number, paymentId: number, body: { fromTerminalId: number | null; terminalId: number; reason: string }) =>
    api.post<OrderView>(`/orders/${id}/payments/${paymentId}/terminal`, body),
  // Pasar productos a otro pedido abierto, o a uno nuevo con `toOrderId` null.
  moveLines: (id: number, body: { clientUuid: string; toOrderId: number | null; lines: SelectedPieces[] }) =>
    api.post<{ from: OrderView; to: OrderView }>(`/orders/${id}/lines/move`, body),

  // Ajustes de negocio. GET lo puede leer cualquier autenticado (el cobro lo necesita); el
  // PUT lo restringe el backend a admin/gerente.
  // ¿hay caja abierta? Para el aviso del POS (disponible a cualquier rol).
  // `deOtroDia` lo decide el SERVIDOR, que es donde vive la zona del negocio. Los tres campos
  // nuevos son opcionales a propósito: el front se despliega antes que el backend, y durante esos
  // minutos la pantalla tiene que quedarse sin aviso, no rota.
  cashStatus: () =>
    api.get<{
      open: boolean;
      openedAt?: string;
      businessDate?: string;
      deOtroDia?: boolean;
      // El negocio cobra sin abrir caja (spec 110): no hay franja ni aviso, se cobra directo.
      chargeWithoutRegister?: boolean;
    }>('/cash-status'),

  businessSettings: () => api.get<BusinessSettings>('/business-settings'),
  // Binario del logo. Lanza ApiError 404 cuando el negocio no subió ninguno: quien llama cae al
  // logo por default.
  ticketLogo: () => api.getRaw('/business-settings/ticket-logo'),
  // Configuración del ticket. Campos ausentes = no se tocan, así que esta pantalla no pisa el
  // costo de envío que edita la de Negocio.
  updateTicketSettings: (body: TicketSettingsInput) => api.put<BusinessSettings>('/business-settings', body),
  uploadTicketLogo: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return api.putForm<BusinessSettings>('/business-settings/ticket-logo', fd);
  },
  deleteTicketLogo: () => api.del<BusinessSettings>('/business-settings/ticket-logo'),
  updateBusinessSettings: (deliveryFee: number) =>
    api.put<BusinessSettings>('/business-settings', { deliveryFee }),
  // La zona decide de qué DÍA es una venta, un corte o un gasto. Va sola en su llamada porque
  // los campos ausentes no se tocan: guardarla no debe pisar el costo de envío ni el ticket.
  updateTimezone: (timezone: string) =>
    api.put<BusinessSettings>('/business-settings', { timezone }),
  // Hasta cuándo se ven los pedidos entregados. Es un ajuste de PANTALLA: no cambia de qué día es
  // una venta ni en qué arqueo cae su dinero.
  updateCorteDeVista: (corteDeVista: string) =>
    api.put<BusinessSettings>('/business-settings', { corteDeVista }),
  updateFolioScheme: (folioScheme: string) =>
    api.put<BusinessSettings>('/business-settings', { folioScheme }),
  // Arqueo ciego: quien cuenta el cajón no ve lo esperado. Va sola, como las demás: los campos
  // ausentes no se tocan, y guardar este no puede pisar la zona ni el costo de envío.
  updateArqueoCiego: (blindCashCount: boolean) =>
    api.put<BusinessSettings>('/business-settings', { blindCashCount }),
  // «Cobrar sin abrir caja» (spec 110). Encender con una caja abierta responde 409 CASH_SESSION_OPEN.
  setChargeWithoutRegister: (enabled: boolean) =>
    api.put<{ chargeWithoutRegister: boolean }>('/settings/charge-without-register', { enabled }),
};

// El dinero viaja como string decimal exacto (ver types/pos.ts).
export interface BusinessSettings {
  deliveryFee: string;
  // Spec 038: cómo se costea un insumo al comprarlo y cómo se le dice a lo del almacén.
  costingMethod?: 'last' | 'weighted';
  // A partir de cuánto una merma espera aprobación; nulo, ninguna (spec 039).
  wasteApprovalThreshold?: string | null;
  // La merma general (spec 096): texto decimal, null = sin merma general.
  expectedWastePct?: string | null;
  // La merma esperada también descuenta del almacén (spec 096, subida 2); falta en una API anterior.
  expectedWasteDeducts?: boolean;
  stockItemLabel?: string;
  // Identidad que va en el encabezado del ticket. Los opcionales llegan como string vacío y no
  // como null: el ticket omite el renglón cuando está vacío.
  businessName: string;
  address: string;
  phone: string;
  headerNote: string;
  footerNote: string;
  // Si el POS imprime el ticket solo al cerrar una venta. Lo lee cualquier autenticado porque
  // quien tiene que obedecerlo es la caja, no el panel.
  autoPrintOnClose: boolean;
  // Nombre IANA de la zona del local. La base guarda instantes en UTC; esta zona es la que decide
  // de qué DÍA es cada venta, corte y gasto. El servidor rechaza un nombre que no exista.
  timezone: string;
  corteDeVista: string;
  // Con qué se nombran los pedidos: 'razas' (default) o 'animales'.
  folioScheme: string;
  // Si el ticket lista los adicionales que no cuestan. Encendido por default: cocina los usa para
  // preparar y el cliente para reclamar; apagarlo solo acorta el papel.
  printFreeModifiers: boolean;
  // Si al mandar el pedido sale una comanda SIN precios para cocina. Apagado por default: donde la
  // cocina está pegada al mostrador sería papel que duplica lo que el cocinero ya ve.
  printKitchenTicket: boolean;
  // Si quien cuenta el cajón ve lo que el sistema espera. Encendido, la diferencia aparece al
  // confirmar el cierre.
  blindCashCount: boolean;
  // Spec 110: opcional, el front sube antes que la API.
  chargeWithoutRegister?: boolean;
  // Identificación: cómo se identifica quien opera la estación y cada cuánto deja de estarlo.
  pinOnlyUnlock: boolean;
  lockAfterSeconds: number;
  sessionHours: number;
  // El binario NO viene aquí: se pide por su propio endpoint. hasLogo evita pedirlo cuando no hay,
  // y logoUpdatedAt sirve de versión para invalidar la copia en caché.
  hasLogo: boolean;
  logoUpdatedAt: string | null;
}

export interface Company {
  id: number;
  slug: string;
  name: string;
  isActive: boolean;
}

export type ModifierDefaults = Record<string, Record<string, RankedOption[]>>;


// Lo editable de la configuración del ticket. Todo opcional: se manda solo lo que cambió.
export interface TicketSettingsInput {
  businessName?: string;
  address?: string;
  phone?: string;
  headerNote?: string;
  footerNote?: string;
  autoPrintOnClose?: boolean;
  printFreeModifiers?: boolean;
  printKitchenTicket?: boolean;
  pinOnlyUnlock?: boolean;
  lockAfterSeconds?: number;
  sessionHours?: number;
}
