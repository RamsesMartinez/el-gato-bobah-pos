import { api } from './client';

// Menús de plataforma (spec 020): leer lo publicado arriba y ver en qué difiere del catálogo.
//
// LA DIRECCIÓN DE LA VERDAD, y de aquí sale cómo se redacta la pantalla: **manda lo publicado en la
// plataforma**. El precio por plataforma del POS no es el precio al que se vende — es una copia que
// alguien captura DESPUÉS, a mano, para que el ticket cuadre con lo que la app ya cobró. Por eso
// una diferencia de precio significa casi siempre «el POS está desactualizado», no «la plataforma
// está mal», y la pantalla lo dice en ese orden.

/** Los tres estados de una lectura. Significan cosas opuestas y una pantalla mal hecha los muestra igual. */
export type EstadoDeLectura = 'en_curso' | 'ok' | 'fallida';

/** Por qué no sirvió. Lista cerrada: el servidor nunca manda el mensaje de la plataforma. */
export type ClaseDeFallo =
  | 'sin_credenciales'
  | 'auth_rechazada'
  | 'tiempo_agotado'
  | 'respuesta_invalida'
  | 'menu_vacio'
  | 'menu_truncado';

/** Cómo se le dice a cada fallo en pantalla. El operador no lee `failureKind`. */
export const TEXTO_DE_FALLO: Record<ClaseDeFallo, string> = {
  sin_credenciales: 'No se puede leer el menú hasta conectar con la plataforma (en «Conexión»).',
  auth_rechazada: 'La plataforma no aceptó el acceso.',
  tiempo_agotado: 'La plataforma tardó demasiado en responder.',
  respuesta_invalida: 'La plataforma respondió algo que no se pudo leer.',
  menu_vacio: 'La plataforma respondió sin productos, así que la lectura no sirve.',
  menu_truncado: 'La plataforma entregó el menú incompleto.',
};

export interface ResumenDeLectura {
  id: number;
  status: EstadoDeLectura;
  startedAt: string;
  finishedAt: string | null;
  itemCount: number | null;
  failureKind: ClaseDeFallo | null;
  /** Lo calcula el servidor: si lo derivara la pantalla, dos tabletas con distinto reloj dirían cosas distintas. */
  stale: boolean;
}

export interface ConexionDePlataforma {
  id: number;
  platformId: number;
  platformName: string;
  externalStoreId: string;
  label: string;
  /** La sucursal de la tienda (spec 107). Opcional: una versión anterior del servidor no la manda. */
  branchName?: string;
  active: boolean;
  /** Quién maneja el menú (spec 123). Opcional: la versión anterior del servidor no la manda. */
  menuManager?: 'platform' | 'pos';
  /** Si el despliegue tiene credenciales para esa plataforma. Nunca viaja el secreto ni parte de él. */
  credentialsConfigured: boolean;
  /** `null` = NUNCA se ha leído. No es lo mismo que «sin diferencias». */
  lastRead: ResumenDeLectura | null;
}

export type ClaseDeItem = 'platillo' | 'grupo' | 'opcion';
export type ClaseLocal = 'producto' | 'opcion_de_modificador';

export interface ItemDePlataforma {
  externalId: string;
  kind: ClaseDeItem;
  name: string;
  /** Centavos, como los entrega la plataforma. La conversión a pesos vive en el servidor. */
  priceCents: number;
  available: boolean;
  /** `null` = sin pareja ni propuesta. `confirmed: false` = PROPUESTA, y se pinta distinta. */
  link: {
    localId: number;
    localName: string;
    localKind: ClaseLocal;
    confirmed: boolean;
    /** Cuándo se confirmó. Es lo único que hace correcto un «deshacer el último»: la lista llega
     *  ordenada por nombre, y adivinar ahí deshace la pareja equivocada sin que nadie lo note. */
    confirmedAt?: string;
  } | null;
}

export interface Emparejamiento {
  readAt: string;
  items: ItemDePlataforma[];
  /** Lo del POS que todavía no tiene pareja: productos u opciones, según el nivel que se pidió. */
  unlinkedLocal: { id: number; name: string }[];
}

export type ClaseDeDiferencia = 'precio' | 'disponibilidad' | 'solo_en_plataforma' | 'solo_en_catalogo';

export interface Diferencia {
  kind: ClaseDeDiferencia;
  externalId?: string;
  platformName?: string;
  localId?: number;
  localName?: string;
  platformPrice?: string;
  catalogPrice?: string;
  platformAvailable?: boolean;
  catalogActive?: boolean;
}

export interface Comparacion {
  readAt: string;
  stale: boolean;
  differences: Diferencia[];
  /** Cuántos quedan sin emparejar de los dos lados. Con muchos, la lista de «solo en un lado» es ruido. */
  unpaired: number;
}

/** Una tienda como la reporta la plataforma, para elegirla en vez de teclear su identificador. */
export interface TiendaDePlataforma {
  externalStoreId: string;
  name: string;
  city: string;
  /** Si esa tienda ya tiene un punto de venta conectado del lado de la plataforma. */
  posConnected: boolean;
  /** Si esta empresa ya la dio de alta aquí. Se marca en vez de esconderla: quien la busca y no la
   *  encuentra cree que se equivocó de tienda. */
  alreadyAdded: boolean;
}

