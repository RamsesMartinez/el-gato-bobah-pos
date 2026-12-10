import { render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi, beforeEach, test, expect, describe } from 'vitest';
import { MemoryRouter } from 'react-router';
import userEvent from '@testing-library/user-event';
import { Provider } from '../../components/ui/provider';
import { usePosStore } from '../../stores/pos';
import type { AccountItem, DraftView } from '../../types/pos';
import { cuenta } from './__fixtures__/cuentas';
import { reiniciarCaptura } from './useCuenta';
import { reportarResultado } from './useSinConexion';
import { act } from '@testing-library/react';
import { ApiError } from '../../api/client';
import { toaster } from '../../components/ui/toaster';
import { useSessionStore } from '../../stores/session';
import { POSPage } from './POSPage';

const pendientes = vi.hoisted(() => ({ current: [] as unknown[] }));
vi.mock('../../api/pedidosEntrantes', () => ({
  pedidosEntrantes: () => Promise.resolve(pendientes.current),
}));

const cashStatus = vi.hoisted(() => ({
  current: { open: true } as { open: boolean; deOtroDia?: boolean; openedAt?: string },
}));
const vivas = vi.hoisted(() => ({ current: [] as AccountItem[] }));
const api = vi.hoisted(() => ({
  getDraft: vi.fn(),
  order: vi.fn(),
  sendDraft: vi.fn(),
  discardDraft: vi.fn(),
  paymentMethods: vi.fn(),
  deliverOrder: vi.fn(),
}));
vi.mock('../../api/pos', () => ({
  posApi: {
    cashStatus: () => Promise.resolve(cashStatus.current),
    menu: () => Promise.resolve({ categories: [], products: [] }),
    popular: () => Promise.resolve({ items: [] }),
    modifierDefaults: () => Promise.resolve({}),
    businessSettings: () => Promise.resolve({ deliveryFee: '20', timezone: 'America/Mexico_City' }),
    folioNames: () => Promise.resolve({ items: ['Levkoy'] }),
    liveAccounts: () => Promise.resolve({ items: vivas.current, outstanding: '0.00', serverTime: '2026-10-08T16:00:00Z' }),
    quoteOrder: vi.fn(),
    ...api,
  },
}));
const menuQ = vi.hoisted(() => ({ error: null as Error | null, products: [] as unknown[], popular: [] as number[], soldOut: new Set<number>() }));
vi.mock('../../hooks/useMenu', () => ({
  useMenu: () => ({ data: { categories: [], products: menuQ.products, platforms: [] }, isLoading: false, error: menuQ.error }),
}));
vi.mock('../../hooks/usePopular', () => ({ usePopular: () => ({ data: menuQ.popular }) }));
vi.mock('../../hooks/useSoldOut', () => ({ useSoldOut: () => menuQ.soldOut }));
// EL ANCHO SE MOCKEA PORQUE JSDOM NO HACE LAYOUT: sin esto `wide` sería siempre false y la rama
// ancha del POS —donde viven la píldora y el panel— no se montaría nunca.
const anchoDelPos = vi.hoisted(() => ({ width: 500 }));
function tabletaBaja(baja: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: baja && query.includes('max-height'),
    media: query,
    onchange: null,
    addEventListener: () => {}, removeEventListener: () => {},
    addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
}
vi.mock('../../hooks/useContainerWidth', () => ({
  useContainerWidth: () => ({ ref: { current: null }, width: anchoDelPos.width }),
}));
vi.mock('../../hooks/useModifierDefaults', () => ({ useModifierDefaults: () => ({ data: {} }) }));

function draft(over: Partial<DraftView> = {}): DraftView {
  return {
    id: 'd-1', orderId: null, folioName: 'Levkoy', status: 'capturando', headerVersion: 1, version: 1,
    updatedAt: '', createdAt: '', openedBy: 'Ana', serviceType: 'mostrador', customerName: null,
    platformId: null, platformOrderRef: null, deliveryFee: '0.00', discount: { amount: '20.00' },
    lines: [{ id: 'l-1', version: 1, productId: 1, productName: 'Crepa', qty: '1', unitPrice: '95.00', modifiers: [], notes: '', lineTotal: '95.00', available: true }],
    subtotal: '95.00', discountTotal: '20.00', total: '75.00', unavailable: [], ...over,
  };
}

