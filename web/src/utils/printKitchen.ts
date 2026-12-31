import { nombresDeOpciones } from './nombresDeOpciones';
import type { ReceiptOrder } from '../types/pos';
import { soloHora, textoProgramado } from './horaDelNegocio';
import { DEFAULT_TIMEZONE } from './zonaPorDefecto';
import { printableLines } from './printableLines';
import { orderRef } from './orderRef';

// La comanda de cocina: el papel que reemplaza a la libreta.
//
// Es OTRO documento que el ticket del cliente, no el mismo con menos cosas. Lleva folio grande, qué
// preparar y las notas; NO lleva precios ni total. Si llevara importes y alguien se lo entregara al
// cliente, se volvería un comprobante que el negocio no emitió.
//
// Los adicionales sin costo SÍ salen, al revés que en el ticket del cliente: "sin cebolla" no
// cuesta y es justo lo que cambia cómo se prepara el plato. El ajuste que los oculta existe para
// acortar el papel del cliente, no el de cocina.

function esc(s: string): string {
  return s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c] as string);
}

// ANCHO_COMANDA: los píxeles que quedan para el folio en un rollo de 58 mm.
//
// 58 mm menos los 4 mm de margen por lado son 50 mm, que a 96 dpi son ~189 px. Courier New avanza
// ~0.6 em por carácter, así que un nombre de N letras pide 0.6 × N × tamaño.
const ANCHO_COMANDA = 189;
const AVANCE = 0.6;
const TAMANO_FOLIO = 46;

// tamanoDelFolio decide de qué tamaño se imprime el nombre del pedido.
//
// Los animales caben todos a 46 px, pero las razas de gato no: "Colorpoint Shorthair" a ese tamaño
// se sale del rollo y la impresora la corta — el operador se queda con "Colorpoi" y el papel no
// sirve para cantar el pedido. Se mide la palabra MÁS LARGA porque es la única que no se puede
// partir: el resto envuelve solo.
//
// Se encoge el papel y no la lista a propósito: recortar "Colorpoint Shorthair" a "Colorpoint" la
// convierte en otra raza.
export function tamanoDelFolio(nombre: string): number {
  const masLarga = nombre.split(/[\s-]+/).reduce((n, p) => Math.max(n, p.length), 0);
  if (masLarga === 0) return TAMANO_FOLIO;
  // Piso de 16: la referencia de 18 caracteres (spec 104) a 18 px medía 194 de 189 y perdía su final,
  // que es lo que distingue al pedido.
  return Math.max(16, Math.min(TAMANO_FOLIO, Math.floor(ANCHO_COMANDA / (AVANCE * masLarga))));
}

