import { describe, expect, it } from 'vitest';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

// NINGUNA PANTALLA NI PLANTILLA IMPRESA VUELVE A MOSTRAR EL «#N» DE UN PEDIDO (spec 104). El número
// por turno le decía al cliente cuántos pedidos iban; ahora se muestra la referencia, y el único que
// puede escribir «#N» (para un pedido anterior) es utils/orderRef.ts. Con los pedidos nuevos en
// número 0, el número tampoco sirve de llave de React: dos pedidos lo comparten.
const SRC = resolve(__dirname);
const PERMITIDO = join('utils', 'orderRef.ts');
const PROHIBIDO = [
  /#\$\{[^}]*\b(number|dailyNumber|numero)\b/,
  /#\{[^}]*\b(number|dailyNumber|numero)\b/,
  /['"`]#['"`]\s*\+/,
  /\b(Pedido|Venta|Ticket|Comanda)( agregado)? #/,
  /\b(Pedido|Venta|Ticket|Comanda)\b[^`]*\$\{[^}]*\b(order|pedido|sale|venta|lastOrder)\??\.(number|dailyNumber)\b/,
  /key=\{[^}]*\b(number|dailyNumber|numero)\b[^}]*\}/,
];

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
    const hallazgos = fuentes(SRC)
      .filter((archivo) => relative(SRC, archivo) !== PERMITIDO)
      .flatMap((archivo) => readFileSync(archivo, 'utf8').split('\n')
        .map((linea, i) => ({ linea, i }))
        .filter(({ linea }) => PROHIBIDO.some((re) => re.test(linea)))
        .map(({ linea, i }) => `${relative(SRC, archivo)}:${i + 1}: ${linea.trim()}`));
    expect(hallazgos, 'usa orderRef(o) / orderRefShort(o) de utils/orderRef.ts').toEqual([]);
  });
});