function montarArbol(ruta = '/pos') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <Provider>
        <MemoryRouter initialEntries={[ruta]}>
          <POSPage />
        </MemoryRouter>
      </Provider>
    </QueryClientProvider>
  );
}
const montar = () => render(montarArbol());

beforeEach(() => {
  vi.clearAllMocks();
  reiniciarCaptura();
  localStorage.clear();
  anchoDelPos.width = 500;
  tabletaBaja(false);
  cashStatus.current = { open: true };
  menuQ.error = null;
  menuQ.products = [];
  menuQ.popular = [];
  menuQ.soldOut = new Set();
  pendientes.current = [];
  vivas.current = [];
  usePosStore.setState({ selected: null });
  usePosStore.getState().reiniciarNueva();
  api.paymentMethods.mockResolvedValue({ items: [{ id: 1, name: 'Efectivo', kind: 'efectivo', deliveryPlatformId: null }] });
});

// Roles por empresa (spec 068): los controles salen por PERMISO. Un admin cuyo rol perdió el permiso
// no los ve, y un rol propio que lo tiene sí, aunque no se llame «admin» ni «gerente».
describe('los controles por permiso', () => {
  const entrar = (role: string, permissions: string[]) =>
    useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role, permissions } });

  test('«Abrir caja» se ofrece con cash.operate, no por ser admin', async () => {
    cashStatus.current = { open: false };
    entrar('admin', []);
    const { unmount } = montar();
    expect(await screen.findByText(/pídele a alguien que pueda abrirla/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /abrir caja/i })).not.toBeInTheDocument();
    unmount();
    entrar('', ['cash.operate']);
    montar();
    expect(await screen.findByRole('button', { name: /abrir caja/i })).toBeInTheDocument();
  });

  test('«Editar productos» se ofrece con menu.configure, no por ser admin', async () => {
    entrar('admin', ['cash.operate']);
    const { unmount } = montar();
    expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Editar productos' })).not.toBeInTheDocument();
    unmount();
    entrar('', ['menu.configure']);
    montar();
    expect(await screen.findByRole('button', { name: 'Editar productos' })).toBeInTheDocument();
  });
});

describe('caja', () => {
  // «Tomar pedidos sí, cobrar no» (spec 108): con la caja cerrada se vende, con la franja arriba.
  test('sin caja abierta se vende, con la franja de caja cerrada', async () => {
    cashStatus.current = { open: false };
    montar();
    expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
    expect(await screen.findByText('La caja está cerrada.')).toBeInTheDocument();
  });

  // El aviso de pedidos por aceptar lo pinta el shell en TODAS las pantallas (spec 093). Si Vender
  // montara el suyo, un mismo pedido saldría dos veces: dos botones de Aceptar para lo mismo.
  test('Vender no pinta su propio aviso de pedidos por aceptar', async () => {
    pendientes.current = [{ source: 'platform', id: 1, sourceName: 'Uber Eats', displayId: 'K4T2', customerName: 'Ana',
      customerPhone: '', address: '', serviceType: 'domicilio', total: '342.00', placedAt: null, decideBefore: null, lines: [] }];
    montar();
    expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
    expect(screen.queryByTestId('aviso-de-pedido-entrante')).not.toBeInTheDocument();
    expect(screen.queryByTestId('franja-de-entrantes')).not.toBeInTheDocument();
  });

  test('con caja abierta la pantalla de venta se muestra', async () => {
    montar();
    expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
    expect(screen.queryByText(/la caja está cerrada/i)).not.toBeInTheDocument();
  });

  // Un turno abierto de otro día avisa pero NO bloquea: un negocio prefiere una fecha corrida a una
  // caja parada.
  test('el aviso de turno viejo se ve y NO bloquea la pantalla de venta', async () => {
    cashStatus.current = { open: true, deOtroDia: true, openedAt: '2026-08-31T18:29:00Z' };
    montar();
    expect(await screen.findByText(/la caja lleva abierta desde/i)).toBeInTheDocument();
    expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
  });

  test('un turno de hoy, o sin el campo del servidor, no muestra el aviso', async () => {
    cashStatus.current = { open: true, deOtroDia: false };
    montar();
    expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
    expect(screen.queryByText(/la caja lleva abierta desde/i)).not.toBeInTheDocument();
  });
});

