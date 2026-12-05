import { test, expect } from '@playwright/test';
import { API, tokenDeApi } from './ambiente';
import { abrirTicket, entrar, pedidoPorApi } from './pos';

// LA REFERENCIA DEL PEDIDO EN LA PANTALLA (spec 104), contra la API local: el tablero enseña los 6 del
// final, el ticket la referencia completa y ningún «#N»; Ventas la encuentra en minúsculas y por sus 6
// del final; y el código de la sucursal se cambia desde Ajustes sin tocar las referencias hechas.
// Los pedidos que crea los cierra la limpieza de la suite.
const FORMA = /^[A-Z0-9]{6}\d{6}[23456789ABCDEFGHJKMNPQRSTUVWXYZ]{6}$/;

test.describe('referencia del pedido', () => {
  test('R1 · tablero con los 6 del final, ticket con la completa y sin «#N»', async ({ page }) => {
    const jwt = await tokenDeApi();
    const o = await pedidoPorApi(jwt);
    expect(o.reference, `el pedido nació con la referencia ${o.reference}`).toMatch(FORMA);
    await entrar(page);
    await page.goto('/pedidos');
    const tarjeta = page.locator('[data-order-card]').filter({ hasText: o.folioName }).first();
    await expect(tarjeta.getByText(o.reference.slice(-6), { exact: true })).toBeVisible({ timeout: 30_000 });
    await expect(tarjeta).not.toContainText(/#\d/);
    await tarjeta.getByRole('button', { name: 'Abrir cuenta' }).click();
    await abrirTicket(page);
    await expect(page.getByText(o.reference).first()).toBeVisible({ timeout: 30_000 });
    // En la pantalla del pedido, con su ticket abierto, no aparece ningún «#N».
    await expect(page.locator('body')).not.toContainText(/#\d/);
  });

  test('R2 · Ventas encuentra el pedido por su referencia en minúsculas y por sus 6 del final', async ({ page }) => {
    const jwt = await tokenDeApi();
    const o = await pedidoPorApi(jwt);
    await entrar(page);
    await page.goto('/ventas');
    const buscador = page.getByLabel('Buscar referencia o folio de plataforma');
    for (const q of [o.reference.toLowerCase(), o.reference.slice(-6).toLowerCase()]) {
      await buscador.fill(q);
      await expect(page.getByRole('row').filter({ hasText: o.folioName })).toHaveCount(1, { timeout: 30_000 });
    }
  });

  test('R3 · cambiar el código de la sucursal no cambia la referencia hecha', async ({ page }) => {
    const jwt = await tokenDeApi();
    const antes = await pedidoPorApi(jwt);
    const cab = { Authorization: `Bearer ${jwt}`, 'Content-Type': 'application/json' };
    const { items } = await (await fetch(`${API}/branches`, { headers: cab })).json() as { items: { id: number; code: string }[] };
    const original = items[0].code;
    const nuevo = original === 'PRUEBA' ? 'PRUEB2' : 'PRUEBA';
    // Todo dentro del try: si algo falla a medias, el código se devuelve igual.
    try {
      await entrar(page);
      await page.goto('/negocio');
      await page.getByText('Sucursales', { exact: true }).first().click();
      await page.getByRole('button', { name: 'Cambiar', exact: true }).first().click();
      const dialogo = page.getByRole('dialog');
      await dialogo.getByLabel('Código').fill(nuevo.toLowerCase());
      await expect(dialogo.getByText(new RegExp(`^${nuevo}\\d{6}K7M3PX$`))).toBeVisible();
      await dialogo.getByRole('button', { name: 'Guardar' }).click();
      await expect(page.getByText(nuevo, { exact: true })).toBeVisible({ timeout: 30_000 });
      const despues = await pedidoPorApi(jwt);
      expect(despues.reference.startsWith(nuevo)).toBe(true);
      const leido = await (await fetch(`${API}/orders/${antes.id}`, { headers: cab })).json() as { reference: string };
      expect(leido.reference, 'la referencia vieja cambió con el código').toBe(antes.reference);
    } finally {
      await fetch(`${API}/branches/${items[0].id}/code`, { method: 'PATCH', headers: cab, body: JSON.stringify({ code: original }) });
    }
  });
});
