import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Provider } from '../../../components/ui/provider';
import type { IncomingSoundSettings } from '../../../api/incomingSound';
import { IncomingAlertSection } from './IncomingAlertSection';

let guardado: IncomingSoundSettings;
const guardar = vi.fn();
const preview = vi.fn(async (_sound: unknown) => true);
let qc: QueryClient;

vi.mock('../../../api/incomingSound', () => ({
  INCOMING_SOUND_KEY: ['pedidos-entrantes', 'sonido'],
  getIncomingSound: () => Promise.resolve(guardado),
  saveIncomingSound: (s: IncomingSoundSettings) => guardar(s),
}));
vi.mock('../../../shared/entrantes/alarma', () => ({ alarmaDeLaApp: { preview: (a: unknown) => preview(a) } }));

function pinta() {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<Provider><QueryClientProvider client={qc}><IncomingAlertSection /></QueryClientProvider></Provider>);
}

beforeEach(() => {
  guardado = {
    sound: 'chime', everySeconds: 2, volume: 100,
    platforms: [{ id: 2, name: 'Uber Eats', sound: null }, { id: 3, name: 'Rappi', sound: 'low' }],
  };
  guardar.mockReset();
  // Como el servidor: una plataforma que no viene conserva su sonido, y responde el ajuste completo.
  guardar.mockImplementation(async (s: IncomingSoundSettings) => {
    const cambio = s.platforms ?? [];
    guardado = { ...s, platforms: (guardado.platforms ?? []).map((p) => cambio.find((c) => c.id === p.id) ?? p) };
    return guardado;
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
    expect(guardar.mock.calls[0][0]).toEqual({ sound: 'bell', everySeconds: 2, volume: 100, platforms: [] });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Campana' })).toHaveAttribute('aria-pressed', 'true'));
  });

  it('en una plataforma se elige un sonido o «Igual que el base»', async () => {
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: /Uber Eats/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Sirena corta' }));
    await waitFor(() => expect(guardar).toHaveBeenCalledTimes(1));
    // Solo la plataforma que cambió: otra pantalla con la lista vieja no pisa lo que alguien más guardó.
    expect(guardar.mock.calls[0][0].platforms).toEqual([{ id: 2, name: 'Uber Eats', sound: 'siren' }]);
    fireEvent.click(screen.getByRole('button', { name: /Rappi/ }));
    fireEvent.click(await screen.findByRole('button', { name: 'Igual que el base' }));
    await waitFor(() => expect(guardar).toHaveBeenCalledTimes(2));
    expect(guardar.mock.calls[1][0].platforms).toEqual([{ id: 3, name: 'Rappi', sound: null }]);
  });

  // Un sondeo que salió antes de guardar y llega después no puede desmarcar lo recién guardado.
  it('al guardar cancela la lectura en vuelo', async () => {
    pinta();
    const cancelar = vi.spyOn(qc, 'cancelQueries');
    fireEvent.click(await screen.findByRole('button', { name: 'Campana' }));
    await waitFor(() => expect(cancelar).toHaveBeenCalledWith({ queryKey: ['pedidos-entrantes', 'sonido'] }));
  });

  it('si el navegador no deja sonar, el botón no dice «Sonando»', async () => {
    preview.mockResolvedValueOnce(false);
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: 'Escuchar Campana' }));
    await waitFor(() => expect(preview).toHaveBeenCalled());
    expect(screen.queryByRole('button', { name: 'Sonando Campana' })).not.toBeInTheDocument();
  });

  // La plataforma elegida desapareció (se desconectó su tienda): se vuelve a Base, con su pestaña
  // marcada, en vez de mostrar los sonidos del base sin decirlo.
  it('si la plataforma elegida desaparece, vuelve a Base marcada', async () => {
    pinta();
    fireEvent.click(await screen.findByRole('button', { name: /Uber Eats/ }));
    guardado = { ...guardado, platforms: [{ id: 3, name: 'Rappi', sound: 'low' }] };
    await qc.invalidateQueries();
    await waitFor(() => expect(screen.queryByRole('button', { name: /Uber Eats/ })).not.toBeInTheDocument());
    expect(screen.getByRole('button', { name: /^Base/ })).toHaveAttribute('aria-pressed', 'true');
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

  // Prueba con usuario nuevo: sin tienda conectada no hay pestañas de plataforma, y sin decirlo la
  // persona busca a Uber Eats sin encontrarlo.
  it('sin tiendas conectadas dice cuándo aparecen las plataformas', async () => {
    guardado.platforms = [];
    pinta();
    expect(await screen.findByText(/Cuando conectes una tienda/)).toBeInTheDocument();
  });

  it('con tiendas conectadas no lo dice', async () => {
    pinta();
    await screen.findByRole('button', { name: 'Campana' });
    expect(screen.queryByText(/Cuando conectes una tienda/)).not.toBeInTheDocument();
  });

  it('sin control nativo: ni select ni barra deslizante', async () => {
    const { container } = pinta();
    await screen.findByRole('button', { name: 'Campana' });
    expect(container.querySelector('select, input[type="range"]')).toBeNull();
    expect(screen.getByText('Cada 2 s')).toBeInTheDocument();
    expect(screen.getByText('Máximo')).toBeInTheDocument();
  });
});
