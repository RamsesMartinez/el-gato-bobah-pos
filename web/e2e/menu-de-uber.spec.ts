import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { API, tokenDeRequest } from './ambiente';
import { ALTO, ANCHO } from './pantalla';
import { iniciarSesion } from './sesion';

// EL MENÚ DE UBER EATS DESDE EL POS (spec 123), contra la API local con Uber simulado.
//
// SOLO CORRE EN LOCAL, y no es comodidad: en el ambiente de pruebas la API habla con Uber y ahí también
// está conectada la tienda real, cuyo menú reemplazaría la subida de esta prueba.
const LOCAL = /localhost|127\.0\.0\.1/.test(API);
const SHOTS = process.env.E2E_CAPTURAS ?? 'test-results/menu-de-uber';
const STORE = 'simulated-centro';
const LABEL = 'Tienda e2e';

type Item = { externalId: string; name: string; price: string; linkedProductId: number | null; out: string | null };
type Published = { manager: string; items: Item[]; changes: unknown[]; openUpload: unknown };

test.describe('menú de Uber Eats desde el POS', () => {
  test.skip(!LOCAL, 'solo contra la API local con Uber simulado');
  test.describe.configure({ mode: 'serial' });

  let jwt = '';
  let platform = 0;
  let conn = 0;
  const call = async (request: APIRequestContext, method: string, path: string, data?: unknown) => {
    const r = await request.fetch(`${API}${path}`, { method, data, headers: { Authorization: `Bearer ${jwt}` } });
    expect(r.ok(), `${method} ${path}: ${r.status()} ${r.ok() ? '' : await r.text()}`).toBe(true);
    return r.status() === 204 ? null : r.json();
  };
  const root = () => `/admin/platform-menus/connections/${conn}`;
  const published = (request: APIRequestContext): Promise<Published> => call(request, 'GET', `${root()}/published-menu`);
  const find = async (request: APIRequestContext, name: string) => (await published(request)).items.find((i) => i.name === name);

  test.beforeAll(async ({ request }) => {
    jwt = await tokenDeRequest(request);
    platform = (await call(request, 'GET', '/pos/menu')).platforms.find((p: { name: string }) => p.name === 'Uber Eats').id;
    const { connections } = await call(request, 'GET', '/admin/platform-menus/connections');
    // Solo si no hay: guardarlas encima borraría las que alguien haya configurado en su base local.
    if (!connections.some((c: { platformId: number; credentialsConfigured: boolean }) => c.platformId === platform && c.credentialsConfigured)) {
      await call(request, 'PUT', `/admin/platform-menus/credentials/${platform}`, { clientId: 'e2e-local', clientSecret: 'e2e-local-simulado' });
    }
    conn = connections.find((c: { externalStoreId: string }) => c.externalStoreId === STORE)?.id
      ?? (await call(request, 'POST', '/admin/platform-menus/connections', { platformId: platform, externalStoreId: STORE, label: LABEL })).id;
    await call(request, 'PUT', `${root()}/menu-manager`, { manager: 'platform' });
  });
  test.afterAll(async ({ request }) => {
    if (conn) await call(request, 'PUT', `${root()}/menu-manager`, { manager: 'platform' });
  });

  const open = async (page: Page, path: string) => {
    await page.goto('/');
    await page.waitForLoadState('networkidle');
    await iniciarSesion(page);
    await page.goto(path);
  };
  const shot = async (page: Page, name: string) => {
    mkdirSync(SHOTS, { recursive: true });
    await page.screenshot({ path: `${SHOTS}/${name}.png` });
  };
  const typePrice = async (page: Page, keys: string) => {
    for (const k of keys) await page.getByRole('dialog').getByRole('button', { name: k, exact: true }).click();
  };

  test('prepara, revisa, sube y restaura el menú', async ({ page, request }) => {
    test.setTimeout(120_000);
    await open(page, `/plataformas/menu?p=${platform}&t=${conn}`);
    await expect(page.getByText(/Precios de Uber Eats/)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Agregar producto' })).toHaveCount(0);
    await shot(page, '01-uber-a-cargo');
    await page.getByRole('button', { name: 'El POS' }).click();

    const list = page.getByTestId('menu-publicado');
    await expect(list.getByText('Crepa de cajeta')).toBeVisible();
    const original = (await published(request)).items;
    await shot(page, '02-pos-a-cargo');

    // SC-002: cambiar un precio y subirlo, contando toques sin las teclas del precio.
    let taps = 0;
    const tap = async (name: string | RegExp) => { await page.getByRole('button', { name }).click(); taps++; };
    await tap('Precio de Crepa de cajeta');
    await expect(page.getByRole('dialog')).toBeVisible();
    await shot(page, '03-precio');
    await typePrice(page, '99');
    await tap('Guardar');
    await expect(page.getByText('Por subir (1)')).toBeVisible();

    await page.getByRole('button', { name: 'Quitar Limonada mineral' }).click();
    await expect(page.getByText('Por subir (2)')).toBeVisible();
    await page.getByRole('button', { name: 'Agregar producto' }).click();
    await expect(page.getByRole('dialog').getByLabel('Buscar producto')).toBeVisible();
    await shot(page, '04-agregar');
    const row = page.getByRole('dialog').locator('button', { hasText: '$' }).first();
    const added = (await row.locator('p').first().innerText()).trim();
    await row.click();
    await expect(page.getByTestId('precio-tecleado')).toBeVisible();
    await page.getByRole('button', { name: 'Agregar', exact: true }).click();
    await expect(page.getByText('Por subir (3)')).toBeVisible();
    // Los cambios son de la tienda, no de la pestaña.
    await page.reload();
    await expect(page.getByText('Por subir (3)')).toBeVisible();
    await shot(page, '05-por-subir');
    // Nada llegó todavía a la plataforma.
    expect((await published(request)).items).toEqual(original);

    await tap(/Revisar y subir/);
    await expect(page.getByText('Cambian de precio (1)')).toBeVisible();
    await expect(page.getByText('Entran (1)')).toBeVisible();
    await expect(page.getByText('Salen (1)')).toBeVisible();
    await shot(page, '06-revision');
    await tap(/Subir a Uber Eats/);
    await expect(page.getByText('Uber Eats ya tiene el menú nuevo')).toBeVisible();
    await shot(page, '07-subido');
    expect(taps, 'toques para cambiar un precio y subirlo').toBeLessThanOrEqual(5);
    await page.getByRole('button', { name: 'Listo' }).click();
    await expect(page.getByText('Por subir (0)')).toBeVisible();

    const after = (await published(request)).items;
    expect(Number(after.find((i) => i.name === 'Crepa de cajeta')?.price)).toBe(99);
    expect(after.some((i) => i.name === 'Limonada mineral')).toBe(false);
    expect(after.find((i) => i.name === added)?.linkedProductId, 'lo agregado queda emparejado').toBeTruthy();
    expect(after.filter((i) => i.name === 'Malteada de fresa')).toEqual(original.filter((i) => i.name === 'Malteada de fresa'));

    await page.getByRole('button', { name: 'Subidas' }).click();
    await expect(page.getByText('3 cambios · Subido').first()).toBeVisible();
    await shot(page, '08-subidas');
    await page.getByRole('button', { name: /Volver a como estaba antes/ }).first().click();
    await expect(page.getByText(/Volver al menú anterior al/)).toBeVisible();
    await page.getByRole('button', { name: /Restaurar en Uber Eats/ }).click();
    await expect(page.getByText('Menú anterior restaurado')).toBeVisible();
    const names = (xs: Item[]) => xs.map((i) => `${i.externalId} ${Number(i.price)}`).sort();
    expect(names((await published(request)).items)).toEqual(names(original));
  });

  test('dos personas revisan y la segunda no sube lo que ya cambió', async ({ page, request }) => {
    await call(request, 'PUT', `${root()}/menu-changes`, { action: 'price', externalId: 'malteada', price: '81' });
    await open(page, `/plataformas/menu?p=${platform}&t=${conn}`);
    await page.getByRole('button', { name: /Revisar y subir/ }).click();
    await expect(page.getByText('Cambian de precio (1)')).toBeVisible();
    // La otra persona cambia el precio después de esta revisión.
    await call(request, 'PUT', `${root()}/menu-changes`, { action: 'price', externalId: 'malteada', price: '82' });
    await page.getByRole('button', { name: /Subir a Uber Eats/ }).click();
    await expect(page.getByText('El menú cambió, revisa otra vez')).toBeVisible();
    await expect(page.getByText('$82.00')).toBeVisible();
    expect(Number((await find(request, 'Malteada de fresa'))?.price)).toBe(80);
    await shot(page, '09-cambio');
  });

  test('«Se acabó» agota y reactiva un platillo en menos de 30 s', async ({ page, request }) => {
    test.setTimeout(120_000);
    await open(page, '/se-acabo');
    await page.getByLabel('¿Qué se acabó?').fill('malteada de f');
    const dish = page.getByRole('button', { name: /Malteada de fresa\s*Uber Eats/ });
    await expect(dish).toBeVisible();
    await shot(page, '10-se-acabo');
    await dish.click();
    await page.waitForTimeout(500);
    await page.getByRole('button', { name: /Malteada de fresa.*Toca otra vez/ }).click();
    await expect(page.getByText('Malteada de fresa se está agotando en Uber Eats')).toBeVisible();
    await expect.poll(async () => (await find(request, 'Malteada de fresa'))?.out, { timeout: 30_000 }).toBe('pos');
    await expect(page.getByTestId('agotado-en-uber')).toBeVisible();
    await shot(page, '11-agotado');
    await page.getByRole('button', { name: 'Reactivar Malteada de fresa' }).click();
    await expect.poll(async () => (await find(request, 'Malteada de fresa'))?.out, { timeout: 30_000 }).toBe(null);
  });

  test('regresar a Uber Eats dice qué se descarta', async ({ page, request }) => {
    await open(page, `/plataformas/menu?p=${platform}&t=${conn}`);
    await expect(page.getByText('Por subir (1)')).toBeVisible();
    await page.getByRole('group', { name: 'Quién maneja el menú' }).getByRole('button', { name: 'Uber Eats' }).click();
    await expect(page.getByText('Se descarta 1 cambio por subir.')).toBeVisible();
    await shot(page, '12-regresar');
    await page.getByRole('button', { name: 'Regresar a Uber Eats' }).click();
    await expect(page.getByText(/Precios de Uber Eats/)).toBeVisible();
    // Al volver a darle el menú al POS, los cambios descartados no reaparecen.
    await call(request, 'PUT', `${root()}/menu-manager`, { manager: 'pos' });
    expect((await published(request)).changes).toEqual([]);
  });

  test('cabe a 1280×854 y cada control mide 44 px', async ({ page, request }) => {
    await call(request, 'PUT', `${root()}/menu-manager`, { manager: 'pos' });
    await call(request, 'PUT', `${root()}/menu-changes`, { action: 'remove', externalId: 'limonada' });
    await page.setViewportSize({ width: ANCHO, height: ALTO });
    await open(page, `/plataformas/menu?p=${platform}&t=${conn}`);
    await expect(page.getByTestId('menu-publicado')).toBeVisible();
    const measure = () => page.evaluate(() => ({
      overflow: document.documentElement.scrollWidth > window.innerWidth || document.documentElement.scrollHeight > window.innerHeight,
      small: [...document.querySelectorAll('button')]
        // El sello de versión del riel no es de estas pantallas.
        .filter((b) => !/^v[0-9a-f]{6,}$/.test(b.textContent ?? ''))
        .filter((b) => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height < 44; }).map((b) => b.textContent),
    }));
    expect(await measure()).toEqual({ overflow: false, small: [] });
    await page.getByRole('button', { name: /Revisar y subir/ }).click();
    await expect(page.getByText('Salen (1)')).toBeVisible();
    expect(await measure()).toEqual({ overflow: false, small: [] });
    await page.setViewportSize({ width: 2560, height: 1440 });
    await page.getByRole('button', { name: 'Volver al menú' }).click();
    await expect(page.getByTestId('menu-publicado')).toBeVisible();
    await shot(page, '13-2k');
  });
});
