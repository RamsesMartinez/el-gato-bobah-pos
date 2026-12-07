import { describe, expect, test, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Provider } from '../../components/ui/provider';
import type { BoardOrder } from '../../types/pos';
import { MoveToOrder } from './MoveToOrder';

const api = vi.hoisted(() => ({ activeOrders: vi.fn() }));
vi.mock('../../api/pos', () => ({ posApi: api }));

function pedido(id: number, folioName: string, reference: string | null, number = 0): BoardOrder {
  return {
    id, number, reference, folioName, status: 'abierta', serviceType: 'mostrador', deliveryPlatformId: null,
    customerName: null, total: '120.00', currency: 'MXN', paid: false, outstanding: '120.00',
    openedAt: '2026-12-05T15:00:00Z', enPreparacion: true, renglones: 2, lines: [],
  } as unknown as BoardOrder;
}

function montar(items: BoardOrder[]) {
  api.activeOrders.mockResolvedValue({ items });
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <Provider>
        <MoveToOrder fromOrderId={1} count={1} names={['Café']} currency="MXN" everything={false} moving={false}
          onBack={vi.fn()} onConfirm={vi.fn()} />
      </Provider>
    </QueryClientProvider>,
  );
}

describe('«Pasar a otro pedido» busca por referencia (spec 104, FR-010)', () => {
  test('por su final o completa, sin distinguir mayúsculas', async () => {
    montar([pedido(2, 'Persa', 'CEN000261205K7M3PX'), pedido(3, 'Siamés', 'CEN000261205AB10QZ'), pedido(4, 'Manx', null, 31)]);
    await screen.findByRole('button', { name: /^Persa/ });
    const buscar = screen.getByRole('textbox', { name: 'Buscar pedido' });
    for (const q of ['k7m3px', 'cen000261205k7m3px', ' K7m3Px ']) {
      fireEvent.change(buscar, { target: { value: q } });
      expect(screen.getByRole('button', { name: /^Persa/ })).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /^Siamés/ })).toBeNull();
      expect(screen.queryByRole('button', { name: /^Manx/ })).toBeNull();
    }
  });

  test('un pedido anterior a la referencia se sigue encontrando por su número', async () => {
    montar([pedido(2, 'Persa', 'CEN000261205K7M3PX'), pedido(4, 'Manx', null, 31)]);
    const buscar = await screen.findByRole('textbox', { name: 'Buscar pedido' });
    fireEvent.change(buscar, { target: { value: '31' } });
    expect(await screen.findByRole('button', { name: /^Manx/ })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Persa/ })).toBeNull();
  });

  test('el pedido de origen no aparece como destino', async () => {
    montar([pedido(1, 'Origen', 'CEN000261205ORIG01'), pedido(2, 'Persa', 'CEN000261205K7M3PX')]);
    await screen.findByRole('button', { name: /^Persa/ });
    expect(screen.queryByRole('button', { name: /^Origen/ })).toBeNull();
  });
});
