import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, useLocation } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { PlatformSection } from './PestanasDePlataforma';
import * as api from '../../api/plataformas';
import * as hookMenu from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';

vi.mock('../../api/plataformas', async () => {
  const real = await vi.importActual<typeof api>('../../api/plataformas');
  return { ...real, listarConexiones: vi.fn() };
});
vi.mock('../../hooks/useMenu');

const tienda = (id: number, platformId: number, label: string): api.ConexionDePlataforma => ({
  id, platformId, platformName: platformId === 6 ? 'Uber Eats' : 'Didi', externalStoreId: `x${id}`, label,
  branchName: 'Matriz', active: true, credentialsConfigured: true, lastRead: null,
});

function Donde() {
  const l = useLocation();
  return <output data-testid="donde">{l.search}</output>;
}

const montar = (url = '/plataformas/resumen', allStores = false) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[url]}>
        <Provider>
          <PlatformSection title="Resumen" allStores={allStores}>
            {({ platform, store }) => <p>Elegida: {platform.name} / {store ? store.label : 'Todas'}</p>}
          </PlatformSection>
          <Donde />
        </Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.clearAllMocks();
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['platforms.configure', 'sales.view'] } as never });
  vi.mocked(hookMenu.useMenu).mockReturnValue({
    data: {
      platforms: [
        { id: 6, name: 'Uber Eats', markupPct: '35' },
        { id: 5, name: 'Didi', markupPct: '35' },
        { id: 7, name: 'Rappi', markupPct: '35' },
        { id: 8, name: 'Propio', markupPct: '0' },
      ],
    },
  } as never);
  vi.mocked(api.listarConexiones).mockResolvedValue([
    tienda(1, 6, 'Centro'), tienda(2, 6, 'Sur'), tienda(3, 5, 'DiDi Centro'),
  ]);
});

