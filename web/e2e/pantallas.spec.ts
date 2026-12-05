import { test, expect, type Page } from '@playwright/test';
import { pickDate } from './pickDate';
import { API, tokenDeRequest } from './ambiente';
import { iniciarSesion } from './sesion';

// LA MATRIZ DE PANTALLAS, EXTREMO A EXTREMO. Ver docs/matriz-de-pantallas.md.
//
// Lo que estas pruebas atrapan y las de vitest no: que la pantalla y el servidor estén hablando del
// MISMO periodo. Con el backend simulado, la pantalla y su mock coinciden por construcción — que es
// justo la coincidencia que aquí hay que poner en duda.
//
// NO CREAN PEDIDOS. Es a propósito: el ambiente lo comparte una persona y lo que estas pruebas
// miden —rangos, cotas, cuadres, alto de pantalla— se mide sobre lo que ya hay. Lo que sí crea
// pedidos vive en dinero.spec.ts, que además los cobra.


// entrar pasa por el LOGIN REAL, no por localStorage.
//
// El access token vive solo en memoria a propósito —para que un XSS no pueda leerlo— y el rol vive
// en el mismo store. Sembrar `pos.session` en localStorage no autentica nada: `RequireRole` lee
// `user.role`, no encuentra usuario y manda a /pos. Las pruebas de `dinero.spec.ts` no lo notaron
// porque solo visitan `/`, y su aserción de URL acepta `/pos`.
async function entrar(page: Page, ruta: string) {
  await page.goto('/');
  await page.waitForLoadState('networkidle');
  await iniciarSesion(page);
  await page.waitForURL(/\/(pos)?$/);
  await page.goto(ruta);
}

test.describe('R — el rango de fechas contra el servidor real', () => {
  test('R1 · un preset inventado se rechaza, no cae a hoy', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    for (const ruta of ['/sales?preset=el-mes-pasado-pero-solo-martes', '/reports/sales?preset=inventado']) {
      const r = await request.get(`${API}${ruta}`, { headers: auth });
      expect(r.status(), `${ruta} debería rechazar el preset, no contestar otro periodo`)
        .toBeGreaterThanOrEqual(400);
      expect(r.status()).toBeLessThan(500);
    }
  });

  // Invertido devuelve CERO filas sin error si nadie lo rechaza, y quien lo lee cree que no vendió.
  test('R2 · un rango invertido se rechaza', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    const q = 'preset=rango&from=2026-08-31&to=2026-08-01';
    for (const base of ['/sales', '/reports/sales', '/reports/tips', '/reports/margins']) {
      const r = await request.get(`${API}${base}?${q}`, { headers: auth });
      expect(r.status(), `${base} aceptó un rango invertido`).toBeGreaterThanOrEqual(400);
      expect(r.status()).toBeLessThan(500);
    }
  });

  // Sin cota, un "del 2020 a hoy" escanea sin límite en el gigabyte de RAM del VPS.
  test('R3 · un rango de años se rechaza en las cuatro rutas', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    const q = 'preset=rango&from=2020-01-01&to=2026-12-31';
    for (const base of ['/sales', '/sales/summary', '/reports/sales', '/reports/margins']) {
      const r = await request.get(`${API}${base}?${q}`, { headers: auth });
      expect(r.status(), `${base} aceptó un rango de años`).toBeGreaterThanOrEqual(400);
      expect(r.status()).toBeLessThan(500);
    }
  });

  // Una fecha que el preset no va a usar se descartaba en silencio: la respuesta era HOY con la
  // pantalla viéndose perfecta.
  test('R5 · fechas con un preset que no las usa se rechazan', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    const r = await request.get(`${API}/sales?preset=hoy&from=2026-01-01&to=2026-01-31`, { headers: auth });
    expect(r.status(), 'se aceptaron unas fechas que el preset iba a descartar')
      .toBeGreaterThanOrEqual(400);
    expect(r.status()).toBeLessThan(500);
  });

  test('R8 · una fecha malformada se rechaza, no cae al default', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    for (const mala of ['31/08/2026', '2026-13-45', 'ayer', '2026-8-1']) {
      const r = await request.get(
        `${API}/reports/sales?preset=rango&from=${encodeURIComponent(mala)}&to=2026-09-01`,
        { headers: auth },
      );
      expect(r.status(), `la fecha ${mala} no se rechazó`).toBeGreaterThanOrEqual(400);
      expect(r.status()).toBeLessThan(500);
    }
  });
});

