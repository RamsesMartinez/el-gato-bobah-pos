import { vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChakraProvider, defaultSystem } from '@chakra-ui/react';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { ReactNode } from 'react';
import { useSessionStore } from '../stores/session';

const estado = vi.hoisted(() => ({ current: { open: false } as { open: boolean; chargeWithoutRegister?: boolean } }));
const cashStatus = vi.hoisted(() => vi.fn());
vi.mock('../api/pos', () => ({ posApi: { cashStatus } }));
const cashRegisters = vi.hoisted(() => vi.fn());
vi.mock('../api/backoffice', () => ({ backofficeApi: { cashRegisters } }));

import { AvisoCobrarSinCaja, AvisoDeCajaCerrada, useCobrarConCaja } from './cajaCerrada';

function pinta(nodo: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <ChakraProvider value={defaultSystem}>
      <QueryClientProvider client={qc}><MemoryRouter>{nodo}</MemoryRouter></QueryClientProvider>
    </ChakraProvider>,
  );
}

const entrar = (permissions: string[]) =>
  useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role: '', permissions } as never });

beforeEach(() => {
  estado.current = { open: false };
  cashStatus.mockReset();
  cashStatus.mockImplementation(() => Promise.resolve(estado.current));
});

// Spec 108, maqueta A: una franja de una línea mientras la caja está cerrada. El botón lo decide el
// PERMISO de operar la caja, no el nombre del rol; sin él, solo el texto.
test('la franja ofrece «Abrir caja» solo con cash.operate', async () => {
  entrar(['cash.operate']);
  const { unmount } = pinta(<AvisoDeCajaCerrada />);
  expect(await screen.findByRole('button', { name: 'Abrir caja' })).toBeInTheDocument();
  unmount();
  entrar([]);
  pinta(<AvisoDeCajaCerrada />);
  expect(await screen.findByText(/pide que la abran/i)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Abrir caja' })).toBeNull();
});

// Mide 44 px con o sin botón y no se encoge: si saltara de alto entre usuarios, o se aplastara, la
// pantalla de abajo se movería.
test('la franja mide 44 px y no se encoge', async () => {
  entrar([]);
  pinta(<AvisoDeCajaCerrada />);
  const franja = await screen.findByRole('status');
  const css = getComputedStyle(franja);
  expect(css.minHeight).toBe('44px');
  expect(css.flexShrink).toBe('0');
});

test('con la caja abierta no hay franja', async () => {
  estado.current = { open: true };
  entrar(['cash.operate']);
  pinta(<><AvisoDeCajaCerrada /><span>listo</span></>);
  await screen.findByText('listo');
  await new Promise((r) => setTimeout(r, 0));
  expect(screen.queryByRole('status')).toBeNull();
});

test('el aviso al cobrar: con permiso «Ahora no» y «Abrir caja»; sin permiso, «Entendido»', () => {
  entrar(['cash.operate']);
  const { unmount } = pinta(<AvisoCobrarSinCaja abierto onCerrar={() => {}} />);
  expect(screen.getByRole('button', { name: 'Ahora no' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Abrir caja' })).toBeInTheDocument();
  unmount();
  entrar([]);
  pinta(<AvisoCobrarSinCaja abierto onCerrar={() => {}} />);
  expect(screen.getByRole('button', { name: 'Entendido' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Abrir caja' })).toBeNull();
  expect(screen.getByText('Pídele a alguien que pueda abrir la caja.')).toBeInTheDocument();
});

// Spec 110: el negocio cobra sin abrir caja. No hay franja ni aviso: «Cobrar» cobra.
test('cobrando sin abrir caja no hay franja y «Cobrar» cobra directo', async () => {
  estado.current = { open: false, chargeWithoutRegister: true };
  entrar(['cash.operate']);
  const cobrar = vi.fn();
  pinta(<><AvisoDeCajaCerrada /><Probador onCobrar={cobrar} /></>);
  await userEvent.click(screen.getByRole('button', { name: 'Cobrar' }));
  await vi.waitFor(() => expect(cobrar).toHaveBeenCalledTimes(1));
  expect(screen.queryByRole('status')).toBeNull();
  expect(screen.queryByText('La caja está cerrada')).toBeNull();
});

function Probador({ onCobrar }: { onCobrar: () => void }) {
  const { intentar, aviso } = useCobrarConCaja();
  return <><button onClick={() => void intentar(onCobrar)}>Cobrar</button>{aviso}</>;
}

// Decide con lo que dice el servidor AL TOCAR, no con el dato en caché (hasta 30 s viejo).
test('cobrar con la caja cerrada abre el aviso y no cobra; abierta, cobra', async () => {
  entrar(['cash.operate']);
  const cobrar = vi.fn();
  pinta(<Probador onCobrar={cobrar} />);
  await userEvent.click(screen.getByRole('button', { name: 'Cobrar' }));
  expect(await screen.findByText('La caja está cerrada')).toBeInTheDocument();
  expect(cobrar).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole('button', { name: 'Ahora no' }));
  estado.current = { open: true };
  await userEvent.click(screen.getByRole('button', { name: 'Cobrar' }));
  expect(cobrar).toHaveBeenCalledTimes(1);
});

// Con la consulta fallando (red caída, 500), no se decide con la caché vieja: puede decir «cerrada»
// con la caja ya abierta en otra tableta. Se deja pasar y el servidor decide al cobrar.
test('si no se puede preguntar por la caja, se deja cobrar', async () => {
  entrar(['cash.operate']);
  const cobrar = vi.fn();
  pinta(<><AvisoDeCajaCerrada /><Probador onCobrar={cobrar} /></>);
  await screen.findByText('La caja está cerrada.'); // la caché dice «cerrada»
  cashStatus.mockRejectedValue(new TypeError('Failed to fetch'));
  await userEvent.click(screen.getByRole('button', { name: 'Cobrar' }));
  await vi.waitFor(() => expect(cobrar).toHaveBeenCalledTimes(1));
  expect(screen.queryByText('Para cobrar este pedido hay que abrir la caja. El pedido ya está en cocina y se queda guardado.')).toBeNull();
});

// Dos toques mientras se pregunta abrían la hoja dos veces, y la segunda borraba lo tecleado.
test('un segundo toque mientras se pregunta no cobra dos veces', async () => {
  estado.current = { open: true };
  entrar(['cash.operate']);
  const cobrar = vi.fn();
  let soltar: (v: { open: boolean }) => void = () => {};
  cashStatus.mockImplementation(() => new Promise((r) => { soltar = r; }));
  pinta(<Probador onCobrar={cobrar} />);
  const boton = screen.getByRole('button', { name: 'Cobrar' });
  await userEvent.click(boton);
  await userEvent.click(boton);
  soltar({ open: true });
  await vi.waitFor(() => expect(cobrar).toHaveBeenCalledTimes(1));
  await new Promise((r) => setTimeout(r, 20));
  expect(cobrar).toHaveBeenCalledTimes(1);
});

// «Abrir caja» lleva a la caja principal, no a la pantalla de cajas: ahí se veía otra caja abierta con
// su «Cerrar caja» grande, y en la prueba con usuario nuevo casi se cierra la equivocada.
test('«Abrir caja» lleva directo a la caja principal', async () => {
  entrar(['cash.operate']);
  cashRegisters.mockResolvedValue({ items: [
    { id: 4, name: 'Caja clip', isPrimary: false, isActive: true, openSessionId: 9 },
    { id: 2, name: 'Caja principal', isPrimary: true, isActive: true, openSessionId: null },
  ] });
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <ChakraProvider value={defaultSystem}>
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/pos']}>
          <Routes>
            <Route path="/pos" element={<AvisoDeCajaCerrada />} />
            <Route path="/caja/2" element={<span>en la caja principal</span>} />
            <Route path="/caja/4" element={<span>en otra caja</span>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </ChakraProvider>,
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Abrir caja' }));
  expect(await screen.findByText("en la caja principal")).toBeInTheDocument();
  expect(cashRegisters).toHaveBeenCalled();
});
