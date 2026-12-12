import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { Provider } from '../../components/ui/provider';
import { ConexionPage } from './ConexionPage';
import * as api from '../../api/plataformas';
import * as hookMenu from '../../hooks/useMenu';
import { ApiError } from '../../api/client';
import { useSessionStore } from '../../stores/session';

vi.mock('../../api/plataformas', async () => {
  const real = await vi.importActual<typeof api>('../../api/plataformas');
  return { ...real, listarConexiones: vi.fn(), crearConexion: vi.fn(), parejasDeLaConexion: vi.fn(), borrarConexion: vi.fn(), diferencias: vi.fn(), tiendasDisponibles: vi.fn(), createAuthorizationLink: vi.fn(), getAuthorizationState: vi.fn(), estadoDeLlave: vi.fn(), guardarLlave: vi.fn(), retirarLlaveAnterior: vi.fn(), getCredentialsState: vi.fn(), saveCredentials: vi.fn() };
});
vi.mock('../../hooks/useMenu');

// La plataforma la elige la pestaña (`?p=`). Por omisión, Uber Eats (el 6 de esta empresa).
const montar = (url = '/plataformas/conexion?p=6') =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[url]}>
        <Provider>
          <ConexionPage />
        </Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );

// El alta va plegada detrás de la única entrada «Agregar tienda» (spec 119).
const abrirAlta = async () => userEvent.click(await screen.findByRole('button', { name: 'Agregar tienda' }));

beforeEach(() => {
  vi.mocked(api.listarConexiones).mockResolvedValue([]);
  vi.mocked(api.diferencias).mockRejectedValue(new Error('sin lectura'));
  vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: false, rotating: false });
  vi.mocked(api.guardarLlave).mockResolvedValue(undefined);
  // Uber se puede conectar en este despliegue; Didi no (no hay con qué hablarle).
  vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
    id === 6
      ? { available: true, environment: 'production', configured: false, needsRecapture: false }
      : { available: false, configured: false, needsRecapture: false },
  );
  vi.mocked(api.saveCredentials).mockResolvedValue(undefined);
  useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['platforms.configure', 'platforms.credentials'] } as never });
  vi.mocked(api.tiendasDisponibles).mockResolvedValue([
    { externalStoreId: '3806dacf-965d-4b09-91b6-6d40ad5e15db', name: 'El Gato Bobah', city: 'Monterrey', posConnected: true, alreadyAdded: false },
    { externalStoreId: '9f1c2b7e-0000-4000-8000-aaaaaaaaaaaa', name: 'El Gato Bobah Sur', city: 'Monterrey', posConnected: false, alreadyAdded: true },
  ]);
  // Los ids de ESTA empresa. En el respaldo real, Uber Eats es el 6 para el negocio y el 2 para la
  // empresa de pruebas: el id NO es universal.
  vi.mocked(hookMenu.useMenu).mockReturnValue({
    data: {
      platforms: [
        { id: 5, name: 'Didi', markupPct: '35' },
        { id: 6, name: 'Uber Eats', markupPct: '35' },
        { id: 7, name: 'Rappi', markupPct: '35' },
        { id: 8, name: 'Propio', markupPct: '0' },
      ],
    },
  } as never);
});

