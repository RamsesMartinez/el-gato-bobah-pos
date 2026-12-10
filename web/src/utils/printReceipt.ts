import type { PaymentView, ReceiptLine, ReceiptOrder } from '../types/pos';
import { fechaYHora } from './horaDelNegocio';
import { DEFAULT_TIMEZONE } from './zonaPorDefecto';
import { money } from './format';
import { printableLines } from './printableLines';
import { orderRef } from './orderRef';

const SERVICE: Record<string, string> = {
  mostrador: 'Mostrador',
  para_llevar: 'Para llevar',
  domicilio: 'Domicilio',
};

// Escapa datos controlados por el usuario (nombres de producto/cliente, modificadores)
// antes de interpolarlos en el HTML del ticket. Sin esto, un nombre malicioso ejecuta
// JS en la ventana same-origin del ticket (acceso a window.opener → token en localStorage).
function esc(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

// TicketBusinessInfo es la identidad del negocio tal como sale en el encabezado. Los opcionales
// llegan como string vacío (no null) y su renglón simplemente no se imprime.
export interface TicketBusinessInfo {
  businessName: string;
  address: string;
  phone: string;
  headerNote: string;
  footerNote: string;
  // Data URI, NUNCA una URL remota. Dos razones: la CSP de producción es `img-src 'self' data:` y
  // la API vive en otro dominio, así que un <img src="https://api…"> queda bloqueado solo en el
  // sitio publicado; y una carga de red puede no haber terminado cuando se dispara print(), que
  // saca el ticket con un hueco blanco donde iba el logo. Vacío = sin logo.
  logoDataUri: string;
  // La zona del negocio. Va en la identidad y no como parámetro suelto porque es lo mismo que el
  // nombre y el domicilio: parte de quién emite el papel. Sin ella, el ticket que se lleva el
  // cliente lleva la hora de la tableta que lo imprimió.
  timezone: string;
}

// paymentRows arma los renglones de lo que cubrió UN pago. La cantidad y el importe salen de la
// cobertura que asignó el servidor, nunca de recalcular el renglón: con descuento o con piezas
// sueltas, cantidad × unitario no es lo que esa persona pagó.
//
// Los adicionales van sin cifra: su costo ya está dentro del importe de la cobertura, y repetirlo
// abajo haría que el papel sumara más de lo que se cobró.
function paymentRows(
  order: ReceiptOrder,
  payment: PaymentView,
  printFreeModifiers: boolean | undefined,
): string {
  const lines = order.lines ?? [];
  return payment.lines
    .map((c) => {
      const l = lines.find((x) => x.id === c.lineId);
      if (!l) return '';
      const mods = (l.modifiers ?? [])
        .filter((m) => printFreeModifiers !== false || Number(m.priceDelta) !== 0 || order.platformName)
        .map((m) => `<tr><td class="mod">+ ${esc(m.name)}${m.quantity > 1 ? ` x${m.quantity}` : ''}</td><td class="r mod"></td></tr>`)
        .join('');
      return `<tr><td>${esc(String(Number(c.qty)))}x ${esc(l.productName)}</td>` +
             `<td class="r">${money(c.amount)}</td></tr>${mods}${platformNote(order, l)}`;
    })
    .join('');
}

// platformNote imprime la nota del renglón en el ticket de un pedido que entró por la API de una
// plataforma: ahí van las opciones sin pareja en el catálogo y la instrucción del cliente
// («Nota: sin popote»), que no tienen otro lugar. En un pedido del POS la nota es para cocina y el
// ticket del cliente no la lleva.
function platformNote(order: ReceiptOrder, l: ReceiptLine): string {
  if (!order.platformName || !l.notes) return '';
  return `<tr><td class="mod">${esc(l.notes)}</td><td class="r mod"></td></tr>`;
}

// buildReceiptHtml arma el HTML del ticket (función pura y testeable). Todo string de
// datos pasa por esc(); los numéricos van por money() y son seguros.
//
// Con `payment` sale el ticket de ESE pago de una cuenta dividida. `outstanding` es lo que el
// pedido sigue debiendo y solo se imprime en ese ticket: en el del pedido completo ya lo dice
// PAGADO o POR COBRAR.
export function buildReceiptHtml(
  order: ReceiptOrder & { outstanding?: string },
  business: TicketBusinessInfo,
  opts: {
    reprint?: boolean; sample?: boolean; preCuenta?: boolean; printFreeModifiers?: boolean;
    payment?: PaymentView;
  } = {},
): string {
  if (opts.payment) return receiptShell(order, business, opts, paymentBody(order, opts.payment, opts.printFreeModifiers));
  // El renglón del producto muestra su BASE (cantidad × unitario) y cada adicional con costo lleva
  // el suyo debajo, así los números suman a la vista. Antes el renglón traía el total con los
  // extras adentro y el cliente no tenía cómo explicarse por qué pagó de más.
  const rows = printableLines(order.lines)
    .map((l) => {
      const qty = Number(l.quantity) || 0;
      const unit = Number(l.unitPrice) || 0;
      const mods = (l.modifiers ?? [])
        .map((m) => {
          const delta = Number(m.priceDelta) || 0;
          const veces = m.quantity > 1 ? ` x${m.quantity}` : '';
          // Sin costo: se lista sin cifra. La ausencia de número es lo que hace que los que sí
          // cuestan salten a la vista, y el negocio puede apagarlos para no alargar el papel.
          if (delta === 0) {
            // Las de un pedido de plataforma entran sin precio porque el del platillo ya las trae: no
            // son «adicionales sin costo», y apagarlas dejaba el renglón sin lo que el cliente pidió.
            if (opts.printFreeModifiers === false && !order.platformName) return '';
            return `<tr><td class="mod">+ ${esc(m.name)}${veces}</td><td class="r mod"></td></tr>`;
          }
          const importe = delta * m.quantity * qty;
          return `<tr><td class="mod">+ ${esc(m.name)}${veces} @${money(delta)}</td>` +
                 `<td class="r mod">${money(importe)}</td></tr>`;
        })
        .join('');
      return `<tr><td>${l.quantity}x ${esc(l.productName)} @${money(unit)}</td>` +
             `<td class="r">${money(qty * unit)}</td></tr>${mods}${platformNote(order, l)}`;
    })
    .join('');

  // Desglose cuando hubo envío O descuento: sin él, el cliente suma los renglones del papel, le da
  // otra cifra que el total, y quien atiende no tiene con qué explicarlo.
  //
  // Cada renglón aparece SOLO si existe. Un "Descuento $0.00" impreso en cada ticket enseña a no
  // leer esa zona del papel, que es justo donde vive el dinero.
  const envioImpreso = Number(order.deliveryFee) > 0;
  const descuentoImpreso = Number(order.discount) > 0;
  const totalsHead = envioImpreso || descuentoImpreso
    ? `<tr><td>Subtotal</td><td class="r">${money(order.subtotal)}</td></tr>` +
      (descuentoImpreso ? `<tr><td>Descuento</td><td class="r">-${money(order.discount)}</td></tr>` : '') +
      (envioImpreso ? `<tr><td>Envío</td><td class="r">${money(order.deliveryFee)}</td></tr>` : '')
    : '';

  return receiptShell(order, business, opts, `
  <hr/>
  <table>${rows}</table>
  <hr/>
  <table>${totalsHead}<tr><td class="total">TOTAL</td><td class="r total">${money(order.total)}</td></tr></table>
  ${opts.preCuenta ? '' : `<div class="center muted" style="margin-top:8px">${order.paid ? 'PAGADO' : 'POR COBRAR'}</div>`}`);
}

// paymentBody es el cuerpo del ticket de un pago: qué pago fue, lo que cubrió, con qué se pagó y
// cuánto le queda al pedido. Sin el total del pedido a propósito: en la mano de quien pagó un
// platillo, esa cifra se lee como lo que él pagó.
function paymentBody(order: ReceiptOrder & { outstanding?: string }, payment: PaymentView, printFreeModifiers?: boolean): string {
  const rows = paymentRows(order, payment, printFreeModifiers);
  const tip = Number(payment.tip) > 0;
  const owed = order.outstanding === undefined ? null : Number(order.outstanding);
  const footer = owed === null
    ? ''
    : owed > 0
      ? `Del pedido quedan por pagar ${money(order.outstanding as string)}`
      : 'PEDIDO PAGADO';
  return `
  <div class="center reprint">Pago ${payment.number}</div>
  ${payment.split ? `<div class="center muted">Parte ${payment.split.part} de ${payment.split.of}</div>` : ''}
  <hr/>
  ${rows ? `<table>${rows}</table><hr/>` : ''}
  <table>
    <tr><td class="total">PAGO</td><td class="r total">${money(payment.amount)}</td></tr>
    ${tip ? `<tr><td>Propina</td><td class="r">${money(payment.tip)}</td></tr>` : ''}
    <tr><td>${esc(payment.methodName)}</td><td class="r"></td></tr>
  </table>
  ${footer ? `<div class="center muted" style="margin-top:8px">${footer}</div>` : ''}`;
}

// Geometría del documento del ticket. El cuerpo es content-box: mide RECEIPT_BODY_MM MÁS su relleno
// lateral, 88 mm en total, no los 80 mm del papel. Al imprimir, Chromium encoge el documento al
// ancho del papel y sale completo: medido el 2026-11-12 imprimiendo a PDF con Chromium en papel de
// 80 y de 72 mm, el último importe termina a 3.5 y 3.1 mm del borde. No medido con el controlador de
// la térmica. La vista previa tiene que reservar el ancho entero o recorta la columna de importes
// (#233). Se exporta para que el marco de la vista previa salga de aquí y no de
// una copia del número.
const RECEIPT_BODY_MM = 80;
const RECEIPT_SIDE_PADDING_MM = 4;
export const RECEIPT_DOCUMENT_PX = Math.ceil(((RECEIPT_BODY_MM + 2 * RECEIPT_SIDE_PADDING_MM) * 96) / 25.4);

// receiptShell es lo que comparten el ticket del pedido y el de un pago: identidad del negocio,
// datos del pedido, marcas y pie.
function receiptShell(
  order: ReceiptOrder,
  business: TicketBusinessInfo,
  opts: { reprint?: boolean; sample?: boolean; preCuenta?: boolean },
  body: string,
): string {
  return `<!doctype html><html><head><meta charset="utf-8"><title>Ticket ${esc(orderRef(order))}</title>
<style>
  @page { size: 80mm auto; margin: 0; }
  /* Todo en negro puro y en negritas: la térmica imprime a 1 bit, así que un gris no sale gris —
     sale como un patrón de puntos salteados que se lee desvaído, y un trazo delgado se pierde
     entre los puntos. La jerarquía se hace con tamaño y espaciado, nunca con color. */
  body { width: ${RECEIPT_BODY_MM}mm; margin: 0; padding: 6mm ${RECEIPT_SIDE_PADDING_MM}mm; font-family: 'Courier New', monospace; font-size: 13px; font-weight: bold; color: #000; }
  h1 { font-size: 17px; text-align: center; margin: 0 0 2px; }
  .center { text-align: center; }
  .muted { color: #000; font-size: 12px; }
  /* pre-line: los textos del negocio son bloques de varios renglones (el aviso de "sin valor
     fiscal" y sus datos de facturación). Sin esto el HTML colapsa los saltos y sale un párrafo
     corrido que nadie lee. */
  .note { margin: 3px 0; white-space: pre-line; }
  hr { border: none; border-top: 1px dashed #000; margin: 6px 0; }
  table { width: 100%; border-collapse: collapse; }
  td { vertical-align: top; padding: 2px 0; }
  .r { text-align: right; white-space: nowrap; }
  .mod { font-size: 11px; padding-left: 8px; }
  .total { font-size: 15px; font-weight: bold; }
  .logo { display: block; margin: 0 auto 4px; max-width: 40mm; max-height: 20mm; }
  .reprint { font-weight: bold; letter-spacing: 1px; margin: 4px 0; }
  /* La referencia (spec 104) en su renglón y más grande: el cliente la dicta para reclamar o
     facturar. A 16 px con 1 px entre letras sus 18 caracteres miden ~50 mm: una línea en el cuerpo de
     80 mm. */
  .ref { font-size: 16px; letter-spacing: 1px; margin: 2px 0; }
</style></head><body>
  ${business.logoDataUri ? `<img class="logo" src="${esc(business.logoDataUri)}" alt=""/>` : ''}
  <h1>${esc(business.businessName)}</h1>
  ${business.address ? `<div class="center muted">${esc(business.address)}</div>` : ''}
  ${business.phone ? `<div class="center muted">Tel. ${esc(business.phone)}</div>` : ''}
  ${business.headerNote ? `<div class="center note">${esc(business.headerNote)}</div>` : ''}
  ${order.folioName ? `<div class="center muted">${esc(order.folioName)}</div>` : ''}
  ${!opts.preCuenta && orderRef(order) ? `<div class="center ref">${esc(orderRef(order))}</div>` : ''}
  ${order.platformName && order.platformDisplayId ? `<div class="center">${esc(order.platformName)} · Pedido ${esc(order.platformDisplayId)}</div>` : ''}
  <div class="center muted">${fechaYHora(order.openedAt, business.timezone ?? DEFAULT_TIMEZONE)}</div>
  <div class="center muted">${esc(SERVICE[order.serviceType] ?? order.serviceType)}${order.customerName ? ` · ${esc(order.customerName)}` : ''}</div>
  ${opts.reprint ? '<div class="center reprint">** REIMPRESIÓN **</div>' : ''}
  ${opts.sample ? '<div class="center reprint">** TICKET DE PRUEBA **</div>' : ''}
  ${opts.preCuenta ? '<div class="center reprint">** PRE-CUENTA **</div>' : ''}
  ${body}
  <div class="center note" style="margin-top:10px">${business.footerNote ? esc(business.footerNote) : "¡Gracias!"}</div>
</body></html>`;
}

// Cuánto se deja el iframe en el DOM después de disparar la impresión, y cuánto se espera a que
// cargue antes de rendirse. Generosos a propósito: el costo de esperar de más es un iframe
// invisible unos segundos; el de quedarse corto es un ticket que no sale.
const FRAME_CLEANUP_MS = 10000;
const FRAME_LOAD_TIMEOUT_MS = 15000;

// Ventana del candado anti-doble-toque. No es un número mágico: es cuánto tarda en aparecer el
// diálogo (o el trabajo, con impresión directa) para que el operador vea que ya pasó algo.
const PRINT_LOCK_MS = 1000;
let printing = false;

// printFrame manda a imprimir el documento que YA está montado en el iframe de la vista previa.
// Se llama desde el padre, nunca con un <script> dentro del srcdoc: la CSP de producción es
// `script-src 'self'` y ese script quedaría bloqueado en el sitio publicado mientras funciona en
// dev, donde Vite no manda CSP — el peor tipo de falla, la que solo aparece con el cliente enfrente.
//
// Devuelve false si no hubo nada que imprimir (iframe aún sin documento) o si el candado sigue
// activo. Reemplaza al window.open de antes, que los bloqueadores de popups mataban en silencio.
export function printFrame(frame: HTMLIFrameElement | null): boolean {
  const win = frame?.contentWindow;
  if (!win || printing) return false;
  printing = true;
  setTimeout(() => {
    printing = false;
  }, PRINT_LOCK_MS);
  win.focus();
  win.print();
  return true;
}

// printHtmlOffscreen imprime un ticket SIN vista previa: es lo que usa la impresión automática al
// cerrar una venta. Monta el documento en un iframe fuera de pantalla, espera a que cargue,
// imprime y lo desmonta.
//
// Esperar el `load` no es opcional: disparar print() antes de que el documento exista saca papel en
// blanco, que es un fallo que solo se nota cuando el cliente ya tiene el ticket en la mano.
export function printHtmlOffscreen(html: string): Promise<boolean> {
  return new Promise((resolve) => {
    const frame = document.createElement('iframe');
    // Fuera de la vista pero DENTRO del layout: display:none no renderiza y algunos navegadores no
    // imprimen un frame sin caja.
    frame.setAttribute('aria-hidden', 'true');
    frame.style.cssText = 'position:fixed;left:-10000px;top:0;width:80mm;height:1px;border:0;';
    // Mismo sandbox que la vista previa: sin allow-scripts, con allow-modals para que pase print().
    frame.setAttribute('sandbox', 'allow-same-origin allow-modals');
    frame.setAttribute('srcdoc', html);

    let terminado = false;
    const cleanup = (printed: boolean) => {
      if (terminado) return;
      terminado = true;
      // El iframe NO se quita en el mismo tick en que se imprime: quitarlo ahí cancela el trabajo
      // en algunos navegadores —el diálogo alcanza a abrir y se queda sin documento— y con
      // impresión directa el trabajo se va a medias.
      setTimeout(() => frame.remove(), FRAME_CLEANUP_MS);
      resolve(printed);
    };

    frame.addEventListener('load', () => {
      // Un iframe recién insertado dispara `load` por su about:blank inicial ANTES de cargar el
      // srcdoc. Imprimir en ese momento saca papel en blanco y desmonta el marco antes de que
      // llegue el ticket, así que se espera hasta que el documento traiga contenido de verdad.
      const doc = frame.contentDocument;
      if (!doc?.body?.hasChildNodes()) return;
      try {
        cleanup(printFrame(frame));
      } catch {
        // Una impresora apagada no debe tumbar la venta: el pedido ya está registrado y el
        // operador puede reimprimir desde el tablero.
        cleanup(false);
      }
    });

    // Red de seguridad: si el documento nunca carga (srcdoc bloqueado, navegador raro), no se deja
    // un iframe colgado en el DOM del POS ni una promesa sin resolver por el resto del turno.
    setTimeout(() => cleanup(false), FRAME_LOAD_TIMEOUT_MS);
    document.body.appendChild(frame);
  });
}

// sampleTicketOrder arma un pedido de muestra para el ticket de prueba de la pantalla de
// configuración: sirve para ver en papel cómo quedó el logo y los textos sin tener que cobrar una
// venta de mentiras, que ensuciaría los reportes y el corte de caja.
export function sampleTicketOrder(): ReceiptOrder {
  return {
    id: 0,
    number: 0,
    reference: 'CEN000261205K7M3PX',
    status: 'entregada',
    serviceType: 'mostrador',
    customerName: null,
    subtotal: '250',
    discount: '0',
    deliveryFee: '0',
    total: '250',
    currency: 'MXN',
    folioName: 'Tigre',
    paid: true,
    // Fecha fija: el ticket de prueba se compara contra el papel anterior al ajustar la impresora,
    // y una hora que cambia en cada impresión estorba esa comparación.
    openedAt: '2026-01-01T12:00:00.000Z',
    lines: [
      {
        productName: 'Producto de ejemplo',
        quantity: '2',
        unitPrice: '80',
        lineTotal: '160',
        modifiers: [{ name: 'Con modificador', quantity: 1, priceDelta: '0' }],
      },
      { productName: 'Otro producto', quantity: '1', unitPrice: '90', lineTotal: '90', modifiers: [] },
    ],
  };
}

// Ancho útil del ticket en caracteres. El texto del cuerpo mide 80mm ≈ 302px y Courier New avanza
// 0.6em ≈ 7.8px a 13px, así que caben ~38; encoger el documento al papel (ver RECEIPT_BODY_MM) no
// cambia cuántos caben por renglón. Se deja en 32 para no quedar al filo: un renglón que se pasa por
// uno no "se ve apretado", se parte en dos y desacomoda el bloque entero.
export const TICKET_COLUMNS = 32;

// overflowingLines devuelve los números de renglón (1-based) que no caben a lo ancho del papel.
// Es lo que deja avisar al operador MIENTRAS escribe, en vez de que lo descubra imprimiendo.
export function overflowingLines(text: string, width = TICKET_COLUMNS): number[] {
  if (!text) return [];
  return text
    .split('\n')
    // Array.from y no .length: "ñ" son dos bytes pero un carácter, y medir en bytes marcaría como
    // largo un renglón que sí cabe.
    .map((line, i) => (Array.from(line).length > width ? i + 1 : 0))
    .filter((n) => n > 0);
}
