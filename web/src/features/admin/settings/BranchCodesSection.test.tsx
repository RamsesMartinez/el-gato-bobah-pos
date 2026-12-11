import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Provider } from '../../../components/ui/provider';
import { ApiError } from '../../../api/client';
import { Toaster } from '../../../components/ui/toaster';
import { BranchCodesSection } from './BranchCodesSection';

const setBranchCode = vi.fn();
// El rechazo va por fuera del vi.fn: un vi.fn que rechaza hizo fallar la prueba con su propio error
// aunque la pantalla lo atrapaba y lo mostraba (visto con vitest 5).
const rechazo = vi.hoisted(() => ({ current: null as Error | null }));
vi.mock('../../../api/backoffice', () => ({
  backofficeApi: {
    branchCodes: () => Promise.resolve({ items: [
      { id: 1, name: 'Centro', code: 'CENTRO', isHeadquarters: true, isActive: true },
      { id: 2, name: 'Plaza Norte', code: 'PLAZAN', isHeadquarters: false, isActive: true },
    ] }),
    setBranchCode: (id: number, code: string) => (rechazo.current ? Promise.reject(rechazo.current) : setBranchCode(id, code)),
  },
}));

function pinta() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<Provider><QueryClientProvider client={qc}><BranchCodesSection /><Toaster /></QueryClientProvider></Provider>);
}

beforeEach(() => { setBranchCode.mockReset(); rechazo.current = null; });

// Ajustes › Sucursales (spec 104, maqueta «Sucursales» B): renglón por sucursal con su código y un
// diálogo «Cambiar» que enseña cómo empezarán las referencias.
describe('Ajustes › Sucursales', () => {
  it('lista cada sucursal con su código', async () => {
    pinta();
    expect(await screen.findByText('Centro')).toBeInTheDocument();
    expect(screen.queryByText(/Con él empieza la referencia/)).toBeNull();
    expect(screen.getByText('CENTRO')).toBeInTheDocument();
    expect(screen.getByText('PLAZAN')).toBeInTheDocument();
  });

  it('el diálogo muestra la referencia de ejemplo completando con ceros y guarda en mayúsculas', async () => {
    setBranchCode.mockResolvedValue({ id: 1, code: 'CEN' });
    pinta();
    fireEvent.click((await screen.findAllByRole('button', { name: 'Cambiar' }))[0]);
    const dialogo = await screen.findByRole('dialog');
    fireEvent.change(within(dialogo).getByLabelText('Código'), { target: { value: 'cen' } });
    expect(within(dialogo).getByText(/^CEN000\d{6}K7M3PX$/)).toBeInTheDocument();
    fireEvent.click(within(dialogo).getByRole('button', { name: 'Guardar' }));
    await waitFor(() => expect(setBranchCode).toHaveBeenCalledWith(1, 'CEN'));
  });

  it('no deja guardar un código fuera de 3 a 6 letras o números', async () => {
    pinta();
    fireEvent.click((await screen.findAllByRole('button', { name: 'Cambiar' }))[0]);
    const dialogo = await screen.findByRole('dialog');
    fireEvent.change(within(dialogo).getByLabelText('Código'), { target: { value: 'c-n' } });
    expect(within(dialogo).getByRole('button', { name: 'Guardar' })).toBeDisabled();
    expect(setBranchCode).not.toHaveBeenCalled();
  });
});

it('si otra sucursal ya usa el código, el diálogo lo dice con el mensaje del servidor', async () => {
  rechazo.current = new ApiError(409, 'CONFLICT', 'otra sucursal ya usa el código PLAZAN', 'r');
  pinta();
  fireEvent.click((await screen.findAllByRole('button', { name: 'Cambiar' }))[0]);
  const dialogo = await screen.findByRole('dialog');
  fireEvent.change(within(dialogo).getByLabelText('Código'), { target: { value: 'PLAZAN' } });
  fireEvent.click(within(dialogo).getByRole('button', { name: 'Guardar' }));
  expect(await within(dialogo).findByRole('alert')).toHaveTextContent('otra sucursal ya usa el código PLAZAN');
});
