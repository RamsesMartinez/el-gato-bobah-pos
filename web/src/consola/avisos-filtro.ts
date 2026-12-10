import type { FiltroDeAvisos, PlataformaDeAviso, ResultadoDeAviso } from './api';

// Etiquetas y fechas de los avisos de plataformas (spec 106), aparte de la pantalla para que el
// shell pueda crear el filtro inicial sin importar componentes.

export const PLATAFORMAS: Record<PlataformaDeAviso, string> = { 'uber-eats': 'Uber Eats', didi: 'DiDi' };

// Un solo mapa de etiquetas para la pastilla, la hoja y el detalle: si cada lugar escribe la suya,
// terminan diciendo cosas distintas del mismo aviso.
export const RESULTADOS: Record<ResultadoDeAviso, { uno: string; varios: string }> = {
  rejected: { uno: 'Rechazado', varios: 'Rechazados' },
  failed: { uno: 'Fallido', varios: 'Fallidos' },
  accepted: { uno: 'Aceptado', varios: 'Aceptados' },
  duplicate: { uno: 'Repetido', varios: 'Repetidos' },
};

export const RAZONES: Record<string, string> = {
  unauthenticated: 'firma o tienda no reconocida',
  wrong_environment: 'ambiente de pruebas',
  invalid: 'cuerpo inválido',
  too_large: 'demasiado grande',
  platform_disabled: 'plataforma apagada',
  processing: 'no se pudo procesar',
};

export function isoLocal(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

export function haceDias(n: number): string {
  const d = new Date();
  d.setDate(d.getDate() - n);
  return isoLocal(d);
}

export const FECHAS = [
  { nombre: 'Hoy', desde: 0, hasta: 0 },
  { nombre: 'Ayer', desde: 1, hasta: 1 },
  { nombre: 'Últimos 7 días', desde: 6, hasta: 0 },
  { nombre: 'Últimos 30 días', desde: 29, hasta: 0 },
];

export function filtroInicial(): FiltroDeAvisos {
  return { from: haceDias(6), to: haceDias(0), page: 1 };
}

export function nombreDeFechas(f: FiltroDeAvisos): string {
  const p = FECHAS.find((x) => f.from === haceDias(x.desde) && f.to === haceDias(x.hasta));
  return p ? p.nombre : `${f.from} a ${f.to}`;
}

