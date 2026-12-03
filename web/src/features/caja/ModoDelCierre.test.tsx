import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Provider } from '../../components/ui/provider';
import { backofficeApi } from '../../api/backoffice';
import { ModoDelCierre } from './ModoDelCierre';

afterEach(() => vi.restoreAllMocks());

function pinta(modo: 'warn' | 'block' | undefined = 'warn') {
  vi.spyOn(backofficeApi, 'cashCloseSettings').mockResolvedValue({ tolerance: '0.00', openerClockOutMode: modo });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <Provider><ModoDelCierre /></Provider></QueryClientProvider>);
}

const boton = (name: string) => screen.findByRole('button', { name });

// Spec 101, maqueta A: el ajuste dice lo que hace la opción elegida y se guarda al tocar.
test('muestra el modo del servidor y lo que hace', async () => {
  pinta('warn');
  expect(await screen.findByText('Al cerrar, si quien abrió no marcó su salida')).toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('button', { name: 'Avisar' })).toHaveAttribute('aria-pressed', 'true'));
  expect(screen.getByText(/Se puede cerrar y queda en la bitácora/)).toBeInTheDocument();
});

test('tocar «Bloquear» guarda en un paso y explica el bloqueo', async () => {
  pinta('warn');
  // Como el servidor: después de guardar, la lectura trae lo guardado.
  const guardar = vi.spyOn(backofficeApi, 'setCashCloseOpenerMode').mockImplementation(async (m) => {
    vi.mocked(backofficeApi.cashCloseSettings).mockResolvedValue({ tolerance: '0.00', openerClockOutMode: m });
    return { openerClockOutMode: m };
  });
  await userEvent.click(await boton('Bloquear'));
  await waitFor(() => expect(guardar).toHaveBeenCalledWith('block'));
  expect(await screen.findByText(/No se cierra hasta que marque su salida/)).toBeInTheDocument();
});

// Mientras guarda no se puede volver a tocar: un doble toque mandaría dos cambios encontrados.
test('mientras guarda, las dos opciones quedan apagadas', async () => {
  let soltar: (v: { openerClockOutMode: 'block' }) => void = () => {};
  vi.spyOn(backofficeApi, 'setCashCloseOpenerMode').mockReturnValue(new Promise((r) => { soltar = r; }));
  pinta('warn');
  await userEvent.click(await boton('Bloquear'));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Avisar' })).toBeDisabled());
  soltar({ openerClockOutMode: 'block' });
  await waitFor(() => expect(screen.getByRole('button', { name: 'Avisar' })).toBeEnabled());
});

// Si el servidor no lo guardó, la pantalla no puede quedarse mostrando el valor que no quedó.
test('si falla, vuelve al valor del servidor', async () => {
  vi.spyOn(backofficeApi, 'setCashCloseOpenerMode').mockRejectedValue(new Error('sin red'));
  pinta('warn');
  await userEvent.click(await boton('Bloquear'));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Avisar' })).toHaveAttribute('aria-pressed', 'true'));
  expect(screen.getByText(/Se puede cerrar y queda en la bitácora/)).toBeInTheDocument();
});

// La API anterior, durante una subida, no trae el modo: no se adivina uno.
test('sin el modo del servidor no se muestra el ajuste', async () => {
  pinta(undefined);
  await waitFor(() => expect(backofficeApi.cashCloseSettings).toHaveBeenCalled());
  expect(screen.queryByRole('button', { name: 'Avisar' })).toBeNull();
});

// Lo guardado entra a la caché al momento: si la lectura de después tarda (o no llega), la pantalla
// no regresa un instante al valor anterior.
test('lo guardado se ve aunque la lectura nueva no haya llegado', async () => {
  pinta('warn');
  vi.spyOn(backofficeApi, 'setCashCloseOpenerMode').mockImplementation(async () => {
    vi.mocked(backofficeApi.cashCloseSettings).mockReturnValue(new Promise(() => {}));
    return { openerClockOutMode: 'block' };
  });
  await userEvent.click(await boton('Bloquear'));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Avisar' })).toBeEnabled());
  expect(screen.getByRole('button', { name: 'Bloquear' })).toHaveAttribute('aria-pressed', 'true');
});
