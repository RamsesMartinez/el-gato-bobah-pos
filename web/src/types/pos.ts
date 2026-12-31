// Tipos del dominio POS (espejo del backend Go). camelCase. El DINERO viaja como string
// decimal exacto ("70.50") — nunca number en el cable (ver utils/format.ts money()). Los
// tipos internos del ticket (TicketLine/TicketModifier) sí usan number: son solo la
// previsualización local; el servidor recalcula el total autoritativo.

// Moneda ISO-4217. Hoy se opera en una a la vez; el default del local es MXN.
export type Currency = 'MXN' | 'USD';

export interface MenuOption {
  id: number;
  name: string;
  priceDelta: string;
  maxPerLine: number;
  favorite: boolean;
}

export interface MenuGroup {
  id: number;
  title: string;
  min: number;
  max: number;
  options: MenuOption[];
}

// Opción sugerida por el recomendador: pct = % de probabilidad (share del grupo).
export interface RankedOption {
  id: number;
  pct: number;
}

export interface MenuCategory {
  id: number;
  name: string;
  parentId: number | null;
  sortKey: number;
  color: string | null;
  imageUrl: string | null;
}

export interface MenuProduct {
  id: number;
  name: string;
  // Código del producto. La mayoría del catálogo migrado de FUDO no tiene, por eso es nullable.
  sku: string | null;
  description: string | null;
  price: string;
  cost: string;
  margin: string;
  categoryId: number;
  type: 'simple' | 'combo';
  favorite: boolean;
  imageUrl: string | null;
  trackStock: boolean;
  groups: MenuGroup[];
  // Otros nombres con que se busca (spec 063). Opcional: el menú lo omite si no hay, y una tableta con
  // el menú guardado de antes no lo trae.
  altNames?: string[];
}

export interface Menu {
  version: number;
  categories: MenuCategory[];
  products: MenuProduct[];
  // Listas de precios que el operador puede elegir. "Propio" no viene: es reparto del propio
  // negocio, a precio base y sin método de pago propio.
  platforms: MenuPlatform[];
  // Solo las EXCEPCIONES capturadas a mano, indexadas por plataforma y luego por producto/opción.
  // Un id ausente usa base × (1 + margen). El dinero viaja como string decimal exacto.
  platformPrices: Record<number, Record<number, string>>;
  platformModPrices: Record<number, Record<number, string>>;
  // Cuándo copió la plataforma conectada cada precio. Un id presente aquí no se edita en el POS:
  // lo pone la plataforma. Opcionales para que el compilador obligue a la guarda.
  platformSynced?: Record<number, Record<number, string>>;
  platformModSynced?: Record<number, Record<number, string>>;
}

export interface MenuPlatform {
  id: number;
  name: string;
  markupPct: string;
}

export type ServiceType = 'mostrador' | 'para_llevar' | 'domicilio';

export interface PaymentMethod {
  id: number;
  name: string;
  kind: string;
  // Si su dinero cae en el cajón físico y por lo tanto se cuenta con él. Configurable desde Ajustes:
  // el reparto de un pedido de app en efectivo lo hace a veces gente del local —y el dinero
  // regresa— y a veces el repartidor de la plataforma, que se lo lleva.
  affectsCashDrawer: boolean;
  autoDeclare: boolean;
  isActive: boolean;
  // Se cobra en billetes. Es propiedad del método, no configuración: lo que el negocio decide es si
  // ese efectivo llega a su cajón. Solo viaja en la lista de ajustes.
  isCash?: boolean;
  // A qué plataforma pertenece, o null si no es de plataforma. Deja filtrar los métodos de la
  // lista activa sin compararlos por nombre.
  deliveryPlatformId: number | null;
}

// --- Ticket (estado local del cajero) ---

export interface TicketModifier {
  optionId: number;
  groupId: number;
  name: string;
  priceDelta: number;
  qty: number;
}

export interface TicketLine {
  lineId: string; // uuid local; dos bebidas con distintos toppings = 2 líneas
  productId: number;
  name: string;
  unitPrice: number;
  qty: number;
  modifiers: TicketModifier[];
  notes?: string;
}

// --- Órdenes (respuesta del backend) ---