test.describe('Q — los reportes responden un solo periodo', () => {
  // EL CUADRE QUE NINGÚN UNITARIO PUEDE HACER: sobre los datos reales del ambiente, la suma de los
  // medios de pago no puede pasarse de la venta del periodo. Si se pasa, alguna de las dos tablas
  // está contestando otro rango o incluyendo ventas que la otra excluye.
  //
  // No se exige igualdad: una venta mandada a cocina y todavía sin cobrar suma a la venta del día y
  // no a ningún método, así que lo cobrado va POR DEBAJO de lo vendido. Lo que no puede pasar es lo
  // contrario — ahí es donde vivía el defecto.
  test('Q1 · lo cobrado por método nunca excede la venta del periodo', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    for (const preset of ['30d', 'semana', 'mes']) {
      const r = await request.get(`${API}/reports/sales?preset=${preset}`, { headers: auth });
      expect(r.ok(), `/reports/sales?preset=${preset}`).toBeTruthy();
      const { range, byDay, byMethod } = await r.json();

      expect(range?.from, 'la respuesta no dice qué periodo consultó').toBeTruthy();
      expect(range?.to).toBeTruthy();

      const vendido = byDay.reduce((s: number, d: { revenue: string }) => s + Number(d.revenue), 0);
      const cobrado = byMethod.reduce((s: number, m: { total: string }) => s + Number(m.total), 0);
      expect(cobrado, `en ${preset} (${range.from}..${range.to}) los métodos suman ${cobrado} `
        + `sobre una venta de ${vendido}: una de las dos tablas mira otro periodo`)
        .toBeLessThanOrEqual(vendido + 0.011);
    }
  });

  // Los tres reportes responden EL MISMO rango. Es lo que impide que la pantalla pinte dos periodos
  // uno junto a otro sin nada que lo delate.
  test('Q4 · los tres reportes devuelven el mismo rango', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    const q = 'preset=rango&from=2026-08-01&to=2026-08-31';
    const rangos: Record<string, string> = {};
    for (const base of ['/reports/sales', '/reports/tips', '/reports/margins']) {
      const r = await request.get(`${API}${base}?${q}`, { headers: auth });
      expect(r.ok(), `${base} con rango libre`).toBeTruthy();
      const { range } = await r.json();
      rangos[base] = `${range.from}..${range.to}`;
    }
    const distintos = new Set(Object.values(rangos));
    expect(distintos.size, `los reportes contestaron periodos distintos: ${JSON.stringify(rangos)}`)
      .toBe(1);
    expect([...distintos][0]).toBe('2026-08-01..2026-08-31');
  });

  // "30d" son TREINTA días contando hoy. El handler restaba 30 al día de fin, que son treinta y uno:
  // la diferencia no se ve, y por eso muerde al comparar dos periodos "de 30 días".
  test('Q6 · el preset de 30 días mide treinta días', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const r = await request.get(`${API}/reports/sales?preset=30d`, {
      headers: { Authorization: `Bearer ${jwt}` },
    });
    const { range } = await r.json();
    const dias = Math.round(
      (Date.parse(`${range.to}T00:00:00Z`) - Date.parse(`${range.from}T00:00:00Z`)) / 86_400_000,
    ) + 1;
    expect(dias, `el periodo ${range.from}..${range.to} mide ${dias} días`).toBe(30);
  });
});

