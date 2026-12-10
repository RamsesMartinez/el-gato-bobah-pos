import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { DEFAULT_ALERT_SOUND, SOUNDS, samplesFor, soundFor } from './sounds';

const F = 8000;

// El timbre de la spec 093 tal como sonaba antes de esta feature, copiado para compararlo: si el
// ajuste por omisión deja de reproducirlo muestra por muestra, alguna empresa nota el cambio sin haber
// configurado nada (FR-005, SC-001).
function timbreDeAntes(): Float32Array {
  const largo = Math.floor(F * 2);
  const datos = new Float32Array(largo);
  const pitido = (inicio: number, dur: number) => {
    const a = Math.floor(inicio * F);
    const n = Math.floor(dur * F);
    for (let i = 0; i < n && a + i < largo; i++) {
      const rampa = Math.min(1, i / (0.005 * F), (n - i) / (0.005 * F));
      datos[a + i] = 0.97 * rampa * Math.sin((2 * Math.PI * 880 * i) / F);
    }
  };
  pitido(0, 0.18);
  pitido(0.3, 0.18);
  return datos;
}

const pico = (d: Float32Array) => d.reduce((m, v) => Math.max(m, Math.abs(v)), 0);

describe('el catálogo de sonidos', () => {
  it('sin configurar suena exactamente el timbre de antes', () => {
    const d = samplesFor(DEFAULT_ALERT_SOUND, F);
    const antes = timbreDeAntes();
    expect(d.length).toBe(antes.length);
    expect(Array.from(d)).toEqual(Array.from(Float32Array.from(antes)));
  });

  it('cada cuánto se repite es el largo del ciclo', () => {
    expect(samplesFor({ ...DEFAULT_ALERT_SOUND, everySeconds: 10 }, F).length).toBe(10 * F);
  });

  it('cada sonido cabe en el ciclo más corto, suena y nunca rebasa el límite que distorsiona', () => {
    for (const s of SOUNDS) {
      const d = samplesFor({ sound: s.id, everySeconds: 2, volume: 100 }, F);
      expect(pico(d), s.id).toBeGreaterThan(0.9);
      expect(pico(d), s.id).toBeLessThan(0.971); // float32 redondea 0.97 un pelo arriba; el recorte es en 1
      // Los últimos 0.2 s del ciclo de 2 s son silencio: el sonido termina antes de repetirse.
      expect(pico(d.subarray(Math.floor(1.8 * F))), s.id).toBe(0);
    }
  });

  it('el volumen escala la amplitud y el mínimo no es silencio', () => {
    const lleno = pico(samplesFor({ sound: 'bell', everySeconds: 2, volume: 100 }, F));
    const cuarto = pico(samplesFor({ sound: 'bell', everySeconds: 2, volume: 25 }, F));
    expect(cuarto).toBeCloseTo(lleno / 4, 5);
    expect(cuarto).toBeGreaterThan(0.2);
  });

  // Un id que esta versión no conoce (lo guardó una más nueva) suena como el timbre, nunca en silencio.
  it('un sonido desconocido suena como el timbre', () => {
    expect(Array.from(samplesFor({ sound: 'nuevo', everySeconds: 2, volume: 100 }, F))).toEqual(Array.from(samplesFor(DEFAULT_ALERT_SOUND, F)));
  });

  // La lista del servidor (domain.IncomingSounds) y la de aquí son la misma: un id que el servidor
  // acepta y el front no genera sonaría como el timbre sin que nadie lo note.
  it('es el mismo catálogo que valida el servidor', () => {
    const go = readFileSync(resolve(__dirname, '../../../../server/internal/domain/incoming_sound.go'), 'utf8');
    const lista = /IncomingSounds = \[\]string\{([^}]*)\}/.exec(go)?.[1] ?? '';
    const delServidor = [...lista.matchAll(/"([a-z]+)"/g)].map((m) => m[1]);
    expect(SOUNDS.map((s) => s.id)).toEqual(delServidor);
  });
});

describe('qué sonido toca con varios pendientes (FR-007)', () => {
  const p = (sound?: string) => ({ sound });
  it('sin pendientes o sin sonido propio, el base', () => {
    expect(soundFor([], 'bell')).toBe('bell');
    expect(soundFor([p(), p()], 'bell')).toBe('bell');
  });
  it('una plataforma con sonido propio, el suyo', () => {
    expect(soundFor([p('siren'), p('siren')], 'bell')).toBe('siren');
  });
  it('dos plataformas con el mismo sonido, ése', () => {
    expect(soundFor([p('low'), p('low')], 'bell')).toBe('low');
  });
  it('sonidos distintos, el base: nunca dos a la vez', () => {
    expect(soundFor([p('siren'), p('low')], 'bell')).toBe('bell');
    expect(soundFor([p('siren'), p()], 'bell')).toBe('bell');
  });
});