describe('ConexionPage', () => {
  // EL ID DE PLATAFORMA ES POR EMPRESA. Una lista fija en el front manda el id de otra empresa: la
  // FK compuesta lo rechaza —falla seguro— pero el formulario deja de servir sin decir por qué.
  it('ofrece las plataformas de la empresa, y el alta pide las tiendas con el id de la pestaña', async () => {
    montar();
    const pestanas = await screen.findByRole('group', { name: 'Plataforma' });
    expect(within(pestanas).getByRole('button', { name: /Uber Eats/ })).toHaveAttribute('aria-pressed', 'true');
    // «Propio» es reparto del propio negocio: no tiene menú publicado que leer.
    expect(within(pestanas).queryByRole('button', { name: /Propio/ })).not.toBeInTheDocument();
    // El alta ya no pregunta la plataforma: es la de la pestaña.
    expect(screen.queryByRole('button', { name: /De qué plataforma/ })).not.toBeInTheDocument();
    await abrirAlta();
    await vi.waitFor(() => expect(api.tiendasDisponibles).toHaveBeenCalledWith(6));
  });

  it('sin tiendas dadas de alta lo dice, en vez de una pantalla vacía', async () => {
    montar();
    expect(await screen.findByText('Todavía no hay ninguna tienda de Uber Eats.')).toBeInTheDocument();
  });

  // Quitar se lleva las lecturas Y el emparejamiento: hasta una sesión completa de trabajo manual. La
  // cuenta va en el diálogo, antes de confirmar. Una tienda de Uber se quita ya desconectada (spec 116).
  it('al quitar dice cuántos platillos emparejados se pierden, y quita la tienda al confirmar', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      {
        id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc',
        label: 'Sucursal Centro', active: false, credentialsConfigured: true, lastRead: null,
      },
    ]);
    vi.mocked(api.parejasDeLaConexion).mockResolvedValue(41);
    montar();
    await screen.findByText(/Sucursal Centro/);
    vi.mocked(api.borrarConexion).mockResolvedValue(undefined);
    await userEvent.click(screen.getByRole('button', { name: 'Quitar Sucursal Centro' }));
    expect(await screen.findByText(/Se pierden 41 platillos/)).toBeInTheDocument();
    vi.mocked(api.listarConexiones).mockResolvedValue([]);
    const hoja = await screen.findByRole('dialog');
    await userEvent.click(within(hoja).getByRole('button', { name: 'Quitar' }));
    expect(api.borrarConexion).toHaveBeenCalledWith(1);
    expect(await screen.findByText('Todavía no hay ninguna tienda de Uber Eats.')).toBeInTheDocument();
  });

  // La acción que borra va apartada y con su confirmación: nunca un toque directo.
  // Sin acceso posible a la app, «Conectar otra tienda» llevaba a «Primero conecta… arriba», donde no
  // hay nada: un callejón sin salida.
  it('una plataforma que este sistema no sabe conectar no ofrece alta y dice a quién pedírselo', async () => {
    montar('/plataformas/conexion?p=5');
    expect(await screen.findByText('DiDi Food todavía no se puede conectar desde aquí. Pídeselo a quien te instaló el sistema.')).toBeInTheDocument();
    expect(screen.queryByText(/Conectar una tienda/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Agregar tienda' })).not.toBeInTheDocument();
    expect(screen.queryByText(/Primero conecta/)).not.toBeInTheDocument();
    // Ni un panel de acceso vacío.
    expect(screen.queryByText(/Acceso a/)).not.toBeInTheDocument();
  });

  it('Rappi se lleva a mano y manda a Menú y precios', async () => {
    montar('/plataformas/conexion?p=7');
    expect(await screen.findByText('Rappi se lleva a mano')).toBeInTheDocument();
    expect(screen.queryByText(/Conectar una tienda/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Acceso a/)).not.toBeInTheDocument();
    // Un renglón, no un panel de tiendas vacío debajo (revisión de tableta).
    expect(screen.queryByText(/Todavía no hay ninguna tienda de Rappi/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Menú y precios/ }));
    expect(api.tiendasDisponibles).not.toHaveBeenCalled();
  });

  // Si no se pudo contar, decir «no hay nada que perder» es afirmar algo que no se sabe.
  it('si no se pudo contar las parejas lo dice y ofrece reintentar, sin ofrecer quitar', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro', active: false, credentialsConfigured: true, lastRead: null },
    ]);
    vi.mocked(api.parejasDeLaConexion).mockRejectedValueOnce(new Error('red')).mockResolvedValueOnce(7);
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Quitar Sucursal Centro' }));
    const hoja = await screen.findByRole('dialog');
    expect(await within(hoja).findByText(/No se pudo comprobar cuántos platillos emparejados se pierden/)).toBeInTheDocument();
    expect(within(hoja).queryByText(/No hay platillos emparejados/)).not.toBeInTheDocument();
    expect(within(hoja).queryByRole('button', { name: 'Quitar' })).not.toBeInTheDocument();
    await userEvent.click(within(hoja).getByRole('button', { name: 'Reintentar' }));
    expect(await within(hoja).findByText(/Se pierden 7 platillos/)).toBeInTheDocument();
    expect(api.borrarConexion).not.toHaveBeenCalled();
  });

  // Un borrado que falló no se ve como hecho: la hoja sigue abierta y lo dice.
  it('si no se pudo quitar, la hoja sigue abierta con el error', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro', active: false, credentialsConfigured: true, lastRead: null },
    ]);
    vi.mocked(api.parejasDeLaConexion).mockResolvedValue(3);
    vi.mocked(api.borrarConexion).mockRejectedValue(new Error('500'));
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Quitar Sucursal Centro' }));
    const hoja = await screen.findByRole('dialog');
    await userEvent.click(await within(hoja).findByRole('button', { name: 'Quitar' }));
    expect(await within(hoja).findByText(/No se pudo quitar la tienda/)).toBeInTheDocument();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('quitar una tienda pide confirmación antes de borrar', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro', active: false, credentialsConfigured: true, lastRead: null },
    ]);
    vi.mocked(api.parejasDeLaConexion).mockResolvedValue(0);
    montar();
    await userEvent.click(await screen.findByRole('button', { name: 'Quitar Sucursal Centro' }));
    expect(await screen.findByText('No hay platillos emparejados que perder.')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Mejor no' }));
    expect(api.borrarConexion).not.toHaveBeenCalled();
  });

  // EL UUID NO SE TECLEA. Es el único dato del alta que una persona no puede producir ni deducir, y
  // pedirlo escrito es lo que deja fuera a quien nunca ha usado el sistema. Si esta prueba se cae,
  // el alta volvió a ser un campo de texto.
  it('ofrece las tiendas por nombre y ciudad, no un campo para escribir el id', async () => {
    montar();
    await abrirAlta();
    await userEvent.click(await screen.findByRole('button', { name: /Elige tu tienda/ }));
    expect(await screen.findByText('El Gato Bobah — Monterrey')).toBeInTheDocument();
    expect(api.tiendasDisponibles).toHaveBeenCalledWith(6);
  });

  // Marcada y NO escondida: quien la busca y no la encuentra cree que se equivocó de tienda.
  it('una tienda ya conectada se marca y no deja volver a conectarla', async () => {
    montar();
    await abrirAlta();
    await userEvent.click(await screen.findByRole('button', { name: /Elige tu tienda/ }));
    await userEvent.click(await screen.findByText('El Gato Bobah Sur — Monterrey'));
    expect(await screen.findByText(/ya está conectada/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Conectar$/ })).toBeDisabled();
  });

  // Cambiar de pestaña con el alta abierta puede hacer que la respuesta de la PRIMERA plataforma
  // llegue al final. Sin descartarla, la pantalla queda mostrando las tiendas de otra app —con sus
  // nombres reales, así que se ve bien— y el alta conecta la tienda a la plataforma equivocada.
  it('descarta las tiendas de una plataforma que ya no está elegida', async () => {
    // Una segunda plataforma que este despliegue sí sabe conectar.
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      ({ available: id === 6 || id === 7, environment: 'production', configured: false, needsRecapture: false }));
    let responderUber: (t: api.TiendaDePlataforma[]) => void = () => {};
    vi.mocked(api.tiendasDisponibles).mockImplementation((id) =>
      id === 6
        ? new Promise((res) => {
            responderUber = res;
          })
        : Promise.resolve([
            { externalStoreId: 'rappi-1', name: 'Bobah en Rappi', city: 'Monterrey', posConnected: false, alreadyAdded: false },
          ]),
    );
    montar();
    await abrirAlta();
    await vi.waitFor(() => expect(api.tiendasDisponibles).toHaveBeenCalledWith(6));
    // DiDi no tiene lista (su tienda se autoriza con enlace): la otra app con lista es Rappi.
    await userEvent.click(screen.getByRole('button', { name: /Rappi/ }));
    await abrirAlta();
    await screen.findByRole('button', { name: /Elige tu tienda/ });
    responderUber([
      { externalStoreId: 'uber-1', name: 'Bobah en Uber', city: 'Monterrey', posConnected: false, alreadyAdded: false },
    ]);
    await userEvent.click(screen.getByRole('button', { name: /Elige tu tienda/ }));
    expect(await screen.findByText('Bobah en Rappi — Monterrey')).toBeInTheDocument();
    expect(screen.queryByText('Bobah en Uber — Monterrey')).not.toBeInTheDocument();
  });

  // La lista puede no cargar —credenciales sin configurar, la plataforma caída— y el alta no puede
  // quedar bloqueada por eso: escribir el id a mano sigue siendo la salida.
  it('si no se pueden traer las tiendas, deja escribir el id a mano', async () => {
    vi.mocked(api.tiendasDisponibles).mockRejectedValue(new Error('sin credenciales'));
    montar();
    await abrirAlta();
    expect(await screen.findByText(/No se pudo traer la lista/)).toBeInTheDocument();
  });

  // DOS `Page` ANIDADOS SON 48 px DE RELLENO QUE NO SEPARA NADA: la tableta perdía el 8% de su alto
  // en márgenes y el ancho se recortaba dos veces. `maxW` es la firma del `Page`.
  it('las piezas de la conexión no traen un segundo contenedor de página', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      {
        id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc',
        label: 'Sucursal Centro', active: true, credentialsConfigured: true, lastRead: null,
      },
    ]);
    const { container } = montar();
    await screen.findByText(/Sucursal Centro/);
    const contenedores = [...container.querySelectorAll('div')].filter(
      (d) => getComputedStyle(d).maxWidth === '1150px',
    );
    expect(contenedores).toHaveLength(1);
  });

  // Conectar una tienda se hace UNA VEZ por sucursal; revisar diferencias, todos los días. El
  // formulario desplegado le cobraba ~250 px de una tableta de 600 a la tarea que sí se usa.
  it('con una tienda ya conectada el alta se guarda detrás de un botón', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      {
        id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc',
        label: 'Sucursal Centro', active: true, credentialsConfigured: true, lastRead: null,
      },
    ]);
    montar();
    await screen.findByText(/Sucursal Centro/);
    expect(screen.queryByText(/Conectar una tienda/)).not.toBeInTheDocument();
    await abrirAlta();
    expect(await screen.findByText('Conectar una tienda de Uber Eats')).toBeInTheDocument();
  });

  // T037: la segunda tienda aparece sin recargar en la lista y en el conteo de la pestaña, que es
  // de donde salen también los chips de las otras secciones.
  it('tras dar de alta la segunda tienda se refrescan la lista y el conteo de la pestaña', async () => {
    const centro = { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro', active: true, credentialsConfigured: true, lastRead: null };
    vi.mocked(api.listarConexiones).mockResolvedValue([centro]);
    vi.mocked(api.crearConexion).mockImplementation(async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([centro, { ...centro, id: 2, externalStoreId: '3806dacf-965d-4b09-91b6-6d40ad5e15db', label: 'Sucursal Sur' }]);
      return { id: 2 };
    });
    montar();
    await screen.findByText('Sucursal Centro');
    expect(screen.queryByTestId('segmented-count-6')).not.toBeInTheDocument();
    await abrirAlta();
    await userEvent.click(await screen.findByRole('button', { name: /Elige tu tienda/ }));
    await userEvent.click(await screen.findByText('El Gato Bobah — Monterrey'));
    await userEvent.type(screen.getByPlaceholderText('Sucursal Centro'), 'Sucursal Sur');
    await userEvent.click(screen.getByRole('button', { name: /Conectar$/ }));
    expect(api.crearConexion).toHaveBeenCalledWith({ platformId: 6, externalStoreId: '3806dacf-965d-4b09-91b6-6d40ad5e15db', label: 'Sucursal Sur' });
    expect(await screen.findByText('Sucursal Sur')).toBeInTheDocument();
    expect(await screen.findByTestId('segmented-count-6')).toHaveTextContent('2');
    // El alta se cierra al terminar.
    expect(screen.getByRole('button', { name: 'Agregar tienda' })).toBeInTheDocument();
    expect(screen.queryByText('Conectar una tienda de Uber Eats')).not.toBeInTheDocument();
  });

  // La sucursal de cada tienda y si recibe pedidos, en el renglón.
  it('cada tienda dice su sucursal y si recibe pedidos', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc', label: 'Sucursal Centro', branchName: 'Matriz', active: true, credentialsConfigured: true, lastRead: null },
      { id: 2, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'def', label: 'Sucursal Sur', branchName: 'Sur', active: true, credentialsConfigured: false, lastRead: null },
      { id: 3, platformId: 5, platformName: 'Didi', externalStoreId: 'ghi', label: 'DiDi Centro', active: true, credentialsConfigured: true, lastRead: null },
    ]);
    montar();
    const centro = (await screen.findByText('Matriz')).closest('[data-testid="tienda"]') as HTMLElement;
    expect(within(centro).getByText('Conectada')).toBeInTheDocument();
    const sur = screen.getByText('Sur').closest('[data-testid="tienda"]') as HTMLElement;
    // El mismo estado, con las mismas palabras, que la tarjeta de Resumen.
    expect(within(sur).getByText('Sin conexión')).toBeInTheDocument();
    // Solo la plataforma de la pestaña.
    expect(screen.queryByText('DiDi Centro')).not.toBeInTheDocument();
  });

  // LA LLAVE DE FIRMA (spec 021). Sin ella ningún pedido de la app entra, y ninguna otra pantalla
  // lo dice: la tienda aparece «Conectada» porque para leer el menú sí lo está.
  describe('la llave para recibir pedidos', () => {
    const uber = {
      id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc',
      label: 'Sucursal Centro', active: true, credentialsConfigured: true, lastRead: null,
    };
    const LLAVE = 'whsec_una-llave-de-verdad-larga';

    it('dice que falta, y se captura pegándola', async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([uber]);
      montar();
      expect(await screen.findByText('Llave de pedidos')).toBeInTheDocument();
      expect(screen.getByText('· Falta')).toBeInTheDocument();
      // Se pide por el id de la plataforma DE ESTA EMPRESA, no por el de la tienda.
      expect(api.estadoDeLlave).toHaveBeenCalledWith(6);

      await userEvent.click(screen.getByRole('button', { name: /Poner la llave/ }));
      await userEvent.type(screen.getByLabelText(/Llave de firma de Uber Eats/), LLAVE);
      vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: false });
      await userEvent.click(screen.getByRole('button', { name: /^Guardar la llave/ }));

      expect(api.guardarLlave).toHaveBeenCalledWith(6, LLAVE);
      expect(await screen.findByText('· Guardada')).toBeInTheDocument();
    });

    // UNA VEZ GUARDADA NO SE VUELVE A VER. Ni en el campo ni en texto: lo que se puede releer desde
    // la pantalla se filtra por una foto de la tableta, y con esa llave se meten pedidos a la cocina.
    it('una vez guardada, la llave no queda en ningún lado de la pantalla', async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([uber]);
      montar();
      await userEvent.click(await screen.findByRole('button', { name: /Poner la llave/ }));
      const campo = screen.getByLabelText(/Llave de firma de Uber Eats/);
      // Mientras se pega tampoco se lee por encima del hombro.
      expect(campo).toHaveAttribute('type', 'password');
      await userEvent.type(campo, LLAVE);
      vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: false });
      await userEvent.click(screen.getByRole('button', { name: /^Guardar la llave/ }));
      await screen.findByText('· Guardada');

      expect(screen.queryByDisplayValue(LLAVE)).not.toBeInTheDocument();
      expect(document.body.innerHTML).not.toContain(LLAVE);

      // Y al volver a abrir para cambiarla, el campo nace vacío: no trae la anterior.
      await userEvent.click(screen.getByRole('button', { name: /Cambiar la llave/ }));
      expect(screen.getByLabelText(/Llave de firma de Uber Eats/)).toHaveValue('');
    });

    // #466: «la llave actual sigue sirviendo» pasó detrás del (i); el campo se escribe igual.
    it('al cambiar una llave ya puesta, que la actual sigue sirviendo está en el (i)', async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([uber]);
      vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: false });
      montar();
      await userEvent.click(await screen.findByRole('button', { name: /Cambiar la llave/ }));
      expect(screen.queryByText(/sigue sirviendo/)).not.toBeInTheDocument();
      await userEvent.type(screen.getByLabelText(/Llave de firma de Uber Eats/), 'abc');
      expect(screen.getByLabelText(/Llave de firma de Uber Eats/)).toHaveValue('abc');
      await userEvent.click(screen.getByRole('button', { name: 'Qué pasa con la llave actual' }));
      expect(screen.getByText(/La llave actual sigue sirviendo/)).toBeInTheDocument();
    });

    it('si el servidor la rechaza lo dice, y no la da por guardada', async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([uber]);
      vi.mocked(api.guardarLlave).mockRejectedValue(new Error('400'));
      montar();
      await userEvent.click(await screen.findByRole('button', { name: /Poner la llave/ }));
      await userEvent.type(screen.getByLabelText(/Llave de firma de Uber Eats/), 'corta');
      await userEvent.click(screen.getByRole('button', { name: /^Guardar la llave/ }));
      expect(await screen.findByText(/No se pudo guardar/)).toBeInTheDocument();
      expect(screen.getByText('· Falta')).toBeInTheDocument();
    });

    // Cambiar la llave deja la anterior sirviendo; si nadie la retira sirve para siempre. La
    // pantalla lo dice y da con qué retirarla.
    it('a media rotación ofrece retirar la anterior', async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([uber]);
      vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: true, rotatedAt: '2026-09-20T12:00:00Z' });
      vi.mocked(api.retirarLlaveAnterior).mockResolvedValue(undefined);
      montar();
      await userEvent.click(await screen.findByRole('button', { name: /Retirar la anterior/ }));
      expect(api.retirarLlaveAnterior).toHaveBeenCalledWith(6);
    });

    // Dos sucursales de la misma app comparten llave: se pide UNA vez, no una por tienda.
    it('dos tiendas de la misma app piden una sola llave', async () => {
      vi.mocked(api.listarConexiones).mockResolvedValue([uber, { ...uber, id: 2, label: 'Sucursal Sur', externalStoreId: 'def' }]);
      montar();
      expect(await screen.findAllByText('Llave de pedidos')).toHaveLength(1);
    });
  });
});