test.describe('F — el control de rango en la tableta', () => {
  test('F8 · Ventas con el rango abierto deja renglones de tabla a la vista', async ({ page }) => {
    await entrar(page, '/ventas');

    await page.getByRole('button', { name: 'Rango' }).click();
    await expect(page.getByRole('button', { name: 'Desde', exact: true })).toBeVisible();

    // El presupuesto es 600 px de alto. Lo que gastan el encabezado, los chips, las fechas, las
    // tarjetas de resumen y los filtros es alto que la tabla ya no tiene: si no quedan al menos dos
    // renglones a la vista, el filtro se comió la pantalla que vino a filtrar.
    const tabla = await page.locator('table').first().boundingBox();
    expect(tabla, 'no se encontró la tabla de ventas').not.toBeNull();
    const visible = 600 - (tabla?.y ?? 600);
    expect(visible, `a la tabla le quedan ${Math.round(visible)} px de los 600 de la tableta`)
      .toBeGreaterThan(120);
  });

  // 44 px es el mínimo con el que un dedo acierta a la primera. Por debajo el operador toca dos
  // veces y la segunda cae en otra cosa.
  test('F9 · los controles del rango miden al menos 44 px', async ({ page }) => {
    await entrar(page, '/ventas');

    for (const nombre of ['Ver el mes anterior', 'Ver el mes siguiente', 'Hoy', 'Ayer', 'Semana', 'Rango']) {
      const caja = await page.getByRole('button', { name: nombre, exact: true }).boundingBox();
      expect(caja?.height ?? 0, `el chip "${nombre}" mide ${caja?.height} px`).toBeGreaterThanOrEqual(44);
    }
    await page.getByRole('button', { name: 'Rango' }).click();
    for (const campo of ['Desde', 'Hasta']) {
      const caja = await page.getByRole('button', { name: campo, exact: true }).boundingBox();
      expect(caja?.height ?? 0, `el campo "${campo}" mide ${caja?.height} px`).toBeGreaterThanOrEqual(44);
    }
  });

  // Un rango a medias no consulta: la pantalla conserva el periodo anterior —que su encabezado sigue
  // nombrando— y dice qué falta. Sin esto se manda media fecha y el servidor contesta un 400 que el
  // operador lee como "se descompuso".
  test('F2 · con una sola fecha no se consulta y se dice qué falta', async ({ page }) => {
    await entrar(page, '/ventas');
    await page.getByRole('button', { name: 'Rango' }).click();

    let peticiones = 0;
    page.on('request', (r) => { if (r.url().includes('/sales?')) peticiones += 1; });
    await pickDate(page, 'Desde', '2026-08-01');

    await expect(page.getByText(/Elige las dos fechas/)).toBeVisible();
    expect(peticiones, 'se consultó con media fecha').toBe(0);
  });

  test('F3 · un rango invertido se avisa antes de ir al servidor', async ({ page }) => {
    await entrar(page, '/ventas');
    await page.getByRole('button', { name: 'Rango' }).click();
    await pickDate(page, 'Desde', '2026-08-31');
    await pickDate(page, 'Hasta', '2026-08-01');

    await expect(page.getByText(/La fecha de inicio va antes que la de fin/)).toBeVisible();
  });

  // El encabezado dice el periodo que el SERVIDOR consultó. Una cifra sin su periodo no se puede
  // auditar; una con el periodo equivocado se audita mal.
  test('F10 · Reportes imprime el periodo que consultó', async ({ page }) => {
    await entrar(page, '/reportes');

    await page.getByRole('button', { name: 'Rango' }).click();
    await pickDate(page, 'Desde', '2026-08-01');
    await pickDate(page, 'Hasta', '2026-08-31');

    await expect(page.getByText('2026-08-01 al 2026-08-31')).toBeVisible();
    await expect(page.getByText(/últimos 30 días/i)).toHaveCount(0);
  });

  test('F11 · Reportes cabe en la tableta con el rango abierto', async ({ page }) => {
    await entrar(page, '/reportes');
    await page.getByRole('button', { name: 'Rango' }).click();
    await expect(page.getByRole('button', { name: 'Desde', exact: true })).toBeVisible();

    // Nada del filtro puede empujar el contenido fuera de la pantalla horizontalmente: el cuerpo no
    // se desplaza de lado en una tableta; se desplazan las tablas dentro de su caja.
    const ancho = await page.evaluate(() => document.body.scrollWidth);
    expect(ancho, `el cuerpo mide ${ancho} px de ancho sobre una pantalla de 1024`)
      .toBeLessThanOrEqual(1024);

    // Y con el filtro abierto tiene que quedar contenido debajo: las tarjetas de cifras son lo
    // primero que el gerente viene a leer, y un filtro que las empuja fuera de los 600 px obliga a
    // desplazarse para ver el número por el que entró.
    const tarjeta = await page.getByText('Ventas', { exact: true }).first().boundingBox();
    expect(tarjeta, 'no se encontró la tarjeta de Ventas').not.toBeNull();
    expect(tarjeta?.y ?? 600, `las cifras empiezan en ${Math.round(tarjeta?.y ?? 0)} px de los 600`)
      .toBeLessThan(420);
  });
});

