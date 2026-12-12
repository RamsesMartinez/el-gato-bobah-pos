import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { ResumenPage } from './ResumenPage';
import * as api from '../../api/plataformas';
import * as hookMenu from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';

const settlements = vi.hoisted(() => ({ summary: vi.fn(), list: vi.fn(), get: vi.fn(), save: vi.fn() }));
vi.mock('../../api/settlements', async (orig) => ({ ...(await orig<object>()), settlementsApi: settlements }));
vi.mock('../../api/plataformas', async () => {
  const real = await vi.importActual<typeof api>('../../api/plataformas');
  return { ...real, listarConexiones: vi.fn(), diferencias: vi.fn(), getCredentialsState: vi.fn() };
});
vi.mock('../../hooks/useMenu');
const tiendas = vi.hoisted(() => ({ estado: vi.fn(), pausar: vi.fn(), reabrir: vi.fn(), tiempo: vi.fn() }));
vi.mock('../../api/tiendasDePlataforma', async (orig) => ({ ...(await orig<object>()), tiendasApi: tiendas }));

const tienda = (over: Partial<api.ConexionDePlataforma> = {}): api.ConexionDePlataforma => ({
  id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro',
  branchName: 'Matriz', active: true, credentialsConfigured: true,
  lastRead: { id: 9, status: 'ok', startedAt: '2026-12-08T16:00:00Z', finishedAt: null, itemCount: 60, failureKind: null, stale: false },
  ...over,
});

function Donde() {
  const l = useLocation();
  return <output data-testid="donde">{l.pathname}{l.search}</output>;
}

const montar = (url = '/plataformas/resumen') =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[url]}>
        <Provider>
          <Routes>
            <Route path="/plataformas/resumen" element={<ResumenPage />} />
            <Route path="*" element={<Donde />} />
          </Routes>
        </Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );

const cifra = { amount: '0', orders: 0, incluye: '', excluye: '' };

beforeEach(() => {
  vi.clearAllMocks();
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['platforms.configure', 'sales.view'] } as never });
  vi.mocked(hookMenu.useMenu).mockReturnValue({
    data: { platforms: [{ id: 6, name: 'Uber Eats', markupPct: '35' }, { id: 5, name: 'Didi', markupPct: '35' }, { id: 7, name: 'Rappi', markupPct: '35' }] },
  } as never);
  vi.mocked(api.listarConexiones).mockResolvedValue([tienda(), tienda({ id: 2, label: 'Sucursal Sur', branchName: 'Sur', credentialsConfigured: false, lastRead: null })]);
  vi.mocked(api.diferencias).mockResolvedValue({ readAt: '', stale: false, differences: [], unpaired: 12 });
  vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
    ({ available: id !== 7, configured: false, needsRecapture: false }));
  settlements.summary.mockResolvedValue({
    range: { from: '2026-12-07', to: '2026-12-13' }, vendido: cifra, seQuedoLaPlataforma: cifra, llegoAlBanco: cifra,
    sinLiquidar: { orders: 5 }, sinFolio: { orders: 0 },
  });
  tiendas.estado.mockResolvedValue([{ connectionId: 1, label: 'Sucursal Centro', state: 'open', reopenable: false, prepTimeMinutes: 15, checkedAt: '2026-12-10T20:52:00Z' }]);
});