// `soloLineas` limita el papel a esos renglones: es la comanda de un AGREGADO.
//
// Cocina ya está preparando lo anterior, así que reimprimir el pedido entero la haría preparar dos
// veces lo mismo. El folio es el mismo en los dos papeles: es con lo que los junta.
export function buildKitchenHtml(order: ReceiptOrder, soloLineas?: number[], zona?: string): string {
  const hora = new Date(order.openedAt);
  // La hora del NEGOCIO, no la de la tableta: dos estaciones con el reloj distinto sacarían
  // comandas con horas distintas del mismo pedido, y cocina las junta por hora.
  const horaTxt = Number.isNaN(hora.getTime()) ? '' : soloHora(hora, zona ?? DEFAULT_TIMEZONE);

  const esAgregado = soloLineas !== undefined && soloLineas.length > 0;
  const vivos = printableLines(order.lines);
  const aImprimir = esAgregado
    ? vivos.filter((l) => l.id !== undefined && soloLineas.includes(l.id))
    : vivos;

  const lineas = aImprimir
    .map((l) => {
      const nombres = nombresDeOpciones(l.modifiers ?? []);
      const mods = (l.modifiers ?? [])
        .map((m, i) => `<div class="mod">+ ${esc(nombres[i])}${m.quantity > 1 ? ` x${m.quantity}` : ''}</div>`)
        .join('');
      const nota = l.notes ? `<div class="nota">${esc(l.notes)}</div>` : '';
      const alergia = l.allergy ? `<div class="alergia">ALERGIA: ${esc(l.allergy)}</div>` : '';
      return `<div class="linea"><div class="prod">${l.quantity}x ${esc(l.productName)}</div>${mods}${nota}${alergia}</div>`;
    })
    .join('');

  const instrucciones = order.notes ? `<div class="instrucciones">INSTRUCCIONES: ${esc(order.notes)}</div>` : '';
  // Contra la hora del pedido y no la de ahora: reimprimirla otro día no cambia el papel.
  const programado = textoProgramado(order, zona ?? DEFAULT_TIMEZONE, order.openedAt);
  const paraCuando = programado ? `<div class="programado">${esc(programado)}</div>` : '';
  const quien = order.customerName ? `<div class="quien">${esc(order.customerName)}</div>` : '';

// Tipografía grande y de ancho fijo: se lee de lejos, con las manos ocupadas y bajo la luz de una
  // cocina. El folio es lo más grande del papel porque es con lo que se canta el pedido.
  return `<!doctype html><html><head><meta charset="utf-8"><title>Comanda ${esAgregado ? 'agregado ' : ''}${esc(orderRef(order))}</title>
<style>
  @page { margin: 4mm; }
  body { font-family: 'Courier New', monospace; font-size: 15px; margin: 0; }
  .folio { font-size: ${tamanoDelFolio(order.folioName || orderRef(order))}px; font-weight: 800; line-height: 1.05; }
  /* Negro y grueso: la térmica imprime a 1 bit, y un gris sale como puntos salteados. */
  .num { font-size: 15px; font-weight: 800; color: #000; }
  .cab { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline;
         border-bottom: 2px dashed #000; padding-bottom: 6px; margin-bottom: 8px; }
  .hora { font-size: 16px; margin-left: auto; white-space: nowrap; }
  .quien { font-size: 18px; font-weight: 700; margin-bottom: 8px; }
  .linea { margin-bottom: 10px; }
  .prod { font-size: 20px; font-weight: 700; }
  .mod { font-size: 16px; padding-left: 14px; }
  .nota { font-size: 16px; font-weight: 700; padding-left: 14px; text-transform: uppercase; }
  /* La alergia sale como un renglón más bajo su platillo, sin resaltar (dueño, 2026-12-11): también
     se imprime en papel térmico. El énfasis vive en la pantalla. */
  .alergia { font-size: 16px; font-weight: 700; padding-left: 14px; text-transform: uppercase; }
  .programado { font-size: 18px; font-weight: 800; border: 2px solid #000; padding: 3px 6px; margin-bottom: 8px; }
  .instrucciones { font-size: 16px; font-weight: 700; border: 2px solid #000; padding: 3px 6px; margin-bottom: 8px; }
  /* Lo primero que se lee del papel: sin esto, cocina no distingue un agregado de un pedido nuevo
     con el mismo nombre y prepara dos veces. */
  .agregado { font-size: 22px; font-weight: 800; letter-spacing: 2px; }
</style></head><body>
<div class="cab">
  <div>
    ${esAgregado ? '<div class="agregado">AGREGADO</div>' : ''}
    <div class="folio">${esc(order.folioName || orderRef(order))}</div>
    ${order.folioName && orderRef(order) ? `<div class="num">${esc(orderRef(order))}</div>` : ''}
    ${order.platformName && order.platformDisplayId ? `<div class="num">${esc(order.platformName)} · ${esc(order.platformDisplayId)}</div>` : ''}
  </div>
  <div class="hora">${horaTxt}</div>
</div>
${paraCuando}${quien}${instrucciones}${lineas}
</body></html>`;
}
