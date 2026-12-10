// El catálogo de sonidos del aviso de pedido entrante (spec 112).
//
// ORIGEN Y LICENCIA: los seis sonidos los genera este código, muestra por muestra; son obra propia del
// proyecto, bajo la misma licencia que el repositorio. No hay archivos de audio, ni propios ni de
// terceros, y ninguno imita el sonido de una plataforma de reparto. Por eso no pesan nada en la tableta
// ni se pueden perder de la caché sin red.
//
// Los ids son dato guardado (business_settings.incoming_sound): se agregan, nunca se renombran, y la
// lista es la misma que valida el servidor (domain.IncomingSounds; lo vigila sounds.test.ts).

export type SoundId = 'chime' | 'bell' | 'triple' | 'low' | 'marimba' | 'siren';

export interface AlertSound {
  sound: string;
  everySeconds: number;
  volume: number;
}

/** El aviso de antes de la spec 112: el timbre, cada 2 s, al máximo. */
export const DEFAULT_ALERT_SOUND: AlertSound = { sound: 'chime', everySeconds: 2, volume: 100 };

// AMPLITUD_MAXIMA: el destino de audio recorta todo lo que pase de ±1, y eso es la distorsión (spec
// 107). 0.97 deja margen al redondeo del remuestreo del navegador. El volumen la escala.
export const AMPLITUD_MAXIMA = 0.97;

// `amp` solo la usa el timbre, que se escribe ya a su amplitud para salir idéntico al de la spec 093;
// los demás se escriben a escala 1 y se normalizan después.
type Writer = (data: Float32Array, f: number, amp: number) => void;

const sine = (hz: number, i: number, f: number) => Math.sin((2 * Math.PI * hz * i) / f);

// Un tono con ramp de 5 ms al entrar y al salir: sin ella cada pitido suena con un chasquido.
function beep(data: Float32Array, f: number, start: number, dur: number, hz: number, amp = 1) {
  const a = Math.floor(start * f);
  const n = Math.floor(dur * f);
  for (let i = 0; i < n && a + i < data.length; i++) {
    const ramp = Math.min(1, i / (0.005 * f), (n - i) / (0.005 * f));
    data[a + i] += amp * ramp * sine(hz, i, f);
  }
}

// Un golpe que se apaga solo (campana, marimba): partials con caída exponencial.
function strike(data: Float32Array, f: number, start: number, dur: number, partials: [number, number][], decay: number) {
  const a = Math.floor(start * f);
  const n = Math.floor(dur * f);
  for (let i = 0; i < n && a + i < data.length; i++) {
    const t = i / f;
    const attack = Math.min(1, i / (0.003 * f));
    const release = Math.min(1, (n - i) / (0.01 * f));
    let v = 0;
    for (const [hz, weight] of partials) v += weight * sine(hz, i, f);
    data[a + i] += attack * release * Math.exp(-t / decay) * v;
  }
}

const WRITERS: Record<SoundId, Writer> = {
  // Dos pitidos agudos: el timbre de la spec 093, sin un solo cambio.
  chime: (d, f, amp) => {
    beep(d, f, 0, 0.18, 880, amp);
    beep(d, f, 0.3, 0.18, 880, amp);
  },
  bell: (d, f) => strike(d, f, 0, 1.5, [[660, 1], [1320, 0.5], [1822, 0.35], [3564, 0.15]], 0.45),
  triple: (d, f) => {
    beep(d, f, 0, 0.12, 660);
    beep(d, f, 0.2, 0.12, 880);
    beep(d, f, 0.4, 0.12, 1100);
  },
  low: (d, f) => {
    beep(d, f, 0, 0.25, 440);
    beep(d, f, 0.35, 0.25, 330);
  },
  marimba: (d, f) => {
    for (const [i, hz] of [523, 659, 784].entries()) strike(d, f, i * 0.16, 0.5, [[hz, 1], [hz * 4, 0.25]], 0.12);
  },
  siren: (d, f) => {
    // Sube y baja de 600 a 1200 Hz dos veces; la phase se acumula para que el barrido no truene.
    const n = Math.floor(1.2 * f);
    let phase = 0;
    for (let i = 0; i < n; i++) {
      const t = i / f;
      const hz = 600 + 600 * (0.5 - 0.5 * Math.cos(2 * Math.PI * (t / 0.6)));
      phase += (2 * Math.PI * hz) / f;
      const ramp = Math.min(1, i / (0.01 * f), (n - i) / (0.01 * f));
      d[i] += ramp * Math.sin(phase);
    }
  },
};

/** Los sonidos en el orden en que se ofrecen, con el nombre que ve quien opera. */
export const SOUNDS: { id: SoundId; label: string }[] = [
  { id: 'chime', label: 'Timbre (el de siempre)' },
  { id: 'bell', label: 'Campana' },
  { id: 'triple', label: 'Tres pitidos' },
  { id: 'low', label: 'Grave' },
  { id: 'marimba', label: 'Marimba' },
  { id: 'siren', label: 'Sirena corta' },
];

export const soundLabel = (id: string) => SOUNDS.find((s) => s.id === id)?.label ?? SOUNDS[0].label;

const known = (id: string): id is SoundId => id in WRITERS;

/**
 * samplesFor genera un ciclo del aviso: el sonido y su silencio hasta completar `everySeconds`. Un id
 * desconocido suena como el timbre: el aviso nunca queda mudo por un ajuste que esta versión no entiende.
 */
export function samplesFor(alert: AlertSound, sampleRate: number): Float32Array {
  const data = new Float32Array(Math.floor(sampleRate * alert.everySeconds));
  const id = known(alert.sound) ? alert.sound : 'chime';
  const amp = AMPLITUD_MAXIMA * (alert.volume / 100);
  if (id === 'chime') {
    WRITERS.chime(data, sampleRate, amp);
    return data;
  }
  WRITERS[id](data, sampleRate, 1);
  // El pico se lleva a la amplitud pedida: así todos los sonidos suenan igual de fuerte al mismo volumen.
  const peak = data.reduce((m, v) => Math.max(m, Math.abs(v)), 0);
  for (let i = 0; i < data.length; i++) data[i] *= amp / peak;
  return data;
}

/**
 * soundFor decide el sonido con estos pending (FR-007): el de su plataforma si todos coinciden,
 * y si no el base. Una sola alarma, nunca dos sonidos encimados.
 */
export function soundFor(pending: { sound?: string | null }[], base: string): string {
  const sounds = new Set(pending.map((p) => p.sound ?? base));
  return sounds.size === 1 ? [...sounds][0] : base;
}
