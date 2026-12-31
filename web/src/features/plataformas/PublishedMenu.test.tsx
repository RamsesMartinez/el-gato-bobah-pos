import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { ApiError } from '../../api/client';
import * as api from '../../api/plataformas';
import type { MenuReviewResult, PublishedMenu } from '../../api/platformMenu';
import * as hookMenu from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';
import { MenuYPreciosPage } from './MenuYPreciosPage';

const menu = vi.hoisted(() => ({
  setManager: vi.fn(), published: vi.fn(), saveChange: vi.fn(), discardChange: vi.fn(), review: vi.fn(), upload: vi.fn(), uploads: vi.fn(), check: vi.fn(),
}));
vi.mock('../../api/platformMenu', async (orig) => ({ ...(await orig<object>()), platformMenuApi: menu }));
vi.mock('../../api/plataformas', async (orig) => ({
  ...(await orig<object>()), listarConexiones: vi.fn(), diferencias: vi.fn(), preciosDeLaTienda: vi.fn(),
}));
vi.mock('../../hooks/useMenu');

const store = (over: Partial<api.ConexionDePlataforma> = {}): api.ConexionDePlataforma => ({
  id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Centro', active: true, menuManager: 'pos', credentialsConfigured: true,
  lastRead: { id: 9, status: 'ok', startedAt: '2026-12-08T16:00:00Z', finishedAt: null, itemCount: 60, failureKind: null, stale: false }, ...over,
});
const item = (externalId: string, name: string, price: string, over = {}) => ({
  externalId, kind: 'platillo' as const, name, category: 'Crepas', price, linkedProductId: null, counterPrice: null, out: null, ...over,
});
const published = (over: Partial<PublishedMenu> = {}): PublishedMenu => ({
  manager: 'pos', readAt: '2026-12-08T16:00:00Z', openUpload: null, outByPos: 0,
  items: [item('dulce', 'Crepa dulce', '90', { linkedProductId: 1, counterPrice: '80' }), item('salada', 'Crepa salada', '100', { out: 'uber' }),
    item('nuez', 'Nuez', '15', { kind: 'opcion', category: 'Toppings' })],
  changes: [], ...over,
});
const price = { id: 5, action: 'price' as const, externalId: 'dulce', productId: null, name: 'Crepa dulce', price: '95' };
const removal = { id: 6, action: 'remove' as const, externalId: 'salada', productId: null, name: 'Crepa salada', price: null };
const review = (over: Partial<MenuReviewResult> = {}): MenuReviewResult => ({
  fingerprint: 'f1', wouldBeEmpty: false, skipped: [],
  changes: [{ kind: 'price', name: 'Crepa dulce', before: '90', after: '95', extras: [] }, { kind: 'removed', name: 'Crepa salada', before: '100', after: null, extras: [] }], ...over,
});
const upload = (id: number, status: string, over = {}) => ({ id, status, changeCount: 5, restoredFrom: null, by: 'Alex', at: '2026-12-28T18:12:00Z', ...over });

const show = () => render(
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <MemoryRouter initialEntries={['/plataformas/menu?p=6']}><Provider><MenuYPreciosPage /></Provider></MemoryRouter>
  </QueryClientProvider>,
);
const tap = (name: string | RegExp) => screen.findByRole('button', { name }).then((b) => userEvent.click(b));
const type = async (keys: string) => { for (const k of keys) await userEvent.click(screen.getByRole('button', { name: k })); };

beforeEach(() => {
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['platforms.configure', 'platform_prices.capture'] } as never });
  const product = (id: number, name: string, p: string) => ({ id, name, price: p, categoryId: 1, groups: [] });
  vi.mocked(hookMenu.useMenu).mockReturnValue({ data: {
    platforms: [{ id: 6, name: 'Uber Eats', markupPct: '35' }], products: [product(1, 'Dulce', '80'), product(2, 'Matcha', '70')], platformPrices: {}, platformModPrices: {},
  } } as never);
  vi.mocked(api.listarConexiones).mockResolvedValue([store()]);
  vi.mocked(api.diferencias).mockResolvedValue({ readAt: '', stale: false, differences: [], unpaired: 0 });
  menu.published.mockResolvedValue(published());
  menu.uploads.mockResolvedValue([]);
  menu.review.mockResolvedValue(review());
  menu.saveChange.mockResolvedValue({ id: 5 });
  menu.setManager.mockResolvedValue(undefined);
  menu.discardChange.mockResolvedValue(undefined);
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

