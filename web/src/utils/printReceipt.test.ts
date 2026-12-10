import { describe, it, test, expect, vi, beforeEach, afterEach } from 'vitest';
import { buildReceiptHtml, overflowingLines, printFrame, printHtmlOffscreen, sampleTicketOrder, TICKET_COLUMNS, type TicketBusinessInfo } from './printReceipt';
import { money } from './format';
import type { ReceiptOrder } from '../types/pos';

const baseBusiness: TicketBusinessInfo = {
  businessName: 'El Gato Bobah',
  address: 'Av. Siempre Viva 742',
  phone: '55 1234 5678',
  headerNote: 'Wi-Fi: gatobobah',
  footerNote: '¡Gracias por su compra!',
  logoDataUri: 'data:image/webp;base64,QUFB',
  timezone: 'America/Mexico_City',
};

const baseOrder: ReceiptOrder = {
  folioName: 'Tigre',
  id: 1,
  number: 0,
  reference: 'CEN000261205K7M3PX',
  status: 'abierta',
  serviceType: 'mostrador',
  customerName: null,
  subtotal: '5000',
  discount: '0',
  deliveryFee: '0',
  total: '5000',
  currency: 'MXN',
  paid: false,
  openedAt: '2026-07-19T12:00:00Z',
  lines: [],
};

describe('buildReceiptHtml', () => {
  it('escapes attacker-controlled strings so they cannot inject markup/script', () => {
    const order: ReceiptOrder = {
      ...baseOrder,
      customerName: '<img src=x onerror=alert(1)>',
      lines: [
        {
          productName: '<script>alert(2)</script>',
          quantity: '1',
          unitPrice: '5000',
          lineTotal: '5000',
          modifiers: [{ name: '<b>extra</b>', quantity: 1, priceDelta: '0' }],
        },
      ],
    };
    const html = buildReceiptHtml(order, baseBusiness);

    // No live markup from user data
    expect(html).not.toContain('<img src=x');
    expect(html).not.toContain('<script>alert(2)');
    expect(html).not.toContain('<b>extra</b>');
    // Escaped equivalents are present
    expect(html).toContain('&lt;img src=x');
    expect(html).toContain('&lt;script&gt;alert(2)');
  });

  it('renders normal order data verbatim (no double-escaping of safe text)', () => {
    const order: ReceiptOrder = {
      ...baseOrder,
      customerName: 'María',
      lines: [{ productName: 'Boba fresa', quantity: '2', unitPrice: '2500', lineTotal: '5000', modifiers: [] }],
    };
    const html = buildReceiptHtml(order, baseBusiness);
    expect(html).toContain('María');
    expect(html).toContain('Boba fresa');
    expect(html).toContain('CEN000261205K7M3PX');
  });
});