describe('una sola fila de cuentas (US1)', () => {
  // Las pestañas «Cuenta 1 · 2» vivían solo en una tableta y el botón naranja era otra puerta para
  // lo mismo. Las dos se fueron: la fila es la única.
  test('no quedan las pestañas locales ni el botón de pedidos por cobrar', async () => {
    vivas.current = [cuenta({ key: 'o:1', orderId: 1 })];
    montar();
    expect(await screen.findByRole('button', { name: /^Khao Manee ·/ })).toBeInTheDocument();
    expect(screen.queryByText(/Cuenta 1/)).toBeNull();
    expect(screen.queryByRole('button', { name: /por cobrar/i })).toBeNull();
  });

  // Con 10 cuentas la fila pinta solo las fichas completas y cuenta las demás: nada se desborda ni
  // se esconde detrás de un scroll horizontal.
  test('con 10 cuentas pinta las que caben y «+N» cuenta exactamente las demás', async () => {
    vivas.current = Array.from({ length: 10 }, (_, i) => cuenta({ key: `o:${i + 1}`, orderId: i + 1, folioName: `Gato ${i + 1}` }));
    montar();
    const fila = await screen.findByLabelText('Cuentas');
    await waitFor(() => expect(within(fila).getAllByRole('button').filter((b) => b.dataset.ficha === 'true').length).toBeGreaterThan(0));
    // La ficha de la cuenta nueva (sin productos, todavía no existe en el servidor) no es de las diez.
    const fichas = within(fila).getAllByRole('button')
      .filter((b) => b.dataset.ficha === 'true' && b.getAttribute('aria-label') !== 'Cuenta nueva, sin productos').length;
    expect(within(fila).getByRole('button', { name: new RegExp(`\\(${10 - fichas} más\\)`) })).toBeInTheDocument();
  });

  test('tocar una ficha la abre en el ticket', async () => {
    vivas.current = [cuenta({ key: 'd:d-1', kind: 'draft', draftId: 'd-1', orderId: null, folioName: 'Levkoy', state: 'capturing', group: 'capturing' })];
    api.getDraft.mockResolvedValue(draft());
    anchoDelPos.width = 1024;
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /^Levkoy ·/ }));
    expect(usePosStore.getState().selected).toEqual({ kind: 'draft', id: 'd-1' });
    expect(await screen.findByText('Crepa')).toBeInTheDocument();
  });

  // Con el panel abierto la fila tiene ~612 px: el buscador cede su ancho a las cuentas y se
  // despliega al tocarlo.
  test('con el panel abierto el buscador se pliega a un botón que despliega el campo', async () => {
    anchoDelPos.width = 1024;
    montar();
    const lupa = await screen.findByRole('button', { name: 'Buscar producto' });
    expect(screen.queryByPlaceholderText(/buscar/i)).toBeNull();
    await userEvent.click(lupa);
    expect(screen.getByPlaceholderText(/buscar/i)).toBeInTheDocument();
  });
});

