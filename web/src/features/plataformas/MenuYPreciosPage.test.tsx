import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { MenuYPreciosPage } from './MenuYPreciosPage';
import * as api from '../../api/plataformas';
import { posApi } from '../../api/pos';
import { ApiError } from '../../api/client';
import * as hookMenu from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';

vi.mock('../../api/plataformas', async () => {
  const real = await vi.importActual<typeof api>('../../api/plataformas');
  return { ...real, listarConexiones: vi.fn(), diferencias: vi.fn(), leerMenu: vi.fn(), preciosDeLaTienda: vi.fn() };
});
vi.mock('../../hooks/useMenu');

const tienda: api.ConexionDePlataforma = {
  id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro',
  active: true, credentialsConfigured: true,
  lastRead: { id: 9, status: 'ok', startedAt: '2026-12-08T16:00:00Z', finishedAt: null, itemCount: 60, failureKind: null, stale: false },
};

function Donde() {
  const l = useLocation();
  return <output data-testid="donde">{l.pathname}</output>;
}

let qc: QueryClient;
const montar = (url = '/plataformas/menu?p=6') => {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Provider>
          <Routes>
            <Route path="/plataformas/menu" element={<MenuYPreciosPage />} />
            <Route path="*" element={<Donde />} />
          </Routes>
        </Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

const producto = (id: number, name: string, price: string) => ({
  id, name, price, sku: null, description: null, cost: '0', margin: '0', categoryId: 1, type: 'simple', favorite: false,
  imageUrl: null, trackStock: false, groups: [],
});

beforeEach(() => {
  vi.clearAllMocks();
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['platforms.configure', 'platform_prices.capture'] } as never });
  vi.mocked(hookMenu.useMenu).mockReturnValue({
    data: {
      platforms: [{ id: 6, name: 'Uber Eats', markupPct: '35' }, { id: 7, name: 'Rappi', markupPct: '20' }],
      products: [producto(1, 'Taro', '62.00'), producto(2, 'Matcha', '70.00'), producto(3, 'Horchata', '50.00')],
      platformPrices: { 7: { 2: '95.00' } },
      platformModPrices: {},
    },
  } as never);
  vi.mocked(api.listarConexiones).mockResolvedValue([tienda]);
  vi.mocked(api.diferencias).mockResolvedValue({ readAt: '', stale: false, differences: [], unpaired: 3 });
  vi.mocked(api.preciosDeLaTienda).mockResolvedValue({
    products: [{ productId: 1, name: 'Taro', basePrice: '62.00', price: '84.00', syncedAt: '2026-12-08T16:00:00Z' }],
    options: [{ optionId: 9, name: 'Perlas', basePrice: '10.00', priceDelta: '14.00', syncedAt: '2026-12-08T16:00:00Z' }],
  });
});

