import { afterEach, describe, expect, it, vi } from 'vitest';
import { fechaDeNegocio, horaDeNegocio, presetDeFechas } from './avisos-filtro';

// LOS DÍAS SON DEL NEGOCIO, NO DEL NAVEGADOR (revisión de código de la 106): el servidor corta el
// filtro por día en America/Mexico_City. Calculado con el reloj local, desde un navegador en UTC
// «Hoy» pedía mañana pasadas las 18:00 de México y el aviso de hace una hora no aparecía.
afterEach(() => vi.useRealTimers());

describe('fechas de los avisos', () => {
  it('«Hoy» es el día de México aunque en UTC ya sea mañana', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-10T01:00:00Z')); // 19:00 del 9 en CDMX
    expect(fechaDeNegocio(0)).toBe('2026-12-09');
    expect(fechaDeNegocio(1)).toBe('2026-12-08');
    expect(presetDeFechas('Últimos 7 días')).toMatchObject({ from: '2026-12-03', to: '2026-12-09' });
  });

  it('la hora de un aviso se pinta en la hora de México', () => {
    expect(horaDeNegocio('2026-12-09T23:52:46Z')).toMatch(/17:52:46/);
  });
});