// LA REFERENCIA VA EN SU PROPIO RENGLÓN (spec 104, maqueta «Ticket» B): es lo que el cliente usa para
// reclamar o facturar, y en su renglón cabe en una línea a 58 mm. Ningún «#N» en el papel.
describe('buildReceiptHtml — referencia del pedido', () => {
  it('imprime la referencia en un renglón propio y el nombre aparte, sin número', () => {
    const html = buildReceiptHtml(baseOrder, baseBusiness);
    expect(html).toMatch(/<div class="center ref">CEN000261205K7M3PX<\/div>/);
    expect(html).toContain('<title>Ticket CEN000261205K7M3PX</title>');
    expect(html.replace(/<style>[\s\S]*?<\/style>/, '')).not.toMatch(/#\d/);
  });
  it('un pedido anterior sin referencia imprime su número', () => {
    const html = buildReceiptHtml({ ...baseOrder, reference: null, number: 42 }, baseBusiness);
    expect(html).toContain('#42');
  });
  it('la pre-cuenta no lleva referencia: todavía no es pedido', () => {
    const html = buildReceiptHtml({ ...baseOrder, reference: null, number: 0 }, baseBusiness, { preCuenta: true });
    expect(html).not.toContain('class="center ref"');
    expect(html.replace(/<style>[\s\S]*?<\/style>/, '')).not.toMatch(/#\d/);
  });
});

describe('buildReceiptHtml — encabezado del negocio', () => {
  it('imprime la identidad, el contacto y el logo', () => {
    const html = buildReceiptHtml(baseOrder, baseBusiness);
    expect(html).toContain('El Gato Bobah');
    expect(html).toContain('Av. Siempre Viva 742');
    expect(html).toContain('55 1234 5678');
    expect(html).toContain('¡Gracias por su compra!');
    // El logo va incrustado, no referenciado: un <img src> remoto lo bloquea la CSP de producción
    // (img-src 'self' data:) y además puede no haber cargado cuando se dispara print().
    expect(html).toContain('src="data:image/webp;base64,QUFB"');
  });

  it('omite los renglones opcionales vacíos en vez de dejar huecos', () => {
    const html = buildReceiptHtml(baseOrder, { ...baseBusiness, address: '', phone: '', footerNote: '' });
    expect(html).toContain('El Gato Bobah');
    expect(html).not.toContain('Av. Siempre Viva');
    expect(html).not.toContain('55 1234 5678');
    // Sin leyenda propia, el ticket cierra con el saludo por default.
    expect(html).toContain('¡Gracias!');
  });

  it('escapa los datos del negocio igual que los del pedido', () => {
    // El documento del ticket vive en un iframe srcdoc, o sea MISMO ORIGEN: un onerror en el
    // nombre del negocio correría con acceso al token en localStorage.
    const html = buildReceiptHtml(baseOrder, {
      ...baseBusiness,
      businessName: '<img src=x onerror=alert(1)>',
      footerNote: '<script>alert(2)</script>',
    });
    expect(html).not.toContain('<img src=x');
    expect(html).not.toContain('<script>alert(2)');
    expect(html).toContain('&lt;img src=x');
  });
});

describe('buildReceiptHtml — reimpresión', () => {
  it('marca el papel cuando es reimpresión', () => {
    expect(buildReceiptHtml(baseOrder, baseBusiness, { reprint: true })).toContain('REIMPRESIÓN');
  });

  it('no marca el ticket original', () => {
    expect(buildReceiptHtml(baseOrder, baseBusiness)).not.toContain('REIMPRESIÓN');
  });
});

describe('buildReceiptHtml — dinero', () => {
  it('imprime los importes del pedido sin recalcularlos', () => {
    // El total NO cuadra con las líneas a propósito: el servidor es la única fuente de verdad de
    // los precios y el ticket no debe "corregirlo" (FR-014). Si el builder sumara, $999 no
    // aparecería en ninguna parte del documento.
    const order: ReceiptOrder = {
      ...baseOrder,
      subtotal: '100',
      discount: '0',
      total: '999',
      lines: [{ productName: 'Ramen', quantity: '1', unitPrice: '100', lineTotal: '100', modifiers: [] }],
    };
    expect(buildReceiptHtml(order, baseBusiness)).toContain(money('999'));
  });
});

describe('printFrame', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    document.querySelectorAll('iframe').forEach((f) => f.remove());
  });

  function mountFrame() {
    const frame = document.createElement('iframe');
    document.body.appendChild(frame);
    const print = vi.fn();
    // jsdom no implementa print(); se reemplaza para poder contar las llamadas.
    Object.defineProperty(frame.contentWindow!, 'print', { value: print, writable: true });
    Object.defineProperty(frame.contentWindow!, 'focus', { value: vi.fn(), writable: true });
    return { frame, print };
  }

  it('imprime el documento del iframe que ya está montado', () => {
    const { frame, print } = mountFrame();
    expect(printFrame(frame)).toBe(true);
    expect(print).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(2000);
  });

  it('un segundo toque inmediato no manda un segundo trabajo', () => {
    // Dos tickets por un doble toque son papel desperdiciado y un comprobante duplicado en la
    // mano del cliente; el candado dura lo que tarda el diálogo del navegador en aparecer.
    const { frame, print } = mountFrame();
    expect(printFrame(frame)).toBe(true);
    expect(printFrame(frame)).toBe(false);
    expect(print).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(2000);
  });

  it('vuelve a permitir imprimir cuando pasó la ventana del candado', () => {
    const { frame, print } = mountFrame();
    printFrame(frame);
    vi.advanceTimersByTime(2000);
    expect(printFrame(frame)).toBe(true);
    expect(print).toHaveBeenCalledTimes(2);
    vi.advanceTimersByTime(2000);
  });

  it('no revienta cuando todavía no hay iframe', () => {
    expect(printFrame(null)).toBe(false);
  });
});

