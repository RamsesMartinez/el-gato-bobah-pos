import { afterEach, describe, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import { Provider } from '../../components/ui/provider';
import { useSessionStore } from '../../stores/session';
import type { Permission } from '../../app/permissions';
import { ApiError } from '../../api/client';
import type { EstadoDeTienda } from '../../api/tiendasDePlataforma';
import { BotonDeTienda } from './BotonDeTienda';
import { FranjaDeTiendaPausada } from './FranjaDeTiendaPausada';
import { BloqueDeTienda } from './BloqueDeTienda';
import { CLAVE_TIENDAS, INTERVALO_DE_TIENDAS } from './useEstadoDeTiendas';

const tiendas = vi.hoisted(() => ({ estado: vi.fn(), pausar: vi.fn(), reabrir: vi.fn(), tiempo: vi.fn() }));
vi.mock('../../api/tiendasDePlataforma', async (orig) => ({ ...(await orig<object>()), tiendasApi: tiendas }));
vi.mock('../../api/pos', () => ({ posApi: { businessSettings: vi.fn(() => Promise.resolve({ timezone: 'America/Mexico_City' })) } }));

const abierta: EstadoDeTienda = {
  connectionId: 7, label: 'Sucursal Centro', state: 'open', reopenable: false, prepTimeMinutes: 15,
  checkedAt: '2026-12-10T20:52:00Z',
};
const pausada: EstadoDeTienda = {
  ...abierta, state: 'closed', reason: 'paused_by_pos', reopenable: true, pausedUntil: '2026-12-10T21:30:00Z',
};

const montar = (permissions: Permission[], lista: EstadoDeTienda[], ui: React.ReactNode = <><FranjaDeTiendaPausada /><BotonDeTienda /></>) => {
  useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role: 'cajero', permissions } as never });
  tiendas.estado.mockResolvedValue(lista);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={qc}><Provider>{ui}</Provider></QueryClientProvider>);
  return qc;
};

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('botón de la tienda en Pedidos', () => {
  test('abierta: un toque abre la hoja y otro pausa por la duración elegida', async () => {
    tiendas.pausar.mockResolvedValue(pausada);
    montar(['platforms.store_pause'], [abierta]);
    fireEvent.click(await screen.findByRole('button', { name: /Uber Eats · Abierta/ }));
    expect(await screen.findByText('Abierta: recibe pedidos')).toBeTruthy();
    expect(screen.getByText('Actualizado 02:52 p.m.')).toBeTruthy();
    for (const d of ['15 min', '30 min', '1 h', '2 h', 'Resto del día']) expect(screen.getByRole('button', { name: d })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '30 min' }));
    await waitFor(() => expect(tiendas.pausar).toHaveBeenCalledWith(7, '30m'));
  });

  test('pausada: dice hasta cuándo y ofrece reabrir', async () => {
    tiendas.reabrir.mockResolvedValue(abierta);
    montar(['platforms.store_pause'], [pausada], <BotonDeTienda />);
    // La hora la dice la franja: en el botón no cabe con el renglón lleno (revisión de tableta).
    fireEvent.click(await screen.findByRole('button', { name: 'Uber Eats · Pausada' }));
    expect(await screen.findByText('Pausada desde el POS · vuelve a las 03:30 p.m.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Reabrir ahora' }));
    await waitFor(() => expect(tiendas.reabrir).toHaveBeenCalledWith(7));
  });

  test('sin permiso de pausar ni configurar, o sin tiendas de Uber, no hay botón', async () => {
    montar(['orders.accept_incoming'], [abierta], <BotonDeTienda />);
    await new Promise((r) => setTimeout(r, 30));
    expect(screen.queryByRole('button', { name: /Uber Eats/ })).toBeNull();
    cleanup();
    montar(['platforms.store_pause'], [], <BotonDeTienda />);
    await new Promise((r) => setTimeout(r, 30));
    expect(screen.queryByRole('button', { name: /Uber Eats/ })).toBeNull();
  });

  test('se vuelve a consultar cada 45 s: con el caché de 15 s del servidor, un minuto en el peor caso', () => {
    expect(INTERVALO_DE_TIENDAS).toBe(45_000);
  });
});

