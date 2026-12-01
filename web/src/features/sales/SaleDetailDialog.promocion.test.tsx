import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi, expect, test } from 'vitest';

import { Provider } from '../../components/ui/provider';
import type { SaleRow } from '../../api/sales';
import { SaleDetailDialog } from './SaleDetailDialog';

// Spec 100 (FR-017, Historia 4 escenario 4): una promoción de plataforma se lee distinta de un
// descuento de mostrador, con quién la pagó. Nulo = no se registró: dice «Descuento», sin inventar.
const absorbe = vi.hoisted(() => ({ current: 'store' as string | null }));
vi.mock('../../stores/session', () => ({
  useSessionStore: Object.assign((sel: (s: unknown) => unknown) => sel({ user: { id: 1, role: 'gerente', permissions: [] } }),
    { getState: () => ({ user: { id: 1, role: 'gerente', permissions: [] } }) }),
}));
vi.mock('../../api/pos', () => ({
  posApi: { order: () => Promise.resolve({ lines: [], payments: [], discountAbsorbedBy: absorbe.current }), cardTerminals: () => Promise.resolve({ items: [] }) },
}));
vi.mock('../../api/sales', async (orig) => ({ ...(await orig()), salesApi: { settlement: () => Promise.resolve(null) } }));
vi.mock('../../hooks/useHoraDelNegocio', () => ({ useHoraDelNegocio: () => ({ zona: 'America/Mexico_City' }) }));

const venta = {
  id: 9, dailyNumber: 2, date: '2026-11-20', openedAt: '2026-11-20T19:50:00Z', completedAt: null,
  status: 'entregada', serviceType: 'domicilio', total: '250', deliveryFee: '0', tips: '0', openedBy: 'Ana',
  paid: '250', methods: 'Uber Eats en línea', platform: 'Uber Eats', platformOrderRef: 'F41FA', discount: '50', refund: '0',
} as unknown as SaleRow;

function pinta() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}><Provider><SaleDetailDialog venta={venta} isOpen onClose={vi.fn()} /></Provider></QueryClientProvider>);
}

test('la promoción dice de qué plataforma y quién la pagó', async () => {
  absorbe.current = 'store';
  pinta();
  expect(await screen.findByText('Promoción de Uber Eats · la paga la tienda')).toBeInTheDocument();
});

test('sin quién la pagó es un descuento, sin inventarlo', async () => {
  absorbe.current = null;
  pinta();
  expect(await screen.findByText('Descuento')).toBeInTheDocument();
  expect(screen.queryByText(/Promoción/)).toBeNull();
});
