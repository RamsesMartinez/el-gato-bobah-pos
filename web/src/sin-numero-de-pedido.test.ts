import { describe, expect, it } from 'vitest';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve, sep } from 'node:path';

// NINGUNA PANTALLA NI PLANTILLA IMPRESA VUELVE A MOSTRAR EL «#N» DE UN PEDIDO (spec 104). El número
// por turno le decía al cliente cuántos pedidos iban; ahora se muestra la referencia, y el único que
// puede escribir «#N» (para un pedido anterior) es utils/orderRef.ts. Con los pedidos nuevos en
// número 0, el número tampoco sirve de llave de React: dos pedidos lo comparten.
//
// La guardia no depende del nombre de la variable: todo «#» pegado a un valor (`#${x}`, `#{x}` en JSX,
// '#' + x) truena salvo los de EXCEPCIONES, cada uno con su porqué.
const SRC = resolve(__dirname);
const PERMITIDO = join('utils', 'orderRef.ts');
const PROHIBIDO = [
  /#\$\{/,
  /#\{/,
  /['"`]#['"`]\s*\+/,
  /\b(Pedido|Venta|Ticket|Comanda)( agregado)? #/,
  /\b(Pedido|Venta|Ticket|Comanda)\b[^`]*\$\{[^}]*\b(order|pedido|sale|venta|lastOrder)\??\.(number|dailyNumber)\b/,
  /key=\{[^}]*\b(number|dailyNumber|numero)\b[^}]*\}/,
];

// Los «#» legítimos: no son un pedido. `archivo` es la ruta desde src/ y `linea` un pedazo de la
// línea; una excepción que ya no encuentra su línea truena, para que la lista no guarde permisos de
// código que ya no existe.
const EXCEPCIONES: { archivo: string; linea: string; porque: string }[] = [
  { archivo: 'features/caja/reporte.tsx', linea: 'abrir el turno #{data.explainedByNext.sessionId}', porque: 'id del turno de caja: es el folio del corte, no un pedido' },
  { archivo: 'features/caja/reporte.tsx', linea: 'Ver el turno #{data.explainedByNext.sessionId}', porque: 'id del turno de caja' },
  { archivo: 'features/caja/reporte.tsx', linea: '#{r.id} · {r.registerName}', porque: 'id del corte en la lista de cortes' },
  { archivo: 'features/caja/reporte.tsx', linea: 'Corte #{detailId}', porque: 'id del corte' },
  { archivo: 'features/caja/reporte.tsx', linea: 'Corte #{id}', porque: 'id del corte' },
  { archivo: 'features/caja/CorregirCorte.tsx', linea: 'Corregir el corte #{sessionId}', porque: 'id del corte' },
  { archivo: 'features/caja/CorreccionesDelCorte.tsx', linea: 'Revirtió la corrección #${a.reversesId}', porque: 'id de una corrección del corte' },
  { archivo: 'features/backoffice/articles/CostTrend.tsx', linea: 'url(#${gradId})', porque: 'referencia a un degradado del SVG, no texto' },
  { archivo: 'components/CatalogImage.tsx', linea: '#${familySymbol(family)}', porque: 'fragmento del sprite SVG, no texto' },
];

const aRuta = (r: string) => r.split(sep).join('/');

/** Las líneas de `texto` (del archivo `rel`) que arman «#» + valor y no son excepción; anota en `usadas` las excepciones que sí encontraron su línea. */
function hallazgosDeNumero(rel: string, texto: string, usadas = new Set<number>()): string[] {
  if (aRuta(rel) === aRuta(PERMITIDO)) return [];
  return texto.split('\n').flatMap((linea, i) => {
    if (!PROHIBIDO.some((re) => re.test(linea))) return [];
    const j = EXCEPCIONES.findIndex((e) => e.archivo === aRuta(rel) && linea.includes(e.linea));
    if (j >= 0) {
      usadas.add(j);
      return [];
    }
    return [`${aRuta(rel)}:${i + 1}: ${linea.trim()}`];
  });
}

function fuentes(dir: string): string[] {
  return readdirSync(dir).flatMap((nombre) => {
    const ruta = join(dir, nombre);
    if (statSync(ruta).isDirectory()) return nombre === 'consola' && dir === SRC ? [] : fuentes(ruta);
    if (!/\.(ts|tsx)$/.test(nombre) || /\.test\.(ts|tsx)$/.test(nombre)) return [];
    return [ruta];
  });
}

describe('número de pedido en pantalla', () => {
  it('ninguna pantalla ni plantilla arma «#N» fuera de utils/orderRef.ts', () => {
    const usadas = new Set<number>();
    const hallazgos = fuentes(SRC).flatMap((archivo) => hallazgosDeNumero(relative(SRC, archivo), readFileSync(archivo, 'utf8'), usadas));
    expect(hallazgos, 'usa orderRef(o) / orderRefShort(o); si no es un pedido, agrégalo a EXCEPCIONES con su porqué').toEqual([]);
    const viejas = EXCEPCIONES.filter((_, j) => !usadas.has(j)).map((e) => `${e.archivo}: ${e.linea}`);
    expect(viejas, 'excepciones que ya no encuentran su línea: bórralas').toEqual([]);
  });

  it('truena con un «#» de pedido aunque la variable no se llame number', () => {
    for (const linea of [
      'const t = `Orden #${o.folio}`;',
      '<Text>#{pedido.seq}</Text>',
      "const t = '#' + venta.consecutivo;",
      '<Heading>Pedido #{o.n}</Heading>',
      'return `#${String(x.turnNumber)}`;',
    ]) {
      expect(hallazgosDeNumero('features/pos/Nueva.tsx', linea), linea).toHaveLength(1);
    }
  });

  it('no truena con la referencia ni con los «#» de la lista de excepciones', () => {
    for (const linea of ['<Text>{orderRef(o)}</Text>', 'const color = "#ff8800";', 'href="#contenido"']) {
      expect(hallazgosDeNumero('features/pos/Nueva.tsx', linea), linea).toEqual([]);
    }
    expect(hallazgosDeNumero('features/caja/reporte.tsx', '<Heading as="h3" size="md">Corte #{detailId}</Heading>')).toEqual([]);
    // Una excepción vale solo en su archivo.
    expect(hallazgosDeNumero('features/pos/Nueva.tsx', '<Heading>Corte #{detailId}</Heading>')).toHaveLength(1);
    expect(hallazgosDeNumero('utils/orderRef.ts', 'return n > 0 ? `#${n}` : "";')).toEqual([]);
  });
});
