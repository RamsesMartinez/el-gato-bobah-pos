import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { LiquidacionesPage } from './LiquidacionesPage';
import * as api from '../../api/plataformas';
import type { SettlementRow } from '../../api/settlements';
import * as hookMenu from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';

const settlements = vi.hoisted(() => ({ summary: vi.fn(), list: vi.fn(), get: vi.fn(), save: vi.fn() }));
vi.mock('../../api/settlements', async (orig) => ({ ...(await orig<object>()), settlementsApi: settlements }));
vi.mock('../../api/plataformas', async () => {
  const real = await vi.importActual<typeof api>('../../api/plataformas');
  return { ...real, listarConexiones: vi.fn() };
});
vi.mock('../../hooks/useMenu');

const tienda = (id: number, label: string): api.ConexionDePlataforma => ({
  id, platformId: 6, platformName: 'Uber Eats', externalStoreId: `x${id}`, label, active: true, credentialsConfigured: true, lastRead: null,
});

const renglon = (over: Partial<SettlementRow> = {}): SettlementRow => ({
  orderId: 120, reference: 'A1B2C3', businessDate: '2026-12-08', openedAt: '2026-12-08T20:15:00Z', status: 'entregada',
  total: '186.00', platformOrderRef: '8C21F', connectionId: 1, storeLabel: 'Centro', settled: false,
  commissionAmount: null, netAmount: null, ...over,
});

const cifra = (amount: string, orders: number) => ({ amount, orders, incluye: 'x', excluye: 'y' });

const montar = (url = '/plataformas/liquidaciones?p=6') =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <MemoryRouter initialEntries={[url]}>
        <Provider>
          <LiquidacionesPage />
        </Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.clearAllMocks();
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['sales.view', 'platform_settlements.capture'] } as never });
  vi.mocked(hookMenu.useMenu).mockReturnValue({
    data: { platforms: [{ id: 6, name: 'Uber Eats', markupPct: '35' }, { id: 7, name: 'Rappi', markupPct: '20' }] },
  } as never);
  vi.mocked(api.listarConexiones).mockResolvedValue([tienda(1, 'Centro'), tienda(2, 'Sur')]);
  settlements.summary.mockResolvedValue({
    range: { from: '2026-12-07', to: '2026-12-13' }, vendido: cifra('3000', 3), seQuedoLaPlataforma: cifra('900', 1),
    llegoAlBanco: cifra('2100', 1), sinLiquidar: { orders: 1 }, sinFolio: { orders: 1 },
  });
  settlements.list.mockResolvedValue({
    range: { from: '2026-12-07', to: '2026-12-13' }, total: 3,
    items: [
      renglon(),
      renglon({ orderId: 121, settled: true, commissionAmount: '30.00', netAmount: '150.00' }),
      renglon({ orderId: 122, platformOrderRef: '', connectionId: null, storeLabel: null }),
    ],
  });
  settlements.get.mockRejectedValue(new Error('404'));
});