describe('buildReceiptHtml — legibilidad en térmica', () => {
  function css(html: string) {
    return html.slice(html.indexOf('<style>'), html.indexOf('</style>'));
  }

  it('no declara ningún color que no sea negro puro', () => {
    // La impresora térmica es de 1 bit: cualquier gris se convierte en un patrón de puntos
    // salteados y el texto sale desvaído. La jerarquía visual tiene que venir del tamaño y del
    // peso, nunca del color.
    const colores = [...css(buildReceiptHtml(baseOrder, baseBusiness)).matchAll(/[^-]color:\s*([^;]+);/g)]
      .map((m) => m[1].trim());
    expect(colores.length).toBeGreaterThan(0);
    expect(colores.filter((c) => c !== '#000')).toEqual([]);
  });

  it('imprime en negritas: en térmica el trazo delgado no se distingue', () => {
    expect(css(buildReceiptHtml(baseOrder, baseBusiness))).toMatch(/body\s*\{[^}]*font-weight:\s*bold/);
  });
});

describe('buildReceiptHtml — texto superior', () => {
  it('imprime el texto superior arriba del detalle del pedido', () => {
    const html = buildReceiptHtml(baseOrder, { ...baseBusiness, headerNote: 'Wi-Fi: gatobobah' });
    expect(html).toContain('Wi-Fi: gatobobah');
    // Arriba del detalle, no en cualquier lado: va antes de la línea que separa el encabezado.
    expect(html.indexOf('Wi-Fi: gatobobah')).toBeLessThan(html.indexOf('<table>'));
  });

  // EL PAPEL TIENE QUE CERRAR. El cliente suma los renglones, le da $5000 y el papel dice $4500:
  // lo normal es que reclame, y quien atiende no tiene con qué explicarlo.
  it('con descuento imprime subtotal, descuento y total, y las tres cifras cierran', () => {
    const html = buildReceiptHtml(
      { ...baseOrder, subtotal: '5000', discount: '500', deliveryFee: '0', total: '4500' },
      baseBusiness,
    );
    expect(html).toContain('Subtotal');
    expect(html).toContain('Descuento');
    expect(html).toContain('-$500');
    expect(html).toContain('$4,500');
  });

  // Un renglón que siempre dice $0.00 enseña a no leer esa zona del papel, que es donde vive el
  // dinero.
  it('sin descuento no imprime un renglón de descuento en cero', () => {
    expect(buildReceiptHtml(baseOrder, baseBusiness)).not.toContain('Descuento');
  });

  // Los dos a la vez, en el orden en que se aplican: se descuenta la comida y el envío se suma
  // después. Es la misma aritmética del servidor.
  it('con descuento y envío el papel muestra los cuatro renglones', () => {
    const html = buildReceiptHtml(
      { ...baseOrder, subtotal: '5000', discount: '500', deliveryFee: '200', total: '4700' },
      baseBusiness,
    );
    const posDescuento = html.indexOf('Descuento');
    const posEnvio = html.indexOf('Envío');
    expect(posDescuento).toBeGreaterThan(-1);
    expect(posEnvio).toBeGreaterThan(posDescuento);
    expect(html).toContain('$4,700');
  });

  it('omite el renglón cuando no hay texto superior', () => {
    expect(buildReceiptHtml(baseOrder, { ...baseBusiness, headerNote: '' })).not.toContain('class="note"');
  });

  it('escapa el texto superior', () => {
    const html = buildReceiptHtml(baseOrder, { ...baseBusiness, headerNote: '<img src=x onerror=alert(1)>' });
    expect(html).not.toContain('<img src=x');
    expect(html).toContain('&lt;img src=x');
  });
});