// V — el envío del POS.
//
// NO hay caso extremo a extremo aquí, y decirlo importa más que tener uno verde. La decisión sobre
// el envío se prueba en `domain/envio.test.ts` (12 casos), en `stores/ticket.test.ts` y en
// `Ticket.test.tsx`; lo que faltaría medir en el navegador es el cableado de la píldora, y el
// intento de escribirlo falló por una suposición mía: a 1024x600 el POS entra en modo ANGOSTO y la
// píldora flotante no existe — la que cobra es la barra inferior. Un test que se ajusta hasta pasar
// sin entender qué está mirando no prueba nada.
//
// Queda como renglón declarado en docs/matriz-de-pantallas.md, no como test que se ve verde.

test.describe('D — devolver dinero: lo que el servidor NO acepta', () => {
  // Estos casos NO crean ni devuelven nada: comprueban los RECHAZOS. Una devolución no se puede
  // deshacer, así que un e2e que las cree dejaría dinero devuelto de mentira en el ambiente que
  // comparte una persona — y el arqueo del día lo reflejaría.

  test('D1 · devolver más de lo cobrado se rechaza', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    const abiertos = await (await request.get(`${API}/pos/accounts`, { headers: auth })).json();
    const cuenta = (abiertos.items ?? []).find((o: { kind: string }) => o.kind === 'order');
    // Puede no haber ninguno: el `test.skip` de abajo lo dice.
    const alguno = (cuenta ? { id: cuenta.orderId } : undefined) as { id: number };
    test.skip(!alguno, 'no hay pedidos en el ambiente para probar el rechazo');

    const r = await request.post(`${API}/orders/${alguno.id}/refund`, {
      headers: auth,
      data: { reason: 'prueba de tope', amount: 999999 },
    });
    expect(r.status(), 'se aceptó devolver 999,999 de un pedido que no cobró tanto')
      .toBeGreaterThanOrEqual(400);
    expect(r.status()).toBeLessThan(500);
  });

  test('D2 · un motivo en blanco se rechaza', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const auth = { Authorization: `Bearer ${jwt}` };
    const abiertos = await (await request.get(`${API}/pos/accounts`, { headers: auth })).json();
    const cuenta = (abiertos.items ?? []).find((o: { kind: string }) => o.kind === 'order');
    // Puede no haber ninguno: el `test.skip` de abajo lo dice.
    const alguno = (cuenta ? { id: cuenta.orderId } : undefined) as { id: number };
    test.skip(!alguno, 'no hay pedidos en el ambiente para probar el rechazo');

    for (const reason of ['', '   ']) {
      const r = await request.post(`${API}/orders/${alguno.id}/refund`, {
        headers: auth, data: { reason, amount: 1 },
      });
      expect(r.status(), `se aceptó el motivo ${JSON.stringify(reason)}`).toBeGreaterThanOrEqual(400);
      expect(r.status()).toBeLessThan(500);
    }
  });

  // Un id que no parsea tiene que ser 400, no 500: un 500 dice "el servidor se rompió" y manda a
  // revisar logs por una petición que nunca valió.
  test('D3 · un id de renglón inválido es 400, no 500', async ({ request }) => {
    const jwt = await tokenDeRequest(request);
    const r = await request.post(`${API}/orders/1/lines/abc/cancel`, {
      headers: { Authorization: `Bearer ${jwt}` }, data: { reason: 'prueba' },
    });
    expect(r.status()).toBeGreaterThanOrEqual(400);
    expect(r.status(), 'un id ilegible salió como 500').toBeLessThan(500);
  });
});

test.describe('B — compras al almacén en la tableta (spec 038)', () => {
  // «cover» con scroll interno dejaba el diálogo en 400 de los 600 px: el margen del positioner más
  // el tope de alto de la receta. A los renglones del ticket les quedaba lugar para casi ninguno.
  test('B15 · la captura de una compra ocupa todo el alto de la tableta', async ({ page }) => {
    await entrar(page, '/gastos');
    await page.getByRole('button', { name: /Nuevo gasto/ }).click();
    await page.getByRole('button', { name: /Capturar sin ticket/ }).click();
    await page.getByRole('button', { name: 'Sí', exact: true }).click();
    const caja = await page.getByRole('dialog').boundingBox();
    expect(caja, 'no se encontró el diálogo').not.toBeNull();
    expect(caja?.height ?? 0, `el diálogo mide ${Math.round(caja?.height ?? 0)} px de los 600`).toBeGreaterThanOrEqual(580);
    await page.keyboard.press('Escape');
  });
});