describe('LiquidacionesPage', () => {
  it('por omisión la semana y «Todas»: lista y cifras con los mismos parámetros', async () => {
    montar();
    await screen.findByText('Vendido por plataformas');
    expect(settlements.summary).toHaveBeenCalledWith({ preset: 'semana', platformId: 6, connectionId: null });
    expect(settlements.list).toHaveBeenCalledWith({ preset: 'semana', platformId: 6, connectionId: null, page: 0, pageSize: 50 });
    expect(screen.getByRole('button', { name: /Esta semana/ })).toBeInTheDocument();
  });

  it('las cinco cifras van en una sola fila con desplazamiento propio', async () => {
    montar();
    await screen.findByText('Vendido por plataformas');
    const fila = screen.getByTestId('cifras-de-plataforma');
    expect(getComputedStyle(fila).overflowX).toBe('auto');
    for (const t of ['Vendido por plataformas', 'Se quedó la plataforma', 'Llegó al banco', 'Sin liquidar', 'Sin folio de plataforma']) {
      expect(within(fila).getByText(t)).toBeInTheDocument();
    }
  });

  it('el periodo se elige con el Picker y llega al servidor como su preset', async () => {
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /Esta semana/ }));
    await userEvent.click(await screen.findByText('Últimos 30 días'));
    await waitFor(() => expect(settlements.list).toHaveBeenLastCalledWith(expect.objectContaining({ preset: '30d', page: 0 })));
    expect(settlements.summary).toHaveBeenLastCalledWith(expect.objectContaining({ preset: '30d' }));
  });

  // El acceso desde Resumen llega con la semana y la tienda: los dos «sin liquidar» coinciden.
  it('aplica el periodo y la tienda que trae la URL', async () => {
    montar('/plataformas/liquidaciones?p=6&t=2&preset=mes');
    await screen.findByText('Vendido por plataformas');
    expect(settlements.list).toHaveBeenCalledWith(expect.objectContaining({ preset: 'mes', connectionId: 2 }));
    expect(screen.getByRole('button', { name: /Este mes/ })).toBeInTheDocument();
  });

  it('elegir una tienda filtra y avisa que los capturados a mano solo salen en «Todas»', async () => {
    montar();
    await screen.findByText('Vendido por plataformas');
    expect(screen.queryByText(/capturados a mano/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Sur' }));
    await waitFor(() => expect(settlements.summary).toHaveBeenLastCalledWith({ preset: 'semana', platformId: 6, connectionId: 2 }));
    expect(screen.getByText(/Los pedidos capturados a mano solo se ven en «Todas»/)).toBeInTheDocument();
  });

  it('cada renglón dice su estado con la etiqueta común', async () => {
    montar();
    await screen.findByText('Vendido por plataformas');
    expect(within(await screen.findByTestId('liquidacion-120')).getByText('Sin liquidar')).toBeInTheDocument();
    expect(within(screen.getByTestId('liquidacion-121')).getByText('Liquidado')).toBeInTheDocument();
    expect(within(screen.getByTestId('liquidacion-122')).getByText('Sin folio')).toBeInTheDocument();
    expect(within(screen.getByTestId('liquidacion-120')).getByText('8C21F')).toBeInTheDocument();
  });

  it('tocar el renglón abre la liquidación, y guardarla refresca la lista y las cifras', async () => {
    settlements.save.mockResolvedValue({});
    montar();
    await userEvent.click(await screen.findByTestId('liquidacion-120'));
    const hoja = await screen.findByRole('dialog');
    expect(within(hoja).getByText('Liquidación de Uber Eats')).toBeInTheDocument();
    const listas = settlements.list.mock.calls.length;
    const resumenes = settlements.summary.mock.calls.length;
    for (const [campo, v] of [['Venta que reporta', '186'], ['Comisión', '30'], ['Depositado (neto)', '156']]) {
      await userEvent.type(within(hoja).getByLabelText(campo), v);
    }
    await userEvent.click(within(hoja).getByRole('button', { name: 'Guardar liquidación' }));
    expect(settlements.save).toHaveBeenCalledWith(120, expect.objectContaining({ reportedGross: '186' }));
    await waitFor(() => expect(settlements.list.mock.calls.length).toBeGreaterThan(listas));
    expect(settlements.summary.mock.calls.length).toBeGreaterThan(resumenes);
  });

  // El servidor solo acepta la captura a quien tiene el permiso: a los demás no se les ofrece.
  it('sin permiso de capturar, el renglón no abre la captura', async () => {
    useSessionStore.setState({ user: { id: 2, name: 'Cajera', role: '', permissions: ['sales.view'] } as never });
    montar();
    await userEvent.click(await screen.findByTestId('liquidacion-120'));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('lista vacía con su mensaje', async () => {
    settlements.list.mockResolvedValue({ range: { from: '2026-12-07', to: '2026-12-13' }, total: 0, items: [] });
    montar();
    expect(await screen.findByText('No hay pedidos de Uber Eats en este periodo.')).toBeInTheDocument();
  });

  it('el paginador avanza a la página siguiente con 44 px', async () => {
    settlements.list.mockResolvedValue({ range: { from: '2026-12-07', to: '2026-12-13' }, total: 120, items: [renglon()] });
    montar();
    const siguiente = await screen.findByRole('button', { name: 'Siguiente' });
    expect(parseInt(getComputedStyle(siguiente).minHeight, 10)).toBeGreaterThanOrEqual(44);
    expect(await screen.findByText('1 / 3')).toBeInTheDocument();
    await userEvent.click(siguiente);
    await waitFor(() => expect(settlements.list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1 })));
  });

  it('un solo contenedor de página, en columna de alto completo', async () => {
    const { container } = montar();
    await screen.findByText('Vendido por plataformas');
    const paginas = [...container.querySelectorAll('div')].filter((d) => getComputedStyle(d).maxWidth === '1150px');
    expect(paginas).toHaveLength(1);
    expect(getComputedStyle(paginas[0]).flexDirection).toBe('column');
  });
});
