import { vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChakraProvider, defaultSystem } from '@chakra-ui/react';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';

const businessSettings = vi.hoisted(() => vi.fn());
const paymentMethods = vi.hoisted(() => vi.fn());
const allPaymentMethods = vi.hoisted(() => vi.fn());
const updatePaymentMethod = vi.hoisted(() => vi.fn());
const updateArqueoCiego = vi.hoisted(() => vi.fn());
vi.mock('../../api/backoffice', () => ({ backofficeApi: { updatePaymentMethod } }));
const updateCorteDeVista = vi.hoisted(() => vi.fn());
const updateTimezone = vi.hoisted(() => vi.fn());
const company = vi.hoisted(() => vi.fn());
const updateCompany = vi.hoisted(() => vi.fn());
vi.mock('../../api/pos', () => ({
  posApi: {
    businessSettings,
    paymentMethods,
    allPaymentMethods,
    updateCorteDeVista,
    updateTimezone,
    company,
    updateCompany,
    updateArqueoCiego,
    updateBusinessSettings: vi.fn(),
    updateBusinessInfo: vi.fn(),
    businessLogo: vi.fn(),
    uploadBusinessLogo: vi.fn(),
    deleteBusinessLogo: vi.fn(),
  },
}));
vi.mock('../../components/ui/toaster', () => ({ toaster: { create: vi.fn() } }));
// Los ajustes de caja tienen su propia prueba (AjustesDeCaja.test.tsx).
vi.mock('./AjustesDeCaja', () => ({ AjustesDeCaja: () => null }));

import { BusinessSettingsPage } from './BusinessSettingsPage';
import { toaster } from '../../components/ui/toaster';

const ajustes = {
  deliveryFee: '20', businessName: 'Gato', address: '', phone: '', headerNote: '', footerNote: '',
  autoPrintOnClose: false, timezone: 'America/Mexico_City', printFreeModifiers: true,
  printKitchenTicket: true, pinOnlyUnlock: false, lockAfterSeconds: 180,
  sessionHours: 8, hasLogo: false, logoUpdatedAt: null, corteDeVista: 'medianoche', blindCashCount: false,
};

// Spec 092: la pantalla va por secciones; cada prueba abre la suya por la URL, como un enlace.
function pinta(nodo: ReactNode, seccion?: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <ChakraProvider value={defaultSystem}>
      <QueryClientProvider client={qc}><MemoryRouter initialEntries={[seccion ? `/negocio?seccion=${seccion}` : '/negocio']}>{nodo}</MemoryRouter></QueryClientProvider>
    </ChakraProvider>,
  );
}

// `isCash` decide qué interruptores tienen sentido: lo que se cobra en billetes puede entrar al
// cajón y NO puede auto-declararse; lo demás, al revés. «Rappi efectivo» va apagado a propósito —
// la lista de ajustes tiene que traerlo o no habría desde dónde volver a encenderlo.
const metodos = [
  { id: 1, name: 'Efectivo', kind: 'efectivo', isCash: true, affectsCashDrawer: true, autoDeclare: false, isActive: true, deliveryPlatformId: null },
  { id: 8, name: 'Didi efectivo', kind: 'plataforma', isCash: true, affectsCashDrawer: true, autoDeclare: false, isActive: true, deliveryPlatformId: 1 },
  { id: 10, name: 'Rappi efectivo', kind: 'plataforma', isCash: true, affectsCashDrawer: false, autoDeclare: false, isActive: false, deliveryPlatformId: 3 },
  { id: 2, name: 'Tarjeta débito', kind: 'tarjeta', isCash: false, affectsCashDrawer: false, autoDeclare: true, isActive: true, deliveryPlatformId: null },
];

beforeEach(() => {
  businessSettings.mockResolvedValue(ajustes);
  paymentMethods.mockResolvedValue({ items: metodos.filter((m) => m.isActive) });
  allPaymentMethods.mockResolvedValue({ items: metodos });
  updatePaymentMethod.mockResolvedValue(metodos[0]);
  updateArqueoCiego.mockResolvedValue(ajustes);
  company.mockResolvedValue({ id: 2, name: 'Gato', slug: 'gatobobah' });
  updateCompany.mockResolvedValue({ id: 2, name: 'Gato', slug: 'gato' });
});
afterEach(() => { vi.clearAllMocks(); });

// El corte se elige con `Picker`, nunca con un `<select>` nativo: en una tableta de 7 pulgadas el
// desplegable del sistema tapa la pantalla con renglones de 20 px y no se acierta con el dedo.
test('el corte de vista se elige sin desplegables del sistema', async () => {
  const { container } = pinta(<BusinessSettingsPage />, 'mostrador');
  await screen.findByText(/Pedidos entregados en pantalla/i);
  expect(container.querySelector('select'), 'un <select> nativo en 7 pulgadas no se puede tocar').toBeNull();
});

