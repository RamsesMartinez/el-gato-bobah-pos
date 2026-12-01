import { describe, expect, it } from 'vitest';
import { nombresDeOpciones } from './nombresDeOpciones';

// Spec 100, FR-021: un ramen con la mozzarella incluida y otra extra se leía «Mozarella - Ramen ·
// Mozarella - Ramen», y nadie distinguía cuál era cuál (medido el 2026-12-01).
describe('el nombre de una opción que se repite en el renglón', () => {
  it('la que cuesta se lee «Extra:»', () => {
    expect(nombresDeOpciones([
      { name: 'Mozarella', priceDelta: '0', group: 'Ingrediente incluido' },
      { name: 'Mozarella', priceDelta: '30', group: 'Ingrediente extra' },
    ])).toEqual(['Mozarella', 'Extra: Mozarella']);
  });

  it('si las dos valen lo mismo, cada una lleva su grupo', () => {
    expect(nombresDeOpciones([
      { name: 'Catsup', priceDelta: '0', group: 'Aderezo 1' },
      { name: 'Catsup', priceDelta: '0', group: 'Aderezo 2' },
    ])).toEqual(['Aderezo 1: Catsup', 'Aderezo 2: Catsup']);
  });

  it('un nombre que no se repite queda igual', () => {
    expect(nombresDeOpciones([{ name: 'Catsup', priceDelta: '0' }, { name: 'Queso extra', priceDelta: '20' }]))
      .toEqual(['Catsup', 'Queso extra']);
  });
});

it('si cuestan las dos, cada una con su grupo', () => {
  expect(nombresDeOpciones([
    { name: 'Queso', priceDelta: '10', group: 'Extra chico' },
    { name: 'Queso', priceDelta: '30', group: 'Extra grande' },
  ])).toEqual(['Extra chico: Queso', 'Extra grande: Queso']);
});