describe('printHtmlOffscreen', () => {
  // Relojes falsos y avance al final de cada caso: printFrame guarda su candado anti-doble-toque
  // en el módulo, así que sin esto un test deja bloqueado al siguiente.
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.advanceTimersByTime(60_000);
    vi.useRealTimers();
    document.querySelectorAll('iframe').forEach((f) => f.remove());
  });

  it('imprime el documento fuera de pantalla y no deja el iframe montado', async () => {
    const doc = '<!doctype html><html><body>ticket</body></html>';
    const promesa = printHtmlOffscreen(doc);

    // El iframe se monta de forma síncrona: si no, no habría a qué engancharle el load.
    const frame = document.querySelector('iframe');
    expect(frame).not.toBeNull();
    expect(frame!.getAttribute('srcdoc')).toBe(doc);

    const print = vi.fn();
    Object.defineProperty(frame!.contentWindow!, 'print', { value: print, writable: true });
    Object.defineProperty(frame!.contentWindow!, 'focus', { value: vi.fn(), writable: true });

    // Imprimir ANTES del load saca papel en blanco: el documento todavía no existe.
    expect(print).not.toHaveBeenCalled();
    frame!.contentDocument!.body.innerHTML = '<p>ticket</p>';
    frame!.dispatchEvent(new Event('load'));

    await expect(promesa).resolves.toBe(true);
    expect(print).toHaveBeenCalledTimes(1);
  });
});

describe('buildReceiptHtml — textos de varios renglones', () => {
  const bloque = '=============\nTICKET SIN VALOR FISCAL\n=============\nfacturacion@elgatobobah.com';

  it('respeta los saltos de línea del texto inferior', () => {
    const html = buildReceiptHtml(baseOrder, { ...baseBusiness, footerNote: bloque });
    // Sin pre-line, el HTML colapsa los saltos y el aviso sale como un párrafo corrido.
    expect(html).toMatch(/\.note[^}]*white-space:\s*pre-line/);
    expect(html).toContain('TICKET SIN VALOR FISCAL');
    expect(html).toContain('facturacion@elgatobobah.com');
    // El texto conserva sus saltos: el navegador es quien los pinta como renglones.
    expect(html).toContain(bloque);
  });

  it('sigue escapando aunque venga en varios renglones', () => {
    const html = buildReceiptHtml(baseOrder, { ...baseBusiness, footerNote: 'linea 1\n<script>alert(1)</script>' });
    expect(html).not.toContain('<script>alert(1)');
    expect(html).toContain('&lt;script&gt;');
  });
});

describe('buildReceiptHtml — ticket de prueba', () => {
  it('marca el papel como prueba', () => {
    // Un ticket de prueba que llega a manos de un cliente parece una venta. La marca es lo que
    // lo distingue en el papel, igual que la de reimpresión.
    expect(buildReceiptHtml(baseOrder, baseBusiness, { sample: true })).toContain('TICKET DE PRUEBA');
  });

  it('no marca un ticket normal', () => {
    expect(buildReceiptHtml(baseOrder, baseBusiness)).not.toContain('TICKET DE PRUEBA');
  });

  it('el pedido de muestra ejercita el encabezado, las líneas y los totales', () => {
    const html = buildReceiptHtml(sampleTicketOrder(), baseBusiness, { sample: true });
    expect(html).toContain('El Gato Bobah');
    expect(html).toMatch(/<tr><td>\d+x /); // al menos una línea con cantidad
    expect(html).toContain('TOTAL');
  });
});

describe('overflowingLines', () => {
  it('señala los renglones que no caben a lo ancho del papel', () => {
    const texto = ['corto', 'x'.repeat(TICKET_COLUMNS), 'y'.repeat(TICKET_COLUMNS + 1), 'otro corto'].join('\n');
    // Renglón 3 (1-based): es el único que se pasa. El que mide justo el ancho SÍ cabe.
    expect(overflowingLines(texto)).toEqual([3]);
  });

  it('no señala nada cuando todo cabe', () => {
    expect(overflowingLines('uno\ndos\ntres')).toEqual([]);
  });

  it('texto vacío no señala nada', () => {
    expect(overflowingLines('')).toEqual([]);
  });

  it('cuenta caracteres, no bytes: los acentos no acortan el renglón', () => {
    // "ñ" ocupa dos bytes; medir en bytes marcaría como largo un renglón que sí cabe.
    expect(overflowingLines('ñ'.repeat(TICKET_COLUMNS))).toEqual([]);
  });
});

