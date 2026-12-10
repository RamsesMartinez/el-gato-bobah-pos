import { describe, expect, it, vi } from 'vitest';
import { crearAlarma, tonoPorOmision, type ContextoDeAudio } from './alarma';

// Un AudioContext falso: el navegador real no deja sonar sin un toque, y eso es justo lo que se
// prueba. `permitido` decide si `resume()` lo deja corriendo.
function contextoFalso(permitido: boolean) {
  const fuentes: { start: ReturnType<typeof vi.fn>; stop: ReturnType<typeof vi.fn>; loop: boolean; buffer: unknown }[] = [];
  const oyentes: (() => void)[] = [];
  const ctx = {
    state: 'suspended' as AudioContextState,
    permitido,
    sampleRate: 8000,
    destination: {},
    resume: vi.fn(async () => {
      if (ctx.permitido) {
        ctx.state = 'running';
        oyentes.forEach((f) => f());
      }
    }),
    createBuffer: vi.fn((_c: number, n: number) => ({ getChannelData: () => new Float32Array(n), length: n })),
    createBufferSource: vi.fn(() => {
      const f = { start: vi.fn(), stop: vi.fn(), loop: false, buffer: null as unknown, connect: vi.fn() };
      fuentes.push(f);
      return f;
    }),
    addEventListener: (_: string, f: () => void) => oyentes.push(f),
  };
  return { ctx: ctx as unknown as ContextoDeAudio & { permitido: boolean; state: AudioContextState }, fuentes };
}

const espera = () => new Promise((r) => setTimeout(r, 0));

describe('alarma', () => {
  it('con un pendiente y el sonido permitido, suena en bucle', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.sonar(true);
    expect(a.estado()).toBe('sonando');
    expect(fuentes).toHaveLength(1);
    expect(fuentes[0].loop).toBe(true);
    expect(fuentes[0].start).toHaveBeenCalled();
  });

  // FR-011: con varios pendientes, UNA alarma. Pedir que suene otra vez no apila otro bucle.
  it('pedirle que suene dos veces no superpone dos sonidos', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.sonar(true);
    a.sonar(true);
    expect(fuentes).toHaveLength(1);
  });

  it('sin pendientes se calla', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.sonar(true);
    a.sonar(false);
    expect(fuentes[0].stop).toHaveBeenCalled();
    expect(a.estado()).toBe('callada');
  });

  // EL BORDE QUE IMPORTA: el navegador no deja sonar hasta el primer toque. La alarma no finge que
  // suena: queda «bloqueada», que es lo que hace aparecer el botón para activarla.
  it('con el navegador bloqueando el sonido queda bloqueada, y el primer toque la hace sonar', async () => {
    const { ctx, fuentes } = contextoFalso(false);
    const a = crearAlarma({ contexto: () => ctx });
    const cambios = vi.fn();
    a.suscribir(cambios);
    a.sonar(true);
    await espera();
    expect(a.estado()).toBe('bloqueada');
    expect(fuentes).toHaveLength(0);

    ctx.permitido = true; // la persona tocó la pantalla
    a.desbloquear();
    await espera();
    expect(ctx.resume).toHaveBeenCalled();
    expect(a.estado()).toBe('sonando');
    expect(fuentes).toHaveLength(1);
    expect(cambios).toHaveBeenCalled();
  });

  it('si después del toque sigue bloqueada, lo dice', async () => {
    const { ctx } = contextoFalso(false);
    const a = crearAlarma({ contexto: () => ctx });
    a.sonar(true);
    a.desbloquear();
    await espera();
    expect(a.estado()).toBe('bloqueada');
  });

  // FR-013: el tono es una pieza aparte. Cambiarlo no toca la lógica de cuándo suena.
  it('usa el tono que se le pase', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const miTono = vi.fn(() => ({ propio: true }) as unknown as AudioBuffer);
    const a = crearAlarma({ contexto: () => ctx, tono: miTono });
    a.desbloquear();
    await espera();
    a.sonar(true);
    expect(miTono).toHaveBeenCalledWith(ctx);
    expect(fuentes[0].buffer).toEqual({ propio: true });
  });

  it('sin AudioContext en el navegador no truena: queda bloqueada', () => {
    const a = crearAlarma({ contexto: () => null });
    a.sonar(true);
    expect(a.estado()).toBe('bloqueada');
  });
});

// iOS deja el contexto `interrupted` o `closed` tras una llamada o un bloqueo largo, y ahí `resume()`
// rechaza para siempre. Sin recrearlo, la alarma quedaría muda hasta recargar la página.
describe('alarma con un contexto que ya no revive', () => {
  it('si resume() falla, el siguiente toque crea un contexto nuevo y suena', async () => {
    const muerto = contextoFalso(false).ctx;
    (muerto as unknown as { resume: () => Promise<void> }).resume = vi.fn(async () => { throw new Error('closed'); });
    const vivo = contextoFalso(true);
    const crear = vi.fn().mockReturnValueOnce(muerto).mockReturnValue(vivo.ctx);
    const a = crearAlarma({ contexto: crear });
    a.sonar(true);
    a.desbloquear();
    await espera();
    await espera();
    expect(crear).toHaveBeenCalledTimes(2);
    expect(a.estado()).toBe('sonando');
    // Dos intentos encimados (sonar y el toque) no dejan dos bucles sonando.
    expect(vivo.fuentes).toHaveLength(1);
  });

  it('un contexto cerrado se reemplaza en el siguiente toque', async () => {
    const cerrado = contextoFalso(false).ctx;
    (cerrado as unknown as { state: string }).state = 'closed';
    const vivo = contextoFalso(true);
    const crear = vi.fn().mockReturnValueOnce(cerrado).mockReturnValue(vivo.ctx);
    const a = crearAlarma({ contexto: crear });
    a.sonar(true);
    a.desbloquear();
    await espera();
    await espera();
    expect(a.estado()).toBe('sonando');
  });
});