export interface OrderView {
  // Instrucciones del cliente para el pedido completo (la comanda las imprime). Opcional: un
  // servidor anterior no lo manda.
  notes?: string;
  // Spec 100: lo que dijo el portal y quién pagó la promoción. Null = no se registró.
  platformPortalTotal?: string | null;
  discountAbsorbedBy?: DiscountAbsorbedBy | null;
  // Los renglones que ACABAN de entrar, para imprimir la comanda del agregado sin volver a
  // preguntar cuáles eran. Vacío en cualquier otra respuesta.
  agregados?: number[];
  id: number;
  number: number;
  // Referencia del pedido (spec 104); nula en los anteriores, que se nombran por su número.
  reference?: string | null;
  // Nombre con el que se canta el pedido en cocina ("Tigre"). Vacío en los pedidos anteriores a
  // que existiera: a esos no se les inventa uno.
  folioName: string;
  status: string;
  serviceType: string;
  // Con qué lista se armó. Viaja para que un pedido recién creado se baste solo a la hora de
  // cobrarlo: la hoja de cobro ofrece solo los métodos con los que ESE pedido se puede saldar.
  deliveryPlatformId: number | null;
  // El folio guardado, ya recortado por el servidor. Viaja para que la pantalla confirme lo que
  // quedó y no lo que ella cree haber mandado.
  platformOrderRef: string | null;
  // La plataforma que cobró un pedido que entró por su API y el número que el cliente ve en su app
  // («CBDAF»). Vacíos en uno de mostrador o de plataforma capturado a mano. Opcionales para que el
  // compilador obligue a la guarda en lo que se arma en el POS sin pasar por el servidor.
  platformName?: string;
  platformDisplayId?: string;
  // Cuándo espera el cliente un pedido programado; faltan en uno normal.
  scheduledFrom?: string;
  scheduledTo?: string;
  customerName: string | null;
  subtotal: string;
  // Lo que se descontó, siempre presente aunque sea "0.00". El servidor lo manda en toda respuesta
  // de pedido: un campo que a veces falta obliga a cada pantalla a adivinar.
  discount: string;
  deliveryFee: string;
  total: string;
  currency: Currency;
  paid: boolean;
  // Lo ya devuelto de este pedido. Es el otro extremo del tope: se puede devolver lo cobrado MENOS
  // esto, y sin el dato la pantalla ofrecería devolver dos veces lo mismo.
  refund?: string;
  // Lo que falta por cobrar, tal como lo calcula el servidor. La hoja de cobro lo necesita entre
  // pedazo y pedazo de una cuenta dividida: restarlo aquí sería una segunda implementación de la
  // misma cifra, que es lo que ya dejó a la barra del POS diciendo $2,141 y a su lista $1,928.
  outstanding: string;
  openedAt: string;
  lines?: OrderLine[];
  // Los pagos del pedido, vivos y devueltos, en el orden de su número (spec 027). Opcional para que
  // el compilador obligue a la guarda: un `null` tumbaría la hoja de cobro sin error del servidor.
  payments?: PaymentView[];
  // El pedido con el que se juntó éste al pasarle todos sus productos.
  mergedIntoOrderId?: number | null;
  // Si se puede dividir o pasar productos: no es de plataforma y su turno sigue abierto.
  canSplit?: boolean;
}

// PaymentView es un pago del pedido como lo pinta la hoja de cobro. `number` es el de su ticket
// impreso y no cambia: un pago devuelto conserva el suyo y sale tachado.
export interface PaymentView {
  id: number;
  number: number;
  voided: boolean;
  voidedAt?: string;
  voidReason?: string;
  /** El pago rebotó (spec 102): sigue en la historia de la venta, pero ya no es dinero del pedido. */
  bounced?: boolean;
  bouncedAt?: string;
  bounceReason?: string;
  methodId: number;
  methodName: string;
  // 'tarjeta' es la única con terminal. Opcional: una API anterior a la 036 no lo manda.
  methodKind?: string;
  amount: string;
  tip: string;
  reference: string;
  paidAt: string;
  receivedBy: string;
  split: { part: number; of: number } | null;
  // En qué terminal se cobró con tarjeta; null en efectivo, devuelto o anterior a las terminales.
  // Opcional porque una API anterior a la 036 no lo manda.
  terminalId?: number | null;
  terminalName?: string | null;
  // Lo que cubrió: vacío en un pago por monto o por partes.
  lines: PaymentLine[];
}

export interface PaymentLine {
  lineId: number;
  qty: string;
  amount: string;
}

// SelectedPieces: cuántas piezas de un renglón paga, pasa o quita esta persona.
export interface SelectedPieces {
  lineId: number;
  qty: string;
}

// ChargeShape es la forma de un cobro dividido; se excluyen entre sí y con el monto tecleado.
export type ChargeShape =
  | { lines: SelectedPieces[] }
  | { allRemaining: true }
  | { split: { part: number; of: number } };

