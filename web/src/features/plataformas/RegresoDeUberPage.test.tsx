import { beforeEach, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { RegresoDeUberPage } from './RegresoDeUberPage';
import { integracionUber } from '../../api/integracionUber';
import { ApiError } from '../../api/client';
import { salir } from './conectarConUber';

vi.mock('../../api/integracionUber', () => ({
  integracionUber: { regresar: vi.fn(), activar: vi.fn(), empezar: vi.fn() },
}));

function Url() {
  const l = useLocation();
  return <output data-testid="url">{l.pathname}{l.search}</output>;
}

function Donde() {
  const l = useLocation();
  return <output data-testid="donde">{l.pathname}</output>;
}

const montar = (q = '?code=CODE&state=STATE&otra=cosa') =>
  render(
    <MemoryRouter initialEntries={[`/plataformas/uber/regreso${q}`]}>
      <Provider>
        <Routes>
          <Route path="/plataformas/uber/regreso" element={<><RegresoDeUberPage /><Url /></>} />
          <Route path="*" element={<Donde />} />
        </Routes>
      </Provider>
    </MemoryRouter>,
  );

const tiendas = {
  attempt: 'A1',
  stores: [
    { externalStoreId: 's-centro', name: 'Bobah Centro', address: 'Av. Juárez 120', alreadyConnected: true, branchName: 'Matriz' },
    { externalStoreId: 's-norte', name: 'Bobah Norte', address: 'Calle Roble 45', alreadyConnected: false, branchName: 'Matriz' },
  ],
};

beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(salir, 'a').mockImplementation(() => {});
  vi.mocked(integracionUber.regresar).mockResolvedValue(tiendas);
});

it('manda solo code, state y error, una sola vez, y lista las tiendas', async () => {
  montar();
  expect(await screen.findByText('Bobah Norte')).toBeInTheDocument();
  expect(integracionUber.regresar).toHaveBeenCalledTimes(1);
  expect(integracionUber.regresar).toHaveBeenCalledWith({ code: 'CODE', state: 'STATE', error: '' });
  expect(screen.getByText('Ya conectada')).toBeInTheDocument();
  expect(screen.getAllByRole('button', { name: /^Conectar/ })).toHaveLength(1);
});

it('conectar pide confirmar con la sucursal y al final ofrece emparejar el menú', async () => {
  vi.mocked(integracionUber.activar).mockResolvedValue({ connectionId: 42, label: 'Bobah Norte', reactivated: false });
  montar();
  await userEvent.click(await screen.findByRole('button', { name: 'Conectar Bobah Norte' }));
  const hoja = await screen.findByRole('dialog');
  expect(within(hoja).getByText('Se liga a la sucursal Matriz.')).toBeInTheDocument();
  await userEvent.click(within(hoja).getByRole('button', { name: 'Conectar' }));
  expect(integracionUber.activar).toHaveBeenCalledWith('A1', 's-norte');
  expect(await screen.findByText('Bobah Norte quedó conectada')).toBeInTheDocument();
  expect(screen.getByText('Falta emparejar su menú y encender «Recibir pedidos en el POS» en Conexión › Pedidos y avisos.')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: /Emparejar el menú/ }));
  expect(screen.getByTestId('donde')).toHaveTextContent('/plataformas/42/emparejar');
});

it.each([
  ['CONNECT_ATTEMPT_INVALID', /ya se usó o pasaron más de 10 minutos/],
  ['PLATFORM_AUTHORIZATION_DENIED', /No se dio permiso en Uber Eats/],
  ['PLATFORM_UNAVAILABLE', /Uber Eats no respondió/],
])('%s se dice en palabras de quien opera y ofrece volver a intentar', async (code, texto) => {
  vi.mocked(integracionUber.regresar).mockRejectedValue(new ApiError(400, code, 'x', 'r'));
  montar();
  expect(await screen.findByText(texto)).toBeInTheDocument();
  vi.mocked(integracionUber.empezar).mockResolvedValue({ authorizeUrl: 'https://login.example/x' });
  await userEvent.click(screen.getByRole('button', { name: 'Volver a intentar' }));
  expect(salir.a).toHaveBeenCalledWith('https://login.example/x');
});

it('sin state no llama al servidor', async () => {
  montar('?code=CODE');
  expect(await screen.findByText(/ya se usó o pasaron más de 10 minutos/)).toBeInTheDocument();
  expect(integracionUber.regresar).not.toHaveBeenCalled();
});

it('una tienda tomada por otro negocio lo dice al conectar', async () => {
  vi.mocked(integracionUber.activar).mockRejectedValue(new ApiError(409, 'PLATFORM_STORE_TAKEN', 'x', 'r'));
  montar();
  await userEvent.click(await screen.findByRole('button', { name: 'Conectar Bobah Norte' }));
  await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByText(/ya está conectada en otro negocio/)).toBeInTheDocument();
});

// Uber 403 user_not_allowed: la app está bien, la persona no administra esa tienda. El texto antiguo
// («no aceptó el acceso de la app») mandaba a revisar lo que no era.
it('sin rol de administrador dice qué hacer y vuelve a pedir el inicio de sesión de Uber', async () => {
  vi.mocked(integracionUber.activar).mockRejectedValue(new ApiError(422, 'PLATFORM_STORE_ROLE_REQUIRED', 'x', 'r'));
  vi.mocked(integracionUber.empezar).mockResolvedValue({ authorizeUrl: 'https://auth.uber.com/x' });
  montar();
  await userEvent.click(await screen.findByRole('button', { name: 'Conectar Bobah Norte' }));
  await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByText('Entra a Uber con un usuario administrador o gerente de esa tienda.')).toBeInTheDocument();
  expect(screen.queryByText(/no aceptó el acceso/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Conectar desde Uber Eats' }));
  expect(salir.a).toHaveBeenCalledWith('https://auth.uber.com/x');
});

// Uber puede regresar sin state cuando la persona niega el permiso: decir «ya se usó» sería mentir.
it('sin state pero con error de Uber dice que no se dio permiso', async () => {
  montar('?error=access_denied');
  expect(await screen.findByText(/No se dio permiso en Uber Eats/)).toBeInTheDocument();
  expect(integracionUber.regresar).not.toHaveBeenCalled();
});

// El code y el state no se quedan en la barra de direcciones ni en el historial.
it('quita code y state de la URL después de leerlos', async () => {
  montar();
  await screen.findByText('Bobah Norte');
  expect(screen.getByTestId('url')).toHaveTextContent(/^\/plataformas\/uber\/regreso$/);
});

// Un fallo al conectar una tienda no obliga a volver a iniciar sesión en Uber: la autorización sigue
// vigente y se puede elegir otra tienda (revisión de código).
it('un fallo al conectar deja la lista para elegir otra tienda, sin mandar a Uber', async () => {
  vi.mocked(integracionUber.activar).mockRejectedValueOnce(new ApiError(503, 'PLATFORM_UNAVAILABLE', 'x', 'r'));
  montar();
  await userEvent.click(await screen.findByRole('button', { name: 'Conectar Bobah Norte' }));
  await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByText(/Uber Eats no respondió/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Volver a intentar' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Conectar Bobah Norte' })).toBeInTheDocument();
});

it('una cuenta sin tiendas lo dice', async () => {
  vi.mocked(integracionUber.regresar).mockResolvedValue({ attempt: 'A', stores: [] });
  montar();
  expect(await screen.findByText(/no tiene tiendas/)).toBeInTheDocument();
});