describe('ResumenPage', () => {
  it('la tarjeta de la tienda dice su sucursal, si recibe pedidos, cuándo se leyó y cuántos sin pareja', async () => {
    montar();
    expect(await screen.findByText('Sucursal Centro', { selector: 'p' })).toBeInTheDocument();
    expect(screen.getByText('Sucursal: Matriz')).toBeInTheDocument();
    expect(screen.getByText('Conectada')).toBeInTheDocument();
    expect(screen.getByText(/Menú leído el/)).toBeInTheDocument();
    expect(await screen.findByText('12 platillos sin pareja')).toBeInTheDocument();
    expect(api.diferencias).toHaveBeenCalledWith(1);
  });

  // El control de la tienda (spec 115) vive también en su tarjeta: el estado y el tiempo de
  // preparación, que aquí se cambia con la hoja de siempre (quien entra aquí configura plataformas).
  it('la tarjeta de una tienda de Uber trae su estado en Uber Eats y su tiempo de preparación', async () => {
    montar();
    expect(await screen.findByText('Abierta')).toBeInTheDocument();
    // La pestaña ya es Uber Eats: el recuadro no repite el título (#466).
    expect(screen.queryByText('En Uber Eats')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /15 min/ })).toBeInTheDocument();
    expect(document.querySelector('select')).toBeNull();
  });

  // Abrir en una plataforma vacía cuando otra tiene tiendas obligaba a buscar la pestaña buena.
  it('abre en la primera plataforma que tiene tiendas', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([tienda({ id: 4, platformId: 5, platformName: 'Didi', label: 'DiDi Centro' })]);
    montar();
    expect(await screen.findByText('DiDi Centro', { selector: 'p' })).toBeInTheDocument();
  });

  it('sin tiendas en ninguna, abre en la primera plataforma', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([]);
    montar();
    expect(await screen.findByText('Uber Eats no está conectado')).toBeInTheDocument();
  });

  it('una tienda sin conexión ofrece ir a Conexión', async () => {
    montar('/plataformas/resumen?p=6&t=2');
    await userEvent.click(await screen.findByRole('button', { name: /Ir a Conexión/ }));
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/conexion?p=6');
  });

  it('el conteo de tiendas de la pestaña se anuncia como «2 tiendas»', async () => {
    montar();
    const globo = await screen.findByTestId('segmented-count-6');
    expect(globo).toHaveAttribute('aria-label', '2 tiendas');
    expect(globo).toHaveAttribute('title', '2 tiendas');
  });

  it('una tienda sin acceso a la app dice «Sin conexión»', async () => {
    montar('/plataformas/resumen?p=6&t=2');
    expect(await screen.findByText('Sucursal Sur', { selector: 'p' })).toBeInTheDocument();
    expect(screen.getByText('Sin conexión')).toBeInTheDocument();
    expect(screen.getByText('Nunca se ha leído su menú')).toBeInTheDocument();
    // Con conexión no hay a dónde ir.
  });

  it('una tienda que recibe pedidos no ofrece ir a Conexión', async () => {
    montar();
    await screen.findByText('Conectada');
    expect(screen.queryByRole('button', { name: /Ir a Conexión/ })).not.toBeInTheDocument();
  });

  // El conteo de Resumen y el de Liquidaciones tienen que ser el mismo número: mismo endpoint y la
  // misma semana, con la tienda.
  it('los sin liquidar salen del resumen de liquidaciones de la semana, con la plataforma y la tienda', async () => {
    montar();
    expect(await screen.findByText('5 pedidos sin liquidar esta semana')).toBeInTheDocument();
    expect(settlements.summary).toHaveBeenCalledWith({ preset: 'semana', platformId: 6, connectionId: 1 });
  });

  it('el acceso a Liquidaciones lleva la plataforma, la tienda y la semana', async () => {
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /Liquidaciones/ }));
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/liquidaciones?p=6&t=1&preset=semana');
  });

  it('el acceso a Menú y precios lleva la plataforma y la tienda', async () => {
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /Menú y precios/ }));
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/menu?p=6&t=1');
  });

  // Quien no ve ventas no ve el dinero: ni el conteo ni el acceso.
  it('sin permiso de ver ventas no hay conteo de liquidaciones ni acceso', async () => {
    useSessionStore.setState({ user: { id: 2, name: 'Encargada', role: '', permissions: ['platforms.configure'] } as never });
    montar();
    await screen.findByText('Sucursal Centro', { selector: 'p' });
    expect(screen.queryByRole('button', { name: /Liquidaciones/ })).not.toBeInTheDocument();
    expect(settlements.summary).not.toHaveBeenCalled();
  });

  it('una plataforma que se puede conectar y no tiene tiendas manda a Conexión', async () => {
    montar('/plataformas/resumen?p=5');
    expect(await screen.findByText('DiDi Food no está conectado')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Conectar/ }));
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/conexion?p=5');
  });

  it('una plataforma sin conexión posible se lleva a mano y manda a Menú y precios', async () => {
    montar('/plataformas/resumen?p=7');
    expect(await screen.findByText('Rappi se lleva a mano')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Menú y precios/ }));
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/menu?p=7');
  });

  it('un solo contenedor de página y ningún texto con «Prueba»', async () => {
    const { container } = montar();
    await screen.findByText('12 platillos sin pareja');
    expect([...container.querySelectorAll('div')].filter((d) => getComputedStyle(d).maxWidth === '1150px')).toHaveLength(1);
    expect(container.textContent).not.toMatch(/Prueba/);
  });
});
