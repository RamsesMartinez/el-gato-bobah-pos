import { describe, expect, it } from 'vitest';
import { ApiError } from '../../api/client';
import { avisoDeCancelacionDeLaPlataforma, avisoDeDecisionFallida } from './fallos';

const err = (status: number, code: string) => new ApiError(status, code, 'texto del servidor', 'req-1');

describe('avisoDeDecisionFallida', () => {
  // Pruebas con Uber, 2026-12-10: un fallo del POS se anunciaba como «Uber Eats no lo
  // confirmó», cuando Uber sí lo había aceptado. Cada causa dice la suya.
  it('solo culpa a la plataforma cuando la plataforma no confirmó', () => {
    const a = avisoDeDecisionFallida(err(409, 'PLATFORM_DID_NOT_CONFIRM'), 'aceptar', 'Uber Eats');
    expect(a.description).toContain('Uber Eats no lo confirmó');
    const b = avisoDeDecisionFallida(err(500, 'INTERNAL'), 'aceptar', 'Uber Eats');
    expect(b.description).not.toContain('no lo confirmó');
    expect(b.description).toContain('todavía no sabe');
  });

  // un Aceptar tardío decía «Otra tableta ya lo atendió».
  it('un vencido o cancelado allá no dice que otra tableta lo atendió', () => {
    const vencido = avisoDeDecisionFallida(err(409, 'INCOMING_EXPIRED'), 'aceptar', 'Uber Eats');
    expect(vencido.title).toBe('Ese pedido venció');
    expect(vencido.description).toBe('Uber Eats ya lo canceló.');
    const cancelado = avisoDeDecisionFallida(err(409, 'INCOMING_CANCELLED'), 'rechazar', 'Uber Eats');
    expect(cancelado.title).toBe('Uber Eats canceló ese pedido');
    expect(avisoDeDecisionFallida(err(409, 'ALREADY_DECIDED'), 'aceptar', 'Uber Eats').title).toBe('Otra tableta ya lo atendió');
  });

  // El cliente envuelve la caída de la red como NETWORK y el proxy responde 502-504 sin cuerpo
  // durante una subida: en los dos el pedido pudo quedar aceptado. Decir «no se pudo registrar»
  // mandaba a reintentar y dejaba el pedido sin comanda.
  it('sin respuesta de la API no se sabe si quedó', () => {
    for (const e of [new ApiError(0, 'NETWORK', 'sin red', ''), new ApiError(504, 'ERROR', 'Gateway Timeout', ''), new TypeError('x')]) {
      expect(avisoDeDecisionFallida(e, 'aceptar', 'Uber Eats').title).toBe('No se supo si quedó aceptado');
    }
  });
});

describe('avisoDeCancelacionDeLaPlataforma', () => {
  // el cliente canceló después de aceptado y cocina lo seguía preparando sin saberlo.
  it('nombra la plataforma y el número que ve el cliente', () => {
    const a = avisoDeCancelacionDeLaPlataforma(JSON.stringify({ type: 'platform.order.cancelled', data: { id: 903, platform: 'Uber Eats', displayId: 'BA452' } }));
    expect(a?.title).toBe('Uber Eats canceló el pedido BA452');
    expect(a?.description).toContain('Ya no se prepara');
  });
  it('si no se pudo anular solo, lo dice', () => {
    const a = avisoDeCancelacionDeLaPlataforma(JSON.stringify({ type: 'platform.order.cancelled', data: { id: 9, platform: 'Uber Eats', displayId: 'X1', applied: false } }));
    expect(a?.type).toBe('error');
    expect(a?.description).toContain('No se pudo anular solo');
  });
  it('un evento ilegible no avisa', () => {
    expect(avisoDeCancelacionDeLaPlataforma('no es json')).toBeNull();
    expect(avisoDeCancelacionDeLaPlataforma(JSON.stringify({ type: 'platform.order.cancelled', data: { platform: 'Uber Eats' } }))).toBeNull();
  });
});
