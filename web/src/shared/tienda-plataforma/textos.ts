import { ApiError } from '../../api/client';
import type { EstadoDeTienda, MotivoDeCierre, ProblemaDeTienda } from '../../api/tiendasDePlataforma';

// Los textos de la tienda de Uber (spec 115), en palabras de quien opera: nunca el código de Uber.

const MOTIVOS: Record<MotivoDeCierre, { texto: string; ayuda?: string }> = {
  paused_by_pos: { texto: 'Pausada desde el POS' },
  paused_by_store: { texto: 'Pausada en la tableta de Uber' },
  out_of_hours: { texto: 'Cerrada · fuera de horario', ayuda: 'Abre sola en su horario.' },
  paused_by_platform: { texto: 'Pausada por Uber Eats', ayuda: 'Solo Uber Eats puede reabrirla.' },
  hidden: { texto: 'Oculta por Uber Eats', ayuda: 'Solo el soporte de Uber Eats puede mostrarla.' },
  unknown: { texto: 'Cerrada' },
};

const PROBLEMAS: Record<ProblemaDeTienda, string> = {
  unavailable: 'No se pudo consultar a Uber Eats.',
  missing_permission: 'La app de Uber Eats no tiene permiso para ver o cambiar la tienda.',
  credentials_rejected: 'Uber Eats no aceptó el acceso de la app. Revísalo en Plataformas › Conexión.',
  needs_recapture: 'Hay que volver a capturar el acceso a Uber Eats en Plataformas › Conexión.',
  not_connected: 'Uber Eats no está conectado.',
};

/** Una pausa es lo que se puede reabrir desde aquí: la tienda o el POS la pusieron. */
export const estaPausada = (t: EstadoDeTienda) =>
  t.state === 'closed' && (t.reason === 'paused_by_pos' || t.reason === 'paused_by_store');

export const motivo = (t: EstadoDeTienda) => MOTIVOS[t.reason ?? 'unknown'];

export const problema = (p: ProblemaDeTienda) => PROBLEMAS[p] ?? PROBLEMAS.unavailable;

/** El texto de un fallo al pausar, reabrir o cambiar el tiempo. */
export function errorDeAccion(e: unknown): string {
  const code = e instanceof ApiError ? e.code : '';
  switch (code) {
    case 'STORE_REOPEN_BLOCKED':
      return 'Uber Eats no permite reabrir por ahora porque detectó una falla al recibir pedidos. Intenta en unos minutos.';
    case 'PLATFORM_CREDENTIALS_MISSING_SCOPES':
      return PROBLEMAS.missing_permission;
    case 'PLATFORM_CREDENTIALS_REJECTED':
      return PROBLEMAS.credentials_rejected;
    case 'PLATFORM_CREDENTIALS_UNREADABLE':
      return PROBLEMAS.needs_recapture;
    case 'PLATFORM_NOT_CONFIGURED':
      return PROBLEMAS.not_connected;
    case 'FORBIDDEN':
      return 'Tu usuario no puede hacer esto.';
    case 'NOT_FOUND':
      return 'Esa tienda ya no está conectada.';
    default:
      return 'Uber Eats no respondió. Intenta de nuevo.';
  }
}
