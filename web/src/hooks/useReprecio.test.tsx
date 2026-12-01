import { describe, expect, test, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { useReprecio } from './useReprecio';

// Issue #408: tras corregir un precio, la lista de cuentas seguía diciendo el total viejo: el reprecio
// volvía a pedir el menú y la cuenta, pero no la lista.
describe('repreciar', () => {
  test('vuelve a pedir el menú, la cuenta y la lista de cuentas', async () => {
    const qc = new QueryClient();
    const spy = vi.spyOn(qc, 'invalidateQueries');
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => useReprecio(), { wrapper });
    await result.current();
    const claves = spy.mock.calls.map((c) => JSON.stringify(c[0]?.queryKey));
    expect(claves).toContain(JSON.stringify(['pos', 'accounts']));
  });
});