// Spec 089, US2: lo que le falta a una cuenta se resuelve desde Vender sin abrirla primero.
describe('resolver una cuenta desde la columna', () => {
  const pedidoDe = (id: number, folioName: string, over: Record<string, unknown> = {}) => ({
    id, number: id, folioName, status: 'entregada', serviceType: 'mostrador', deliveryPlatformId: null,
    platformOrderRef: null, customerName: null, subtotal: '195.00', discount: '0.00', deliveryFee: '0.00',
    total: '195.00', currency: 'MXN', paid: false, outstanding: '195.00', openedAt: '',
    lines: [{ id: 1, productName: 'Crepa', quantity: '1', unitPrice: '195.00', lineTotal: '195.00', delivered: '1', cancelled: false, modifiers: [] }],
    payments: [], ...over,
  });

  test('«Cobrar» abre la hoja de cobro de ESE pedido aunque la cuenta abierta sea otra', async () => {
    anchoDelPos.width = 1024;
    vivas.current = [
      cuenta({ key: 'd:d-1', kind: 'draft', draftId: 'd-1', orderId: null, folioName: 'Levkoy', state: 'capturing', group: 'capturing' }),
      cuenta({ key: 'o:7', orderId: 7, folioName: 'Bosque de Noruega', state: 'delivered_owes', group: 'delivered_owes', outstanding: '195.00', total: '195.00' }),
    ];
    usePosStore.getState().seleccionar({ kind: 'draft', id: 'd-1' });
    api.getDraft.mockResolvedValue(draft());
    api.order.mockResolvedValue(pedidoDe(7, 'Bosque de Noruega'));
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Cobrar $195 Bosque de Noruega' }));
    await waitFor(() => expect(api.order).toHaveBeenCalledWith(7));
    const hoja = await screen.findByRole('dialog');
    expect(within(hoja).getAllByText(/\$195/).length).toBeGreaterThan(0);
  });

  // Revisión de la 089: con la red lenta, la respuesta tardía del primer «Cobrar» reemplazaba la hoja
  // que ya se estaba usando para otra cuenta, y lo tecleado se perdía.
  test('una respuesta tardía de otro «Cobrar» no reemplaza la hoja que ya está abierta', async () => {
    anchoDelPos.width = 1024;
    vivas.current = [
      cuenta({ key: 'o:7', orderId: 7, folioName: 'Bosque de Noruega', state: 'delivered_owes', outstanding: '195.00', total: '195.00' }),
      cuenta({ key: 'o:8', orderId: 8, folioName: 'Manx', state: 'delivered_owes', outstanding: '88.00', total: '88.00', openedAt: '2026-10-08T15:30:00Z' }),
    ];
    let soltar: (v: unknown) => void = () => {};
    api.order.mockImplementation((id: number) => (id === 7
      ? new Promise((r) => { soltar = r; })
      : Promise.resolve(pedidoDe(8, 'Manx', { total: '88.00', outstanding: '88.00' }))));
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Cobrar $195 Bosque de Noruega' }));
    await userEvent.click(screen.getByRole('button', { name: 'Cobrar $88 Manx' }));
    const hoja = await screen.findByRole('dialog');
    await waitFor(() => expect(within(hoja).getAllByText(/\$88/).length).toBeGreaterThan(0));
    await act(async () => { soltar(pedidoDe(7, 'Bosque de Noruega')); });
    expect(within(screen.getByRole('dialog')).queryAllByText(/\$195/)).toHaveLength(0);
  });

  // Prueba con usuario nuevo (089): entregar la cuenta ABIERTA ya pagada la cerraba, salía de la
  // columna, pero el ticket se quedaba en ella («falta $0», «Enviar a cocina») y el siguiente producto
  // se rechazaba con «ya está pagada y entregada». Al cerrarse, la tableta pasa a una cuenta nueva.
  test('entregar la cuenta abierta ya pagada deja la tableta en una cuenta nueva', async () => {
    anchoDelPos.width = 1024;
    vivas.current = [cuenta({ key: 'o:6', orderId: 6, folioName: 'Siamés', state: 'paid_in_kitchen', paid: '63.00', total: '63.00', outstanding: '0.00' })];
    usePosStore.getState().seleccionar({ kind: 'order', id: 6 });
    api.order.mockResolvedValue(pedidoDe(6, 'Siamés', { status: 'abierta', paid: true, outstanding: '0.00', total: '63.00' }));
    api.deliverOrder.mockResolvedValue(undefined);
    montar();
    await screen.findByRole('button', { name: /^Siamés ·/ });
    await userEvent.click((await screen.findAllByRole('button', { name: 'Entregar Siamés' }))[0]);
    await waitFor(() => expect(api.deliverOrder).toHaveBeenCalledWith(6));
    await waitFor(() => expect(usePosStore.getState().selected).toBeNull());
  });

  test('entregar la cuenta abierta que todavía debe la deja abierta para cobrarla', async () => {
    anchoDelPos.width = 1024;
    vivas.current = [cuenta({ key: 'o:5', orderId: 5, folioName: 'Persa', state: 'in_kitchen', outstanding: '90.00', total: '90.00' })];
    usePosStore.getState().seleccionar({ kind: 'order', id: 5 });
    api.order.mockResolvedValue(pedidoDe(5, 'Persa', { status: 'abierta', outstanding: '90.00', total: '90.00' }));
    api.deliverOrder.mockResolvedValue(undefined);
    montar();
    await userEvent.click((await screen.findAllByRole('button', { name: 'Entregar Persa' }))[0]);
    await waitFor(() => expect(api.deliverOrder).toHaveBeenCalledWith(5));
    expect(usePosStore.getState().selected).toEqual({ kind: 'order', id: 5 });
  });

  test('«Entregar» entrega ese pedido sin abrirlo', async () => {
    anchoDelPos.width = 1024;
    vivas.current = [cuenta({ key: 'o:6', orderId: 6, folioName: 'Siamés', state: 'paid_in_kitchen', paid: '63.00', total: '63.00', outstanding: '0.00' })];
    api.deliverOrder.mockResolvedValue(undefined);
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Entregar Siamés' }));
    await waitFor(() => expect(api.deliverOrder).toHaveBeenCalledWith(6));
    expect(usePosStore.getState().selected).toBeNull();
  });
});