// EL ACCESO A LA APP SE CAPTURA AQUÍ, Y ANTES QUE CUALQUIER TIENDA: sin él no se puede ni pedir la
// lista de tiendas. Lo que se prueba es lo que ve quien entra por primera vez y lo que pasa cuando
// la plataforma dice que no.
describe('Acceso a la app de la plataforma', () => {
  const capture = async (id = 'client-id-de-la-app', secreto = 'el-secreto-de-la-app-01') => {
    await userEvent.click(await screen.findByRole('button', { name: /Conectar con Uber Eats/ }));
    await userEvent.type(screen.getByLabelText(/Client ID de Uber Eats/), id);
    await userEvent.type(screen.getByLabelText(/Client Secret de Uber Eats/), secreto);
    await userEvent.click(screen.getByRole('button', { name: /Comprobar y guardar/ }));
  };

  it('sin credenciales lo dice antes que nada, y solo para las apps que este sistema sabe usar', async () => {
    const { unmount } = montar();
    expect(await screen.findByText(/^· Faltan$/)).toBeInTheDocument();
    unmount();
    // Didi no está disponible: pedirle credenciales que nadie va a usar solo confunde.
    montar('/plataformas/conexion?p=5');
    await screen.findByText('Tiendas');
    await vi.waitFor(() => expect(api.getCredentialsState).toHaveBeenCalledWith(5));
    expect(screen.queryByRole('button', { name: /Conectar con DiDi Food/ })).not.toBeInTheDocument();
  });

  // El cliente nunca ve «Prueba»/«Pruebas» (spec 107, R9): el tipo de app se nombra como el portal.
  it('la ayuda de Uber nombra el tipo de app como el portal, sin decir «Pruebas»', async () => {
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      id === 6
        ? { available: true, environment: 'sandbox', configured: false, needsRecapture: false }
        : { available: false, configured: false, needsRecapture: false },
    );
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /Dónde encontrar las credenciales de Uber Eats/ }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toMatch(/de tipo Testing/);
    expect(dialog.textContent).not.toMatch(/prueba/i);
  });

  it('guarda, y el secreto no vuelve a la pantalla', async () => {
    let guardado = false;
    vi.mocked(api.saveCredentials).mockImplementation(async () => { guardado = true; });
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      id !== 6
        ? { available: false, configured: false, needsRecapture: false }
        : guardado
          ? {
              available: true, environment: 'production', configured: true, needsRecapture: false,
              clientId: 'client-id-de-la-app', updatedBy: 'Admin', updatedAt: '2026-09-27T10:00:00Z',
            }
          : { available: true, environment: 'production', configured: false, needsRecapture: false },
    );
    montar();
    await capture();
    expect(api.saveCredentials).toHaveBeenCalledWith(6, { clientId: 'client-id-de-la-app', clientSecret: 'el-secreto-de-la-app-01' });
    expect(await screen.findByText(/Guardadas/)).toBeInTheDocument();
    expect(screen.queryByLabelText(/Client Secret de Uber Eats/)).not.toBeInTheDocument();
    expect(screen.queryByDisplayValue('el-secreto-de-la-app-01')).not.toBeInTheDocument();
  });

  it('el secreto se escribe en un campo que no se lee por encima del hombro', async () => {
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /Conectar con Uber Eats/ }));
    expect(screen.getByLabelText(/Client Secret de Uber Eats/)).toHaveAttribute('type', 'password');
  });

  // Cada rechazo pide corregir algo distinto; un «no se pudo» genérico manda a adivinar.
  it.each([
    ['PLATFORM_CREDENTIALS_REJECTED', 422, /no reconoce/],
    ['PLATFORM_CREDENTIALS_MISSING_SCOPES', 422, /permiso/],
    ['PLATFORM_UNAVAILABLE', 503, /no respondió/],
    // KMS caído al guardar: no es culpa de quien captura, y tiene que saber que puede reintentar.
    ['KEY_SERVICE_UNAVAILABLE', 503, /servicio de seguridad no respondió/],
    ['INTERNAL', 500, /No se pudo guardar/],
  ])('si la plataforma responde %s, lo dice en palabras de quien opera', async (code, status, frase) => {
    vi.mocked(api.saveCredentials).mockRejectedValue(new ApiError(status, code, 'x', 'req'));
    montar();
    await capture();
    expect(await screen.findByText(frase)).toBeInTheDocument();
    // Nada se guardó, y lo que se tecleó sigue ahí para corregirlo sin volver a copiar todo.
    expect(screen.getByLabelText(/Client ID de Uber Eats/)).toHaveValue('client-id-de-la-app');
  });

  it('con Uber sin responder deja claro que no se guardó nada', async () => {
    vi.mocked(api.saveCredentials).mockRejectedValue(new ApiError(503, 'PLATFORM_UNAVAILABLE', 'x', 'req'));
    montar();
    await capture();
    expect(await screen.findByText(/No se guardó nada/)).toBeInTheDocument();
  });

  // Al restaurar un respaldo de otro ambiente: hay credenciales, pero ilegibles aquí. No es «nunca
  // se capturaron» y no es un error: es «vuelve a capturarlas».
  it('distingue «vuelve a capturarlas» de «falta conectarla»', async () => {
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      id === 6
        ? { available: true, environment: 'production', configured: true, needsRecapture: true, clientId: 'client-id-de-la-app' }
        : { available: false, configured: false, needsRecapture: false },
    );
    montar();
    expect(await screen.findByText(/vuelve a capturarlas/)).toBeInTheDocument();
    // El botón dice lo que el estado pide, no «cambiar».
    expect(screen.getByRole('button', { name: /Volver a capturar/ })).toBeInTheDocument();
    expect(screen.queryByText(/^· Faltan$/)).not.toBeInTheDocument();
  });

  // El servidor solo deja escribir al administrador; el botón no se ofrece a quien lo verá fallar.
  it('un gerente ve el estado pero no puede cambiar el acceso', async () => {
    useSessionStore.setState({ user: { id: 2, name: 'Gerente', role: 'gerente', permissions: ['platforms.configure'] } as never });
    montar();
    expect(await screen.findByText(/^· Faltan$/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Conectar con Uber Eats/ })).not.toBeInTheDocument();
    // Sin botón, tiene que decir a quién pedírselo: si no, parece un error del sistema. Una vez, no
    // una por renglón (#466).
    expect(screen.getAllByText(/Pídele a quien tenga el acceso a las apps/)).toHaveLength(1);
  });

  // Roles por empresa (spec 068): lo decide el permiso, no el nombre del rol.
  it('un admin cuyo rol perdió platforms.credentials no puede cambiar el acceso', async () => {
    useSessionStore.setState({ user: { id: 1, name: 'Admin', role: 'admin', permissions: ['platforms.configure'] } as never });
    montar();
    expect(await screen.findByText(/^· Faltan$/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Conectar con Uber Eats/ })).not.toBeInTheDocument();
  });

  it('un rol propio con platforms.credentials sí puede conectar', async () => {
    useSessionStore.setState({ user: { id: 3, name: 'Encargada', role: '', permissions: ['platforms.configure', 'platforms.credentials'] } as never });
    montar();
    expect(await screen.findByRole('button', { name: /Conectar con Uber Eats/ })).toBeInTheDocument();
  });

  // Sin credenciales no hay lista de tiendas. Decir «no se pudo traer la lista, escribe el id» manda
  // a buscar un UUID que nadie sabe de dónde sacar; lo que falta es conectar la app.
  it('al dar de alta una tienda sin acceso a la app, manda a conectarla primero', async () => {
    vi.mocked(api.tiendasDisponibles).mockRejectedValue(new ApiError(412, 'PLATFORM_NOT_CONFIGURED', 'x', 'req'));
    montar();
    await abrirAlta();
    expect(await screen.findByText(/Primero conecta con Uber Eats/)).toBeInTheDocument();
    // Y no se ofrece terminar un alta que no puede terminar: el nombre y el botón esperan.
    expect(screen.queryByPlaceholderText('Sucursal Centro')).not.toBeInTheDocument();
  });

  // Al escribir, el placeholder desaparece; con un mensaje que dice «cada uno en su campo», el
  // nombre del campo tiene que seguir a la vista.
  it('cada campo conserva su nombre a la vista', async () => {
    montar();
    await userEvent.click(await screen.findByRole('button', { name: /Conectar con Uber Eats/ }));
    expect(screen.getByText('Client ID', { selector: 'p, label, span' })).toBeInTheDocument();
    expect(screen.getByText('Client Secret', { selector: 'p, label, span' })).toBeInTheDocument();
  });

  it('una vez conectada, dice con cuál app sin que haga falta saber qué es «…k9Qz»', async () => {
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      id === 6
        ? { available: true, environment: 'production', configured: true, needsRecapture: false, clientId: 'aB3dEfGhk9Qz' }
        : { available: false, configured: false, needsRecapture: false },
    );
    montar();
    expect(await screen.findByText(/Client ID termina en k9Qz/)).toBeInTheDocument();
  });

  // CON UNA TIENDA Y SIN CONEXIÓN, LO QUE FALTA VA ARRIBA. Debajo de una comparación que no puede
  // funcionar, el único botón que sirve quedaba al fondo de la pantalla.
  it('con una tienda y sin conexión, la conexión va antes que la tienda', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      {
        id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc',
        label: 'Sucursal Centro', active: true, credentialsConfigured: false, lastRead: null,
      },
    ]);
    montar();
    const conexion = await screen.findByText(/^· Faltan$/);
    const tiendas = screen.getByText('Tiendas');
    expect(conexion.compareDocumentPosition(tiendas) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // La llave de pedidos es su propio renglón del mismo panel, con su nombre.
    expect(await screen.findByText('Llave de pedidos')).toBeInTheDocument();
  });

  // La llave de pedidos también es solo del administrador (el servidor responde 403 al gerente).
  it('un gerente ve la llave de pedidos pero no puede ponerla ni retirar la anterior', async () => {
    useSessionStore.setState({ user: { id: 2, name: 'Gerente', role: 'gerente', permissions: ['platforms.configure'] } as never });
    vi.mocked(api.listarConexiones).mockResolvedValue([
      {
        id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'abc',
        label: 'Sucursal Centro', active: true, credentialsConfigured: true, lastRead: null,
      },
    ]);
    vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: true });
    montar();
    expect(await screen.findByText('Llave de pedidos')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Cambiar la llave|Poner la llave/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Retirar la anterior/ })).not.toBeInTheDocument();
  });
});

