import type { PlatformTracking } from '../../types/pos';
import { soloHora } from '../../utils/horaDelNegocio';

// El seguimiento de la entrega en palabras de quien opera (spec 109). Los estados vienen del
// servidor ya traducidos al vocabulario del POS, no al de una plataforma.

export type Tono = 'neutro' | 'normal' | 'bien' | 'mal';

const ESTADOS: Record<string, { estado: string; tono: Tono }> = {
  unassigned: { estado: 'Sin repartidor todavía', tono: 'neutro' },
  to_pickup: { estado: 'El repartidor va por el pedido', tono: 'normal' },
  at_pickup: { estado: 'El repartidor llegó', tono: 'normal' },
  to_dropoff: { estado: 'Recogido, va con el cliente', tono: 'normal' },
  delivered: { estado: 'Entregado al cliente', tono: 'bien' },
  failed: { estado: 'La entrega falló', tono: 'mal' },
};

export interface RenglonDeSeguimiento {
  estado: string;
  // Lo que va después del estado: quién viene y luego la hora de recogida. Quién va primero porque
  // es lo que se busca cuando el repartidor llega preguntando (prueba con usuario nuevo: con la hora
  // primero, el nombre quedaba fuera del renglón). Vacío si no hay nada.
  detalle: string;
  tono: Tono;
}

// renglonDeSeguimiento: el renglón de la tarjeta en «En curso», o null si no hay nada que decir.
export function renglonDeSeguimiento(t: PlatformTracking | undefined, zona: string, plataforma = 'La plataforma'): RenglonDeSeguimiento | null {
  if (!t) return null;
  if (t.platformCancelled) return { estado: `${plataforma} lo marca como cancelado`, detalle: '', tono: 'mal' };
  // Object.hasOwn y no `ESTADOS[x]` a secas: «constructor» o «toString» devolverían lo heredado.
  const e = t.deliveryState && Object.hasOwn(ESTADOS, t.deliveryState) ? ESTADOS[t.deliveryState] : undefined;
  if (!e) return null;
  const hora = t.pickupEta ? soloHora(t.pickupEta, zona) : '';
  const partes = [
    t.courierName?.trim() ?? '',
    t.courierVehicle?.trim() ?? '',
    hora ? `recoge ${hora}` : '',
  ].filter((x) => x !== '');
  return { ...e, detalle: partes.join(' · ') };
}

// estadoDeCerrado: la etiqueta de un pedido de plataforma en «Cerrados», o null si no se sabe.
export function estadoDeCerrado(t: PlatformTracking | undefined, plataforma: string): { texto: string; color: 'green' | 'blue' | 'red' } | null {
  if (!t) return null;
  if (t.platformCancelled) return { texto: `Cancelado en ${plataforma}`, color: 'red' };
  if (t.deliveryState === 'delivered') return { texto: 'Entregado al cliente', color: 'green' };
  if (t.deliveryState === 'to_dropoff') return { texto: 'Con el repartidor', color: 'blue' };
  if (t.deliveryState === 'failed') return { texto: 'La entrega falló', color: 'red' };
  return null;
}
