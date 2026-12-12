import { vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChakraProvider, defaultSystem } from '@chakra-ui/react';
import type { ReactNode } from 'react';

const businessSettings = vi.hoisted(() => vi.fn());
const updateTicketSettings = vi.hoisted(() => vi.fn());
vi.mock('../../api/pos', () => ({
  posApi: {
    businessSettings,
    updateTicketSettings,
    updateBusinessInfo: vi.fn(),
    ticketLogo: vi.fn(),
    uploadTicketLogo: vi.fn(),
    deleteTicketLogo: vi.fn(),
  },
}));
vi.mock('../../components/ui/toaster', () => ({ toaster: { create: vi.fn() } }));

import { PrintSettingsPage } from './PrintSettingsPage';

const ajustes = (over: Record<string, unknown> = {}) => ({
  deliveryFee: '20', businessName: 'Gato', address: '', phone: '', headerNote: '', footerNote: '',
  autoPrintOnClose: false, timezone: 'America/Mexico_City', printFreeModifiers: true,
  printKitchenTicket: true, pinOnlyUnlock: false,
  lockAfterSeconds: 0, sessionHours: 8, hasLogo: false, logoUpdatedAt: null,
  corteDeVista: 'medianoche', folioScheme: 'razas', ...over,
});

function pinta(nodo: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <ChakraProvider value={defaultSystem}>
      <QueryClientProvider client={qc}>{nodo}</QueryClientProvider>
    </ChakraProvider>,
  );
}

beforeEach(() => {
  businessSettings.mockResolvedValue(ajustes());
  updateTicketSettings.mockImplementation(async (v: Record<string, unknown>) => ({ ...ajustes(), ...v }));
});
afterEach(() => { vi.clearAllMocks(); });

// «No parece app, parece una revista» (dueño, #466): cada tarjeta lleva su nombre y su control;
// lo que explica cómo funciona va detrás del (i), nunca como frase gris bajo el título.
const SUBTITULOS = [
  /Qué sale en el ticket de venta/,
  /PNG o JPEG/,
  /32 caracteres/,
  /sale solo al cobrar/,
  /Los que sí cuestan/,
  /sale un papel sin precios/,
  /se bloquea sola/,
  /Después pide usuario y contraseña/,
  /Ahorra tocar el nombre/,
];

test('ninguna tarjeta de Impresión lleva explicación a la vista', async () => {
  pinta(<PrintSettingsPage />);
  await screen.findByText('Logo del ticket');
  for (const t of SUBTITULOS) expect(screen.queryByText(t)).toBeNull();
});

test('la explicación de cada ajuste se lee al tocar su (i)', async () => {
  const u = userEvent.setup();
  pinta(<PrintSettingsPage />);
  await screen.findByText('Logo del ticket');
  await u.click(screen.getByRole('button', { name: 'Qué formato acepta el logo' }));
  expect(screen.getByText(/PNG o JPEG/)).toBeInTheDocument();
  await u.click(screen.getByRole('button', { name: 'Qué hace la comanda para cocina' }));
  expect(screen.getByText(/sale un papel sin precios/)).toBeInTheDocument();
});

// El (?) de «cómo configurar la impresión directa» medía ~20 px: el dedo no acierta.
test('el botón de cómo configurar la impresión directa mide 44 px', async () => {
  pinta(<PrintSettingsPage />);
  const b = await screen.findByRole('button', { name: 'Cómo configurar la impresión directa' });
  expect(getComputedStyle(b).minHeight).toBe('44px');
});

// Revisión de código: sin subtítulo, el único texto junto a cada interruptor era el (i) «Qué hace…»,
// que no nombra la acción. Cada interruptor lleva su propio nombre.
test('cada interruptor de Impresión se llama como su ajuste', async () => {
  pinta(<PrintSettingsPage />);
  await screen.findByText('Logo del ticket');
  for (const n of ['Imprimir al cerrar la venta', 'Imprimir adicionales sin costo', 'Imprimir comanda para cocina', 'Desbloquear solo con el PIN']) {
    expect(screen.getByRole('checkbox', { name: n })).toBeInTheDocument();
  }
});