describe('DiDi (spec 105)', () => {
  const didiConnected = { available: true, environment: 'sandbox' as const, configured: true, needsRecapture: false, clientId: '5764607636157235207', keyFromCredentials: true };
  const didiStore = {
    id: 9, platformId: 5, platformName: 'Didi', externalStoreId: 'egb0123456789abcdef01234567',
    label: 'DiDi Centro', active: true, credentialsConfigured: true, lastRead: null,
  };
  beforeEach(() => {
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      id === 5
        ? { available: true, environment: 'sandbox', configured: false, needsRecapture: false, keyFromCredentials: true }
        : { available: false, configured: false, needsRecapture: false },
    );
    vi.mocked(api.createAuthorizationLink).mockResolvedValue('https://didi-food.com/es-MX/store/ui-sdk/authorization?appShopId=x');
    vi.mocked(api.getAuthorizationState).mockResolvedValue({ linked: false });
  });

  // La ayuda se escribió primero para Uber. Con el mismo componente, DiDi mostraría los pasos de
  // Uber: quien la abre buscaría permisos que DiDi no tiene.
  it('pide App ID y App Secret, y su ayuda no habla de Uber', async () => {
    montar('/plataformas/conexion?p=5');
    await userEvent.click(await screen.findByRole('button', { name: /Conectar con DiDi Food/ }));
    expect(screen.getByLabelText('App ID de DiDi Food')).toBeInTheDocument();
    expect(screen.getByLabelText('App Secret de DiDi Food')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Dónde encontrar las credenciales de DiDi Food/ }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toMatch(/developer\.didi-food\.com/);
    expect(dialog.textContent).toMatch(/elige tu app/);
    expect(dialog.textContent).not.toMatch(/prueba/i);
    expect(dialog.textContent?.toLowerCase()).not.toMatch(/uber|eats/);
  });

  it('da de alta la tienda sin pedir cuál: el sistema le pone su identificador', async () => {
    vi.mocked(api.crearConexion).mockResolvedValue({ id: 9 });
    montar('/plataformas/conexion?p=5');
    await abrirAlta();
    expect(await screen.findByText(/Conectar una tienda de/)).toBeInTheDocument();
    // La fila de la tienda ya dice «Falta autorizar en DiDi»: el formulario no lo repite (#466).
    expect(screen.queryByText(/autoriza la tienda en DiDi/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Elige tu tienda/ })).not.toBeInTheDocument();
    expect(api.tiendasDisponibles).not.toHaveBeenCalled();
    await userEvent.type(screen.getByPlaceholderText('Sucursal Centro'), 'DiDi Centro');
    await userEvent.click(screen.getByRole('button', { name: /Conectar$/ }));
    expect(api.crearConexion).toHaveBeenCalledWith({ platformId: 5, externalStoreId: '', label: 'DiDi Centro' });
  });

  it('sin autorizar ofrece solo autorizar y comprobar, y dice si DiDi aún no confirma', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(didiConnected);
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    montar('/plataformas/conexion?p=5');
    expect(await screen.findByText('Falta autorizar en DiDi')).toBeInTheDocument();
    const link = await screen.findByRole('link', { name: /Autorizar en DiDi/ });
    await vi.waitFor(() => expect(link).toHaveAttribute('href', 'https://didi-food.com/es-MX/store/ui-sdk/authorization?appShopId=x'));
    expect(link).toHaveAttribute('target', '_blank');
    // Sin token no hay menú que emparejar: el botón no compite por el dedo con los dos pasos.
    expect(screen.queryByRole('button', { name: /Emparejar/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Ya autoricé/ }));
    expect(await screen.findByText(/DiDi todavía no confirma la autorización/)).toBeInTheDocument();

    vi.mocked(api.getAuthorizationState).mockResolvedValue({ linked: true, expiresAt: '2099-01-07T18:00:00Z' });
    await userEvent.click(screen.getByRole('button', { name: /Ya autoricé/ }));
    expect(await screen.findByText(/Ligada · el acceso vence el 7 ene 2099/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Emparejar platillos/ })).toBeInTheDocument();
  });

  // El enlace cuenta contra un límite por hora: se pide una vez por tienda, no en cada consulta.
  it('pide el enlace una sola vez, y lo reintenta solo si falló', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(didiConnected);
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    montar('/plataformas/conexion?p=5');
    await screen.findByRole('link', { name: /Autorizar en DiDi/ });
    await vi.waitFor(() => expect(api.createAuthorizationLink).toHaveBeenCalledTimes(1));
    await userEvent.click(screen.getByRole('button', { name: /Ya autoricé/ }));
    await userEvent.click(await screen.findByRole('button', { name: /Ya autoricé/ }));
    await screen.findByText(/DiDi todavía no confirma/);
    expect(api.createAuthorizationLink).toHaveBeenCalledTimes(1);
  });

  it('si el enlace falla, «Ya autoricé» lo vuelve a pedir', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(didiConnected);
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    vi.mocked(api.createAuthorizationLink).mockRejectedValueOnce(new Error('429'));
    montar('/plataformas/conexion?p=5');
    expect(await screen.findByText(/No se pudo preparar el enlace de DiDi/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Ya autoricé/ }));
    await vi.waitFor(() => expect(api.createAuthorizationLink).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(screen.getByRole('link', { name: /Autorizar en DiDi/ })).toHaveAttribute('href', 'https://didi-food.com/es-MX/store/ui-sdk/authorization?appShopId=x'));
  });

  // Capturar las credenciales tiene que mostrar los pasos de la tienda sin recargar.
  it('al guardar las credenciales de DiDi, la tienda ofrece autorizarla sin recargar', async () => {
    let guardado = false;
    vi.mocked(api.saveCredentials).mockImplementation(async () => { guardado = true; });
    vi.mocked(api.listarConexiones).mockImplementation(async () => [{ ...didiStore, credentialsConfigured: guardado }]);
    montar('/plataformas/conexion?p=5');
    expect(await screen.findByText('Falta conectar con DiDi')).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: /Conectar con DiDi Food/ }));
    await userEvent.type(screen.getByLabelText('App ID de DiDi Food'), '5764607636157235207');
    await userEvent.type(screen.getByLabelText('App Secret de DiDi Food'), 'secreto-de-prueba-0123456789');
    await userEvent.click(screen.getByRole('button', { name: /Comprobar y guardar/ }));
    expect(await screen.findByText('Falta autorizar en DiDi')).toBeInTheDocument();
  });

  // Cambiar el secreto abre una rotación: la fila para retirar el anterior sale sin recargar.
  it('al cambiar el App Secret aparece el anterior para retirarlo, sin recargar', async () => {
    vi.mocked(api.getCredentialsState).mockImplementation(async (id: number) =>
      id === 5 ? didiConnected : { available: false, configured: false, needsRecapture: false });
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    let rotating = false;
    vi.mocked(api.saveCredentials).mockImplementation(async () => { rotating = true; });
    vi.mocked(api.estadoDeLlave).mockImplementation(async () => ({ configured: true, rotating: rotating }));
    montar('/plataformas/conexion?p=5');
    await userEvent.click(await screen.findByRole('button', { name: /Cambiar credenciales/ }));
    await userEvent.type(screen.getByLabelText('App ID de DiDi Food'), '5764607636157235207');
    await userEvent.type(screen.getByLabelText('App Secret de DiDi Food'), 'otro-secreto-de-prueba-0123');
    await userEvent.click(screen.getByRole('button', { name: /Comprobar y guardar/ }));
    expect(await screen.findByRole('button', { name: /Retirar el anterior/ })).toBeInTheDocument();
  });

  // Prueba con usuario nuevo: «Conectada» en verde junto a «Falta autorizar en DiDi» se contradecían.
  // En DiDi el estado de la tienda lo dice su autorización, una sola vez.
  it('una tienda sin autorizar no dice también «Conectada»', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(didiConnected);
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    montar('/plataformas/conexion?p=5');
    const fila = await screen.findByTestId('tienda');
    expect(await within(fila).findByText('Falta autorizar en DiDi')).toBeInTheDocument();
    expect(within(fila).queryByText('Conectada')).not.toBeInTheDocument();
  });

  it('un acceso vencido no se ve como ligado', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(didiConnected);
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    vi.mocked(api.getAuthorizationState).mockResolvedValue({ linked: true, expiresAt: '2020-01-01T00:00:00Z' });
    montar('/plataformas/conexion?p=5');
    expect(await screen.findByText(/El acceso venció · autoriza de nuevo/)).toBeInTheDocument();
    expect(screen.queryByText(/^Ligada/)).not.toBeInTheDocument();
  });

  // La llave de DiDi es el secreto de la app: pedirla aparte haría capturar dos veces lo mismo.
  it('no pide la llave de pedidos aparte; solo ofrece retirar la anterior a media rotación', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(didiConnected);
    vi.mocked(api.listarConexiones).mockResolvedValue([didiStore]);
    vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: false });
    const { unmount } = montar('/plataformas/conexion?p=5');
    await screen.findByText('DiDi Centro', { exact: false });
    await vi.waitFor(() => expect(api.estadoDeLlave).toHaveBeenCalledWith(5));
    await new Promise((r) => setTimeout(r, 0));
    expect(screen.queryByText(/Llave de pedidos|App Secret anterior/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Poner la llave|Cambiar la llave/ })).not.toBeInTheDocument();
    unmount();

    vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: true });
    montar('/plataformas/conexion?p=5');
    expect(await screen.findByRole('button', { name: /Retirar el anterior/ })).toBeInTheDocument();
    expect(screen.getByText('App Secret anterior')).toBeInTheDocument();
    // Su ayuda es la de la llave de webhooks de Uber: con DiDi no aplica.
    expect(screen.queryByRole('button', { name: /Dónde encontrar la llave/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Poner la llave|Cambiar la llave/ })).not.toBeInTheDocument();
  });
});

