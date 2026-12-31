import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';

import { Provider } from '../../components/ui/provider';
import { useSessionStore } from '../../stores/session';
import { ApiError } from '../../api/client';
import { SeAcaboPage } from './SeAcaboPage';

const out = vi.hoisted(() => ({ search: vi.fn(), suggestions: vi.fn(), report: vi.fn(), undo: vi.fn(), notFound: vi.fn() }));
vi.mock('../../api/stockOut', async (orig) => ({ ...(await orig<object>()), stockOutApi: out }));
const dishes = vi.hoisted(() => ({ dishes: vi.fn(), setDishes: vi.fn() }));
vi.mock('../../api/platformMenu', async (orig) => ({ ...(await orig<object>()), platformMenuApi: dishes }));
const back = vi.hoisted(() => ({ warehouses: vi.fn() }));
vi.mock('../../api/backoffice', async (orig) => ({ ...(await orig<object>()), backofficeApi: back }));

const queso = { itemType: 'ingrediente' as const, id: 1, name: 'Queso crema', unit: 'g' };
const bolsa = { itemType: 'ingrediente' as const, id: 2, name: 'Bolsa grande', unit: 'pieza' };

function montar(qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
  return render(
    <QueryClientProvider client={qc}>
      <Provider>
        <MemoryRouter><SeAcaboPage /></MemoryRouter>
      </Provider>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  out.suggestions.mockResolvedValue({ frequent: [queso, bolsa], today: [], undoSeconds: 90 });
  out.search.mockResolvedValue({ items: [queso] });
  out.report.mockResolvedValue({ id: 7, kind: 'report', notificationId: 3, delta: '-3', undoUntil: new Date(Date.now() + 90_000).toISOString(), confirmations: 1 });
  out.undo.mockResolvedValue(undefined);
  out.notFound.mockResolvedValue({ id: 8, notificationId: 4 });
  dishes.dishes.mockResolvedValue([]);
  dishes.setDishes.mockResolvedValue({ stillOut: false });
  back.warehouses.mockResolvedValue({ items: [{ id: 1, name: 'Local', isSales: true, isActive: true, itemsWithStock: 2 }] });
  useSessionStore.setState({ user: { id: 1, name: 'Ana', role: 'gerente', permissions: ['inventory.view'] } as never });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); });

// confirmar: primer toque, la gracia y el segundo toque sobre el mismo mosaico.
async function confirmar(boton: HTMLElement) {
  const nombre = boton.textContent ?? '';
  fireEvent.click(boton);
  await new Promise((r) => setTimeout(r, 450));
  const otra = screen.getAllByRole('button').find((b) => (b.textContent ?? '').startsWith(nombre.slice(0, 8)));
  fireEvent.click(otra ?? boton);
}

