import { api } from './client';

// Conectar, consultar, cambiar y desconectar la tienda de Uber Eats desde el POS (spec 116).

export interface TiendaDeLaCuenta {
  externalStoreId: string;
  name: string;
  address: string;
  alreadyConnected: boolean;
  /** La sucursal a la que se liga: la de la tienda si ya existía aquí, o la del negocio. */
  branchName: string;
}

export interface RegresoDeUber {
  attempt: string;
  stores: TiendaDeLaCuenta[];
}

export interface TiendaConectada {
  connectionId: number;
  label: string;
  reactivated: boolean;
}

export interface ConfiguracionDeIntegracion {
  connectionId: number;
  ordersEnabled: boolean;
  deliveryNotices: boolean;
  manualAcceptance: boolean;
  orderManager: boolean;
  checkedAt: string;
}

const RAIZ = '/admin/platform-menus';

export const integracionUber = {
  empezar: () => api.post<{ authorizeUrl: string }>(`${RAIZ}/uber/connect/start`),
  regresar: (q: { state: string; code: string; error: string }) =>
    api.post<RegresoDeUber>(`${RAIZ}/uber/connect/return`, { state: q.state, code: q.code, error: q.error }),
  activar: (attempt: string, externalStoreId: string) =>
    api.post<TiendaConectada>(`${RAIZ}/uber/connect/activate`, { attempt, externalStoreId }),
  configuracion: (id: number) => api.get<ConfiguracionDeIntegracion>(`${RAIZ}/connections/${id}/integration`),
  cambiar: (id: number, cambio: { ordersEnabled?: boolean; deliveryNotices?: boolean }) =>
    api.patch<ConfiguracionDeIntegracion>(`${RAIZ}/connections/${id}/integration`, cambio),
  desconectar: (id: number, confirm: string) => api.del<void>(`${RAIZ}/connections/${id}/integration`, { confirm }),
};
