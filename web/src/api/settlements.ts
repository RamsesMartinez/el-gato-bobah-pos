import { api } from './client';

// La liquidación de un pedido de plataforma: lo que dice su documento de pago.
//
// Los importes viajan como STRING, igual que el resto del dinero del sistema: el servidor los manda
// exactos y pasarlos por `number` en el camino es donde aparecen los centavos que no cuadran.

export interface Settlement {
  orderId: number;
  reportedGross: string;
  commissionAmount: string;
  /** null = el documento no declara tasa. NO es cero: cero afirmaría que la plataforma no cobró. */
  commissionPct: string | null;
  discountTotal: string;
  discountPlatform: string;
  /** Derivado por el servidor (total − plataforma). No es una columna. */
  discountRestaurant: string;
  withholdings: string;
  /** Puede ser negativo: una promoción que financió el restaurante deja al pedido en pérdida. */
  netAmount: string;
  payoutReference: string;
  documentRef: string;
  capturedAt: string;
  capturedBy: string;
}

export interface SettlementInput {
  reportedGross: string;
  commissionAmount: string;
  commissionPct: string | null;
  discountTotal: string;
  discountPlatform: string;
  withholdings: string;
  netAmount: string;
  payoutReference: string;
  documentRef: string;
}

/** Cada cifra del periodo viaja con SOBRE CUÁNTOS PEDIDOS habla y qué incluye y qué excluye. */
export interface CifraDePlataforma {
  amount: string;
  orders: number;
  incluye: string;
  excluye: string;
}

export interface PlatformMoney {
  range: { from: string; to: string };
  vendido: CifraDePlataforma;
  seQuedoLaPlataforma: CifraDePlataforma;
  llegoAlBanco: CifraDePlataforma;
  // Conteos, sin importe: cuánto dinero hay detrás de un pedido sin liquidar es justamente lo que
  // todavía no se sabe, y un $0.00 ahí se acaba sumando a algo.
  sinLiquidar: { orders: number };
  sinFolio: { orders: number };
}

/** Periodos que el servidor conoce para la lista y el resumen de liquidaciones. */
export type SettlementsPreset = 'hoy' | 'ayer' | 'semana' | 'mes' | '30d';

export interface SettlementsQuery {
  preset?: string;
  from?: string;
  to?: string;
  platformId?: number;
  /** Una tienda: deja fuera los pedidos capturados a mano, que no tienen tienda. */
  connectionId?: number | null;
}

/** Un pedido de plataforma con lo que se sabe de su liquidación (spec 107). */
export interface SettlementRow {
  orderId: number;
  reference: string;
  businessDate: string;
  openedAt: string;
  status: string;
  total: string;
  platformOrderRef: string;
  connectionId: number | null;
  storeLabel: string | null;
  settled: boolean;
  commissionAmount: string | null;
  netAmount: string | null;
}

export interface SettlementsPage {
  range: { from: string; to: string };
  total: number;
  /** Opcional para que el compilador obligue a la guarda: un arreglo ausente tumba la pantalla. */
  items?: SettlementRow[];
}

const params = (q: Record<string, string | number | null | undefined>) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== null && v !== '') p.set(k, String(v));
  return p.toString();
};

export const settlementsApi = {
  // 404 cuando no hay liquidación, y es la respuesta correcta: "todavía no llega el documento" no
  // es lo mismo que "el documento dice cero".
  get: (orderId: number) => api.get<Settlement>(`/orders/${orderId}/settlement`),
  save: (orderId: number, body: SettlementInput) =>
    api.put<Settlement>(`/orders/${orderId}/settlement`, body),
  // La lista y el resumen comparten el predicado en el servidor: con los mismos parámetros, el
  // `total` de la lista es el `vendido.orders` del resumen.
  summary: (q: SettlementsQuery) =>
    api.get<PlatformMoney>(`/platform-settlements/summary?${params({ ...q })}`),
  // `page` es base 0, como en Ventas.
  list: (q: SettlementsQuery & { page: number; pageSize: number }) =>
    api.get<SettlementsPage>(`/platform-settlements?${params({ ...q })}`),
};