// #473: dos renglones sueltos («Uber Eats · Conectada» y «Pedidos de Uber Eats») no decían qué eran
// ni por qué eran dos. Ahora son dos datos del mismo panel, con su nombre y un estado de conjunto.
describe('el panel «Acceso a …» (spec 119)', () => {
  const lista = { available: true, environment: 'production' as const, configured: true, needsRecapture: false, clientId: 'xxxx4f2a' };

  it('agrupa las credenciales y la llave, y dice «Listo» solo con las dos', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(lista);
    vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: false });
    const { unmount } = montar();
    expect(await screen.findByText('Acceso a Uber Eats')).toBeInTheDocument();
    expect(screen.getByText('Credenciales de la app')).toBeInTheDocument();
    expect(await screen.findByText('Listo')).toBeInTheDocument();
    // Dos «Cambiar» a la vista; cada uno dice qué cambia a quien no ve la pantalla.
    expect(screen.getByRole('button', { name: 'Cambiar credenciales de la app' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Cambiar la llave de pedidos' })).toBeInTheDocument();
    unmount();

    vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: false, rotating: false });
    montar();
    expect(await screen.findByText('Falta')).toBeInTheDocument();
    expect(screen.queryByText('Listo')).not.toBeInTheDocument();
  });

  // Revisión de código: con las credenciales leídas y la llave en camino, la insignia decía «Falta» un
  // instante; si la llave no respondía, se quedaba en «Falta» sin renglón que lo explicara.
  it('no dice «Falta» mientras no sabe cómo está la llave', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(lista);
    vi.mocked(api.estadoDeLlave).mockReturnValue(new Promise(() => {}));
    montar();
    expect(await screen.findByText('Acceso a Uber Eats')).toBeInTheDocument();
    await screen.findByText('Credenciales de la app');
    expect(screen.queryByText('Falta')).not.toBeInTheDocument();
    expect(screen.queryByText('Listo')).not.toBeInTheDocument();
  });

  // El formulario se abre bajo el encabezado, no al final de la lista, donde quedaba fuera de pantalla.
  it('el alta se abre arriba de las tiendas', async () => {
    vi.mocked(api.listarConexiones).mockResolvedValue([
      { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'a', label: 'Centro', active: false, credentialsConfigured: true, lastRead: null },
    ]);
    montar();
    await abrirAlta();
    const alta = await screen.findByText('Conectar una tienda de Uber Eats');
    const tienda = screen.getByTestId('tienda');
    expect(alta.compareDocumentPosition(tienda) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  // #466: lo que explica la rotación va detrás del (i); a la vista, el nombre del control.
  it('la explicación de retirar la llave anterior está detrás del (i)', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(lista);
    vi.mocked(api.estadoDeLlave).mockResolvedValue({ configured: true, rotating: true });
    montar();
    expect(await screen.findByRole('button', { name: 'Retirar la anterior' })).toBeInTheDocument();
    expect(screen.queryByText(/sigue sirviendo/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Qué es la llave anterior' }));
    expect(screen.getByText(/sigue sirviendo/)).toBeInTheDocument();
  });

  // Sin la llave no entra ningún pedido: va desde antes de la primera tienda, y el panel no pasa de
  // «Listo» a «Falta» al agregarla (revisión de tableta).
  it('la llave se pide aunque todavía no haya tiendas', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(lista);
    montar();
    expect(await screen.findByText('Llave de pedidos')).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'Poner la llave de pedidos' })).toBeInTheDocument();
  });

  // «Quitar» en su propia columna: el dedo que repite «Emparejar platillos» de la fila de arriba no
  // cae en él.
  it('«Quitar» no ocupa el lugar de «Emparejar platillos»', async () => {
    vi.mocked(api.getCredentialsState).mockResolvedValue(lista);
    vi.mocked(api.listarConexiones).mockResolvedValue([
      { id: 1, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'a', label: 'Centro', active: true, credentialsConfigured: true, lastRead: null },
      { id: 2, platformId: 6, platformName: 'Uber Eats', externalStoreId: 'b', label: 'Plaza', active: false, credentialsConfigured: true, lastRead: null },
    ]);
    montar();
    const [centro, plaza] = await screen.findAllByTestId('tienda');
    const ultimoDe = (fila: HTMLElement) => [...fila.querySelectorAll('button')].at(-1)?.textContent;
    expect(ultimoDe(centro)).toMatch(/Emparejar platillos/);
    expect(ultimoDe(plaza)).toMatch(/Quitar/);
    // La columna existe también vacía, para que las dos filas alineen.
    expect(centro.querySelectorAll('[data-columna="quitar"]')).toHaveLength(1);
    expect(plaza.querySelectorAll('[data-columna="quitar"]')).toHaveLength(1);
  });
});