// LAS SUPERFICIES QUE PINTAN EL TOTAL TIENEN QUE DECIR LO MISMO: el total del SERVIDOR, con su
// descuento. A 1024×600 el panel arranca colapsado y la píldora es la que se ve todo el día.
test.each([500, 1024])('la píldora y la barra pintan el total del servidor, con descuento (ancho %i)', async (ancho) => {
  anchoDelPos.width = ancho;
  tabletaBaja(true);
  usePosStore.getState().seleccionar({ kind: 'draft', id: 'd-1' });
  api.getDraft.mockResolvedValue(draft());
  montar();
  await waitFor(() => expect(screen.getAllByText(/art ·/).length).toBeGreaterThan(0));
  for (const s of screen.getAllByText(/art ·/)) {
    expect(s.textContent, 'esta superficie no pinta el total que cobra el servidor').toContain('$75');
  }
});

// El menú de Chakra se porta a otro nodo: si sobreviviera al panel que lo contiene, quedaría
// flotando sobre el catálogo sin dueño.
test('el menú de la cuenta no queda flotando cuando el panel se va', async () => {
  anchoDelPos.width = 1024;
  usePosStore.getState().seleccionar({ kind: 'draft', id: 'd-1' });
  api.getDraft.mockResolvedValue(draft());
  const { rerender } = montar();
  await screen.findByText('Crepa');
  await userEvent.click(await screen.findByRole('button', { name: 'Más opciones de la cuenta' }));
  expect(await screen.findByRole('menuitem', { name: /Descuento/ })).toBeInTheDocument();
  anchoDelPos.width = 500;
  rerender(montarArbol());
  expect(screen.queryByRole('menuitem', { name: /Descuento/ })).toBeNull();
});

// VALIDACIÓN COMO USUARIO NUEVO.
describe('lo que encontró la validación como usuario nuevo', () => {
  // «Abrir cuenta» del tablero dejaba la cuenta elegida con el ticket cerrado: un toque más.
  test('«Abrir cuenta» desde otra pantalla abre también el ticket', async () => {
    tabletaBaja(true);
    anchoDelPos.width = 1024;
    api.order.mockResolvedValue({ id: 30, number: 7, folioName: 'Devon Rex', status: 'abierta', serviceType: 'mostrador',
      deliveryPlatformId: null, platformOrderRef: null, customerName: null, subtotal: '58', discount: '0', deliveryFee: '0',
      total: '58', currency: 'MXN', paid: false, outstanding: '58', openedAt: '', lines: [], payments: [] });
    render(montarArbol('/pos?pedido=30'));
    expect(await screen.findByRole('button', { name: 'Ocultar pedido' })).toBeInTheDocument();
    expect(usePosStore.getState().selected).toEqual({ kind: 'order', id: 30 });
  });

  // El aviso de sin conexión tapaba la fila de canales. Va sobre los productos, que sin red no se
  // pueden agregar de todos modos.
  test('sin conexión el aviso va sobre los productos, no sobre los canales', async () => {
    anchoDelPos.width = 1024;
    montar();
    await screen.findByLabelText('Cuentas');
    act(() => reportarResultado(new TypeError('Failed to fetch')));
    const aviso = await screen.findByRole('alert');
    expect(screen.getByTestId('zona-de-productos').contains(aviso)).toBe(true);
    act(() => reportarResultado(null));
  });
});

