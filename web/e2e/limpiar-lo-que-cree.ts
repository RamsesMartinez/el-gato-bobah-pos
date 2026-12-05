import { existsSync, readFileSync, unlinkSync } from 'node:fs';
import { API, MARCA, cuentasVivas, pedidosEnCurso, tokenDeApi } from './ambiente';
import { randomUUID } from 'node:crypto';
import { cerrarLaPrincipal } from './caja-principal';

// La suite cobra y cierra lo que ella misma abrió.
//
// Corre contra un ambiente compartido con personas: un pedido de prueba que se queda abierto
// aparece en la barra del POS, suma a "por cobrar" y bloquea el cierre de caja. Dejar esa basura no
// es un detalle de higiene — es hacerle creer a quien opera que hay dinero pendiente que cobrar.
//
// SOLO toca lo que no estaba antes de empezar (ver marcar-lo-que-ya-estaba.ts). Sin esa marca no
// hace nada: es preferible dejar basura a cerrarle a alguien una cuenta viva.
//
// Desde la 030 también hay CUENTAS EN CAPTURA (lo que se toca antes de mandar a cocina vive en el
// servidor): las que creó la suite se descartan, y su nombre vuelve a la bolsa.
// deOtraPersona: lo que se abrió DURANTE la corrida tampoco es todo de la suite. El ambiente es
// compartido y otras suites capturan a la vez; las suyas llevan nombre de cliente, que esta suite
// nunca pone. Sin esta guarda, la limpieza les cobraba y les descartaba las cuentas a media prueba.
const deOtraPersona = (c: { customerName: string | null }) => (c.customerName ?? '').trim() !== '';

export default async function limpiarLoQueCree() {
  if (!existsSync(MARCA)) {
    console.warn('[e2e] sin marca de inicio: no se limpia nada para no tocar pedidos ajenos.');
    return;
  }
  // La marca se lee CON RED. `JSON.parse('')` lanza "Unexpected end of JSON input", y esa excepción
  // tumbaba el teardown ENTERO antes de cerrar un solo pedido — la limpieza moría en silencio
  // justo en el caso en que más hace falta. Pasa de verdad: basta con que una corrida se muera
  // entre que el setup abre el archivo y lo escribe.
  //
  // Sin una marca legible NO se toca nada, que es la misma decisión de siempre: dejar basura es
  // preferible a cerrarle a alguien una cuenta viva.
  let yaEstaban: Set<number>;
  let cuentasQueYaEstaban: Set<string>;
  let cajaAbierta: number | null = null;
  try {
    const crudo = readFileSync(MARCA, 'utf8').trim();
    if (crudo === '') throw new Error('la marca está vacía');
    const marca = JSON.parse(crudo) as number[] | { pedidos: number[]; cuentas: string[]; cajaAbierta?: number };
    // La marca de antes de la 030 era solo la lista de pedidos: sin cuentas anotadas no se descarta
    // ninguna, porque no hay forma de saber cuáles eran de la suite.
    if (Array.isArray(marca)) {
      yaEstaban = new Set(marca);
      cuentasQueYaEstaban = new Set(['*']);
    } else {
      yaEstaban = new Set(marca.pedidos);
      cuentasQueYaEstaban = new Set(marca.cuentas);
      cajaAbierta = marca.cajaAbierta ?? null;
    }
  } catch (e) {
    console.error(`[e2e] la marca de inicio no se pudo leer (${e instanceof Error ? e.message : e}): `
      + 'no se limpia nada. Revisa la barra del POS a mano.');
    unlinkSync(MARCA);
    return;
  }
  unlinkSync(MARCA);

  const jwt = await tokenDeApi();
  const cab = { Authorization: `Bearer ${jwt}`, 'Content-Type': 'application/json' };
  const metodos = await (await fetch(`${API}/payment-methods`, { headers: cab })).json();
  const activos = (metodos.items ?? metodos) as Array<{
    id: number; isActive: boolean; deliveryPlatformId: number | null;
  }>;

  let cerrados = 0;
  const quedaron: string[] = [];

  let descartadas = 0;
  if (!cuentasQueYaEstaban.has('*')) {
    for (const c of await cuentasVivas(jwt)) {
      if (deOtraPersona(c)) continue;
      // Las cuentas nuevas de la suite, y lo «Nuevo» que la suite dejó sobre sus propios pedidos.
      const id = c.kind === 'draft' ? c.draftId
        : (c.orderId !== null && !yaEstaban.has(c.orderId) ? c.pendingDraftId : null);
      if (!id || cuentasQueYaEstaban.has(id)) continue;
      // Descartar exige la versión de la cuenta: se lee justo antes, la de la fila puede ser vieja.
      const vista = await fetch(`${API}/pos/drafts/${id}`, { headers: cab });
      const version = vista.ok ? ((await vista.json()) as { version: number }).version : null;
      const r = await fetch(`${API}/pos/drafts/${id}/discard`, {
        method: 'POST', headers: cab, body: JSON.stringify({ expectedVersion: version }),
      });
      if (r.ok) descartadas++;
      else quedaron.push(`la cuenta ${c.folioName ?? c.draftId} (${r.status})`);
    }
  }

  for (const o of await pedidosEnCurso(jwt)) {
    if (yaEstaban.has(o.id) || deOtraPersona(o)) continue;
    // Entregar primero: un pedido cobrado pero sin entregar sigue en curso y bloquea el corte.
    if (o.enPreparacion) {
      await fetch(`${API}/orders/${o.id}/deliver`, { method: 'POST', headers: cab, body: '{}' });
    }
    const falta = Number(o.outstanding);
    if (falta <= 0) { cerrados++; continue; }
    // Un pedido de plataforma solo acepta el método DE SU plataforma; con el efectivo del mostrador
    // el servidor lo rechaza con PAYMENT_METHOD_PLATFORM.
    const metodo = activos.find((m) => m.isActive !== false && m.deliveryPlatformId === o.deliveryPlatformId);
    if (!metodo) { quedaron.push(`${o.reference ?? o.number} (sin método para su plataforma)`); continue; }
    const r = await fetch(`${API}/orders/${o.id}/pay`, {
      method: 'POST',
      headers: cab,
      body: JSON.stringify({ methodId: metodo.id, amount: falta, tip: 0, clientUuid: randomUUID() }),
    });
    if (r.ok) cerrados++;
    else quedaron.push(`${o.reference ?? o.number} (${r.status})`);
  }
  console.log(`[e2e] ${cerrados} pedidos de prueba cobrados y cerrados; ${descartadas} cuentas en captura descartadas.`);
  // Se GRITA lo que no se pudo cerrar: una limpieza que falla en silencio es peor que no tenerla,
  // porque nadie vuelve a revisar la barra.
  if (quedaron.length) {
    console.error(`[e2e] QUEDARON ABIERTOS: ${quedaron.join(', ')} — hay que cerrarlos a mano.`);
  }

  // Al final: un pedido de la suite sin entregar bloquearía el cierre.
  if (cajaAbierta !== null) {
    try {
      await cerrarLaPrincipal(cajaAbierta);
      console.log('[e2e] la caja principal que abrió la suite quedó cerrada.');
    } catch (e) {
      console.error(`[e2e] LA CAJA PRINCIPAL QUEDÓ ABIERTA (${e instanceof Error ? e.message : e}) — hay que cerrarla a mano.`);
    }
  }
}