describe('Se acabó', () => {
  test('el primer toque arma el mosaico y el segundo reporta; nunca manda cantidad', async () => {
    montar();
    const mosaico = await screen.findByRole('button', { name: /Queso crema/ });
    fireEvent.click(mosaico);
    expect(out.report).not.toHaveBeenCalled();
    expect(screen.getByText('Toca otra vez para avisar que se acabó')).toBeTruthy();
    await new Promise((r) => setTimeout(r, 450));
    fireEvent.click(screen.getByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(1));
    const [item, key] = out.report.mock.calls[0];
    expect(item).toEqual(queso);
    expect(key).toMatch(/^[0-9a-f-]{36}$/);
    expect(JSON.stringify(out.report.mock.calls[0])).not.toMatch(/quantity|qty/);
    expect(await screen.findByText(/Queso crema quedó en 0/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Deshacer/ })).toBeTruthy();
  });

  // El e2e lo vio: con la pantalla abierta un rato, «Deshacer» arrancaba en 92 s, porque la cuenta
  // usaba la hora en que se montó la pantalla hasta el primer tic. Y la revisión: la hora límite viene
  // del reloj de la base; con la tableta 60 s atrasada prometía 150 s y el servidor rechaza a los 90.
  test('la cuenta del deshacer arranca en 90 s aunque la pantalla lleve rato abierta o su reloj vaya atrasado', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, toFake: ['Date'] });
    montar();
    const mosaico = await screen.findByRole('button', { name: /Queso crema/ });
    vi.setSystemTime(Date.now() + 30_000);
    out.report.mockResolvedValue({ id: 7, kind: 'report', notificationId: 3, delta: '-3', undoUntil: new Date(Date.now() + 150_000).toISOString(), confirmations: 1 });
    await confirmar(mosaico);
    expect(await screen.findByRole('button', { name: /Deshacer · (89|90) s/ })).toBeTruthy();
  });

  // Si el servidor guardó el reporte y la respuesta se perdió, reintentar el MISMO artículo reusa la
  // llave (no duplica); reportar OTRO con esa llave devolvía el reporte del primero y la pantalla decía
  // «leche quedó en 0» sin que la leche cambiara.
  test('tras un error, reportar otro artículo estrena llave y reintentar el mismo la reusa', async () => {
    out.report.mockRejectedValueOnce(new ApiError(0, 'NETWORK', 'sin red', 'r'));
    montar();
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(1));
    await screen.findByRole('alert');
    await confirmar(screen.getByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(2));
    expect(out.report.mock.calls[1][1]).toBe(out.report.mock.calls[0][1]);
    await screen.findByText(/Queso crema quedó en 0/);
    out.report.mockRejectedValueOnce(new ApiError(0, 'NETWORK', 'sin red', 'r'));
    await confirmar(screen.getByRole('button', { name: /Bolsa grande/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(3));
    await confirmar(screen.getByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(4));
    expect(out.report.mock.calls[3][1]).not.toBe(out.report.mock.calls[2][1]);
  });

  test('mientras un reporte va en camino, «No lo encuentro» no se puede tocar', async () => {
    out.search.mockResolvedValue({ items: [queso] });
    let soltar: (v: unknown) => void = () => {};
    out.report.mockReturnValue(new Promise((r) => { soltar = r; }));
    montar();
    fireEvent.change(await screen.findByRole('textbox', { name: '¿Qué se acabó?' }), { target: { value: 'queso' } });
    await confirmar(await screen.findByRole('button', { name: /^Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalled());
    expect((screen.getByRole('button', { name: /No lo encuentro/ }) as HTMLButtonElement).disabled).toBe(true);
    soltar({ id: 7, kind: 'report', notificationId: 3, delta: '-3', undoUntil: new Date().toISOString(), confirmations: 1 });
  });

  test('si deshacer falla, el botón de deshacer sigue ahí', async () => {
    out.undo.mockRejectedValueOnce(new ApiError(0, 'NETWORK', 'sin red', 'r'));
    montar();
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    fireEvent.click(await screen.findByRole('button', { name: /Deshacer/ }));
    await screen.findByRole('alert');
    expect(screen.getByRole('button', { name: /Deshacer/ })).toBeTruthy();
    expect(screen.getByText(/Queso crema quedó en 0/)).toBeTruthy();
  });

  test('si falla el reporte de otro, el deshacer del primero sigue ahí', async () => {
    montar();
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    await screen.findByRole('button', { name: /Deshacer/ });
    out.report.mockRejectedValueOnce(new ApiError(0, 'NETWORK', 'sin red', 'r'));
    await confirmar(screen.getByRole('button', { name: /Bolsa grande/ }));
    await screen.findByRole('alert');
    expect(screen.getByRole('button', { name: /Deshacer/ })).toBeTruthy();
  });

  test('mientras busca el texto nuevo no enseña los resultados del anterior', async () => {
    out.search.mockImplementation(async (q: string) => (q === 'queso' ? { items: [queso] } : new Promise(() => {})));
    montar();
    const caja = await screen.findByRole('textbox', { name: '¿Qué se acabó?' });
    fireEvent.change(caja, { target: { value: 'queso' } });
    await screen.findByText('1 coinciden');
    fireEvent.change(caja, { target: { value: 'bolsa' } });
    expect(screen.queryByText('1 coinciden')).toBeNull();
    expect(screen.queryByRole('button', { name: /^Queso crema/ })).toBeNull();
  });

  test('el nombre del mosaico se parte en dos renglones: «… 1 L» y «… 5 L» no se ven iguales', async () => {
    montar();
    const nombre = await screen.findByText('Queso crema');
    expect(getComputedStyle(nombre).getPropertyValue('-webkit-line-clamp')).toBe('2');
  });

  test('un doble toque rápido no confirma (0.4 s de gracia)', async () => {
    montar();
    const mosaico = await screen.findByRole('button', { name: /Queso crema/ });
    fireEvent.click(mosaico);
    fireEvent.click(mosaico);
    await new Promise((r) => setTimeout(r, 50));
    expect(out.report).not.toHaveBeenCalled();
  });

  test('tocar otro mueve el armado y no reporta dos', async () => {
    montar();
    fireEvent.click(await screen.findByRole('button', { name: /Queso crema/ }));
    await new Promise((r) => setTimeout(r, 450));
    fireEvent.click(screen.getByRole('button', { name: /Bolsa grande/ }));
    expect(out.report).not.toHaveBeenCalled();
    expect(screen.getAllByText('Toca otra vez para avisar que se acabó')).toHaveLength(1);
  });

  test('el armado se quita solo a los 4 s', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    montar();
    fireEvent.click(await screen.findByRole('button', { name: /Queso crema/ }));
    expect(screen.queryByText('Toca otra vez para avisar que se acabó')).toBeTruthy();
    await act(async () => { vi.advanceTimersByTime(4100); });
    expect(screen.queryByText('Toca otra vez para avisar que se acabó')).toBeNull();
  });

  test('escribir quita el armado y busca', async () => {
    montar();
    fireEvent.click(await screen.findByRole('button', { name: /Queso crema/ }));
    fireEvent.change(screen.getByRole('textbox', { name: '¿Qué se acabó?' }), { target: { value: 'quesos' } });
    expect(screen.queryByText('Toca otra vez para avisar que se acabó')).toBeNull();
    await waitFor(() => expect(out.search).toHaveBeenCalledWith('quesos', undefined));
  });

  test('«No lo encuentro» también pide un segundo toque y no toca existencias', async () => {
    out.search.mockResolvedValue({ items: [] });
    montar();
    fireEvent.change(await screen.findByRole('textbox', { name: '¿Qué se acabó?' }), { target: { value: 'servitoallas' } });
    const fila = await screen.findByRole('button', { name: /No lo encuentro/ });
    fireEvent.click(fila);
    expect(out.notFound).not.toHaveBeenCalled();
    await new Promise((r) => setTimeout(r, 450));
    fireEvent.click(screen.getByRole('button', { name: /No lo encuentro/ }));
    await waitFor(() => expect(out.notFound).toHaveBeenCalledWith('servitoallas', expect.stringMatching(/^[0-9a-f-]{36}$/)));
    expect(out.report).not.toHaveBeenCalled();
    expect(await screen.findByText(/Avisamos «servitoallas»/)).toBeTruthy();
  });

  test('el tope por hora se dice en pantalla', async () => {
    out.report.mockRejectedValue(new ApiError(429, 'REPORT_LIMIT', 'llegaste al límite de 20 reportes por hora; pide a quien compra que revise los avisos', 'r'));
    montar();
    fireEvent.click(await screen.findByRole('button', { name: /Queso crema/ }));
    await new Promise((r) => setTimeout(r, 450));
    fireEvent.click(screen.getByRole('button', { name: /Queso crema/ }));
    expect(await screen.findByText(/límite de 20 reportes por hora/)).toBeTruthy();
  });

  test('el aviso de deshacer vive en un hueco de alto fijo: los mosaicos no se mueven', async () => {
    montar();
    fireEvent.click(await screen.findByRole('button', { name: /Queso crema/ }));
    expect(screen.getByTestId('hueco-del-aviso').getAttribute('data-alto')).toBe('76');
    await new Promise((r) => setTimeout(r, 450));
    fireEvent.click(screen.getByRole('button', { name: /Queso crema/ }));
    await screen.findByText(/Queso crema quedó en 0/);
    expect(screen.getByTestId('hueco-del-aviso').getAttribute('data-alto')).toBe('76');
  });
});

