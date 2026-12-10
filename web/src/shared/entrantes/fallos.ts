import { ApiError } from '../../api/client';

export interface AvisoDeFallo {
  title: string;
  description?: string;
  type: 'info' | 'warning' | 'error';
}

/**
 * avisoDeDecisionFallida dice por qué no quedó aceptado o rechazado un pedido entrante, por el
 * código del servidor. Cada causa dice la suya: antes, un fallo del POS salía como «{plataforma} no
 * lo confirmó» cuando la plataforma sí lo había aceptado, y un pedido vencido como «otra tableta ya
 * lo atendió» (pruebas con Uber del 2026-12-10).
 */
export function avisoDeDecisionFallida(e: unknown, accion: 'aceptar' | 'rechazar', plataforma: string): AvisoDeFallo {
  const verbo = accion === 'aceptar' ? 'aceptar' : 'rechazar';
  // La red o el proxy sin respuesta de la API (el cliente envuelve la caída de `fetch` como
  // NETWORK; un 502-504 sin cuerpo llega como ERROR): pudo quedar y perderse la respuesta.
  const sinRespuesta = !(e instanceof ApiError) || e.code === 'NETWORK' || (e.status >= 502 && e.code === 'ERROR');
  if (sinRespuesta) {
    // Sin respuesta del servidor no se sabe: pudo quedar y perderse la respuesta.
    return accion === 'aceptar'
      ? { title: 'No se supo si quedó aceptado', description: 'Si aparece en «En preparación», imprime su comanda desde su tarjeta.', type: 'warning' }
      : { title: 'No se supo si quedó rechazado', description: 'Si sigue en «Por aceptar», inténtalo otra vez.', type: 'warning' };
  }
  switch (e.code) {
    case 'ALREADY_DECIDED':
      return { title: 'Otra tableta ya lo atendió', type: 'info' };
    case 'INCOMING_EXPIRED':
      return { title: 'Ese pedido venció', description: `${plataforma} ya lo canceló.`, type: 'warning' };
    case 'INCOMING_CANCELLED':
      return { title: `${plataforma} canceló ese pedido`, type: 'info' };
    case 'PLATFORM_DID_NOT_CONFIRM':
      return { title: `No se pudo ${verbo}`, description: `${plataforma} no lo confirmó. Inténtalo otra vez o atiéndelo en su aplicación.`, type: 'error' };
    default:
      // El POS no lo pudo registrar. Al aceptar, la plataforma se entera al final: si falló aquí,
      // allá sigue esperando.
      return accion === 'aceptar'
        ? { title: 'No se pudo aceptar', description: `No se pudo registrar y ${plataforma} todavía no sabe que se aceptó. Inténtalo otra vez; si sigue, atiéndelo en su aplicación.`, type: 'error' }
        : { title: 'No se pudo rechazar', description: 'Inténtalo otra vez; si sigue, atiéndelo en su aplicación.', type: 'error' };
  }
}

/**
 * avisoDeCancelacionDeLaPlataforma arma el aviso del evento `platform.order.cancelled`: la
 * plataforma canceló un pedido ya aceptado y el POS lo canceló con su devolución. Un evento
 * ilegible no avisa nada: el tablero se refresca igual por `order.updated`.
 */
export function avisoDeCancelacionDeLaPlataforma(crudo: unknown): (AvisoDeFallo & { id: number }) | null {
  type Datos = { id?: unknown; platform?: unknown; displayId?: unknown; applied?: unknown };
  let d: Datos;
  try {
    // El canal manda el evento entero: `{"type": …, "data": {…}}`.
    const sobre = (typeof crudo === 'string' ? JSON.parse(crudo) : crudo) as { data?: Datos } | null;
    d = sobre?.data ?? {};
  } catch {
    return null;
  }
  if (!d || typeof d.id !== 'number') return null;
  const plataforma = typeof d.platform === 'string' && d.platform ? d.platform : 'La plataforma';
  const folio = typeof d.displayId === 'string' && d.displayId ? ` ${d.displayId}` : '';
  // `applied: false`: ya estaba entregado o con entregas, y el POS no lo canceló solo.
  if (d.applied === false) {
    return {
      id: d.id,
      title: `${plataforma} canceló el pedido${folio}`,
      description: 'No se pudo anular solo porque ya se entregó algo. Revísalo en su tarjeta.',
      type: 'error',
    };
  }
  return {
    id: d.id,
    title: `${plataforma} canceló el pedido${folio}`,
    description: 'Ya no se prepara ni se cobra.',
    type: 'warning',
  };
}
