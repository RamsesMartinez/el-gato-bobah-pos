import { render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi, expect, test } from 'vitest';

import { Provider } from '../../components/ui/provider';
import type { SaleRow } from '../../api/sales';
import { SaleDetailDialog } from './SaleDetailDialog';

// Spec 102: un pago rebotado sigue en la lista (es parte de la historia de la venta), marcado, y no se
// ofrece cambiarle la terminal.
vi.mock('../../stores/session', () => ({
  useSessionStore: Object.assign(
    (sel: (s: unknown) => unknown) => sel({ user: { id: 1, role: 'admin', permissions: ['payments.change_terminal'] } }),
    { getState: () => ({ user: { id: 1, role: 'admin', permissions: ['payments.change_terminal'] } }) },
  ),
}));
const base = { voided: false, tip: '0', reference: '', paidAt: '2026-10-11T20:00:00Z', receivedBy: 'Ana', split: null, lines: [] };
vi.mock('../../api/pos', () => ({
  posApi: {
    order: () => Promise.resolve({
      lines: [],
      payments: [
        { ...base, id: 80, number: 1, methodId: 5, methodName: 'Transferencia SPEI', methodKind: 'transferencia', amount: '100', terminalId: null, terminalName: null, bounced: true },
        { ...base, id: 81, number: 2, methodId: 3, methodName: 'Tarjeta débito', methodKind: 'tarjeta', amount: '35', terminalId: 2, terminalName: 'Terminal A', bounced: true },
      ],
    }),
    cardTerminals: () => Promise.resolve({ items: [
      { id: 2, branchId: 1, branchName: 'Matriz', name: 'Terminal A', archived: false },
      { id: 3, branchId: 1, branchName: 'Matriz', name: 'Terminal B', archived: false },
    ] }),
  },
}));
vi.mock('../../hooks/useHoraDelNegocio', () => ({ useHoraDelNegocio: () => ({ zona: 'America/Mexico_City' }) }));

const sale = {
  id: 1180, dailyNumber: 3, date: '2026-10-11', openedAt: '2026-10-11T19:50:00Z', completedAt: null,
  status: 'entregada', serviceType: 'mostrador', total: '135', deliveryFee: '0', tips: '0', openedBy: 'Ana',
  paid: '0', writtenOff: '135', methods: 'Transferencia SPEI', platform: '', platformOrderRef: '', discount: '0', refund: '0',
} as unknown as SaleRow;

test('el pago rebotado se ve marcado y sin «Cambiar terminal»', async () => {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={qc}><Provider>
    <SaleDetailDialog venta={sale} isOpen onClose={vi.fn()} />
  </Provider></QueryClientProvider>);
  const pagos = await screen.findByRole('list', { name: 'Pagos' });
  const items = await within(pagos).findAllByRole('listitem');
  expect(items[0]).toHaveTextContent('Transferencia SPEI · rebotado');
  expect(items[1]).toHaveTextContent('Tarjeta débito · Terminal A · rebotado');
  expect(screen.queryByRole('button', { name: /Cambiar terminal/ })).toBeNull();
});