// VARIOS ALMACENES (spec 094): el de venta va sin almacén; otro, con su id.
describe('se acabó por almacén (spec 094)', () => {
  test('con un solo almacén no pregunta de cuál y reporta sin almacén', async () => {
    montar();
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(1));
    expect(out.report.mock.calls[0][2]).toBeUndefined();
    expect(screen.queryByRole('group', { name: '¿De qué almacén?' })).toBeNull();
  });
  test('con dos pregunta de cuál y la Bodega va con su id y su propia clave', async () => {
    back.warehouses.mockResolvedValue({ items: [
      { id: 1, name: 'Local', isSales: true, isActive: true, itemsWithStock: 2 },
      { id: 2, name: 'Bodega', isSales: false, isActive: true, itemsWithStock: 1 },
    ] });
    out.report.mockRejectedValueOnce(new Error('red'));
    montar();
    const grupo = await screen.findByRole('group', { name: '¿De qué almacén?' });
    expect(screen.getByRole('button', { name: 'Local · de venta' })).toHaveAttribute('aria-pressed', 'true');
    // Falla en el local; el mismo artículo en la bodega no reusa la clave del local.
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole('button', { name: 'Bodega' }));
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    await waitFor(() => expect(out.report).toHaveBeenCalledTimes(2));
    expect(out.report.mock.calls[1][2]).toBe(2);
    expect(out.report.mock.calls[1][1]).not.toBe(out.report.mock.calls[0][1]);
    expect(await screen.findByText(/quedó en 0 en Bodega/)).toBeTruthy();
    expect(grupo).toBeInTheDocument();
  });
  // Prueba con alguien nuevo: el segundo toque no decía dónde quedaba en 0 ni que la existencia se
  // pone en 0; con Bodega elegida, quien reporta no sabía si avisaba del mostrador o de la bodega.
  test('con dos, el primer toque anuncia que queda en 0 en el almacén elegido', async () => {
    back.warehouses.mockResolvedValue({ items: [
      { id: 1, name: 'Local', isSales: true, isActive: true, itemsWithStock: 2 },
      { id: 2, name: 'Bodega', isSales: false, isActive: true, itemsWithStock: 1 },
    ] });
    montar();
    await screen.findByRole('group', { name: '¿De qué almacén?' });
    fireEvent.click(screen.getByRole('button', { name: 'Bodega' }));
    fireEvent.click(await screen.findByRole('button', { name: /Queso crema/ }));
    // Corto a propósito (revisión de código): el largo bajaba a tres renglones y hacía crecer el
    // mosaico justo bajo el dedo antes del segundo toque. El detalle va en el aviso de después.
    expect(await screen.findByText('Otra vez: queda en 0 en Bodega')).toBeTruthy();
  });
  // Revisión de código: «se acabó» pone la existencia en 0 y la lista de compra seguía sin pedirlo.
  test('reportar invalida la lista de compra', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const inv = vi.spyOn(qc, 'invalidateQueries');
    montar(qc);
    await confirmar(await screen.findByRole('button', { name: /Queso crema/ }));
    await screen.findByText(/Queso crema quedó en 0/);
    expect(inv).toHaveBeenCalledWith({ queryKey: ['lista-de-compra'] });
  });
  // «Ya reportado» es del almacén: lo que se reportó en Bodega no puede salir reportado en Local.
  test('la búsqueda va con el almacén elegido; en el de venta, sin almacén', async () => {
    back.warehouses.mockResolvedValue({ items: [
      { id: 1, name: 'Local', isSales: true, isActive: true, itemsWithStock: 2 },
      { id: 2, name: 'Bodega', isSales: false, isActive: true, itemsWithStock: 1 },
    ] });
    montar();
    await screen.findByRole('group', { name: '¿De qué almacén?' });
    const caja = screen.getByRole('textbox', { name: '¿Qué se acabó?' });
    fireEvent.change(caja, { target: { value: 'queso' } });
    await waitFor(() => expect(out.search).toHaveBeenCalledWith('queso', undefined));
    fireEvent.click(screen.getByRole('button', { name: 'Bodega' }));
    await waitFor(() => expect(out.search).toHaveBeenCalledWith('queso', 2));
  });
  test('lo reportado hoy dice el almacén con dos o más', async () => {
    back.warehouses.mockResolvedValue({ items: [
      { id: 1, name: 'Local', isSales: true, isActive: true, itemsWithStock: 2 },
      { id: 2, name: 'Bodega', isSales: false, isActive: true, itemsWithStock: 1 },
    ] });
    out.suggestions.mockResolvedValue({ frequent: [], undoSeconds: 90, today: [{ id: 3, kind: 'report', name: 'Cajeta', reportedAt: '2026-11-23T15:00:00Z',
      reportedById: 1, reportedBy: 'Ana', undoneAt: null, moved: true, open: true, warehouseId: 2, warehouseName: 'Bodega' }] });
    montar();
    expect((await screen.findByText('Cajeta')).closest('[data-row]')!.textContent).toContain('Bodega');
  });
});

