import type { FiltroDeAvisos, PlataformaDeAviso, ResultadoDeAviso } from './api';

// Etiquetas y fechas de los avisos de plataformas (spec 106), aparte de la pantalla para que el
// shell pueda crear el filtro inicial sin importar componentes.
//
// LAS FECHAS Y LAS HORAS SON DE LA ZONA DEL NEGOCIO, no del navegador: el servidor corta el filtro
// por día en America/Mexico_City, y un «Hoy» calculado en la zona de quien mira pedía otro día
// pasada la medianoche de su reloj. Distinto de fecha.ts, que pinta una fecha suelta.

export const ZONA_DEL_NEGOCIO = 'America/Mexico_City';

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

// fechaDeNegocio: el día de hace `n` días en la zona del negocio, como YYYY-MM-DD.
export function fechaDeNegocio(n: number): string {
  const hoy = new Intl.DateTimeFormat('en-CA', { timeZone: ZONA_DEL_NEGOCIO }).format(new Date());
  const [y, m, d] = hoy.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d - n)).toISOString().slice(0, 10);
}

export const FECHAS = [
  { nombre: 'Hoy', desde: 0, hasta: 0 },
  { nombre: 'Ayer', desde: 1, hasta: 1 },
  { nombre: 'Últimos 7 días', desde: 6, hasta: 0 },
  { nombre: 'Últimos 30 días', desde: 29, hasta: 0 },
];

// presetDeFechas fija el rango de un intervalo con nombre. El nombre viaja con el filtro: deducirlo
// de las fechas dejaba de reconocerlo en cuanto la pantalla cruzaba la medianoche.
export function presetDeFechas(nombre: string): Pick<FiltroDeAvisos, 'from' | 'to' | 'preset'> {
  const p = FECHAS.find((x) => x.nombre === nombre) ?? FECHAS[2];
  return { from: fechaDeNegocio(p.desde), to: fechaDeNegocio(p.hasta), preset: p.nombre };
}

export function filtroInicial(): FiltroDeAvisos {
  return { ...presetDeFechas('Últimos 7 días'), page: 1 };
}

function diaLegible(iso: string): string {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString('es-MX', { day: 'numeric', month: 'short', timeZone: 'UTC' });
}

export function nombreDeFechas(f: FiltroDeAvisos): string {
  if (f.preset) return f.preset;
  return f.from === f.to ? diaLegible(f.from) : `${diaLegible(f.from)} – ${diaLegible(f.to)}`;
}

// horaDeNegocio pinta la hora de un aviso en la zona del negocio, la misma con la que se filtra.
export function horaDeNegocio(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString('es-MX', {
    timeZone: ZONA_DEL_NEGOCIO,
    day: '2-digit',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  });
}