// El timbre suena SIEMPRE al máximo que permite el sonido sin distorsionar (spec 107): el pico llega
// casi a 1 y ninguna muestra lo rebasa, porque el destino de audio recorta todo lo que pase de ±1 y
// eso es la distorsión. En una cocina ruidosa un timbre bajo es un pedido que se atrasa.
describe('el timbre por omisión', () => {
  it('suena al máximo sin rebasar el límite', () => {
    const datos = new Float32Array(8000 * 2);
    const ctx = {
      sampleRate: 8000,
      createBuffer: (_c: number, n: number) => ({ getChannelData: () => datos.subarray(0, n), length: n }),
    } as unknown as ContextoDeAudio;
    tonoPorOmision(ctx);
    const pico = datos.reduce((m, v) => Math.max(m, Math.abs(v)), 0);
    expect(pico).toBeGreaterThanOrEqual(0.95);
    expect(pico).toBeLessThanOrEqual(1);
  });
});

// El ajuste de la empresa (spec 112): cambiarlo mientras suena cambia el sonido sin callar ni encimar.
describe('alarma con el ajuste de la empresa', () => {
  const largo = (f: { buffer: unknown }) => (f.buffer as { length: number }).length;

  it('cambiar el ajuste mientras suena detiene el bucle viejo y arranca uno solo nuevo', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.sonar(true);
    a.configure({ sound: 'bell', everySeconds: 5, volume: 50 });
    expect(fuentes).toHaveLength(2);
    expect(fuentes[0].stop).toHaveBeenCalled();
    expect(fuentes[1].loop).toBe(true);
    expect(fuentes[1].start).toHaveBeenCalled();
    expect(largo(fuentes[1])).toBe(5 * 8000);
    expect(a.estado()).toBe('sonando');
  });

  it('el mismo ajuste otra vez no reinicia el sonido', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.configure({ sound: 'bell', everySeconds: 3, volume: 100 });
    a.sonar(true);
    a.configure({ sound: 'bell', everySeconds: 3, volume: 100 });
    expect(fuentes).toHaveLength(1);
    expect(fuentes[0].stop).not.toHaveBeenCalled();
  });

  it('callada, configure no hace sonar nada', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.configure({ sound: 'siren', everySeconds: 2, volume: 100 });
    expect(fuentes).toHaveLength(0);
    expect(a.estado()).toBe('callada');
  });

  // Escuchar un sonido en Ajustes: una vez, sin bucle, y sin apagar la alarma que ya suena.
  it('preview suena una vez y deja la alarma como estaba', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    a.desbloquear();
    await espera();
    a.sonar(true);
    await a.preview({ sound: 'marimba', everySeconds: 2, volume: 25 });
    expect(fuentes).toHaveLength(2);
    expect(fuentes[1].loop).toBe(false);
    expect(fuentes[1].start).toHaveBeenCalled();
    expect(fuentes[0].stop).not.toHaveBeenCalled();
    expect(a.estado()).toBe('sonando');
  });

  it('preview destraba el audio: el toque de «Escuchar» cuenta', async () => {
    const { ctx, fuentes } = contextoFalso(true);
    const a = crearAlarma({ contexto: () => ctx });
    await a.preview({ sound: 'bell', everySeconds: 2, volume: 100 });
    expect(ctx.resume).toHaveBeenCalled();
    expect(fuentes).toHaveLength(1);
  });

  it('si el navegador no deja sonar, preview no finge que sonó', async () => {
    const { ctx, fuentes } = contextoFalso(false);
    const a = crearAlarma({ contexto: () => ctx });
    expect(await a.preview({ sound: 'bell', everySeconds: 2, volume: 100 })).toBe(false);
    expect(fuentes).toHaveLength(0);
  });
});

// iOS deja el contexto `interrupted` tras una llamada y resume() rechaza para siempre: «Escuchar»
// tiene que recuperarse igual que la alarma, con un contexto nuevo.
describe('preview con un contexto que ya no revive', () => {
  it('si resume() falla, crea un contexto nuevo y suena', async () => {
    const muerto = contextoFalso(false).ctx;
    (muerto as unknown as { resume: () => Promise<void> }).resume = vi.fn(async () => { throw new Error('interrupted'); });
    const vivo = contextoFalso(true);
    const crear = vi.fn().mockReturnValueOnce(muerto).mockReturnValue(vivo.ctx);
    const a = crearAlarma({ contexto: crear });
    expect(await a.preview({ sound: 'bell', everySeconds: 2, volume: 100 })).toBe(true);
    expect(vivo.fuentes).toHaveLength(1);
  });
});
