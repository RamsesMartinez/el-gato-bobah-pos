import { describe, expect, it } from 'vitest';
import { deliveryPlatforms, esPlataforma, platformBrand } from './marca';

describe('platformBrand', () => {
  // Los nombres vienen de la base de cada empresa, con la capitalización que alguien les puso.
  it.each([
    ['Uber Eats', 'Uber Eats', 'Ub', '#000000', '#06c167'],
    ['uber eats', 'Uber Eats', 'Ub', '#000000', '#06c167'],
    ['Didi', 'DiDi Food', 'Di', '#fc4c02', '#ffffff'],
    ['DIDI', 'DiDi Food', 'Di', '#fc4c02', '#ffffff'],
    ['Rappi', 'Rappi', 'Ra', '#ff441f', '#ffffff'],
  ])('%s se pinta como %s', (name, label, initials, bg, fg) => {
    expect(platformBrand(name)).toMatchObject({ label, initials, bg, fg });
  });

  it('una plataforma que no conoce conserva su nombre, sus dos primeras letras y un gris', () => {
    const b = platformBrand('Cornershop');
    expect(b.label).toBe('Cornershop');
    expect(b.initials).toBe('Co');
    expect(b.bg).not.toMatch(/fc4c02|ff441f|000000/);
  });

  // El fondo negro de Uber se pierde contra el tema oscuro sin un borde propio.
  it('todas llevan un borde que no es transparente', () => {
    for (const n of ['Uber Eats', 'Didi', 'Rappi', 'Otra']) {
      expect(platformBrand(n).border).toMatch(/^#/);
    }
  });
});

describe('deliveryPlatforms', () => {
  // «Propio» es reparto del propio negocio: no tiene app, ni tiendas, ni liquidaciones.
  it('deja fuera «Propio» se escriba como se escriba', () => {
    const ps = [{ id: 1, name: 'Uber Eats', markupPct: '0' }, { id: 2, name: 'propio', markupPct: '0' }, { id: 3, name: 'Propio', markupPct: '0' }];
    expect(deliveryPlatforms(ps).map((p) => p.id)).toEqual([1]);
  });

  // La franja de la tarjeta usa `accent`: el negro de Uber desaparece en el tema oscuro.
  it('el acento de la franja nunca es negro', () => {
    expect(platformBrand('Uber Eats').accent).toBe('#06c167');
    expect(platformBrand('Didi').accent).toBe('#fc4c02');
    expect(platformBrand('Rappi').accent).toBe('#ff441f');
    expect(platformBrand('Otra').accent).toBe('#71717a');
  });
});

describe('esPlataforma', () => {
  it('«Propio» es reparto del negocio, no plataforma; vacío tampoco', () => {
    expect(esPlataforma('Propio')).toBe(false);
    expect(esPlataforma(' propio ')).toBe(false);
    expect(esPlataforma('')).toBe(false);
    expect(esPlataforma(undefined)).toBe(false);
    expect(esPlataforma('Uber Eats')).toBe(true);
  });
});