describe('printHtmlOffscreen — trampas del navegador real', () => {
  beforeEach(() => vi.useFakeTimers());

  function frameActual() {
    return document.querySelector('iframe');
  }
  function stubPrint(frame: HTMLIFrameElement) {
    const print = vi.fn();
    Object.defineProperty(frame.contentWindow!, 'print', { value: print, writable: true });
    Object.defineProperty(frame.contentWindow!, 'focus', { value: vi.fn(), writable: true });
    return print;
  }
  function llenarDocumento(frame: HTMLIFrameElement) {
    frame.contentDocument!.body.innerHTML = '<h1>El Gato Bobah</h1>';
  }

  afterEach(() => {
    vi.advanceTimersByTime(60_000);
    vi.useRealTimers();
    document.querySelectorAll('iframe').forEach((f) => f.remove());
  });

  it('ignora el load del about:blank inicial y no imprime un documento vacío', () => {
    // Un iframe recién insertado dispara `load` por su about:blank ANTES de cargar el srcdoc.
    // Imprimir ahí saca papel en blanco y, peor, desmonta el iframe antes de que llegue el ticket.
    void printHtmlOffscreen('<!doctype html><html><body>ticket</body></html>');
    const frame = frameActual()!;
    const print = stubPrint(frame);

    frame.dispatchEvent(new Event('load')); // documento todavía vacío
    expect(print).not.toHaveBeenCalled();
    expect(frameActual()).not.toBeNull(); // sigue montado, esperando el documento de verdad

    llenarDocumento(frame);
    frame.dispatchEvent(new Event('load'));
    expect(print).toHaveBeenCalledTimes(1);
  });

  it('no desmonta el iframe en el mismo tick en que imprime', async () => {
    // Quitar el iframe justo después de print() cancela el trabajo en algunos navegadores: el
    // diálogo alcanza a abrir pero se queda sin documento que imprimir.
    const p = printHtmlOffscreen('<!doctype html><html><body>ticket</body></html>');
    const frame = frameActual()!;
    stubPrint(frame);
    llenarDocumento(frame);
    frame.dispatchEvent(new Event('load'));

    expect(frameActual()).not.toBeNull();
    vi.advanceTimersByTime(60_000);
    await p;
    expect(frameActual()).toBeNull();
  });
});

describe('desglose de precio en el ticket', () => {
  const conExtras: ReceiptOrder = {
    ...baseOrder,
    lines: [{
      productName: 'Café Americano',
      quantity: '2',
      unitPrice: '50',
      lineTotal: '120',
      modifiers: [
        { name: 'Leche deslactosada', quantity: 1, priceDelta: '10' },
        { name: 'Canela', quantity: 1, priceDelta: '0' },
      ],
    }],
  };

  // El cliente tiene que poder explicarse el número. Antes el renglón mostraba 120.00 con los
  // extras listados sin precio, y no había forma de saber de dónde salían los 20 de más.
  test('el producto muestra su precio unitario y su base, no el total con extras', () => {
    const html = buildReceiptHtml(conExtras, baseBusiness, {});
    // Se comparan contra money() y no contra un literal: el formato del repo omite los decimales
    // cuando son cero ($50, no $50.00), y clavar el literal ataría el test al formato en vez de al
    // comportamiento.
    expect(html).toContain(`@${money('50')}`);
    expect(html).toContain(money('100')); // 2 × 50 base, sin los extras
  });

  test('un extra que cuesta lleva su unitario y su importe', () => {
    const html = buildReceiptHtml(conExtras, baseBusiness, {});
    expect(html).toContain('Leche deslactosada');
    expect(html).toContain(`@${money('10')}`);
    expect(html).toContain(money('20')); // 2 cafés × 10 de delta
  });

  test('un extra sin costo se lista sin cifra', () => {
    const html = buildReceiptHtml(conExtras, baseBusiness, {});
    // El renglón de Canela llega hasta el cierre de su fila: no debe traer ninguna cifra.
    const desde = html.indexOf('Canela');
    const canela = html.slice(desde, html.indexOf('</tr>', desde));
    expect(canela).not.toMatch(/\$\s?[\d,]+/);
  });

  // El negocio puede apagar los gratuitos para no alargar el papel. Los que cuestan nunca se
  // ocultan: son la explicación del total.
  test('con el interruptor apagado, los gratuitos desaparecen y los que cuestan no', () => {
    const html = buildReceiptHtml(conExtras, baseBusiness, { printFreeModifiers: false });
    expect(html).not.toContain('Canela');
    expect(html).toContain('Leche deslactosada');
  });

  test('el total del ticket no cambia por desglosar', () => {
    const html = buildReceiptHtml(conExtras, baseBusiness, {});
    expect(html).toContain(money(conExtras.total));
  });
});