describe('PlatformSection', () => {
  it('una pestaña por plataforma, sin «Propio», y la primera elegida por omisión', async () => {
    montar();
    expect(await screen.findByText('Elegida: Uber Eats / Centro')).toBeInTheDocument();
    const grupo = screen.getByRole('group', { name: 'Plataforma' });
    expect(within(grupo).getAllByRole('button').map((b) => b.textContent)).toEqual(['UbUber Eats2', 'DiDiDi Food', 'RaRappi']);
  });

  // El conteo solo dice algo con dos o más tiendas.
  it('el conteo de tiendas va solo en la plataforma que tiene dos o más', async () => {
    montar();
    expect(await screen.findByTestId('segmented-count-6')).toHaveTextContent('2');
    expect(screen.queryByTestId('segmented-count-5')).not.toBeInTheDocument();
  });

  it('los chips de tienda salen solo si la plataforma tiene dos o más', async () => {
    montar();
    expect(await screen.findByRole('group', { name: 'Tienda' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /DiDi Food/ }));
    expect(await screen.findByText('Elegida: Didi / DiDi Centro')).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Tienda' })).not.toBeInTheDocument();
  });

  // Recargar no pierde la tienda: vive en la búsqueda de la URL.
  it('cambiar de tienda la escribe en la URL, y la URL la elige al llegar', async () => {
    const { unmount } = montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Sur' }));
    expect(screen.getByTestId('donde').textContent).toBe('?p=6&t=2');
    expect(screen.getByText('Elegida: Uber Eats / Sur')).toBeInTheDocument();
    unmount();
    montar('/plataformas/resumen?p=6&t=2');
    expect(await screen.findByText('Elegida: Uber Eats / Sur')).toBeInTheDocument();
  });

  // Un enlace con solo la tienda (el «volver» de Emparejar) llega a su plataforma.
  it('con solo la tienda en la URL elige también su plataforma', async () => {
    montar('/plataformas/resumen?t=3');
    expect(await screen.findByText('Elegida: Didi / DiDi Centro')).toBeInTheDocument();
  });

  it('en Liquidaciones el primer chip es «Todas» y va elegido por omisión', async () => {
    montar('/plataformas/liquidaciones', true);
    const todas = within(await screen.findByRole('group', { name: 'Tienda' })).getAllByRole('button');
    expect(screen.getByText('Elegida: Uber Eats / Todas')).toBeInTheDocument();
    expect(todas.map((c) => c.textContent)).toEqual(['Todas', 'Centro', 'Sur']);
  });

  // R7: ninguna guía de marca deja a un integrador usar el logo.
  it('el distintivo es un cuadro con iniciales, sin imagen', async () => {
    const { container } = montar();
    await screen.findByText('Elegida: Uber Eats / Centro');
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getAllByTestId('platform-badge')[0]).toHaveTextContent('Ub');
  });

  it('cada pestaña y cada chip mide al menos 44 px', async () => {
    montar();
    await screen.findByRole('group', { name: 'Tienda' });
    for (const b of screen.getAllByRole('button')) {
      expect(parseInt(getComputedStyle(b).minHeight || '0', 10)).toBeGreaterThanOrEqual(44);
    }
  });

  it('un solo contenedor de página', async () => {
    const { container } = montar();
    await screen.findByText('Elegida: Uber Eats / Centro');
    const paginas = [...container.querySelectorAll('div')].filter((d) => getComputedStyle(d).maxWidth === '1150px');
    expect(paginas).toHaveLength(1);
  });

  // Si la lista de tiendas no llegó, decir «no está conectado» sería afirmar algo que no se sabe.
  it('si no se pudieron traer las tiendas lo dice y deja reintentar', async () => {
    vi.mocked(api.listarConexiones).mockRejectedValueOnce(new Error('red'));
    montar();
    expect(await screen.findByText('No se pudieron traer las tiendas.')).toBeInTheDocument();
    expect(screen.queryByText(/Elegida/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Reintentar' }));
    expect(await screen.findByText('Elegida: Uber Eats / Centro')).toBeInTheDocument();
  });

  // La lista de tiendas es de quien configura plataformas: pedirla sin ese permiso es un 403 en cada
  // visita a Liquidaciones. Sin él, solo «Todas».
  it('sin permiso de configurar plataformas no pide las tiendas y queda en «Todas»', async () => {
    useSessionStore.setState({ user: { id: 2, name: 'Cajera', role: '', permissions: ['sales.view'] } as never });
    montar('/plataformas/liquidaciones', true);
    expect(await screen.findByText('Elegida: Uber Eats / Todas')).toBeInTheDocument();
    expect(api.listarConexiones).not.toHaveBeenCalled();
    expect(screen.queryByRole('group', { name: 'Tienda' })).not.toBeInTheDocument();
  });

  // Con una sola tienda elegida por URL tiene que haber cómo volver a «Todas».
  it('en Liquidaciones hay chips con una sola tienda, para poder volver a «Todas»', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([tienda(3, 5, 'DiDi Centro')]);
    montar('/plataformas/liquidaciones?p=5&t=3', true);
    const chips = within(await screen.findByRole('group', { name: 'Tienda' })).getAllByRole('button');
    expect(chips.map((c) => c.textContent)).toEqual(['Todas', 'DiDi Centro']);
    await userEvent.click(chips[0]);
    expect(await screen.findByText('Elegida: Didi / Todas')).toBeInTheDocument();
  });

  // El aviso de que las tiendas no suman «Todas» va detrás de un botón: ahorra un renglón.
  it('en Liquidaciones el aviso de los capturados a mano va detrás de un botón junto a los chips', async () => {
    montar('/plataformas/liquidaciones', true);
    await screen.findByRole('group', { name: 'Tienda' });
    expect(screen.queryByText(/capturados a mano/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Por qué las tiendas no suman «Todas»' }));
    expect(screen.getByText(/Los pedidos capturados a mano no tienen tienda: solo se ven en «Todas»/)).toBeInTheDocument();
  });
});
