// La fecha en la consola se pinta en la zona de QUIEN LA MIRA, y eso es deliberado.
//
// El POS formatea todo en la zona del NEGOCIO (`utils/horaDelNegocio.ts`) porque un ticket con la
// hora del navegador miente sobre cuándo se cobró. Aquí no aplica, y no por descuido: esta pantalla
// la abre quien VENDE el sistema, en su computadora, mirando varias empresas a la vez — no hay una
// zona del negocio que honrar. Y aunque la hubiera, la consola no podría leerla: su rol de base no
// tiene permiso sobre `business_settings`.
//
// Por eso el guardia de `formateoUnico.test.ts` lista este archivo aparte en vez de obligar a
// importar el del POS: son dos productos con dos preguntas distintas.

// soloFecha: "9 sep 2026". Sin hora — para saber desde cuándo es cliente, el día basta.
export function soloFecha(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleDateString('es-MX', { dateStyle: 'medium' });
}

// LOS AVISOS DE PLATAFORMAS (spec 106) son la excepción a «la zona de quien mira»: el servidor corta
// su filtro por día en la zona del negocio, y un «Hoy» calculado con el reloj local pedía otro día
// pasada la medianoche de quien mira. Ahí, días y horas van en la zona del negocio.
export const ZONA_DEL_NEGOCIO = 'America/Mexico_City';

// fechaDeNegocio: el día de hace `n` días en la zona del negocio, como YYYY-MM-DD.
export function fechaDeNegocio(n: number): string {
  const hoy = new Intl.DateTimeFormat('en-CA', { timeZone: ZONA_DEL_NEGOCIO }).format(new Date());
  const [y, m, d] = hoy.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d - n)).toISOString().slice(0, 10);
}

export function diaLegible(iso: string): string {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString('es-MX', { day: 'numeric', month: 'short', timeZone: 'UTC' });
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