describe('quién maneja el menú', () => {
  it('con Uber Eats a cargo la pantalla es la de siempre y dice de cuándo son los precios', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([store({ menuManager: 'platform' })]);
    show();
    expect(await screen.findByText(/Precios de Uber Eats · leídos el/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Diferencias' })).toBeTruthy();
    expect(menu.published).not.toHaveBeenCalled();
    await tap('El POS');
    await waitFor(() => expect(menu.setManager).toHaveBeenCalledWith(1, 'pos'));
  });

  it('regresar a Uber Eats se confirma diciendo qué se descarta y qué se reactiva', async () => {
    menu.published.mockResolvedValue(published({ changes: [price, removal], outByPos: 1 }));
    show();
    await screen.findByText('Por subir (2)');
    await userEvent.click(within(screen.getByRole('group', { name: 'Quién maneja el menú' })).getByRole('button', { name: 'Uber Eats' }));
    expect(await screen.findByText('¿Regresar el menú de Centro a Uber Eats?')).toBeTruthy();
    expect(screen.getByText('Se descartan 2 cambios por subir. Se reactiva 1 platillo agotado.')).toBeTruthy();
    expect(menu.setManager).not.toHaveBeenCalled();
    await tap('Regresar a Uber Eats');
    await waitFor(() => expect(menu.setManager).toHaveBeenCalledWith(1, 'platform'));
  });

  it('sin poder contar lo que se descarta, lo dice en vez de callarlo', async () => {
    menu.published.mockRejectedValue(new ApiError(502, 'PLATFORM_UNAVAILABLE', 'caído', ''));
    show();
    await screen.findByText(/No se pudo leer el menú/);
    await userEvent.click(within(screen.getByRole('group', { name: 'Quién maneja el menú' })).getByRole('button', { name: 'Uber Eats' }));
    expect(await screen.findByText('Se descartan los cambios por subir y se reactiva lo que agotó el POS.')).toBeTruthy();
  });

  // La API anterior no manda el campo: durante la subida de versión la pantalla sigue como estaba.
  it('sin el dato del servidor no ofrece cambiarlo', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([store({ menuManager: undefined })]);
    show();
    await screen.findByRole('button', { name: 'Diferencias' });
    expect(screen.queryByText('Quién maneja el menú')).toBeNull();
  });
});

