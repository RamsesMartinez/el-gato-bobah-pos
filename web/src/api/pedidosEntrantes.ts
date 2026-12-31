import { api } from './client';

// Pedidos entrantes (spec 093, contracts/incoming-orders.md): lo que llega de fuera y espera que el
// negocio lo acepte o lo rechace. Forma COMÚN a todos los orígenes: hoy la plataforma de reparto;
// el pedido web (#328) llega por aquí mismo.

export type OrigenDeEntrante = 'platform';

/** Un platillo con sus opciones colgando. */
export interface RenglonEntrante {
  name: string;
  quantity: string;
  unitPrice: string;
  /** Si tiene pareja en el catálogo. `false` no impide aceptar: el cliente ya pagó. */
  matched: boolean;
  /** Lo que el cliente pidió para este platillo, con sus palabras («sin popote»). */
  instruction?: string;
  /** Lo que cocina no debe servir, ya escrito para ella. Ausente = sin alergia declarada. */
  allergy?: string;
  /** Opcional a propósito: obliga a la guarda aunque el servidor prometa un arreglo. */
  options?: RenglonEntrante[];
}

export interface PedidoEntrante {
  source: OrigenDeEntrante;
  id: number;
  /** El nombre visible del origen: «Uber Eats», después «Web». */
  sourceName: string;
  /** El folio que ve el cliente. Es lo que dice por teléfono. */
  displayId: string;
  customerName: string;
  customerPhone: string;
  address: string;
  serviceType: string;
  total: string;
  placedAt: string | null;
  /** Cuándo vence, en instante absoluto del servidor. Nulo si el origen no tiene plazo. */
  decideBefore: string | null;
  /** El sonido propio de su plataforma (spec 112); ausente = el base de la empresa. */
  sound?: string;
  /** Instrucciones del cliente para el pedido completo. */
  instructions?: string;
  /** Cuándo espera el cliente un pedido programado; faltan en uno normal. */
  scheduledFrom?: string;
  scheduledTo?: string;
  /** Opcional a propósito: un `null` por un camino nuevo tumba la pantalla con la API en 200. */
  lines?: RenglonEntrante[];
}

export interface PedidoAceptado {
  id: number;
  number: number;
  // Referencia del pedido (spec 104); nula en los anteriores, que se nombran por su número.
  reference?: string | null;
  platformRef: string;
}

export type MotivoDeRechazo = 'closed' | 'out_of_stock' | 'too_busy' | 'address' | 'other';

/** Los motivos en palabras de quien opera, en el orden en que se ofrecen. */
export const MOTIVOS_DE_RECHAZO: { code: MotivoDeRechazo; label: string }[] = [
  { code: 'closed', label: 'Ya cerramos' },
  { code: 'out_of_stock', label: 'Se acabó un producto' },
  { code: 'too_busy', label: 'Estamos saturados' },
  { code: 'address', label: 'No llegamos a esa dirección' },
  { code: 'other', label: 'Otro motivo' },
];

export const pedidosEntrantes = () =>
  api.get<{ orders?: PedidoEntrante[] }>('/orders/incoming').then((r) => r.orders ?? []);

export const aceptarEntrante = (p: Pick<PedidoEntrante, 'source' | 'id'>) =>
  api.post<PedidoAceptado>(`/orders/incoming/${p.source}/${p.id}/accept`, {});

export const rechazarEntrante = (p: Pick<PedidoEntrante, 'source' | 'id'>, reason: MotivoDeRechazo) =>
  api.post<void>(`/orders/incoming/${p.source}/${p.id}/reject`, { reason });