// CAMBIAR LA ZONA AVISA, Y DICE LAS DOS COSAS.
//
// Todas las horas de todas las pantallas se mueven de golpe. Sin decirlo antes, se lee como que los
// datos se corrompieron — y la segunda frase es la que desactiva ese miedo: el dinero no se movió.
test('al cambiar la zona se avisa qué cambia y qué NO', async () => {
  pinta(<BusinessSettingsPage />);
  await screen.findByText(/Zona horaria/i);

  // Sin cambio no hay aviso: un mensaje permanente es ruido que se deja de leer.
  expect(screen.queryByText(/no cambian de día/i)).toBeNull();

  fireEvent.click(screen.getByRole('button', { name: /Centro|Ciudad de México/i }));
  fireEvent.click(await screen.findByText(/Tijuana/i));

  await waitFor(() => {
    expect(screen.getByText(/las horas que muestran las pantallas y los tickets cambian/i)).toBeInTheDocument();
    expect(screen.getByText(/no cambian de día ni de corte/i)).toBeInTheDocument();
  });
});


// LOS TRES INTERRUPTORES DE UN MÉTODO (spec 015, US2).
//
// Hasta aquí las dos columnas existían en la base y ningún endpoint las escribía: apagar un método
// o decidir si su efectivo llega al cajón exigía entrar a la base de datos.
describe('los métodos de cobro', () => {
  test('cada método trae sus tres interruptores, con su etiqueta en el encabezado', async () => {
    pinta(<BusinessSettingsPage />, 'caja');
    await screen.findByText('Métodos de cobro');
    // Las etiquetas viven UNA vez, en el encabezado: en 520 px de ancho no caben repetidas por
    // renglón, que es lo que el plan daba por bueno midiendo contra 1024.
    expect(screen.getByRole('columnheader', { name: 'Va al cajón' })).toBeInTheDocument();
    // «Activo» lo tienen todos; los otros dos dependen de si el método se cobra en billetes, y por
    // eso no se pinta un interruptor que el servidor va a rechazar.
    for (const nombre of ['Efectivo', 'Didi efectivo', 'Tarjeta débito']) {
      expect(screen.getByLabelText(`${nombre} activo`)).toBeInTheDocument();
    }
    for (const nombre of ['Efectivo', 'Didi efectivo']) {
      expect(screen.getByLabelText(`${nombre} va al cajón`)).toBeInTheDocument();
      expect(screen.queryByLabelText(`${nombre} automático`)).toBeNull();
    }
    expect(screen.queryByLabelText('Tarjeta débito va al cajón')).toBeNull();
    expect(screen.getByLabelText('Tarjeta débito automático')).toBeInTheDocument();
  });

  // APAGAR UN MÉTODO NO PUEDE BORRARLO DE ESTA PANTALLA.
  //
  // Era una puerta de un solo sentido: la tabla se pintaba con la lista que ofrece el POS para
  // cobrar, que filtra los apagados, así que el renglón desaparecía junto con su propio
  // interruptor y no quedaba camino para volver a encenderlo.
  test('un método apagado sigue en la tabla, con su interruptor en falso', async () => {
    pinta(<BusinessSettingsPage />, 'caja');
    await screen.findByText('Métodos de cobro');
    expect(screen.getByLabelText('Rappi efectivo activo')).not.toBeChecked();
  });

  // EL CASO QUE IMPORTA: apagar uno NO puede tocar los otros dos.
  //
  // Es el mismo defecto que el handler evita con punteros, visto desde la pantalla: si esta manda
  // los tres valores en cada cambio, desactivar un método le apaga de paso el del cajón y saca su
  // dinero del arqueo.
  test('apagar «Activo» manda solo ese interruptor', async () => {
    pinta(<BusinessSettingsPage />, 'caja');
    await screen.findByText('Métodos de cobro');

    fireEvent.click(screen.getByLabelText('Didi efectivo activo'));
    await waitFor(() => expect(updatePaymentMethod).toHaveBeenCalled());
    expect(updatePaymentMethod).toHaveBeenCalledWith(8, { isActive: false });
  });

  test('apagar «Va al cajón» manda solo ese interruptor', async () => {
    pinta(<BusinessSettingsPage />, 'caja');
    await screen.findByText('Métodos de cobro');

    fireEvent.click(screen.getByLabelText('Didi efectivo va al cajón'));
    await waitFor(() => expect(updatePaymentMethod).toHaveBeenCalled());
    expect(updatePaymentMethod).toHaveBeenCalledWith(8, { affectsCashDrawer: false });
  });

  test('no hay desplegables del sistema en el bloque de métodos', async () => {
    const { container } = pinta(<BusinessSettingsPage />, 'caja');
    await screen.findByText('Métodos de cobro');
    expect(container.querySelector('select')).toBeNull();
  });
});


