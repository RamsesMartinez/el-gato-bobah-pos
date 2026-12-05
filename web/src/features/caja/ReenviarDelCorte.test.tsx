import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import { Provider } from '../../components/ui/provider';
import { useSessionStore } from '../../stores/session';
import type { Permission } from '../../app/permissions';
import { ReenviarDelCorte } from './ReenviarDelCorte';

const back = vi.hoisted(() => ({ cashSession: vi.fn(), summaryEmails: vi.fn() }));
vi.mock('../../api/backoffice', async (orig) => ({ ...(await orig<object>()), backofficeApi: back }));
vi.mock('../../api/pos', () => ({ posApi: { businessSettings: vi.fn(() => Promise.resolve({ timezone: 'America/Mexico_City' })) } }));

const montar = (permissions: Permission[], closedAt: string | null) => {
  useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role: 'gerente', permissions } as never });
  back.cashSession.mockResolvedValue({ id: 9, businessDate: '2026-12-03', closedAt, openedAt: '2026-12-03T14:00:00Z' });
  back.summaryEmails.mockResolvedValue({ emails: ['dueno@ejemplo.mx'] });
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={qc}><Provider><ReenviarDelCorte id={9} /></Provider></QueryClientProvider>);
};

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('ReenviarDelCorte', () => {
  test('con permiso y el corte cerrado, dice el día del negocio y abre la hoja con los de siempre', async () => {
    montar(['reports.resend', 'business.configure'], '2026-12-04T05:00:00Z');
    fireEvent.click(await screen.findByRole('button', { name: 'Reenviar resumen del 3 dic' }));
    expect(await screen.findByText('dueno@ejemplo.mx')).toBeTruthy();
  });

  test('sin el permiso no se ofrece', async () => {
    montar(['cash.operate'], '2026-12-04T05:00:00Z');
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole('button', { name: /Reenviar/ })).toBeNull();
  });

  test('un corte abierto todavía no tiene resumen que reenviar', async () => {
    montar(['reports.resend'], null);
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole('button', { name: /Reenviar/ })).toBeNull();
  });

  test('quien no ve la lista de siempre no la pide: el servidor sabe a quién', async () => {
    montar(['reports.resend'], '2026-12-04T05:00:00Z');
    fireEvent.click(await screen.findByRole('button', { name: 'Reenviar resumen del 3 dic' }));
    expect(await screen.findByText('A quienes reciben este reporte.')).toBeTruthy();
    expect(back.summaryEmails).not.toHaveBeenCalled();
  });
});
