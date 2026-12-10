import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';

// EL CLIENTE NUNCA VE «PRUEBA» NI «PRUEBAS» (spec 107, FR de textos; R9).
//
// Lo que es de prueba es asunto de quien instala el sistema, no de quien opera el negocio: una
// etiqueta «Pruebas» en la pantalla de un cliente que paga se lee como un producto a medias. La
// ayuda de credenciales ya la traía dos veces. Se revisan los textos de las pantallas de plataformas
// y de la franja de pedidos entrantes; los comentarios no cuentan, los literales sí.
const CARPETAS = ['src/features/plataformas', 'src/shared/entrantes'];

function archivos(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    if (statSync(p).isDirectory()) return archivos(p);
    return /\.tsx?$/.test(n) && !/\.test\.tsx?$/.test(n) ? [p] : [];
  });
}

// sinComentarios quita `/* … */` (también los de JSX) y `// …` que no estén dentro de una URL.
function sinComentarios(src: string): string {
  return src.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1');
}

test('ningún texto de las pantallas de plataformas dice «Prueba» o «Pruebas»', () => {
  const hallazgos = CARPETAS.flatMap(archivos).flatMap((f) =>
    sinComentarios(readFileSync(f, 'utf8'))
      .split('\n')
      .filter((l) => /\bPruebas?\b/.test(l))
      .map((l) => `${f}: ${l.trim()}`));
  expect(hallazgos, 'quita «Prueba»/«Pruebas» de estos textos: el cliente no los ve').toEqual([]);
});

test('el revisor ve un texto con «Pruebas» y no un comentario', () => {
  expect(/\bPruebas?\b/.test(sinComentarios("const a = 'Pruebas (Testing)';"))).toBe(true);
  expect(/\bPruebas?\b/.test(sinComentarios('// Pruebas en un comentario\nconst a = 1;'))).toBe(false);
  expect(/\bPruebas?\b/.test(sinComentarios('{/* Pruebas */}<Text>Hola</Text>'))).toBe(false);
});