describe('MenuYPreciosPage · tienda conectada', () => {
  // A 1024×600 la comparación y los precios apilados dejaban los precios fuera de la pantalla: son
  // dos vistas, cada una con su lista acotada.
  it('abre en las diferencias y los precios de la tienda son otra vista, con «Lo pone»', async () => {
    montar();
    expect(await screen.findByText(/Menú leído|Leído el/)).toBeInTheDocument();
    expect(api.diferencias).toHaveBeenCalledWith(1, ['precio', 'disponibilidad']);
    expect(screen.queryByText('Perlas')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Precios de la tienda' }));
    expect(screen.queryByText(/Menú leído|Leído el/)).not.toBeInTheDocument();
    expect(await screen.findByText('Perlas')).toBeInTheDocument();
    // El selector ya dice «Precios de la tienda»: sin título que lo repita (#466).
    expect(screen.queryByText(/^Precios de (?!la tienda)/)).not.toBeInTheDocument();
    expect(getComputedStyle(screen.getByTestId('lista-de-precios-de-tienda')).maxHeight).toMatch(/dvh/);
    const taro = screen.getByTestId('precio-de-tienda-p1');
    expect(taro).toHaveTextContent('$84.00');
    expect(taro).toHaveTextContent(/Lo pone Uber Eats/);
    expect(api.preciosDeLaTienda).toHaveBeenCalledWith(1);
    // Nada que editar: el precio lo pone la plataforma.
    expect(within(taro).queryByRole('button')).not.toBeInTheDocument();
  });

  // Cambiar de tienda no regresa a «Diferencias»: quien compara precios de dos tiendas quiere ver
  // los de la otra, no volver a buscar la vista.
  it('cambiar de tienda conserva la vista de precios', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([tienda, { ...tienda, id: 2, label: 'Sucursal Sur' }]);
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Precios de la tienda' }));
    await screen.findByText('Perlas');
    await userEvent.click(screen.getByRole('button', { name: 'Sucursal Sur' }));
    await vi.waitFor(() => expect(api.preciosDeLaTienda).toHaveBeenCalledWith(2));
    expect(screen.getByRole('button', { name: 'Precios de la tienda' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('Emparejar va en el renglón del título y lleva al emparejamiento de esa tienda', async () => {
    montar();
    await screen.findByRole('button', { name: /Emparejar/ });
    const titulo = screen.getByText('Menú y precios').parentElement as HTMLElement;
    expect(within(titulo).getByRole('button', { name: /Emparejar/ })).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: /Emparejar/ }));
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/1/emparejar');
  });

  it('un solo contenedor de página', async () => {
    const { container } = montar();
    await screen.findByText(/Menú leído|Leído el/);
    expect([...container.querySelectorAll('div')].filter((d) => getComputedStyle(d).maxWidth === '1150px')).toHaveLength(1);
  });
});

describe('MenuYPreciosPage · plataforma a mano', () => {
  it('lista los productos con su precio de mostrador y el de la plataforma (excepción o margen)', async () => {
    montar('/plataformas/menu?p=7');
    const matcha = await screen.findByTestId('precio-a-mano-2');
    expect(matcha).toHaveTextContent('$70.00');
    expect(matcha).toHaveTextContent('$95.00');
    // Taro: 62 × 1.20 = 74.40, el mismo cálculo que hace el POS.
    expect(screen.getByTestId('precio-a-mano-1')).toHaveTextContent('$74.40');
  });

  it('el buscador acota la lista, y la lista hace scroll en su propia caja', async () => {
    montar('/plataformas/menu?p=7');
    const caja = await screen.findByTestId('lista-de-precios-a-mano');
    expect(getComputedStyle(caja).overflowY).toBe('auto');
    // Ocupa el alto que queda (Page fill + flex 1), no un tope fijo que a 1280×854 deja blanco abajo.
    expect(getComputedStyle(caja).flexGrow).toBe('1');
    expect(getComputedStyle(caja).minHeight).toBe('0px');
    expect(['', 'none']).toContain(getComputedStyle(caja).maxHeight);
    await userEvent.type(screen.getByRole('textbox', { name: 'Buscar producto' }), 'mat');
    expect(screen.getByTestId('precio-a-mano-2')).toBeInTheDocument();
    expect(screen.queryByTestId('precio-a-mano-1')).not.toBeInTheDocument();
  });

  it('tocar el precio abre el teclado en una hoja y guardar lo manda por renglón e invalida el menú', async () => {
    const set = vi.spyOn(posApi, 'setPlatformPrice').mockResolvedValue({ productId: 1, platformId: 7, price: '80.00' });
    montar('/plataformas/menu?p=7');
    const inval = vi.spyOn(qc, 'invalidateQueries');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Taro en Rappi' }));
    // En una hoja y no dentro de la lista: dentro, el teclado quedaba en un scroll anidado.
    const hoja = await screen.findByRole('dialog');
    expect(screen.getByTestId('lista-de-precios-a-mano')).not.toContainElement(hoja);
    const teclado = within(hoja).getByTestId('teclado');
    for (const k of ['8', '0']) await userEvent.click(within(teclado).getByRole('button', { name: k }));
    expect(screen.getByTestId('precio-tecleado')).toHaveTextContent('80');
    await userEvent.click(screen.getByRole('button', { name: 'Guardar' }));
    expect(set).toHaveBeenCalledWith(1, 7, 80);
    expect(inval).toHaveBeenCalledWith({ queryKey: ['menu'] });
    await vi.waitFor(() => expect(screen.queryByTestId('teclado')).not.toBeInTheDocument());
  });

  // Lo que se ve es lo que se guarda: un tercer decimal se redondearía en el servidor sin avisar.
  it('no acepta un tercer decimal', async () => {
    montar('/plataformas/menu?p=7');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Taro en Rappi' }));
    const teclado = await screen.findByTestId('teclado');
    for (const k of ['1', 'punto', '2', '3', '5']) await userEvent.click(within(teclado).getByRole('button', { name: k }));
    expect(screen.getByTestId('precio-tecleado')).toHaveTextContent('$1.23');
    expect(screen.getByTestId('precio-tecleado')).not.toHaveTextContent('1.235');
  });

  // Guardar A, cancelar y abrir B: la respuesta tardía de A no cierra la hoja de B.
  it('la respuesta tardía de un renglón no cierra la hoja de otro', async () => {
    let responder: () => void = () => {};
    vi.spyOn(posApi, 'setPlatformPrice').mockImplementation(() => new Promise((r) => { responder = () => r({ productId: 1, platformId: 7, price: '80.00' }); }));
    montar('/plataformas/menu?p=7');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Taro en Rappi' }));
    await userEvent.click(within(await screen.findByTestId('teclado')).getByRole('button', { name: '8' }));
    await userEvent.click(screen.getByRole('button', { name: 'Guardar' }));
    await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }));
    await userEvent.click(screen.getByRole('button', { name: 'Cambiar el precio de Matcha en Rappi' }));
    expect(await screen.findByText('Matcha en Rappi')).toBeInTheDocument();
    responder();
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.getByTestId('teclado')).toBeInTheDocument();
    expect(screen.getByText('Matcha en Rappi')).toBeInTheDocument();
  });

  // Quitar la excepción devuelve el producto al calculado, como desde el POS.
  it('un precio capturado a mano se puede quitar y vuelve al calculado', async () => {
    const quitar = vi.spyOn(posApi, 'removePlatformPrice').mockResolvedValue(undefined);
    montar('/plataformas/menu?p=7');
    const inval = vi.spyOn(qc, 'invalidateQueries');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Matcha en Rappi' }));
    await userEvent.click(await screen.findByRole('button', { name: /Quitar precio/ }));
    expect(quitar).toHaveBeenCalledWith(2, 7);
    expect(inval).toHaveBeenCalledWith({ queryKey: ['menu'] });
  });

  it('un precio calculado no ofrece «Quitar precio»', async () => {
    montar('/plataformas/menu?p=7');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Taro en Rappi' }));
    await screen.findByTestId('teclado');
    expect(screen.queryByRole('button', { name: /Quitar precio/ })).not.toBeInTheDocument();
  });

  it('un precio en cero no se deja guardar', async () => {
    montar('/plataformas/menu?p=7');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Taro en Rappi' }));
    await userEvent.click(within(screen.getByTestId('teclado')).getByRole('button', { name: '0' }));
    expect(screen.getByRole('button', { name: 'Guardar' })).toBeDisabled();
  });

  it('si el servidor lo rechaza lo dice y no cierra', async () => {
    vi.spyOn(posApi, 'setPlatformPrice').mockRejectedValue(new ApiError(409, 'PLATFORM_PRICE_MANAGED', 'x', 'r'));
    montar('/plataformas/menu?p=7');
    await userEvent.click(await screen.findByRole('button', { name: 'Cambiar el precio de Taro en Rappi' }));
    await userEvent.click(within(screen.getByTestId('teclado')).getByRole('button', { name: '9' }));
    await userEvent.click(screen.getByRole('button', { name: 'Guardar' }));
    expect(await screen.findByText(/lo pone Rappi/)).toBeInTheDocument();
    expect(screen.getByTestId('teclado')).toBeInTheDocument();
  });

  // El servidor solo acepta la captura a quien tiene el permiso: a los demás no se les ofrece.
  it('sin permiso de capturar precios, el precio se ve pero no se toca', async () => {
    useSessionStore.setState({ user: { id: 2, name: 'Gerente', role: '', permissions: ['platforms.configure'] } as never });
    montar('/plataformas/menu?p=7');
    expect(await screen.findByTestId('precio-a-mano-1')).toHaveTextContent('$74.40');
    expect(screen.queryByRole('button', { name: /Cambiar el precio/ })).not.toBeInTheDocument();
  });

  it('cada renglón mide al menos 44 px', async () => {
    montar('/plataformas/menu?p=7');
    for (const r of await screen.findAllByTestId(/^precio-a-mano-/)) {
      expect(parseInt(getComputedStyle(r).minHeight || '0', 10)).toBeGreaterThanOrEqual(44);
    }
  });
});
