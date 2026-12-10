import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Provider } from '../../../components/ui/provider';
import type { IncomingSoundSettings } from '../../../api/incomingSound';
import { IncomingAlertSection } from './IncomingAlertSection';

let guardado: IncomingSoundSettings;
const guardar = vi.fn();
const preview = vi.fn(async (_sound: unknown) => true);

vi.mock('../../../api/incomingSound', () => ({
  INCOMING_SOUND_KEY: ['pedidos-entrantes', 'sonido'],
  getIncomingSound: () => Promise.resolve(guardado),
  saveIncomingSound: (s: IncomingSoundSettings) => guardar(s),
}));
vi.mock('../../../shared/entrantes/alarma', () => ({ alarmaDeLaApp: { preview: (a: unknown) => preview(a) } }));

function pinta() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<Provider><QueryClientProvider client={qc}><IncomingAlertSection /></QueryClientProvider></Provider>);
}

beforeEach(() => {
  guardado = {
    sound: 'chime', everySeconds: 2, volume: 100,
    platforms: [{ id: 2, name: 'Uber Eats', sound: null }, { id: 3, name: 'Rappi', sound: 'low' }],
  };
  guardar.mockReset();
  guardar.mockImplementation(async (s: IncomingSoundSettings) => {
    guardado = s;
    return s;
  });
  preview.mockClear();
});

describe('Ajustes › Aviso de pedidos (maqueta C)', () => {
  it('abre en Base con los seis sonidos, cada uno con su botón para escucharlo, y el elegido marcado', async () => {
    pinta();
    const timbre = await screen.findByRole('button', { name: 'Timbre (el de siempre)' });
    expect(timbre).toHaveAttribute('aria-pressed', 'true');
    for (const n of ['Campana', 'Tres pitidos', 'Grave', 'Marimba', 'Sirena corta']) {
      expect(screen.getByRole('button', { name: n })).toHaveAttribute('aria-pressed', 'false');
      expect(screen.getByRole('button', { name: `Escuchar ${n}` })).toBeInTheDocument();
    }
    // En Base no se ofrece «Igual que el base».
    expect(screen.queryByRole('button', { name: 'Igual que el base' })).not.toBeInTheDocument();
  });

  it('cada plataforma muestra lo que tiene elegido en su botón', async () => {
    pinta();
    const grupo = await screen.findByRole('group', { name: 'Aviso para' });
    expect(within(grupo).getByRole('button', { name: /Uber Eats.*Igual que el base/ })).toBeInTheDocument();
    expect(within(grupo).getByRole('button', { name: /Rappi.*Grave/ })).toBeInTheDocument();
  });

  it('escuchar suena una vez con el volumen elegido y no guarda nada', async () => {
    guardado.volume = 25;
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: 'Escuchar Campana' }));
    await waitFor(() => expect(preview).toHaveBeenCalledWith({ sound: 'bell', everySeconds: 2, volume: 25 }));
    expect(guardar).not.toHaveBeenCalled();
  });

  it('un toque en un sonido guarda el ajuste entero', async () => {
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: 'Campana' }));
    await waitFor(() => expect(guardar).toHaveBeenCalled());
    expect(guardar.mock.calls[0][0]).toMatchObject({ sound: 'bell', everySeconds: 2, volume: 100 });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Campana' })).toHaveAttribute('aria-pressed', 'true'));
  });

  it('en una plataforma se elige un sonido o «Igual que el base»', async () => {
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: /Uber Eats/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Sirena corta' }));
    await waitFor(() => expect(guardar).toHaveBeenCalledTimes(1));
    expect(guardar.mock.calls[0][0].platforms).toEqual([{ id: 2, name: 'Uber Eats', sound: 'siren' }, { id: 3, name: 'Rappi', sound: 'low' }]);
    fireEvent.click(screen.getByRole('button', { name: /Rappi/ }));
    fireEvent.click(await screen.findByRole('button', { name: 'Igual que el base' }));
    await waitFor(() => expect(guardar).toHaveBeenCalledTimes(2));
    expect(guardar.mock.calls[1][0].platforms[1]).toEqual({ id: 3, name: 'Rappi', sound: null });
  });

  // Un fallo no deja marcada una elección que no se guardó.
  it('si guardar falla, lo dice y deja marcado lo guardado', async () => {
    guardar.mockRejectedValueOnce(new Error('red'));
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: 'Campana' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/no se pudo guardar/i);
    expect(screen.getByRole('button', { name: 'Timbre (el de siempre)' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: 'Campana' })).toHaveAttribute('aria-pressed', 'false');
  });

  it('volumen debajo del máximo se dice a la vista; al máximo, no', async () => {
    const { unmount } = pinta();
    await screen.findByRole('button', { name: 'Campana' });
    expect(screen.queryByText(/volumen de la tableta/)).not.toBeInTheDocument();
    unmount();
    guardado.volume = 50;
    pinta();
    expect(await screen.findByText('El aviso suena al 50 % del volumen de la tableta.')).toBeInTheDocument();
  });

  it('sin control nativo: ni select ni barra deslizante', async () => {
    const { container } = pinta();
    await screen.findByRole('button', { name: 'Campana' });
    expect(container.querySelector('select, input[type="range"]')).toBeNull();
    expect(screen.getByText('Cada 2 s')).toBeInTheDocument();
    expect(screen.getByText('Máximo')).toBeInTheDocument();
  });
});
