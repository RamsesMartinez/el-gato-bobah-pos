import { test, expect } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import { API, tokenDeApi } from './ambiente';
import { entrar, fichas } from './pos';

// CUADRAR LA CUENTA DE PLATAFORMA CON EL PORTAL (spec 100, opción A de las maquetas), contra el
// servidor de verdad y a 1280×854. Lo que vitest no ve: que la diferencia la calcule la pantalla con
// el mismo total que guarda el servidor, y que la promoción llegue a la cuenta con quién la paga.
// Las capturas van a test-results/ (CAPTURAS_DIR para otra carpeta), nunca al repositorio.

const CAPTURAS = process.env.CAPTURAS_DIR ?? 'test-results/cuadre-con-portal';

async function api<T>(jwt: string, method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(`${API}${path}`, {
    method, headers: { Authorization: `Bearer ${jwt}`, 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r.json() as Promise<T>;
}

test.use({ viewport: { width: 1280, height: 854 }, hasTouch: true });

test('la diferencia contra el portal se registra como promoción y la cuenta cuadra', async ({ page }) => {
  const jwt = await tokenDeApi();
  const menu = await api<{ products: Array<{ id: number; name: string; groups?: unknown[] }>; platforms: Array<{ id: number; name: string }> }>(jwt, 'GET', '/pos/menu');
  const uber = menu.platforms.find((p) => p.name === 'Uber Eats');
  test.skip(!uber, 'este negocio no tiene Uber Eats');
  const simples = menu.products.filter((p) => (p.groups ?? []).length === 0).slice(0, 6);
  expect(simples.length).toBe(6);

  const id = randomUUID();
  const creada = await api<{ id: string; folioName: string; headerVersion: number }>(jwt, 'POST', '/pos/drafts', {
    id, orderId: null, lines: simples.map((p) => ({ opId: randomUUID(), productId: p.id, qty: '1', modifiers: [], notes: '' })),
  });
  const cuenta = await api<{ headerVersion: number; total: string }>(jwt, 'PATCH', `/pos/drafts/${creada.id}`,
    { expectedHeaderVersion: creada.headerVersion, platformId: uber!.id, serviceType: 'domicilio' });
  const portal = (Number(cuenta.total) - 10).toFixed(2);
  await api(jwt, 'PATCH', `/pos/drafts/${creada.id}`, { expectedHeaderVersion: cuenta.headerVersion, platformPortalTotal: portal });

  await entrar(page);
  await fichas(page).filter({ hasText: creada.folioName }).first().click();
  const encabezado = page.getByTestId('encabezado-plataforma');
  await expect(encabezado).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole('textbox', { name: 'Total en Uber Eats' })).toHaveValue(portal);
  const diferencia = page.getByRole('button', { name: /ver por qué no cuadra/ });
  await expect(diferencia).toContainText('$10.00 de más');
  await page.screenshot({ path: `${CAPTURAS}/1-diferencia.png` });

  // Seis renglones a 1280×854: cuántos se ven sin desplazar con el encabezado de plataforma.
  const visibles = await page.getByRole('button', { name: 'Quitar' }).evaluateAll((els) =>
    els.filter((e) => { const r = e.getBoundingClientRect(); return r.top >= 0 && r.bottom <= window.innerHeight; }).length);
  console.log(`renglones visibles a 1280×854 con el encabezado de plataforma: ${visibles} de 6`);
  expect(visibles).toBeGreaterThanOrEqual(4);

  await diferencia.click();
  await expect(page.getByText('Precios de Uber Eats en esta cuenta')).toBeVisible();
  await page.waitForTimeout(600); // la hoja termina de subir
  await page.screenshot({ path: `${CAPTURAS}/2-hoja.png` });
  await page.getByRole('button', { name: 'Es promoción de Uber Eats' }).click();
  await expect(page.getByRole('textbox', { name: 'Monto de la promoción' })).toHaveValue('10.00');
  await page.getByRole('button', { name: 'La tienda' }).click();
  await page.getByRole('button', { name: 'Registrar promoción' }).click();

  await expect(page.getByRole('button', { name: 'Cuadra con el portal' })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText('Promoción de Uber Eats · la paga la tienda')).toBeVisible();
  await page.waitForTimeout(600); // la hoja termina de bajar
  await page.screenshot({ path: `${CAPTURAS}/3-cuadra.png` });

  const guardada = await api<{ discountAbsorbedBy: string | null; portalDifference: string | null; discountTotal: string }>(jwt, 'GET', `/pos/drafts/${creada.id}`);
  expect(guardada.discountAbsorbedBy).toBe('store');
  expect(Number(guardada.portalDifference)).toBe(0);
  expect(Number(guardada.discountTotal)).toBe(10);
});