describe('la hoja de una tienda', () => {
  test('fuera de horario no ofrece reabrir y dice qué pasa', async () => {
    montar(['platforms.store_pause'], [], <BloqueDeTienda tienda={{ ...pausada, reason: 'out_of_hours', reopenable: false }} />);
    expect(await screen.findByText('Cerrada · fuera de horario')).toBeTruthy();
    expect(screen.getByText('Abre sola en su horario.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Reabrir/ })).toBeNull();
    expect(screen.queryByRole('button', { name: '30 min' })).toBeNull();
  });

  test('pausada por Uber: el motivo y a quién toca, sin botón', async () => {
    montar(['platforms.store_pause'], [], <BloqueDeTienda tienda={{ ...pausada, reason: 'paused_by_platform', reopenable: false }} />);
    expect(await screen.findByText(/Pausada por Uber Eats/)).toBeTruthy();
    expect(screen.getByText('Solo Uber Eats puede reabrirla.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Reabrir/ })).toBeNull();
  });

  test('si Uber no respondió no inventa un estado y ofrece reintentar', async () => {
    montar(['platforms.store_pause'], [], <BloqueDeTienda tienda={{ connectionId: 7, label: 'Sucursal Centro', reopenable: false, checkedAt: abierta.checkedAt, problem: 'unavailable' }} />);
    expect(await screen.findByText('No se pudo consultar a Uber Eats.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeTruthy();
    expect(screen.queryByText(/Abierta|Pausada/)).toBeNull();
    expect(screen.queryByRole('button', { name: '30 min' })).toBeNull();
  });

  test('el rechazo de Uber al reabrir se dice arriba, en palabras de quien opera', async () => {
    tiendas.reabrir.mockRejectedValue(new ApiError(409, 'STORE_REOPEN_BLOCKED', 'la plataforma no permite…', 'r1'));
    montar(['platforms.store_pause'], [], <BloqueDeTienda tienda={pausada} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Reabrir ahora' }));
    expect(await screen.findByText(/Uber Eats no permite reabrir por ahora porque detectó una falla al recibir pedidos/)).toBeTruthy();
  });

  test('sin permiso de pausar se ve el estado pero no las acciones', async () => {
    montar(['platforms.configure'], [], <BloqueDeTienda tienda={abierta} />);
    expect(await screen.findByText('Abierta: recibe pedidos')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '30 min' })).toBeNull();
  });

  test('el tiempo de preparación se cambia con la hoja de siempre, solo con permiso de configurar', async () => {
    tiendas.tiempo.mockResolvedValue({ ...abierta, prepTimeMinutes: 20 });
    montar(['platforms.configure'], [], <BloqueDeTienda tienda={abierta} />);
    fireEvent.click(await screen.findByRole('button', { name: /15 min/ }));
    fireEvent.click(await screen.findByText('20 min'));
    await waitFor(() => expect(tiendas.tiempo).toHaveBeenCalledWith(7, 20));
    expect(document.querySelector('select')).toBeNull();
    cleanup();
    montar(['orders.accept_incoming'], [], <BloqueDeTienda tienda={abierta} />);
    expect(await screen.findByText('Tiempo de preparación: 15 min')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /15 min/ })).toBeNull();
  });
});

describe('lo que encontró la revisión de código', () => {
  test('un error viejo no se queda: el siguiente cambio que sale bien lo quita', async () => {
    tiendas.pausar.mockRejectedValue(new ApiError(503, 'PLATFORM_UNAVAILABLE', 'x', 'r'));
    tiendas.tiempo.mockResolvedValue({ ...abierta, prepTimeMinutes: 20 });
    montar(['platforms.store_pause', 'platforms.configure'], [], <BloqueDeTienda tienda={abierta} />);
    fireEvent.click(await screen.findByRole('button', { name: '30 min' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    // El segundo «15 min» es el selector del tiempo de preparación (el primero pausa).
    fireEvent.click(screen.getAllByRole('button', { name: /15 min/ })[1]);
    fireEvent.click(await screen.findByText('20 min'));
    await waitFor(() => expect(tiendas.tiempo).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
  });

  test('un tiempo que no es múltiplo de 5 (puesto en Uber) se ve igual', async () => {
    montar(['platforms.configure'], [], <BloqueDeTienda tienda={{ ...abierta, prepTimeMinutes: 12 }} />);
    expect(await screen.findByRole('button', { name: /12 min/ })).toBeTruthy();
  });

  test('sin permiso para algo no se le culpa a Uber', async () => {
    tiendas.pausar.mockRejectedValue(new ApiError(403, 'FORBIDDEN', 'x', 'r'));
    montar(['platforms.store_pause'], [], <BloqueDeTienda tienda={abierta} />);
    fireEvent.click(await screen.findByRole('button', { name: '30 min' }));
    expect(await screen.findByText('Tu usuario no puede hacer esto.')).toBeTruthy();
  });

  test('si Uber no deja reabrir desde la franja, el motivo se queda en la franja', async () => {
    tiendas.reabrir.mockRejectedValue(new ApiError(409, 'STORE_REOPEN_BLOCKED', 'x', 'r'));
    montar(['platforms.store_pause'], [pausada], <FranjaDeTiendaPausada />);
    fireEvent.click(await screen.findByRole('button', { name: 'Reabrir' }));
    expect(await screen.findByText(/Uber Eats no permite reabrir por ahora/)).toBeTruthy();
  });

  test('la hoja de varias pausadas no se vuelve a abrir sola cuando se reabrieron todas', async () => {
    const otra = { ...pausada, connectionId: 8, label: 'Sucursal Norte' };
    const qc = montar(['platforms.store_pause'], [pausada, otra], <FranjaDeTiendaPausada />);
    fireEvent.click(await screen.findByRole('button', { name: 'Reabrir' }));
    expect(await screen.findByText('Tienda en Uber Eats')).toBeTruthy();
    act(() => { qc.setQueryData(CLAVE_TIENDAS, [abierta, { ...otra, state: 'open', reason: undefined, reopenable: false }]); });
    await waitFor(() => expect(screen.queryByText('Tienda en Uber Eats')).toBeNull());
    act(() => { qc.setQueryData(CLAVE_TIENDAS, [pausada, otra]); });
    expect(await screen.findByText(/2 tiendas de Uber Eats están pausadas/)).toBeTruthy();
    expect(screen.queryByText('Tienda en Uber Eats')).toBeNull();
  });
});

describe('la franja de tienda pausada', () => {
  test('con permiso: dice hasta cuándo y reabre en un toque', async () => {
    tiendas.reabrir.mockResolvedValue(abierta);
    montar(['platforms.store_pause'], [pausada], <FranjaDeTiendaPausada />);
    // La hora ya termina en punto («p.m.»): la frase no lleva otro (prueba con usuario nuevo).
    expect(await screen.findByText(/No entran pedidos hasta las 03:30 p\.m\.$/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Reabrir' }));
    await waitFor(() => expect(tiendas.reabrir).toHaveBeenCalledWith(7));
  });

  test('sin permiso la ve igual, sin botón y diciendo a quién pedirlo', async () => {
    montar(['orders.accept_incoming'], [pausada], <FranjaDeTiendaPausada />);
    expect(await screen.findByText(/Pide que la reabran/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Reabrir' })).toBeNull();
  });

  test('fuera de horario no es una pausa: no hay franja', async () => {
    montar(['platforms.store_pause'], [{ ...pausada, reason: 'out_of_hours', reopenable: false }], <FranjaDeTiendaPausada />);
    await new Promise((r) => setTimeout(r, 30));
    expect(screen.queryByText(/está pausada/)).toBeNull();
  });
});
