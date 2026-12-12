import { api } from './client';

// El estado de cada tienda de Uber Eats (spec 115). Vive en Uber: el servidor le pregunta, con un
// caché de 15 s, y nunca inventa un estado (con `problem`, `state` viene vacío).
export type MotivoDeCierre = 'paused_by_store' | 'paused_by_pos' | 'out_of_hours' | 'paused_by_platform' | 'hidden' | 'unknown';
export type ProblemaDeTienda = 'unavailable' | 'missing_permission' | 'credentials_rejected' | 'needs_recapture' | 'not_connected';
export type DuracionDePausa = '15m' | '30m' | '1h' | '2h' | 'rest_of_day';

export interface EstadoDeTienda {
  connectionId: number;
  label: string;
  state?: 'open' | 'closed';
  reason?: MotivoDeCierre;
  reopenable: boolean;
  pausedUntil?: string;
  prepTimeMinutes?: number;
  checkedAt: string;
  problem?: ProblemaDeTienda;
}

export const tiendasApi = {
  estado: () => api.get<EstadoDeTienda[]>('/platform-stores/status'),
  pausar: (id: number, duration: DuracionDePausa) => api.post<EstadoDeTienda>(`/platform-stores/${id}/pause`, { duration }),
  reabrir: (id: number) => api.post<EstadoDeTienda>(`/platform-stores/${id}/reopen`),
  tiempo: (id: number, minutes: number) => api.put<EstadoDeTienda>(`/platform-stores/${id}/prep-time`, { minutes }),
};