// Platillos publicados en las tiendas a cargo del POS (spec 123).
describe('Se acabó · platillos de Uber Eats', () => {
  const combo = { name: 'Combo pareja', stores: ['Centro'], refs: [{ connectionId: 1, externalId: 'combo' }], out: false };

  test('salen en la misma búsqueda y se agotan con el segundo toque, sin tocar existencias', async () => {
    dishes.dishes.mockImplementation((q: string) => Promise.resolve(q ? [combo] : []));
    montar();
    fireEvent.change(screen.getByLabelText('¿Qué se acabó?'), { target: { value: 'co' } });
    const boton = await screen.findByRole('button', { name: /Combo pareja/ });
    expect(await screen.findByText('2 coinciden')).toBeTruthy();
    await confirmar(boton);
    await waitFor(() => expect(dishes.setDishes).toHaveBeenCalledWith(combo.refs, true));
    expect(await screen.findByText('Combo pareja se está agotando en Uber Eats')).toBeTruthy();
    expect(out.report).not.toHaveBeenCalled();
  });

  test('lo agotado a mano se reactiva desde el panel', async () => {
    dishes.dishes.mockResolvedValue([{ ...combo, out: true }]);
    montar();
    fireEvent.click(await screen.findByRole('button', { name: 'Reactivar Combo pareja' }));
    await waitFor(() => expect(dishes.setDishes).toHaveBeenCalledWith(combo.refs, false));
  });

  test('reactivar algo que sigue sin insumo no promete que vuelve', async () => {
    dishes.dishes.mockResolvedValue([{ ...combo, out: true }]);
    dishes.setDishes.mockResolvedValue({ stillOut: true });
    montar();
    fireEvent.click(await screen.findByRole('button', { name: 'Reactivar Combo pareja' }));
    expect(await screen.findByText(/Combo pareja sigue agotado/)).toBeTruthy();
  });

  test('reactivar un platillo no quita el deshacer de un reporte vigente', async () => {
    dishes.dishes.mockResolvedValue([{ ...combo, out: true }]);
    montar();
    await confirmar(await screen.findByRole('button', { name: /Bolsa grande/ }));
    await screen.findByRole('button', { name: /Deshacer/ });
    fireEvent.click(screen.getByRole('button', { name: 'Reactivar Combo pareja' }));
    expect(await screen.findByText(/Combo pareja se está reactivando/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Deshacer/ })).toBeTruthy();
  });

  test('si los platillos fallan, reportar artículos sigue sirviendo', async () => {
    dishes.dishes.mockRejectedValue(new Error('caído'));
    montar();
    fireEvent.change(screen.getByLabelText('¿Qué se acabó?'), { target: { value: 'queso' } });
    expect(await screen.findByText('1 coinciden')).toBeTruthy();
    expect(screen.queryByText('Agotado en Uber Eats')).toBeNull();
  });
});
