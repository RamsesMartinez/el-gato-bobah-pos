import { vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChakraProvider, defaultSystem } from '@chakra-ui/react';
import { MemoryRouter } from 'react-router';
import { useSessionStore } from '../stores/session';
import { ApiError } from '../api/client';

const ajustes = vi.hoisted(() => ({ current: { chargeWithoutRegister: false } }));
const businessSettings = vi.hoisted(() => vi.fn());
const setChargeWithoutRegister = vi.hoisted(() => vi.fn());
vi.mock('../api/pos', () => ({ posApi: { businessSettings, setChargeWithoutRegister } }));

import { CobrarSinAbrirCaja } from './CobrarSinAbrirCaja';

function pinta() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <ChakraProvider value={defaultSystem}>
      <QueryClientProvider client={qc}><MemoryRouter><CobrarSinAbrirCaja /></MemoryRouter></QueryClientProvider>
    </ChakraProvider>,
  );
}

const entrar = (permissions: string[]) =>
  useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role: '', permissions } as never });

beforeEach(() => {
  ajustes.current = { chargeWithoutRegister: false };
  businessSettings.mockReset().mockImplementation(() => Promise.resolve(ajustes.current));
  setChargeWithoutRegister.mockReset().mockImplementation((v: boolean) => {
    ajustes.current = { chargeWithoutRegister: v };
    return Promise.resolve({ chargeWithoutRegister: v });
  });
});

// Spec 110, maqueta A. Cambiarlo es configurar la caja: sin el permiso, no se ve.
test('sin cash.configure no se pinta', async () => {
  entrar(['cash.operate']);
  pinta();
  await new Promise((r) => setTimeout(r, 0));
  expect(screen.queryByRole('checkbox', { name: 'Cobrar sin abrir caja' })).toBeNull();
});

// Encender pregunta con lo que deja de existir, incluido el límite de devolver un pago (revisión de
// tableta 3); apagar no pregunta.
test('encender pide confirmación y dice qué deja de existir; apagar no', async () => {
  entrar(['cash.configure']);
  pinta();
  await userEvent.click(await screen.findByRole('checkbox', { name: 'Cobrar sin abrir caja' }));
  const hoja = await screen.findByRole('dialog');
  expect(within(hoja).getByText(/no habrá cortes/i)).toBeInTheDocument();
  expect(within(hoja).getByText(/solo se puede devolver el mismo día/i)).toBeInTheDocument();
  expect(setChargeWithoutRegister).not.toHaveBeenCalled();
  await userEvent.click(within(hoja).getByRole('button', { name: 'Cobrar sin abrir caja' }));
  await vi.waitFor(() => expect(setChargeWithoutRegister).toHaveBeenCalledWith(true));
  await vi.waitFor(() => expect(screen.getByRole('checkbox', { name: 'Cobrar sin abrir caja' })).toBeChecked());
  await userEvent.click(screen.getByRole('checkbox', { name: 'Cobrar sin abrir caja' }));
  await vi.waitFor(() => expect(setChargeWithoutRegister).toHaveBeenCalledWith(false));
  expect(screen.queryByRole('dialog')).toBeNull();
});

// Con una caja abierta el servidor responde qué caja cerrar; «Ir a la caja» solo con operar la caja
// (revisión de tableta 1): sin él, la ruta lo rebotaría.
test('con caja abierta dice cuál cerrar, y «Ir a la caja» solo con cash.operate', async () => {
  setChargeWithoutRegister.mockRejectedValue(
    new ApiError(409, 'CASH_SESSION_OPEN', 'Cierra Caja principal con su corte para poder cobrar sin abrir caja', 'r1'));
  for (const [permisos, boton] of [[['cash.configure', 'cash.operate'], true], [['cash.configure'], false]] as const) {
    entrar([...permisos]);
    const { unmount } = pinta();
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Cobrar sin abrir caja' }));
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cobrar sin abrir caja' }));
    expect(await screen.findByText(/Cierra Caja principal con su corte/)).toBeInTheDocument();
    expect(!!screen.queryByRole('button', { name: 'Ir a la caja' })).toBe(boton);
    unmount();
  }
});

// Revisión de código: sin el ajuste cargado, el interruptor no se puede tocar; se vería apagado y un
// toque abriría la confirmación de encender lo que ya está encendido.
test('mientras carga el ajuste, el interruptor no se toca', async () => {
  entrar(['cash.configure']);
  businessSettings.mockReturnValue(new Promise(() => {}));
  pinta();
  expect(await screen.findByRole('checkbox', { name: 'Cobrar sin abrir caja' })).toBeDisabled();
});
