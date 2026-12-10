import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

// LOS CONTROLES NUEVOS DE LA CONSOLA MIDEN 44 PX Y NO SE ESTIRAN (spec 106). consola.css tiene
// `button { width: 100% }` global: un botón nuevo que no declare `width: auto` sale del ancho de la
// pantalla, y uno sin `min-height` vuelve a los 30 px de los chips del mapa de uso.
const css = readFileSync(resolve(__dirname, 'consola.css'), 'utf8');

function reglas(selector: string): string {
  const re = new RegExp(`(^|\\n)\\s*${selector.replace('.', '\\.')}\\s*\\{([^}]*)\\}`, 'g');
  return [...css.matchAll(re)].map((m) => m[2]).join(';');
}

describe('consola.css', () => {
  for (const clase of ['.nav-consola button', '.avisos-filtro', '.avisos-abrir', '.avisos-boton', '.avisos-opcion']) {
    it(`${clase} mide al menos 44 px y no hereda el ancho completo`, () => {
      const r = reglas(clase);
      expect(r, `no hay regla para ${clase}`).not.toBe('');
      expect(r).toMatch(/min-height:\s*(4[4-9]|[5-9]\d)px/);
      if (clase !== '.avisos-abrir') expect(r).toMatch(/width:\s*auto/);
    });
  }
});