const RAIZ = '/admin/platform-menus';

/** Un precio que copió la plataforma para ESA tienda (spec 107). Texto decimal con dos cifras. */
export interface PrecioDeTienda {
  productId: number;
  name: string;
  basePrice: string;
  price: string;
  syncedAt: string;
}

export interface PrecioDeOpcionDeTienda {
  optionId: number;
  name: string;
  basePrice: string;
  priceDelta: string;
  syncedAt: string;
}

export interface PreciosDeLaTienda {
  /** Opcionales para que el compilador obligue a la guarda: un arreglo ausente tumba la pantalla. */
  products?: PrecioDeTienda[];
  options?: PrecioDeOpcionDeTienda[];
}

/** Los precios que la tienda copió de su plataforma. Solo se leen: los pone la plataforma. */
export const preciosDeLaTienda = (id: number) => api.get<PreciosDeLaTienda>(`${RAIZ}/connections/${id}/prices`);

export const listarConexiones = () =>
  api.get<{ connections: ConexionDePlataforma[] }>(`${RAIZ}/connections`).then((r) => r.connections);

/** Las tiendas que la plataforma reporta. Es lo que evita pedir un UUID escrito a mano. */
export const tiendasDisponibles = (platformId: number) =>
  api
    .get<{ stores: TiendaDePlataforma[] }>(`${RAIZ}/available-stores?platformId=${platformId}`)
    .then((r) => r.stores);

export const crearConexion = (body: { platformId: number; externalStoreId: string; label: string }) =>
  api.post<{ id: number }>(`${RAIZ}/connections`, body);

export const borrarConexion = (id: number) => api.del<void>(`${RAIZ}/connections/${id}`);

/**
 * Lo que se puede saber de la llave con la que se verifican los pedidos que llegan: si hay, nunca
 * cuál. Va por plataforma y no por tienda: es de la aplicación registrada en la plataforma.
 */
export interface EstadoDeLlave {
  configured: boolean;
  /** La anterior sigue sirviendo: se cambió y todavía nadie la retiró. */
  rotating: boolean;
  rotatedAt?: string;
  /** Hay llave, pero este ambiente no la puede leer (un respaldo de otro): hay que volver a ponerla. */
  needsRecapture?: boolean;
}

export const estadoDeLlave = (platformId: number) =>
  api.get<EstadoDeLlave>(`${RAIZ}/webhook-keys/${platformId}`);

/** Captura la llave o la cambia. Cambiarla deja la anterior sirviendo hasta que se retire. */
export const guardarLlave = (platformId: number, key: string) =>
  api.put<void>(`${RAIZ}/webhook-keys/${platformId}`, { key });

export const retirarLlaveAnterior = (platformId: number) =>
  api.del<void>(`${RAIZ}/webhook-keys/${platformId}/previous`);

/** Cuántas parejas se pierden al dar de baja la tienda. Se muestra ANTES de confirmar. */
export const parejasDeLaConexion = (id: number) =>
  api.get<{ links: number }>(`${RAIZ}/connections/${id}/links/count`).then((r) => r.links);

/** Dispara la lectura. Responde de inmediato: la lectura corre aparte y se sigue con `listarLecturas`. */
export const leerMenu = (id: number) =>
  api.post<{ readId: number; status: EstadoDeLectura; startedAt: string }>(`${RAIZ}/connections/${id}/read`, {});

export const listarLecturas = (id: number) =>
  api.get<{ reads: ResumenDeLectura[] }>(`${RAIZ}/connections/${id}/reads`).then((r) => r.reads);

export const emparejamiento = (id: number, kind: ClaseDeItem = 'platillo') =>
  api.get<Emparejamiento>(`${RAIZ}/connections/${id}/pairing?kind=${kind}`);

export const guardarPareja = (
  id: number,
  externalId: string,
  body: {
    localId: number;
    localKind: ClaseLocal;
    kind: ClaseDeItem;
    /** Pisar una pareja ya confirmada se pide explícito. */
    replace?: boolean;
    /** Si esta pareja da el precio de la captura a mano. Obligatorio cuando el producto ya tiene
     *  otra pareja en la tienda: el servidor responde CAPTURE_PRICE_REQUIRED si falta. */
    capturePrice?: boolean;
  },
) => api.put<void>(`${RAIZ}/connections/${id}/links/${encodeURIComponent(externalId)}`, body);

// --- La pantalla de emparejar (spec 026) ---

export type GrupoDeEmparejamiento = 'unpaired' | 'toReview' | 'done' | 'excluded';

export interface ParejaDelTablero {
  localKind: ClaseLocal;
  localId: number;
  localName: string;
  /** Esta pareja da el precio de la captura a mano de su producto u opción. */
  isCapturePrice: boolean;
  confirmedAt?: string | null;
}