// Quote es lo que /pay cobraría con esa selección, calculado por el servidor.
export interface Quote {
  amount: string;
  lines: PaymentLine[];
  outstandingAfter: string;
}

// PedidoParaCobrar es lo MÍNIMO que la hoja de cobro necesita para hacer su trabajo.
//
// Existe para que la hoja sirva igual a un pedido que viene de la lista del tablero y a uno que
// acaba de crear el POS: los dos tipos lo satisfacen sin conversión. Pedirle un `BoardOrder`
// completo obligaba a inventarle campos al recién creado, y un dato inventado en un tipo es el que
// después alguien lee como verdadero.
export interface PedidoParaCobrar {
  id: number;
  number: number;
  // Referencia del pedido (spec 104); nula en los anteriores, que se nombran por su número.
  reference?: string | null;
  folioName: string;
  total: string;
  outstanding: string;
  currency: Currency;
  deliveryPlatformId: number | null;
}

// CobroHecho es lo que responde cobrar: qué quedó del pedido, no un "ok".
export interface CobroHecho {
  outstanding: string;
  paid: boolean;
  // yaEstaba: este cobro ya se había registrado y esta llamada no movió dinero. Es el reintento de
  // una llamada cuya respuesta se perdió. La pantalla lo necesita para no cantar un cobro que no
  // ocurrió y para no volver a contar su propina.
  yaEstaba: boolean;
  // El pago, su número y lo que se cobró. Con productos o por partes el monto lo calcula el
  // servidor, y la hoja refresca el botón y «Falta» con esta cifra. Opcionales: el front se
  // despliega antes que el backend.
  paymentId?: number;
  number?: number;
  amount?: string;
}

// OrderLine es un renglón tal como lo manda el servidor.
//
// Los campos de entrega van en un tipo aparte de los que imprime el ticket porque el ticket de
// ejemplo de Ajustes no tiene un pedido real detrás: exigirle un id y un `delivered` obligaría a
// inventarlos, y un dato inventado en un tipo es el que después alguien lee como verdadero.
export interface OrderLine extends ReceiptLine {
  id: number;
  // Cuánto de este renglón ya se le dio al cliente. Es cantidad y no un booleano porque la comida
  // sale por tandas: de cinco alitas salen tres y dos siguen en la freidora.
  delivered: string;
  cancelled: boolean;
}

// ReceiptLine es lo único que necesita saber quien imprime.
export interface ReceiptLine {
  // El id del renglón: es con lo que la comanda del agregado sabe cuáles imprimir. Opcional porque
  // el ticket del cliente no lo necesita y los pedidos que ya existían no lo traen.
  id?: number;
  productName: string;
  quantity: string;
  unitPrice: string;
  lineTotal: string;
  notes?: string;
  // Lo que cocina no debe servir, ya escrito para ella («Sin: lácteos · «soy alérgico»»). Opcional:
  // un servidor anterior no lo manda.
  allergy?: string;
  // group: el grupo de la opción; distingue la incluida de la extra con el mismo nombre (spec 100).
  modifiers?: Array<{ name: string; quantity: number; priceDelta: string; group?: string }>;
  // Un renglón cancelado viaja en el pedido para que la pantalla lo tache; al papel no va
  // (printableLines). Opcional: lo que se arma en el POS antes de mandarse nunca está cancelado.
  cancelled?: boolean;
}

// ReceiptOrder es un pedido visto por la impresora: sin los datos de entrega, que el papel no lleva,
// sin el saldo pendiente —asunto de la caja, no del cliente que se lleva el ticket—, sin la lista
// de precios, que decide qué se cobra pero no se imprime, y SIN el folio largo de la plataforma.
//
// Ese folio es dato de conciliación. Lo que sí va es el número corto que el cliente y el repartidor
// ven en la app (`platformDisplayId`, «CBDAF»): con él se junta la bolsa con su pedido.
export type ReceiptOrder =
  Omit<OrderView, 'lines' | 'outstanding' | 'deliveryPlatformId' | 'platformOrderRef'> & { lines?: ReceiptLine[] };

export interface PlatformTracking {
  deliveryState?: string;
  courierName?: string;
  courierVehicle?: string;
  pickupEta?: string;
  // La plataforma lo tiene cancelado o rechazado y aquí sigue aceptado.
  platformCancelled?: boolean;
}

