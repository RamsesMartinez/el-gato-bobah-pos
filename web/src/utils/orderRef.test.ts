import { describe, expect, it } from 'vitest';
import { orderRef, orderRefShort, matchesOrderRef } from './orderRef';

const REF = 'CEN000261205K7M3PX';

describe('orderRef', () => {
  it('la referencia gana aunque haya número', () => {
    expect(orderRef({ reference: REF, number: 12 })).toBe(REF);
  });
  it('un pedido anterior se nombra por su número', () => {
    expect(orderRef({ reference: null, number: 12 })).toBe('#12');
    expect(orderRef({ dailyNumber: 7 })).toBe('#7');
  });
  it('nunca dice #0: los pedidos nuevos no tienen número', () => {
    expect(orderRef({ reference: null, number: 0 })).toBe('');
    expect(orderRef({})).toBe('');
  });
  it('los 6 del final para el tablero; el número viejo tal cual', () => {
    expect(orderRefShort({ reference: REF })).toBe('K7M3PX');
    expect(orderRefShort({ number: 12 })).toBe('#12');
  });
});

describe('matchesOrderRef', () => {
  it('encuentra por la referencia completa o por un pedazo, sin distinguir mayúsculas ni espacios', () => {
    for (const q of [REF, 'cen000261205k7m3px', 'k7m3px', ' K7M ', 'cen000 261205', '#K7M3PX']) {
      expect(matchesOrderRef({ reference: REF }, q)).toBe(true);
    }
  });
  it('menos de 3 caracteres no busca por referencia (todo coincidiría)', () => {
    expect(matchesOrderRef({ reference: REF }, 'k7')).toBe(false);
  });
  it('un pedido anterior se encuentra por su número, con o sin #', () => {
    expect(matchesOrderRef({ number: 12 }, '#12')).toBe(true);
    expect(matchesOrderRef({ number: 12 }, '12')).toBe(true);
    expect(matchesOrderRef({ number: 12 }, '1')).toBe(false);
  });
  it('un 0 no encuentra a los pedidos nuevos por su número', () => {
    expect(matchesOrderRef({ reference: REF, number: 0 }, '0')).toBe(false);
  });
});
