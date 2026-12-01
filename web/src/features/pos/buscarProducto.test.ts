import { describe, expect, it } from 'vitest';
import { aliasCoincidente, buscarProductos, opcionCoincidente } from './buscarProducto';
import type { MenuProduct } from '../../types/pos';

const p = (id: number, name: string, sku: string | null): MenuProduct =>
  ({ id, name, sku, description: null, price: '0', cost: '0', margin: '0', categoryId: 1,
     type: 'simple', favorite: false, imageUrl: null, trackStock: false, groups: [] });

const catalogo = [
  p(1, 'Papas Fritas - Corte Recto - CH (170g)', 'PAP_CH'),
  p(2, 'Boneless J', 'BONE_J'),
  p(3, 'Alitas BBQ', null),
  p(4, 'Café americano', null),
];

describe('buscar un producto en la pantalla de venta', () => {
  it('encuentra por nombre', () => {
    expect(buscarProductos(catalogo, 'bone').map((x) => x.id)).toEqual([2]);
  });

  // Quien transcribe de una libreta en una tableta táctil escribe tres letras en el teclado de
  // pantalla; los códigos son más cortos que los nombres.
  it('encuentra por código', () => {
    expect(buscarProductos(catalogo, 'PAP_CH').map((x) => x.id)).toEqual([1]);
    expect(buscarProductos(catalogo, 'pap').map((x) => x.id)).toEqual([1]);
  });

  // Sin acentos ni mayúsculas: nadie escribe "Café" con acento en el teclado de pantalla mientras
  // hay cinco pedidos en la libreta.
  it('ignora acentos y mayúsculas', () => {
    expect(buscarProductos(catalogo, 'CAFE').map((x) => x.id)).toEqual([4]);
  });

  // Un producto sin código no puede reventar la búsqueda: la mayoría del catálogo migrado no tiene.
  it('un producto sin código no estorba', () => {
    expect(buscarProductos(catalogo, 'alitas').map((x) => x.id)).toEqual([3]);
  });

  // El nombre gana al código: quien escribe "bone" busca el boneless, no un producto cuyo código
  // casualmente lo contenga.
  it('lo que coincide por nombre sale primero', () => {
    const conRuido = [...catalogo, p(5, 'Refresco', 'BONE_REF')];
    expect(buscarProductos(conRuido, 'bone').map((x) => x.id)).toEqual([2, 5]);
  });

  it('sin búsqueda devuelve todo', () => {
    expect(buscarProductos(catalogo, '  ')).toHaveLength(4);
  });
});

// Spec 063: los nombres alternativos.
describe('buscar por otro nombre', () => {
  const conAlt = (id: number, name: string, altNames: string[], sku: string | null = null): MenuProduct =>
    ({ ...p(id, name, sku), altNames });
  const menu = [
    conAlt(10, 'Ice Coffee', ['Café helado', 'Café frío']),
    conAlt(11, 'Café frío de olla', []),
    conAlt(12, 'Malteada', [], 'FRIO1'),
    p(13, 'Té verde', null),
  ];

  it('nombre primero, luego otro nombre, luego código', () => {
    expect(buscarProductos(menu, 'frio').map((x) => x.id)).toEqual([11, 10, 12]);
  });
  it('sin acentos ni mayúsculas', () => {
    expect(buscarProductos(menu, 'CAFÉ FRÍO').map((x) => x.id)).toEqual([11, 10]);
  });
  it('un error de dedo no coincide', () => {
    expect(buscarProductos(menu, 'cafe fiio').map((x) => x.id)).toEqual([]);
  });
  it('dice qué otro nombre coincidió: el primero en el orden capturado', () => {
    expect(aliasCoincidente(menu[0], 'café')).toBe('Café helado');
    expect(aliasCoincidente(menu[0], 'helad')).toBe('Café helado');
    expect(aliasCoincidente(menu[0], 'frío')).toBe('Café frío');
  });
  it('si coincide el nombre no señala otro nombre', () => {
    expect(aliasCoincidente(conAlt(14, 'Café frío', ['Café helado']), 'café')).toBeUndefined();
  });
});

// Spec 100, FR-019: el portal nombra distinto. Medido el 2026-12-01: buscar «ramen» no encontraba
// «Cheese - Ottogi», y en Uber cada crepa va por sabor mientras el POS vende «Arma tu Crepa».
describe('buscar con las palabras del portal', () => {
  const conSabores = (id: number, name: string, sabores: string[]): MenuProduct => ({
    ...p(id, name, null),
    groups: [{ id: 50 + id, name: 'Sabor', min: 1, max: 1, options: sabores.map((s, i) => ({ id: id * 100 + i, name: s, priceDelta: '0', maxPerLine: 1 })) }],
  } as unknown as MenuProduct);
  const menu = [
    p(10, 'Ramen Cheese - Ottogi', null),
    conSabores(11, 'Arma tu Crepa', ['Nutella', 'Cajeta']),
    p(12, 'Papas Corte Recto J (500g)', null),
  ];

  it('las palabras en otro orden y con otra puntuación', () => {
    expect(buscarProductos(menu, 'cheese ottogi').map((x) => x.id)).toEqual([10]);
    expect(buscarProductos(menu, 'papas recto').map((x) => x.id)).toEqual([12]);
  });

  it('por el sabor, que es una opción del producto', () => {
    expect(buscarProductos(menu, 'nutella').map((x) => x.id)).toEqual([11]);
    expect(opcionCoincidente(menu[1], 'nutella')).toBe(1100);
  });

  it('el nombre del producto gana a la opción', () => {
    expect(opcionCoincidente(menu[0], 'ramen')).toBeUndefined();
  });

  // Prueba con usuario nuevo (2026-12-01): el nombre del portal de DiDi «Papas Corte Recto J 500 g»
  // no encontraba «(500g)», y «papas 500 g» traía el corte gajo solo porque «gajo» empieza con g.
  it('las palabras pegadas en el nombre se juntan', () => {
    const papas = [p(20, 'Papas Fritas - Corte Recto J (500g)', null), p(21, 'Papas Fritas - Corte Gajo (380g)', null)];
    expect(buscarProductos(papas, 'Papas Corte Recto J 500 g').map((x) => x.id)).toEqual([20]);
    expect(buscarProductos(papas, 'papas 500 g').map((x) => x.id)).toEqual([20]);
  });
});