export interface BoardOrder {
  // Si a este pedido todavía se le puede AGREGAR. Viene del servidor y no se deduce del estado
  // aquí: la regla quedaría implementada en dos lados y se separarían al primer cambio.
  enPreparacion: boolean;
  // Renglones vivos, para que el renglón diga de un vistazo qué tan grande es el pedido.
  renglones: number;
  id: number;
  number: number;
  // Referencia del pedido (spec 104); nula en los anteriores, que se nombran por su número.
  reference?: string | null;
  folioName: string;
  status: string;
  serviceType: string;
  // Con qué lista se cobró. Deja ofrecer solo los métodos con los que ese pedido se puede cobrar.
  deliveryPlatformId: number | null;
  customerName: string | null;
  // La plataforma y el número que el cliente ve en su app («35A34»); vacíos en un pedido de
  // mostrador. Opcionales: el front se despliega antes que el backend.
  platformName?: string;
  platformDisplayId?: string;
  // Cuándo espera el cliente un pedido programado; faltan en uno normal.
  scheduledFrom?: string;
  scheduledTo?: string;
  // Lo último que se supo de la entrega de la plataforma (spec 109). Falta en un pedido que no vino
  // por la API o del que no se sabe nada; opcional para que el compilador obligue a la guarda.
  platformTracking?: PlatformTracking;
  // Cancelarlo exige decirle a la plataforma el motivo: la hoja de cancelar ofrece los suyos.
  platformCancel?: boolean;
  // Instrucciones del cliente para el pedido completo.
  notes?: string;
  total: string;
  currency: Currency;
  paid: boolean;
  // Lo ya devuelto. El otro extremo del tope de una devolución: se devuelve lo cobrado MENOS esto.
  refund?: string;
  // Lo que falta por cobrar. Viaja aparte de `paid` porque un pedido puede estar ABONADO, y
  // derivar el pendiente del total cobraría de más.
  outstanding: string;
  openedAt: string;
  // Los renglones vivos con lo que falta de cada uno. Vienen en la misma respuesta del tablero:
  // se pintan desplegados, y pedirlos por tarjeta serían N peticiones cada diez segundos.
  // Vacío en las entregadas, que ya no tienen nada pendiente.
  // OPCIONAL a propósito, aunque el servidor garantice el arreglo y tenga su test.
  //
  // El 2026-09-13 llegó `null` —un slice nil de Go se serializa así— y el tablero, que hace
  // `.filter` al pintar cada tarjeta, se cayó entero con el servidor respondiendo 200. El tipo decía
  // `BoardLine[]`, así que ni TypeScript ni el linter podían avisar.
  //
  // Marcarlo opcional convierte al COMPILADOR en el guardia: cualquier acceso sin pasar por
  // `renglonesDe()` deja de compilar. Un test estático se puede olvidar de un archivo nuevo; esto no.
  lines?: BoardLine[];
}

// Un renglón visto desde el tablero. Sin precio: entregar no mueve dinero, y en 600 px de alto una
// columna que no se usa le quita renglones a la que sí.
export interface BoardLine {
  id: number;
  name: string;
  qty: string;
  delivered: string;
  notes?: string;
  // "Alitas" y "Alitas BBQ sin cebolla" son platillos distintos en una cocina.
  modifiers?: string[];
  // Si ya salió a cocina. Decide qué pasa con el insumo al cancelar el renglón: si ya salió, la
  // comida se hizo y el ingrediente no vuelve al almacén.
  enviadoACocina?: boolean;
  // Piezas que cubren pagos vivos. Con alguna, la tarjeta deshabilita el bote con «Pagado».
  paidQty?: string;
  // Alergia del renglón (con la de sus opciones), lista para mostrarse a cocina.
  allergy?: string;
}

// --- Cuentas en captura y cuentas vivas (spec 030, contracts/api.md) ---
//
// La cuenta que se está capturando vive en el SERVIDOR desde el primer producto. Los precios los
// calcula él en cada lectura con la lista de la cuenta: aquí no se guarda ni se suma ningún precio.

export type DraftStatus = 'capturando' | 'enviada' | 'descartada';

export interface DraftModifierInput {
  optionId: number;
  qty: number;
  // Porción de un modificador de combo; vacío en los de siempre.
  portion?: string;
}

export interface DraftModifierView {
  optionId: number;
  name: string;
  qty: number;
  priceDelta: string;
  portion?: string;
}

