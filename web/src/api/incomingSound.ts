import { api } from './client';

// El sonido del aviso de pedido entrante (spec 112, contracts/incoming-sound.md).

export interface PlatformSound {
  id: number;
  name: string;
  /** null = «Igual que el base». */
  sound: string | null;
}

export interface IncomingSoundSettings {
  sound: string;
  everySeconds: number;
  volume: number;
  /** Opcional a propósito: obliga a la guarda aunque el servidor prometa un arreglo. */
  platforms?: PlatformSound[];
}

export const INCOMING_SOUND_KEY = ['pedidos-entrantes', 'sonido'] as const;

export const getIncomingSound = () => api.get<IncomingSoundSettings>('/orders/incoming/sound');
export const saveIncomingSound = (s: IncomingSoundSettings) => api.put<IncomingSoundSettings>('/orders/incoming/sound', s);
