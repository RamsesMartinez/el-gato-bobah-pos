import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import { Provider } from '../components/ui/provider';
import { ApiError } from '../api/client';
import { ReenviarPorCorreo } from './ReenviarPorCorreo';

const api = vi.hoisted(() => ({ reenviar: vi.fn() }));
vi.mock('../api/reportes', () => ({ reportesApi: api }));

const montar = (cierreDelDia?: string) => {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onCerrar = vi.fn();
  render(
    <QueryClientProvider client={qc}><Provider>
      <ReenviarPorCorreo titulo="Reenviar" hoy="2026-12-05" cierreDelDia={cierreDelDia} deSiempre={['ana@ejemplo.mx', 'luis@ejemplo.mx']} onCerrar={onCerrar} />
    </Provider></QueryClientProvider>,
  );
  return onCerrar;
};

beforeEach(() => { api.reenviar.mockResolvedValue({ sentTo: ['ana@ejemplo.mx', 'luis@ejemplo.mx'], failed: 0 }); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('ReenviarPorCorreo', () => {
  test('el cierre de un corte se reenvía a los de siempre en dos toques, del día del corte', async () => {
    montar('2026-11-28');
    expect(screen.getByText('28 nov 2026')).toBeTruthy();
    expect(screen.getByText('ana@ejemplo.mx y luis@ejemplo.mx')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    await waitFor(() => expect(api.reenviar).toHaveBeenCalledWith('daily_close', '2026-11-28', 'configured'));
    expect(await screen.findByText('Se mandó a ana@ejemplo.mx y luis@ejemplo.mx.')).toBeTruthy();
  });

  test('en avisos se elige el reporte y el día; «Ayer» es el ayer del negocio', async () => {
    montar();
    fireEvent.click(screen.getByRole('button', { name: 'Avisos del día' }));
    fireEvent.click(screen.getByRole('button', { name: 'Ayer' }));
    expect(screen.getByRole('button', { name: 'Ayer' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('button', { name: 'Hoy' }).getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    await waitFor(() => expect(api.reenviar).toHaveBeenCalledWith('stock_alerts', '2026-12-04', 'configured'));
  });

  test('un correo mal escrito se dice junto al campo y no se manda', async () => {
    montar('2026-11-28');
    fireEvent.click(screen.getByRole('button', { name: 'A otro correo' }));
    fireEvent.change(screen.getByLabelText('Correo'), { target: { value: 'contador@ejemplo' } });
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(api.reenviar).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('Correo'), { target: { value: ' contador@ejemplo.mx ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    await waitFor(() => expect(api.reenviar).toHaveBeenCalledWith('daily_close', '2026-11-28', 'contador@ejemplo.mx'));
  });

  test('el toque doble del servidor se dice en palabras de quien opera', async () => {
    const choque = new ApiError(409, 'RESEND_TOO_SOON', 'ya se mandó hace un momento', 'r1');
    api.reenviar.mockImplementation(() => Promise.reject(choque));
    montar('2026-11-28');
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    expect(await screen.findByText('Ya se mandó hace un momento.')).toBeTruthy();
  });

  test('mientras viaja, «Mandar» no se puede volver a tocar', async () => {
    let soltar: (v: unknown) => void = () => {};
    api.reenviar.mockReturnValue(new Promise((r) => { soltar = r; }));
    montar('2026-11-28');
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    await waitFor(() => expect(api.reenviar).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole('button', { name: /Mand/ }));
    expect(api.reenviar).toHaveBeenCalledTimes(1);
    soltar({ sentTo: ['ana@ejemplo.mx'], failed: 0 });
    expect(await screen.findByText('Se mandó a ana@ejemplo.mx.')).toBeTruthy();
  });

  test('el tope por hora dice cuánto esperar', async () => {
    api.reenviar.mockImplementation(() => Promise.reject(new ApiError(429, 'RATE_LIMITED', 'too many requests', 'r2', undefined, 1500)));
    montar('2026-11-28');
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    expect(await screen.findByText('Ya se mandaron muchos reenvíos en la última hora; vuelve a intentar en 25 minutos.')).toBeTruthy();
  });

  test('un segundo toque justo después de mandar no cierra la hoja', async () => {
    const onCerrar = montar('2026-11-28');
    fireEvent.click(screen.getByRole('button', { name: 'Mandar' }));
    expect(await screen.findByText(/Se mandó a/)).toBeTruthy();
    const mismo = screen.getByRole('button', { name: 'Mandado' });
    fireEvent.click(mismo);
    expect(onCerrar).not.toHaveBeenCalled();
    expect(api.reenviar).toHaveBeenCalledTimes(1);
  });
});