export interface DraftLineView {
  id: string;
  version: number;
  productId: number;
  productName: string;
  qty: string;
  unitPrice: string;
  // Opcional para que el compilador obligue a la guarda: un `null` del servidor tumbaría el ticket.
  modifiers?: DraftModifierView[];
  notes: string;
  lineTotal: string;
  // false = ya no está en el menú: no suma al total y bloquea el envío.
  available: boolean;
}

export type DraftDiscount = { amount: string } | { percent: string };

export interface DraftHeader {
  serviceType?: ServiceType;
  customerName?: string | null;
  platformId?: number | null;
  platformOrderRef?: string | null;
  deliveryFee?: string;
  discount?: DraftDiscount | null;
  // Spec 100: el total que dice el portal y quién paga la promoción (store o platform).
  platformPortalTotal?: string | null;
  discountAbsorbedBy?: DiscountAbsorbedBy | null;
}

// Quién paga una promoción de plataforma (spec 100).
export type DiscountAbsorbedBy = 'store' | 'platform';

export interface DraftView {
  id: string;
  // null = cuenta nueva; número = lo «Nuevo» de ese pedido.
  orderId: number | null;
  folioName: string | null;
  status: DraftStatus;
  headerVersion: number;
  // La de la cuenta entera: avanza con cualquier cambio. Descartar la exige.
  version: number;
  updatedAt: string;
  createdAt: string;
  openedBy: string;
  serviceType: ServiceType;
  customerName: string | null;
  platformId: number | null;
  platformOrderRef: string | null;
  deliveryFee: string;
  discount: DraftDiscount | null;
  // Spec 100: opcionales para que el compilador obligue a la guarda con una API anterior.
  platformPortalTotal?: string | null;
  discountAbsorbedBy?: DiscountAbsorbedBy | null;
  // total − portal; positivo = la cuenta da de más. Null sin total del portal.
  portalDifference?: string | null;
  lines?: DraftLineView[];
  subtotal: string;
  discountTotal: string;
  total: string;
  unavailable?: string[];
}

export interface DraftLineInput {
  opId: string;
  productId: number;
  qty: string;
  modifiers: DraftModifierInput[];
  notes: string;
}

// El «+» de un renglón: un agregado más (se suma entre tabletas), no un cambio de cantidad.
export interface DraftIntoLineInput {
  opId: string;
  intoLineId: string;
  qty: string;
}

export interface CreateDraftBody {
  id: string;
  orderId: number | null;
  folioName?: string | null;
  header?: DraftHeader;
  lines: DraftLineInput[];
}

export interface ChangeDraftLineBody {
  expectedVersion: number;
  qty?: string;
  modifiers?: DraftModifierInput[];
  notes?: string;
}

export type PatchDraftBody = DraftHeader & { expectedHeaderVersion: number };

export interface SendResult {
  order: OrderView;
  // Renglones para la comanda: todos si nació el pedido, solo lo nuevo si se agregó, vacío en el
  // reintento (para no reimprimir).
  printLineIds?: number[];
  created: boolean;
}

export interface ImportAccount {
  id: string;
  folioName: string;
  header: DraftHeader;
  lines: DraftLineInput[];
}

export interface ImportResult {
  id: string;
  outcome: 'created' | 'exists' | 'already_sent' | 'skipped_empty';
  draftId: string | null;
  orderId: number | null;
}

// El estado y el grupo los decide el servidor (domain.AccountState / AccountGroup): aquí no se
// recalcula ninguna regla.
export type AccountState = 'capturing' | 'in_kitchen' | 'paid_in_kitchen' | 'partly_paid' | 'delivered_owes' | 'closed_with_new';
export type AccountGroup = 'capturing' | 'in_kitchen' | 'delivered_owes' | 'previous_days';

export interface AccountItem {
  key: string;
  kind: 'draft' | 'order';
  draftId?: string | null;
  // La versión de la cuenta en captura (kind=draft), para descartarla desde la fila.
  draftVersion?: number | null;
  orderId?: number | null;
  number: number | null;
  // Referencia del pedido (spec 104); nula en los anteriores, que se nombran por su número.
  reference?: string | null;
  folioName: string | null;
  state: AccountState;
  group: AccountGroup;
  kitchenReady: boolean;
  platformId: number | null;
  serviceType: ServiceType;
  customerName: string | null;
  openedAt: string;
  updatedAt: string;
  businessDate: string | null;
  total: string;
  paid: string;
  outstanding: string;
  lineCount: number;
  pendingDraftId: string | null;
  pendingCount: number;
  closedWithPending: boolean;
}

export interface LiveAccounts {
  items?: AccountItem[];
  outstanding: string;
  serverTime: string;
}