// DESCARTAR CON LA VERSIÓN QUE VIO ESTA TABLETA. Si otra tableta agregó algo justo antes, el servidor
// responde DRAFT_CHANGED sin descartar: la cuenta se queda abierta y se recarga, no se da por perdida.
describe('descartar la cuenta', () => {
  const descartarDesdeElMenu = async () => {
    await screen.findByText('Crepa');
    await userEvent.click(await screen.findByRole('button', { name: 'Más opciones de la cuenta' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: /Descartar cuenta/ }));
    await userEvent.click(await screen.findByRole('button', { name: 'Descartar' }));
  };

  beforeEach(() => {
    anchoDelPos.width = 1024;
    usePosStore.getState().seleccionar({ kind: 'draft', id: 'd-1' });
    api.getDraft.mockResolvedValue(draft({ version: 6 }));
  });

  test('manda la versión de la cuenta que está en pantalla', async () => {
    api.discardDraft.mockResolvedValue(undefined);
    montar();
    await descartarDesdeElMenu();
    await waitFor(() => expect(api.discardDraft).toHaveBeenCalledWith('d-1', 6));
    await waitFor(() => expect(usePosStore.getState().selected).toBeNull());
  });

  test('con 409 la cuenta sigue abierta y se vuelve a pedir al servidor', async () => {
    api.discardDraft.mockRejectedValue(new ApiError(409, 'DRAFT_CHANGED', 'x', 'r'));
    const avisos = vi.spyOn(toaster, 'create');
    montar();
    await screen.findByText('Crepa');
    const lecturas = api.getDraft.mock.calls.length;
    await descartarDesdeElMenu();
    await waitFor(() => expect(api.discardDraft).toHaveBeenCalled());
    await waitFor(() => expect(api.getDraft.mock.calls.length).toBeGreaterThan(lecturas));
    expect(usePosStore.getState().selected).toEqual({ kind: 'draft', id: 'd-1' });
    expect(avisos).toHaveBeenCalledWith(expect.objectContaining({ title: 'La cuenta cambió en otra tableta' }));
  });
});

// La tableta revisa el menú cada minuto. Si una revisión falla sin red, React Query conserva el
// menú pero también reporta el error: la pantalla de venta no puede caerse a «Error cargando el
// menú» con un menú perfectamente usable en memoria.
test('una revisión del menú que falla no tumba la pantalla de venta si ya hay menú', async () => {
  menuQ.error = new Error('sin red');
  montar();
  expect(await screen.findByPlaceholderText(/buscar/i)).toBeInTheDocument();
  expect(screen.queryByText(/error cargando el menú/i)).not.toBeInTheDocument();
});

// Spec 092: lo apagado para Mostrador ya no viene en el menú, y «Top» no lo resucita aunque el
// servidor lo cuente entre los más vendidos; y un agotado se ve en el mosaico con su etiqueta.
describe('dónde se vende y agotado en Vender', () => {
  const producto = (id: number, name: string) => ({ id, name, price: '30.00', categoryId: 1, groups: [], favorite: false });

  test('«Top» no muestra un producto que ya no está en el menú', async () => {
    menuQ.products = [producto(1, 'Agua de jamaica')];
    menuQ.popular = [99, 1];
    montar();
    expect(await screen.findByText('Agua de jamaica')).toBeInTheDocument();
    expect(screen.getAllByRole('button').some((b) => b.textContent?.includes('99'))).toBe(false);
  });

  test('un agotado sale con su etiqueta', async () => {
    menuQ.products = [producto(1, 'Agua de jamaica'), producto(2, 'Lata de refresco')];
    menuQ.soldOut = new Set([2]);
    montar();
    const tile = (await screen.findByText('Lata de refresco')).closest('button')!;
    expect(within(tile).getByText('Agotado')).toBeInTheDocument();
    const otro = screen.getByText('Agua de jamaica').closest('button')!;
    expect(within(otro).queryByText('Agotado')).not.toBeInTheDocument();
  });
});

