import { vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChakraProvider, defaultSystem } from '@chakra-ui/react';
import { MemoryRouter } from 'react-router';
import type { ReactNode } from 'react';
import { useSessionStore } from '../stores/session';

const estado = vi.hoisted(() => ({ current: { open: false } as { open: boolean } }));
vi.mock('../api/pos', () => ({ posApi: { cashStatus: () => Promise.resolve(estado.current) } }));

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

beforeEach(() => { estado.current = { open: false }; });

// Spec 108, maqueta A: una franja de una línea mientras la caja está cerrada. El botón lo decide el
// PERMISO de operar la caja, no el nombre del rol; sin él, solo el texto.
test('la franja ofrece «Abrir caja» solo con cash.operate', async () => {
  entrar(['cash.operate']);
  const { unmount } = pinta(<AvisoDeCajaCerrada />);
  expect(await screen.findByRole('button', { name: 'Abrir caja' })).toBeInTheDocument();
  unmount();
  entrar([]);
  pinta(<AvisoDeCajaCerrada />);
  expect(await screen.findByText(/pídele a alguien que pueda abrirla/i)).toBeInTheDocument();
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