export interface RenglonDelTablero {
  externalId: string;
  kind: ClaseDeItem;
  name: string;
  /** Texto decimal con dos cifras ("82.80"). */
  price: string;
  available: boolean;
  group: GrupoDeEmparejamiento;
  link?: ParejaDelTablero | null;
  proposal?: { localKind: ClaseLocal; localId: number; localName: string } | null;
}

export interface TableroDeEmparejamiento {
  platformName: string;
  storeLabel: string;
  readAt: string;
  counts: { unpaired: number; toReview: number; done: number; excluded: number };
  /** Opcional para que el compilador obligue a la guarda: un arreglo ausente tumba la pantalla. */
  items?: RenglonDelTablero[];
  priceChanges?: { name: string; old?: string | null; new: string }[];
}

export interface CandidatoDelPOS {
  localKind: ClaseLocal;
  id: number;
  name: string;
  /** La categoría de un producto o el grupo de una opción: distingue dos con el mismo nombre. */
  context?: string;
  /** Cuántos platillos de esta tienda ya están ligados a él. */
  linkedCount: number;
}

export const tablero = (id: number) => api.get<TableroDeEmparejamiento>(`${RAIZ}/connections/${id}/board`);

export const candidatos = (id: number, externalId: string, q = '') =>
  api
    .get<{ candidates?: CandidatoDelPOS[] }>(
      `${RAIZ}/connections/${id}/candidates?externalId=${encodeURIComponent(externalId)}&q=${encodeURIComponent(q)}`,
    )
    .then((r) => r.candidates ?? []);

export const confirmarLote = (id: number, confirm: string[]) =>
  api.post<{ confirmed?: string[]; skipped?: string[] }>(`${RAIZ}/connections/${id}/links/batch`, { confirm });

/** «Solo existe en la plataforma»: lo saca de «Sin pareja» sin ligarlo a nada. */
export const marcarSoloEnPlataforma = (id: number, externalId: string) =>
  api.put<void>(`${RAIZ}/connections/${id}/exclusions/${encodeURIComponent(externalId)}`, {});

export const quitarSoloEnPlataforma = (id: number, externalId: string) =>
  api.del<void>(`${RAIZ}/connections/${id}/exclusions/${encodeURIComponent(externalId)}`);

export const borrarPareja = (id: number, externalId: string) =>
  api.del<void>(`${RAIZ}/connections/${id}/links/${encodeURIComponent(externalId)}`);

/**
 * Las diferencias. Por omisión solo las ACCIONABLES —precio y disponibilidad—; los «solo en un
 * lado» se piden aparte, porque la mayoría nunca se van a emparejar a propósito y mezclarlos ahoga
 * todos los días lo que sí hay que corregir.
 */
export const diferencias = (id: number, kinds?: ClaseDeDiferencia[]) => {
  const qs = kinds?.length ? '?' + kinds.map((k) => `kind=${k}`).join('&') : '';
  return api.get<Comparacion>(`${RAIZ}/connections/${id}/differences${qs}`);
};

/**
 * Lo que se puede saber del acceso a la app de la plataforma: cuál app (el Client ID no es
 * secreto) y si este sistema la puede usar. Nunca el Client Secret.
 */
export interface CredentialsState {
  /** Este sistema sabe hablar con esa plataforma. Si no, no se piden credenciales. */
  available: boolean;
  /** De cuál app copiar: 'sandbox' es la de pruebas, 'production' la real. */
  environment?: 'sandbox' | 'production';
  configured: boolean;
  clientId?: string;
  /** Hay credenciales, pero este sistema no las puede leer: hay que capturarlas otra vez. */
  needsRecapture: boolean;
  updatedAt?: string;
  updatedBy?: string;
  /** La llave de los pedidos ES el secreto de la app (DiDi): se guarda con él y no se pide aparte. */
  keyFromCredentials?: boolean;
}

export const getCredentialsState = (platformId: number) =>
  api.get<CredentialsState>(`${RAIZ}/credentials/${platformId}`);

/** Se comprueban con la plataforma antes de guardarse: si no las acepta, no se guarda nada. */
export const saveCredentials = (platformId: number, body: { clientId: string; clientSecret: string }) =>
  api.put<void>(`${RAIZ}/credentials/${platformId}`, body);

// --- La tienda de DiDi se liga con un enlace (spec 105) ---

/** Si la tienda ya está ligada en DiDi y hasta cuándo dura su acceso. */
export interface AuthorizationState {
  linked: boolean;
  expiresAt?: string;
}

/** El enlace de DiDi donde el gerente de la tienda la autoriza. Pedirlo no cambia nada en DiDi. */
export const createAuthorizationLink = (connectionId: number) =>
  api.post<{ url: string }>(`${RAIZ}/connections/${connectionId}/authorization-link`, {}).then((r) => r.url);

export const getAuthorizationState = (connectionId: number) =>
  api.get<AuthorizationState>(`${RAIZ}/connections/${connectionId}/authorization`);

/** DiDi liga la tienda con un enlace en vez de elegirla de una lista. */
export const isDiDi = (nombre: string) => nombre.toLowerCase() === 'didi';