describe('preparar cambios', () => {
  it('cambia un precio, y la primera tecla reemplaza el que había', async () => {
    show();
    await tap('Precio de Crepa dulce');
    expect(await screen.findByText('Publicado $90.00 · Mostrador $80.00')).toBeTruthy();
    await type('95');
    await tap('Guardar');
    await waitFor(() => expect(menu.saveChange).toHaveBeenCalledWith(1, { action: 'price', externalId: 'dulce', price: '95.00' }));
  });

  it('un platillo no puede quedar en $0 y un extra sí', async () => {
    show();
    await tap('Precio de Crepa dulce');
    await type('0');
    expect((screen.getByRole('button', { name: 'Guardar' }) as HTMLButtonElement).disabled).toBe(true);
    await tap('Cancelar');
    await tap('Precio de Nuez');
    await type('0');
    await tap('Guardar');
    await waitFor(() => expect(menu.saveChange).toHaveBeenCalledWith(1, { action: 'price', externalId: 'nuez', price: '0.00' }));
  });

  it('quita un platillo, nunca un extra, y deshace en el mismo lugar', async () => {
    menu.published.mockResolvedValue(published({ changes: [removal] }));
    show();
    await tap('Quitar Crepa dulce');
    await waitFor(() => expect(menu.saveChange).toHaveBeenCalledWith(1, { action: 'remove', externalId: 'dulce' }));
    expect(screen.queryByRole('button', { name: 'Quitar Nuez' })).toBeNull();
    await tap('Deshacer: no quitar Crepa salada');
    await waitFor(() => expect(menu.discardChange).toHaveBeenCalledWith(1, 6));
  });

  it('agrega un producto que no está publicado, con el precio de la plataforma propuesto', async () => {
    show();
    await tap('Agregar producto');
    expect(await screen.findByRole('button', { name: /Matcha/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Dulce/ })).toBeNull(); // ya publicado
    await tap(/Matcha/);
    await waitFor(() => expect(screen.getByTestId('precio-tecleado').textContent).toBe('$94.5'));
    await tap('Agregar');
    await waitFor(() => expect(menu.saveChange).toHaveBeenCalledWith(1, { action: 'add', productId: 2, price: '94.50' }));
  });

  it('lo que está por subir se toca para corregir su precio', async () => {
    menu.published.mockResolvedValue(published({ changes: [price, { id: 7, action: 'add', externalId: null, productId: 2, name: 'Matcha', price: '94' }] }));
    show();
    await tap('Cambiar precio de Matcha');
    await type('99');
    await tap('Guardar');
    await waitFor(() => expect(menu.saveChange).toHaveBeenCalledWith(1, { action: 'add', productId: 2, price: '99.00' }));
  });

  it('con un precio por subir no se puede quitar: se perdería el precio', async () => {
    menu.published.mockResolvedValue(published({ changes: [price] }));
    show();
    expect((await screen.findByRole('button', { name: 'Quitar Crepa dulce' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('sin poder leer el menú ofrece reintentar', async () => {
    menu.published.mockRejectedValueOnce(new ApiError(502, 'PLATFORM_MENU_UNREADABLE', 'no se pudo leer', ''));
    show();
    expect(await screen.findByText('No se pudo leer el menú de Uber Eats.')).toBeTruthy();
    await tap('Reintentar');
    expect(await screen.findByText('Crepa dulce')).toBeTruthy();
  });

  it('una tienda sin platillos ofrece agregar', async () => {
    menu.published.mockResolvedValue(published({ items: [] }));
    show();
    expect(await screen.findByText('La tienda no tiene platillos.')).toBeTruthy();
    expect((screen.getByRole('button', { name: /Revisar y subir/ }) as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('revisar y subir', () => {
  const open = async () => {
    menu.published.mockResolvedValue(published({ changes: [price, removal] }));
    show();
    await tap(/Revisar y subir/);
  };

  it('enseña qué cambia y solo sube al confirmar, con la huella de lo revisado', async () => {
    await open();
    expect(await screen.findByText('Cambian de precio (1)')).toBeTruthy();
    expect(screen.getByText('Salen (1)')).toBeTruthy();
    // En la revisión no se cambia de tienda ni de responsable.
    expect(screen.queryByText('Quién maneja el menú')).toBeNull();
    expect(menu.upload).not.toHaveBeenCalled();
    menu.upload.mockResolvedValue({ id: 3, status: 'uploaded' });
    await tap(/Subir a Uber Eats/);
    expect(await screen.findByText('Uber Eats ya tiene el menú nuevo')).toBeTruthy();
    expect(menu.upload).toHaveBeenCalledWith(1, 'f1', undefined);
  });

  it('si el menú cambió no sube y vuelve a enseñar la revisión nueva', async () => {
    await open();
    await screen.findByText('Cambian de precio (1)');
    menu.upload.mockRejectedValue(new ApiError(409, 'MENU_REVIEW_STALE', 'cambió', ''));
    menu.review.mockResolvedValue(review({ fingerprint: 'f2' }));
    await tap(/Subir a Uber Eats/);
    expect(await screen.findByText('El menú cambió, revisa otra vez')).toBeTruthy();
    menu.upload.mockResolvedValue({ id: 3, status: 'uploaded' });
    await tap(/Subir a Uber Eats/);
    await waitFor(() => expect(menu.upload).toHaveBeenLastCalledWith(1, 'f2', undefined));
  });

  it('sin respuesta de Uber Eats se comprueba, y no dice que subió', async () => {
    await open();
    await screen.findByText('Cambian de precio (1)');
    menu.upload.mockResolvedValue({ id: 3, status: 'unconfirmed' });
    await tap(/Subir a Uber Eats/);
    expect(await screen.findByText('No sabemos si llegó a Uber Eats')).toBeTruthy();
    expect(screen.queryByText('Uber Eats ya tiene el menú nuevo')).toBeNull();
    menu.check.mockResolvedValue({ id: 3, status: 'rejected' });
    await tap('Comprobar');
    expect(await screen.findByText('Uber Eats no aceptó la subida. Tus cambios siguen por subir.')).toBeTruthy();
  });

  it('dice lo que ya no aplica y no deja la tienda sin platillos', async () => {
    menu.review.mockResolvedValue(review({ wouldBeEmpty: true, skipped: [{ changeId: 8, name: 'Crepa vieja', reason: 'product_inactive' }] }));
    await open();
    expect(await screen.findByText('Ya no aplican (1)')).toBeTruthy();
    expect(screen.getByText('La tienda se quedaría sin platillos.')).toBeTruthy();
    expect((screen.getByRole('button', { name: /Subir a Uber Eats/ }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('enseña los extras que se publican con lo que entra', async () => {
    menu.review.mockResolvedValue(review({ changes: [{ kind: 'added', name: 'Alitas', before: null, after: '150', extras: [{ name: 'Salsa extra', price: '22.20' }] }] }));
    await open();
    expect(await screen.findByText('Salsa extra')).toBeTruthy();
    expect(screen.getByText('Con 1 extra')).toBeTruthy();
  });

  it('comprobar dice en qué quedó', async () => {
    menu.published.mockResolvedValue(published({ changes: [price], openUpload: { id: 3, status: 'unconfirmed' } }));
    show();
    menu.check.mockResolvedValueOnce({ id: 3, status: 'unconfirmed' });
    await tap('Comprobar');
    expect(await screen.findByText(/Todavía no aparece/)).toBeTruthy();
    menu.check.mockResolvedValueOnce({ id: 3, status: 'rejected' });
    await tap('Comprobar');
    expect(await screen.findByText(/no aceptó la subida/)).toBeTruthy();
  });

  it('con una subida sin confirmar no ofrece otra', async () => {
    menu.published.mockResolvedValue(published({ changes: [price], openUpload: { id: 3, status: 'unconfirmed' } }));
    show();
    expect(await screen.findByRole('button', { name: 'Comprobar' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Revisar y subir/ })).toBeNull();
  });
});

describe('subidas', () => {
  it('restaura con la misma revisión, y una rechazada no se restaura', async () => {
    menu.uploads.mockResolvedValue([upload(3, 'uploaded'), upload(2, 'rejected', { changeCount: 1 })]);
    show();
    await tap('Subidas');
    const row = await screen.findByTestId('subida-3');
    expect(row.textContent).toMatch(/Alex.*5 cambios · Subido/);
    expect(within(screen.getByTestId('subida-2')).queryByRole('button')).toBeNull();
    await userEvent.click(within(row).getByRole('button', { name: /Volver a como estaba antes/ }));
    expect(await screen.findByText(/Volver al menú anterior al/)).toBeTruthy();
    expect(menu.review).toHaveBeenCalledWith(1, 3);
    menu.upload.mockResolvedValue({ id: 4, status: 'uploaded' });
    await tap(/Restaurar en Uber Eats/);
    expect(await screen.findByText('Menú anterior restaurado')).toBeTruthy();
    expect(menu.upload).toHaveBeenCalledWith(1, 'f1', 3);
  });
});
