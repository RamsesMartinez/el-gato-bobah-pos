import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { ConexionPage } from './ConexionPage';
import * as api from '../../api/plataformas';
import * as hookMenu from '../../hooks/useMenu';
import { integracionUber } from '../../api/integracionUber';
import { ApiError } from '../../api/client';
import { useSessionStore } from '../../stores/session';
import { salir } from './conectarConUber';

// Conexión de Uber Eats (spec 116; renglón de la spec 119): «Pedidos y avisos» abre la hoja de la
// integración; «Quitar» solo para una tienda ya desconectada; y «Agregar tienda» › «Conectar desde
// Uber Eats».
vi.mock('../../api/plataformas', async () => {
  const real = await vi.importActual<typeof api>('../../api/plataformas');
  return { ...real, listarConexiones: vi.fn(), parejasDeLaConexion: vi.fn(), borrarConexion: vi.fn(), tiendasDisponibles: vi.fn(),
    estadoDeLlave: vi.fn(), getCredentialsState: vi.fn() };
});
vi.mock('../../api/integracionUber', () => ({
  integracionUber: { empezar: vi.fn(), configuracion: vi.fn(), cambiar: vi.fn(), desconectar: vi.fn() },
}));
vi.mock('../../hooks/useMenu');

const montar = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/plataformas/conexion?p=6']}>
        <Provider>
          <ConexionPage />
        </Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );

const centro = { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Bobah Centro', branchName: 'Matriz',
  active: true, credentialsConfigured: true, lastRead: null };
const config = { connectionId: 1, ordersEnabled: true, deliveryNotices: true, manualAcceptance: false, checkedAt: '2026-12-11T20:52:00Z' };

const comoAdmin = (perms = ['platforms.configure', 'platforms.credentials']) =>
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: perms } as never });

beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(salir, 'a').mockImplementation(() => {});
  comoAdmin();
  vi.mocked(api.listarConexiones).mockResolvedValue([centro]);
  vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: false });
  vi.mocked(api.tiendasDisponibles).mockResolvedValue([]);
  vi.mocked(api.getCredentialsState).mockResolvedValue({ available: true, environment: 'sandbox', configured: true, needsRecapture: false, clientId: 'xxxx4f2a' } as never);
  vi.mocked(integracionUber.configuracion).mockResolvedValue(config);
  vi.mocked(hookMenu.useMenu).mockReturnValue({ data: { platforms: [{ id: 6, name: 'Uber Eats', markupPct: '35' }] } } as never);
});

describe('el renglón de la tienda', () => {
  it('una tienda de Uber conectada lleva «Pedidos y avisos» y «Emparejar platillos», sin «Quitar»', async () => {
    montar();
    expect(await screen.findByRole('button', { name: 'Pedidos y avisos de Bobah Centro' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Emparejar platillos/ })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Quitar Bobah Centro' })).not.toBeInTheDocument();
  });

  // Sin acceso a la app no hay con qué desconectarla de Uber: se puede quitar.
  it('una conectada sin acceso a la app sí se puede quitar', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([{ ...centro, credentialsConfigured: false }]);
    montar();
    expect(await screen.findByRole('button', { name: 'Quitar Bobah Centro' })).toBeInTheDocument();
  });

  it('una desconectada dice «Desconectada» y sí se puede quitar', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([{ ...centro, active: false }]);
    montar();
    expect(await screen.findByText('Desconectada')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Quitar Bobah Centro' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Pedidos y avisos de Bobah Centro' })).not.toBeInTheDocument();
  });
});

describe('conectar desde Uber Eats', () => {
  it('va a iniciar sesión en Uber con la liga que da el servidor', async () => {
    vi.mocked(integracionUber.empezar).mockResolvedValue({ authorizeUrl: 'https://login.example/authorize?x=1' });
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Agregar tienda' }));
    await userEvent.click(await screen.findByRole('button', { name: /Conectar desde Uber Eats/ }));
    expect(salir.a).toHaveBeenCalledWith('https://login.example/authorize?x=1');
  });

  // Dos botones para agregar competían (#473). Una sola entrada: conectar desde Uber es el camino
  // principal y la tienda que Uber ya conectó, el segundo, dentro de la misma hoja.
  it('sin tiendas hay una sola entrada; el formulario de siempre no se abre solo', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([]);
    montar();
    expect(await screen.findAllByRole('button', { name: /Agregar tienda|Conectar una tienda|Agregar una tienda/ })).toHaveLength(1);
    expect(screen.queryByText('¿Cuál de tus tiendas?')).not.toBeInTheDocument();
    expect(api.tiendasDisponibles).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Agregar tienda' }));
    await userEvent.click(await screen.findByRole('button', { name: /Ya la conectó el soporte de Uber/ }));
    expect(await screen.findByText('¿Cuál de tus tiendas?')).toBeInTheDocument();
  });

  it('sin el permiso de credenciales no se ofrece', async () => {
    comoAdmin(['platforms.configure']);
    montar();
    await screen.findByRole('button', { name: 'Pedidos y avisos de Bobah Centro' });
    await userEvent.click(screen.getByRole('button', { name: 'Agregar tienda' }));
    expect(screen.queryByRole('button', { name: /Conectar desde Uber Eats/ })).not.toBeInTheDocument();
  });
});