// EL ARQUEO CIEGO (spec 015, US3).
//
// Encenderlo enmienda FR-005 de la spec 003 —"la diferencia se ve antes de confirmar"— y por eso es
// un interruptor del negocio y no una preferencia de quien opera: las dos reglas protegen cosas
// distintas, y quién decide cuál aplica es el dueño.
describe('el arqueo ciego', () => {
  test('se enciende desde Ajustes, y el texto dice qué cambia para quien cuenta', async () => {
    pinta(<BusinessSettingsPage />, 'caja');
    await screen.findByText('Contar sin ver lo esperado');
    // Qué cambia para quien cuenta vive detrás del (i) (#466), no bajo el nombre.
    expect(screen.queryByText(/La diferencia aparece al confirmar/i)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Qué hace contar sin ver lo esperado' }));
    expect(screen.getByText(/La diferencia aparece al confirmar/i)).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Contar sin ver lo esperado'));
    await waitFor(() => expect(updateArqueoCiego).toHaveBeenCalledWith(true));
  });
});

// «SLUG» ES PALABRA DE PROGRAMADOR (usuario nuevo de la spec 085, #293): un gerente de otra fonda leyó
// «El «slug» es el identificador…» y no supo qué era. Lo que ve quien opera es lo que escribe al
// entrar: lo que va después de la @.
test('Negocio no dice «slug» ni en el texto ni en el campo', async () => {
  const { container } = pinta(<BusinessSettingsPage />);
  await screen.findByText(/Identidad de la empresa/i);
  expect(container.textContent ?? '').not.toMatch(/slug/i);
  const placeholders = [...container.querySelectorAll('input')].map((i) => i.placeholder);
  expect(placeholders.filter((p) => /slug/i.test(p))).toEqual([]);
});

// El aviso al guardar tampoco: decía «El nuevo slug aplica al login» justo después de que el formulario
// dejó de decirlo (revisión de código del arreglo).
test('al guardar la empresa, el aviso dice cómo se entra y no dice «slug»', async () => {
  pinta(<BusinessSettingsPage />);
  const campo = await screen.findByPlaceholderText('tu-negocio');
  await waitFor(() => expect((campo as HTMLInputElement).value).toBe('gatobobah'));
  fireEvent.change(campo, { target: { value: 'gato' } });
  fireEvent.click(screen.getByRole('button', { name: 'Guardar empresa' }));
  await waitFor(() => expect(toaster.create).toHaveBeenCalled());
  const aviso = vi.mocked(toaster.create).mock.calls.map(([a]) => `${a.title} ${a.description ?? ''}`).join(' ');
  expect(aviso).not.toMatch(/slug/i);
  expect(aviso).toContain('usuario@gato');
});

// «No parece app, parece una revista» (dueño, #466): cada ajuste lleva su nombre y su control; la
// explicación va detrás del (i), nunca como frase gris bajo el título.
test.each([
  ['negocio', [/Lo que va después de la @/, /Define a qué día pertenece/, /La agrega a la pantalla de inicio/]],
  ['mostrador', [/Con qué se nombra cada pedido/, /Hasta cuándo se siguen viendo/, /Se agrega automáticamente al cobrar/]],
  ['caja', [/Quien cuenta el cajón no ve/, /Para negocios que no cuentan su cajón/, /Conceptos de salida/]],
])('la sección %s no lleva explicaciones a la vista', async (seccion, textos) => {
  pinta(<BusinessSettingsPage />, seccion);
  await screen.findAllByRole('button', { name: /^Qué / });
  for (const t of textos) expect(screen.queryByText(t)).toBeNull();
});

// Guardar el código de la empresa no pide confirmación, y cambia cómo entra todo el equipo: con la
// explicación detrás del (i), eso se dice en una línea en cuanto el código cambia (revisión de tableta).
test('cambiar el código de la empresa avisa en una línea cómo va a entrar el equipo', async () => {
  pinta(<BusinessSettingsPage />);
  const campo = await screen.findByPlaceholderText('tu-negocio');
  await waitFor(() => expect((campo as HTMLInputElement).value).toBe('gatobobah'));
  expect(screen.queryByText(/todo el equipo entra como/)).toBeNull();
  fireEvent.change(campo, { target: { value: 'gato' } });
  expect(screen.getByText('Al guardar, todo el equipo entra como usuario@gato.')).toBeInTheDocument();
});

test('la pista de Caja dice en una línea qué vive en Caja → Administrar', async () => {
  pinta(<BusinessSettingsPage />, 'caja');
  expect(await screen.findByText('Fondo fijo, arqueo, terminales y cierre: en Caja → Administrar.')).toBeInTheDocument();
});
