import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

// Un solo estilo (constitución): el aviso va con el token semántico del tema o con `Badge`, no con un
// tono fijo de la paleta que en tema oscuro se lee mal y en otra pantalla es otro naranja.
test('las pantallas de plataformas no pintan texto con un tono fijo de la paleta', () => {
  const dir = 'src/features/plataformas';
  const hallazgos = readdirSync(dir)
    .filter((n) => n.endsWith('.tsx') && !n.endsWith('.test.tsx'))
    .flatMap((n) => readFileSync(join(dir, n), 'utf8').split('\n')
      .filter((l) => /color=\{?[^}\n]*'(orange|red|green|yellow)\.\d{3}'/.test(l) || /color="(orange|red|green|yellow)\.\d{3}"/.test(l))
      .map((l) => `${n}: ${l.trim()}`));
  expect(hallazgos).toEqual([]);
});