// ConfirmSheet no nombra su diálogo: se encuentra por su título.
const dialogo = async (titulo: RegExp) => (await screen.findByText(titulo)).closest('[role="dialog"]') as HTMLElement;

describe('la hoja «Pedidos y avisos»', () => {
  const abrir = async () => {
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Pedidos y avisos de Bobah Centro' }));
    const hoja = await screen.findByRole('dialog');
    await within(hoja).findByText('Recibir pedidos en el POS');
    return hoja;
  };

  it('muestra la configuración leída de Uber', async () => {
    const hoja = await abrir();
    // El título repite el nombre del botón que la abrió.
    expect(within(hoja).getByText('Pedidos y avisos de Bobah Centro')).toBeInTheDocument();
    expect(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' })).toBeChecked();
    expect(within(hoja).getByRole('checkbox', { name: 'Avisos de entrega' })).toBeChecked();
  });

  // «No parece app, parece una revista» (dueño, #466): cada interruptor lleva su nombre y nada más.
  // El estado ya lo dice el interruptor; la hora de consulta no le sirve a nadie para decidir.
  it('los interruptores no llevan subtítulo ni la hoja la hora de consulta', async () => {
    const hoja = await abrir();
    expect(within(hoja).queryByText(/entran al POS/)).not.toBeInTheDocument();
    expect(within(hoja).queryByText(/avisa al POS/)).not.toBeInTheDocument();
    expect(within(hoja).queryByText(/le pregunta a Uber/)).not.toBeInTheDocument();
    expect(within(hoja).queryByText(/Consultado a Uber/)).not.toBeInTheDocument();
  });

  it('qué son los avisos de entrega queda detrás del (i)', async () => {
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('button', { name: 'Qué son los avisos de entrega' }));
    expect(within(hoja).getByText(/dónde va el repartidor/)).toBeInTheDocument();
  });

  it('apagar los pedidos pide confirmar; si se cancela no cambia nada', async () => {
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' }));
    const confirmar = await dialogo(/Dejar de recibir pedidos/);
    await userEvent.click(within(confirmar).getByRole('button', { name: 'Mejor no' }));
    expect(integracionUber.cambiar).not.toHaveBeenCalled();
    expect(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' })).toBeChecked();
  });

  it('apagar los pedidos confirmado lo manda y muestra lo que respondió el servidor', async () => {
    vi.mocked(integracionUber.cambiar).mockResolvedValue({ ...config, ordersEnabled: false });
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' }));
    await userEvent.click(within(await dialogo(/Dejar de recibir pedidos/)).getByRole('button', { name: 'Dejar de recibir' }));
    expect(integracionUber.cambiar).toHaveBeenCalledWith(1, { ordersEnabled: false });
    expect(await within(hoja).findByRole('checkbox', { name: 'Recibir pedidos en el POS' })).not.toBeChecked();
  });

  it('si Uber no confirma, el interruptor vuelve y se dice', async () => {
    vi.mocked(integracionUber.cambiar).mockRejectedValue(new ApiError(503, 'PLATFORM_UNAVAILABLE', 'x', 'r'));
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('checkbox', { name: 'Avisos de entrega' }));
    expect(integracionUber.cambiar).toHaveBeenCalledWith(1, { deliveryNotices: false });
    expect(await within(hoja).findByText(/Uber Eats no respondió/)).toBeInTheDocument();
    expect(within(hoja).getByRole('checkbox', { name: 'Avisos de entrega' })).toBeChecked();
  });

  // Uber respondió 200 al cambio y siguió con el valor de antes (medido en el sandbox, issue #467).
  it('si Uber guarda otra cosa que la pedida, el interruptor muestra lo de Uber y se dice en una línea', async () => {
    vi.mocked(integracionUber.cambiar).mockResolvedValue({ ...config, deliveryNotices: false });
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('checkbox', { name: 'Avisos de entrega' }));
    expect(await within(hoja).findByRole('checkbox', { name: 'Avisos de entrega' })).not.toBeChecked();
    // Pidió apagar y quedó apagado: coincide, sin aviso.
    expect(within(hoja).queryByText(/no lo aplicó/)).not.toBeInTheDocument();

    vi.mocked(integracionUber.cambiar).mockResolvedValue({ ...config, deliveryNotices: false });
    await userEvent.click(within(hoja).getByRole('checkbox', { name: 'Avisos de entrega' }));
    expect(integracionUber.cambiar).toHaveBeenLastCalledWith(1, { deliveryNotices: true });
    expect(await within(hoja).findByText('Uber Eats no lo aplicó: «Avisos de entrega» sigue apagado.')).toBeInTheDocument();
    expect(within(hoja).getByRole('checkbox', { name: 'Avisos de entrega' })).not.toBeChecked();
  });

  it('si Uber no apaga los pedidos, dice que sigue encendido', async () => {
    vi.mocked(integracionUber.cambiar).mockResolvedValue(config);
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' }));
    await userEvent.click(within(await dialogo(/Dejar de recibir pedidos/)).getByRole('button', { name: 'Dejar de recibir' }));
    expect(await within(hoja).findByText('Uber Eats no lo aplicó: «Recibir pedidos en el POS» sigue encendido.')).toBeInTheDocument();
    expect(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' })).toBeChecked();
  });

  it('sin el permiso de credenciales se ve pero no se cambia, y dice por qué', async () => {
    comoAdmin(['platforms.configure']);
    const hoja = await abrir();
    expect(within(hoja).getByRole('checkbox', { name: 'Recibir pedidos en el POS' })).toBeDisabled();
    expect(within(hoja).getByText(/Solo quien administra las conexiones/)).toBeInTheDocument();
    expect(within(hoja).queryByRole('button', { name: /Desconectar de Uber Eats/ })).not.toBeInTheDocument();
  });

  it('avisa si la tienda acepta primero en la tableta de Uber', async () => {
    vi.mocked(integracionUber.configuracion).mockResolvedValue({ ...config, manualAcceptance: true });
    const hoja = await abrir();
    expect(within(hoja).getByText(/aceptar primero en la tableta de Uber/)).toBeInTheDocument();
  });

  // #471: Uber no devuelve quién recibe los pedidos, y la hoja decía siempre «otro sistema». Con la
  // respuesta real del servidor (sin ese dato) se ve el aviso que sí aplica.
  it('nunca dice que otro sistema recibe los pedidos', async () => {
    vi.mocked(integracionUber.configuracion).mockResolvedValue({ ...config, manualAcceptance: true });
    const hoja = await abrir();
    expect(within(hoja).queryByText(/otro sistema/)).not.toBeInTheDocument();
    expect(within(hoja).getByText(/aceptar primero en la tableta de Uber/)).toBeInTheDocument();
  });

  // Sin permiso no se puede tocar nada, y un interruptor deshabilitado no dice por qué.
  it('sin permiso, el aviso de permisos gana a los demás', async () => {
    comoAdmin(['platforms.configure']);
    vi.mocked(integracionUber.configuracion).mockResolvedValue({ ...config, manualAcceptance: true });
    const hoja = await abrir();
    expect(within(hoja).getByText(/Solo quien administra las conexiones/)).toBeInTheDocument();
    expect(within(hoja).queryByText(/aceptar primero en la tableta de Uber/)).not.toBeInTheDocument();
  });

  it('desconectar exige escribir el nombre, sin importar mayúsculas, y se vacía al cancelar', async () => {
    vi.mocked(integracionUber.desconectar).mockResolvedValue(undefined);
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('button', { name: /Desconectar de Uber Eats/ }));
    let conf = await dialogo(/Desconectar Bobah Centro/);
    const boton = () => within(conf).getByRole('button', { name: 'Desconectar' });
    expect(boton()).toBeDisabled();
    await userEvent.type(within(conf).getByRole('textbox'), 'bobah  centro');
    expect(boton()).toBeEnabled();
    await userEvent.click(within(conf).getByRole('button', { name: 'Mejor no' }));
    await userEvent.click(within(hoja).getByRole('button', { name: /Desconectar de Uber Eats/ }));
    conf = await dialogo(/Desconectar Bobah Centro/);
    expect(within(conf).getByRole('textbox')).toHaveValue('');
    await userEvent.type(within(conf).getByRole('textbox'), 'Bobah Centro');
    await userEvent.click(boton());
    expect(integracionUber.desconectar).toHaveBeenCalledWith(1, 'Bobah Centro');
  });

  // Con el teclado abierto, «Desconectar» puede quedar detrás: Enter confirma (revisión de tableta).
  it('Enter en el nombre confirma la desconexión', async () => {
    vi.mocked(integracionUber.desconectar).mockResolvedValue(undefined);
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('button', { name: /Desconectar de Uber Eats/ }));
    const conf = await dialogo(/Desconectar Bobah Centro/);
    await userEvent.type(within(conf).getByRole('textbox'), 'Bobah Centro{Enter}');
    expect(integracionUber.desconectar).toHaveBeenCalledWith(1, 'Bobah Centro');
  });

  it('con pedidos por aceptar, dice cuántos y no desconecta', async () => {
    vi.mocked(integracionUber.desconectar).mockRejectedValue(new ApiError(409, 'PLATFORM_STORE_HAS_PENDING_ORDERS', 'x', 'r', { count: 2 } as never));
    const hoja = await abrir();
    await userEvent.click(within(hoja).getByRole('button', { name: /Desconectar de Uber Eats/ }));
    const conf = await dialogo(/Desconectar Bobah Centro/);
    await userEvent.type(within(conf).getByRole('textbox'), 'Bobah Centro');
    await userEvent.click(within(conf).getByRole('button', { name: 'Desconectar' }));
    expect(await screen.findByText(/Hay 2 pedidos por aceptar/)).toBeInTheDocument();
  });
});