// Ticket por pago (spec 027): cuando una mesa paga por separado, cada quien se lleva el papel de
// lo que ÉL pagó. Un ticket con el pedido entero en la mano de quien pagó un solo platillo le dice
// que pagó de más, y quien atiende no tiene con qué explicarlo.
describe('buildReceiptHtml — ticket de un pago', () => {
  const pedido = {
    ...baseOrder,
    subtotal: '387',
    total: '387',
    outstanding: '177.00',
    lines: [
      { id: 704, productName: 'Ramen', quantity: '2', unitPrice: '110', lineTotal: '220', modifiers: [] },
      { id: 705, productName: 'Té de jazmín', quantity: '1', unitPrice: '167', lineTotal: '167', modifiers: [] },
    ],
  };
  const pago = {
    id: 269, number: 1, voided: false, methodId: 10, methodName: 'Tarjeta débito',
    amount: '210.00', tip: '15.00', reference: '', paidAt: '2026-10-04T21:23:28-06:00',
    receivedBy: 'carlos', split: null,
    lines: [{ lineId: 704, qty: '1', amount: '210.00' }],
  };

  it('lleva SOLO los renglones y las piezas que cubrió ese pago', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, { payment: pago });
    expect(html).toContain('1x Ramen');
    // La cobertura manda, no el renglón: el importe es el que el servidor le asignó a ese pago.
    expect(html).toContain(money('210.00'));
    expect(html).not.toContain('2x Ramen');
    expect(html).not.toContain('Té de jazmín');
  });

  it('dice qué pago es, con qué se pagó y la propina', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, { payment: pago });
    expect(html).toContain('Pago 1');
    expect(html).toContain('Tarjeta débito');
    expect(html).toMatch(new RegExp(`Propina</td><td class="r">${money('15.00').replace('$', '\\$')}`));
  });

  it('sin propina no imprime un renglón de propina en cero', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, { payment: { ...pago, tip: '0.00' } });
    expect(html).not.toContain('Propina');
  });

  it('al pie dice cuánto le queda por pagar al pedido, no el total del pedido', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, { payment: pago });
    expect(html).toContain(`Del pedido quedan por pagar ${money('177.00')}`);
    // El TOTAL del pedido en este papel se leería como lo que pagó esta persona.
    expect(html).not.toContain(money('387'));
    expect(html).not.toContain('POR COBRAR');
  });

  it('el último pago dice que el pedido quedó pagado', () => {
    const html = buildReceiptHtml({ ...pedido, outstanding: '0.00' }, baseBusiness, { payment: pago });
    expect(html).not.toContain('quedan por pagar');
    expect(html).toContain('PEDIDO PAGADO');
  });

  it('un pago por monto imprime su monto y ninguna lista de productos', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, {
      payment: { ...pago, number: 2, amount: '100.00', tip: '0.00', lines: [] },
    });
    expect(html).toContain('Pago 2');
    expect(html).toContain(money('100.00'));
    expect(html).not.toContain('Ramen');
    expect(html).not.toContain('Té de jazmín');
  });

  it('un pago por partes dice qué parte fue', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, {
      payment: { ...pago, number: 3, amount: '129.00', lines: [], split: { part: 2, of: 3 } },
    });
    expect(html).toContain('Pago 3');
    expect(html).toContain('Parte 2 de 3');
    expect(html).not.toContain('Ramen');
  });

  it('escapa el nombre del método', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, {
      payment: { ...pago, methodName: '<img src=x onerror=alert(1)>' },
    });
    expect(html).not.toContain('<img src=x');
  });

  it('sin pago el ticket sigue siendo el del pedido completo', () => {
    const html = buildReceiptHtml(pedido, baseBusiness);
    expect(html).toContain('2x Ramen');
    expect(html).toContain('Té de jazmín');
    expect(html).not.toContain('Pago 1');
    expect(html).toContain('POR COBRAR');
  });
});

