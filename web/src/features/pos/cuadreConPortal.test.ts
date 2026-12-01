import { describe, expect, it } from 'vitest';
import type { Menu, MenuProduct } from '../../types/pos';
import { diferenciaConPortal, preciosDeLaCuenta } from './cuadreConPortal';

// Spec 100 (opción A de las maquetas): la cuenta de plataforma dice cuánto se aleja del portal y
// enseña los precios de la plataforma que la explican.
const ramen = { id: 1, name: 'Ramen queso', price: '100', groups: [{ id: 9, options: [
  { id: 90, name: 'Mozzarella', priceDelta: '30', maxPerLine: 1 }, { id: 91, name: 'Catsup', priceDelta: '0', maxPerLine: 1 }] }] } as unknown as MenuProduct;
const papas = { id: 2, name: 'Papas gajo', price: '100', groups: [] } as unknown as MenuProduct;
const menu = {
  products: [ramen, papas], platforms: [{ id: 6, name: 'Uber Eats', markupPct: '0' }],
  platformPrices: { 6: { 1: '119' } }, platformModPrices: { 6: { 90: '39' } },
  platformSynced: { 6: { 2: '2026-11-30T10:00:00Z' } },
} as unknown as Menu;
const nuevos = [
  { productId: 1, name: 'Ramen queso', modifiers: [{ optionId: 90, name: 'Mozzarella', qty: 1, priceDelta: '39' }, { optionId: 91, name: 'Catsup', qty: 1, priceDelta: '0' }] },
  { productId: 2, name: 'Papas gajo', modifiers: [] },
  { productId: 1, name: 'Ramen queso', modifiers: [] },
];

describe('los precios de la plataforma en la cuenta', () => {
  it('cada producto una vez y cada opción con cargo, con su precio vigente', () => {
    const p = preciosDeLaCuenta(nuevos, menu, 6);
    expect(p.map((x) => [x.kind, x.id, x.vigente])).toEqual([['producto', 1, 119], ['opcion', 90, 39], ['producto', 2, 100]]);
    expect(p[1].en).toBe('Ramen queso');
  });

  it('lo que pone la plataforma conectada no se corrige aquí', () => {
    const p = preciosDeLaCuenta(nuevos, menu, 6);
    expect(p.find((x) => x.id === 2)?.loPoneLaPlataforma).toBe(true);
    expect(p.find((x) => x.id === 1)?.loPoneLaPlataforma).toBe(false);
  });
});

describe('la diferencia contra el portal', () => {
  it('positiva es de más, negativa de menos, cero cuadra; sin portal no hay', () => {
    expect(diferenciaConPortal(287, '269')).toBe(18);
    expect(diferenciaConPortal(118.4, '145')).toBe(-26.6);
    expect(diferenciaConPortal(269, '269.00')).toBe(0);
    expect(diferenciaConPortal(269, null)).toBeNull();
  });
});
