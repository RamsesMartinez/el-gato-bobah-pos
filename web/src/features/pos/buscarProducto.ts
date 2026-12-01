import type { MenuProduct } from '../../types/pos';
import { matchedAlias, normalize } from '../../utils/format';

// Buscar en la pantalla de venta, por nombre Y por código.
//
// El código importa por el flujo real del local: se toma el pedido en libreta y se transcribe en la
// tableta del mostrador, donde escribir es tocar un teclado en pantalla. Un código de tres o cuatro
// letras cuesta menos taps que bajar por categorías o que teclear el nombre completo.
//
// Las coincidencias por NOMBRE van primero: quien escribe "bone" busca el boneless, no un producto
// cuyo código casualmente lo contenga. Después las de otro nombre (spec 063): «café frío» trae «Ice
// Coffee», pero detrás de lo que se llama así.
export function buscarProductos(productos: MenuProduct[], busqueda: string): MenuProduct[] {
  // trim antes de normalizar: `normalize` no lo hace, y una búsqueda de puros espacios pasaría el
  // filtro sin coincidir con nada — la rejilla se vaciaría por un roce del dedo en el campo.
  const q = normalize(busqueda.trim());
  if (!q) return productos;

  const porNombre: MenuProduct[] = [];
  const porPalabras: MenuProduct[] = [];
  const porOtroNombre: MenuProduct[] = [];
  const porOpcion: MenuProduct[] = [];
  const porCodigo: MenuProduct[] = [];
  for (const p of productos) {
    if (normalize(p.name).includes(q)) porNombre.push(p);
    else if (tieneLasPalabras(p.name, busqueda)) porPalabras.push(p);
    else if (aliasCoincidente(p, busqueda)) porOtroNombre.push(p);
    else if (opcionCoincidente(p, busqueda) !== undefined) porOpcion.push(p);
    else if (p.sku && normalize(p.sku).includes(q)) porCodigo.push(p);
  }
  return [...porNombre, ...porPalabras, ...porOtroNombre, ...porOpcion, ...porCodigo];
}

// Las palabras del portal en otro orden o con otra puntuación (spec 100, FR-019): «Cheese Ottogi»
// encuentra «Ramen Cheese - Ottogi». Cada palabra buscada tiene que estar en el nombre.
function palabras(s: string): string[] {
  return normalize(s).split(/[^\p{L}\p{N}]+/u).filter(Boolean);
}

// Una palabra buscada cuenta si empieza una palabra del nombre; dos seguidas que en el nombre van
// pegadas («500 g» contra «(500g)») cuentan juntas. Sin juntarlas, «g» sola empataba con «gajo».
function tieneLasPalabras(nombre: string, busqueda: string): boolean {
  const buscadas = palabras(busqueda);
  if (buscadas.length < 2) return false;
  const del = palabras(nombre);
  const empieza = (b: string) => del.some((w) => w.startsWith(b));
  for (let i = 0; i < buscadas.length; i++) {
    const juntas = i + 1 < buscadas.length ? buscadas[i] + buscadas[i + 1] : null;
    if (juntas && empieza(juntas)) { i++; continue; }
    if (!empieza(buscadas[i])) return false;
  }
  return true;
}

// opcionCoincidente es la opción del producto por la que salió en la búsqueda («Nutella» en «Arma tu
// Crepa»): en Uber cada sabor es su propio producto y en el POS es una opción. La hoja la abre ya
// elegida. Nada si el producto salió por su nombre.
export function opcionCoincidente(p: MenuProduct, busqueda: string): number | undefined {
  const q = normalize(busqueda.trim());
  if (!q || normalize(p.name).includes(q) || tieneLasPalabras(p.name, busqueda)) return undefined;
  for (const g of p.groups ?? []) {
    for (const o of g.options) {
      const n = normalize(o.name);
      if (n.includes(q) || tieneLasPalabras(o.name, busqueda)) return o.id;
    }
  }
  return undefined;
}

const contiene = (texto: string, busqueda: string) => normalize(texto).includes(normalize(busqueda.trim()));

// aliasCoincidente es el otro nombre por el que salió un producto, para señalarlo en el tile; nada si
// salió por su nombre (o no salió).
export function aliasCoincidente(p: MenuProduct, busqueda: string): string | undefined {
  if (!busqueda.trim() || contiene(p.name, busqueda)) return undefined;
  return matchedAlias(p.altNames, busqueda, contiene);
}