// Un renglón cancelado no se cobra y no va en el papel. Caso real (2026-11-02): se cancelaron unos
// boneless, se agregaron otros, y el ticket salió con los dos mientras el total solo contaba uno.
// El cliente suma los renglones, le da de más, y quien atiende no tiene con qué explicarlo.
describe('buildReceiptHtml — renglones cancelados', () => {
  const pedido: ReceiptOrder = {
    ...baseOrder,
    subtotal: '185',
    total: '185',
    lines: [
      { id: 801, cancelled: true, productName: 'Boneless J', quantity: '1', unitPrice: '160', lineTotal: '160', modifiers: [] },
      { id: 802, cancelled: false, productName: 'Boneless J', quantity: '1', unitPrice: '160', lineTotal: '160', modifiers: [] },
      { id: 803, cancelled: false, productName: 'Refresco', quantity: '1', unitPrice: '25', lineTotal: '25', modifiers: [] },
    ],
  };

  // Los importes de la tabla de renglones: la primera tabla después de la línea punteada.
  const sumaDeRenglones = (html: string) => {
    const tabla = html.split('<hr/>')[1];
    return [...tabla.matchAll(/<td class="r">([^<]+)<\/td>/g)]
      .map((m) => Number(m[1].replace(/[^0-9.]/g, '')))
      .reduce((a, b) => a + b, 0);
  };

  it.each([
    ['ticket del pedido', {}],
    ['pre-cuenta', { preCuenta: true }],
    ['reimpresión', { reprint: true }],
  ])('%s: el cancelado no sale y los renglones suman el total', (_, opts) => {
    const html = buildReceiptHtml(pedido, baseBusiness, opts);
    expect(html.match(/Boneless J/g), 'el boneless cancelado salió impreso junto al vivo').toHaveLength(1);
    expect(sumaDeRenglones(html), 'los renglones del papel no suman el total impreso').toBe(Number(pedido.total));
  });

  // El ticket de un pago lista lo que cubrió ese pago, así que un cancelado (que nadie pagó) no
  // puede aparecer: el servidor no deja cancelar piezas cubiertas.
  it('ticket de un pago: solo lo cubierto, nunca el cancelado', () => {
    const html = buildReceiptHtml(pedido, baseBusiness, {
      payment: {
        id: 1, number: 1, voided: false, methodId: 1, methodName: 'Efectivo', amount: '160.00', tip: '0',
        reference: '', paidAt: '2026-11-02T20:00:00Z', receivedBy: 'x', split: null,
        lines: [{ lineId: 802, qty: '1', amount: '160.00' }],
      },
    });
    expect(html.match(/Boneless J/g)).toHaveLength(1);
  });
});

// LA REIMPRESIÓN DE UN PEDIDO DE UBER SALÍA CON «1x Combo alitas + bubble tea @$333» y nada más (pruebas
// con pedidos reales, 2026-12-10): sin las opciones, sin la instrucción del cliente y sin el número que
// el cliente y el repartidor ven en la app. Las opciones emparejadas llegan como opciones del renglón;
// las que no tienen pareja y la instrucción, en la nota.
describe('ticket de un pedido que entró por la API de una plataforma', () => {
  const uber: ReceiptOrder = {
    ...baseOrder,
    serviceType: 'domicilio',
    total: '333',
    paid: true,
    platformName: 'Uber Eats',
    platformDisplayId: 'CBDAF',
    lines: [{
      productName: 'Combo alitas + bubble tea', quantity: '1', unitPrice: '333', lineTotal: '333',
      modifiers: [{ name: 'Búfalo', quantity: 2, priceDelta: '0' }],
      notes: 'Bubble tea chico (25%) · Nota: sin popote',
    }],
  };

  it('lleva las opciones, la nota y el número de la plataforma', () => {
    const html = buildReceiptHtml(uber, baseBusiness, { reprint: true });
    expect(html).toContain('+ Búfalo x2');
    expect(html).toContain('Bubble tea chico (25%) · Nota: sin popote');
    expect(html).toContain('Uber Eats · Pedido CBDAF');
  });

  // Sus opciones entran sin precio (el del platillo ya las trae): con «imprimir adicionales sin costo»
  // apagado se caían del papel y la reimpresión volvía a salir sin opciones.
  it('las opciones salen aunque el negocio no imprima los adicionales sin costo', () => {
    expect(buildReceiptHtml(uber, baseBusiness, { printFreeModifiers: false })).toContain('+ Búfalo x2');
  });

  it('la nota del renglón de un pedido del POS sigue sin ir al ticket del cliente', () => {
    const mostrador: ReceiptOrder = { ...uber, platformName: '', platformDisplayId: '' };
    const html = buildReceiptHtml(mostrador, baseBusiness);
    expect(html).not.toContain('Nota: sin popote');
    expect(html).not.toContain('CBDAF');
  });
});
