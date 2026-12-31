import { describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { Provider } from '../../components/ui/provider';
import type { PedidoEntrante, RenglonEntrante } from '../../api/pedidosEntrantes';
import { TarjetaEntrante } from './TarjetaEntrante';

const r = (name: string, quantity: string, unitPrice: string, options: RenglonEntrante[] = []): RenglonEntrante =>
  ({ name, quantity, unitPrice, matched: true, options });

// La forma del primer pedido real de la plataforma de punta a punta.
const pedido: PedidoEntrante = {
  source: 'platform', id: 1, sourceName: 'Uber Eats', displayId: 'N3S7', customerName: 'Ana', customerPhone: '',
  address: '', serviceType: 'domicilio', total: '249.00', placedAt: null, decideBefore: null,
  lines: [
    r('Bubble tea Taro', '1', '100.00', [r('Grande', '1', '25.00'), r('50%', '1', '0.00')]),
    r('Alitas 6 pzas', '1', '149.00', [
      r('Búfalo', '2', '0.00'), r('BBQ', '1', '0.00'),
      r('Bubble tea chico', '1', '20.00', [r('25%', '1', '0.00')]),
    ]),
  ],
};

describe('TarjetaEntrante: lo que eligió el cliente', () => {
  it('muestra la cantidad de una opción repetida y la opción de una opción, como la comanda', () => {
    render(<Provider><TarjetaEntrante p={pedido} ahora={Date.now()} zona="America/Mexico_City" plegada={false} aceptando={false} ocupada={false}
      onAceptar={vi.fn()} onRechazar={vi.fn()} /></Provider>);
    // Antes salía «Búfalo, BBQ, Bubble tea chico»: sin el 2× la cocina hace la mitad de búfalo, y
    // sin el 25% el bubble tea sale con el azúcar que sea.
    expect(screen.getByText('2× Búfalo · BBQ · Bubble tea chico (25%) (+$20.00)')).toBeInTheDocument();
    expect(screen.getByText('Grande (+$25.00) · 50%')).toBeInTheDocument();
  });
});

describe('TarjetaEntrante: alergias e instrucciones (spec 114)', () => {
  const conAlergia: PedidoEntrante = {
    ...pedido,
    instructions: 'Sin cubiertos',
    lines: [
      { ...r('Bubble tea Taro', '1', '100.00'), allergy: 'Sin: lácteos · «soy alérgico a la leche»' },
      r('Alitas 6 pzas', '1', '149.00', [{ ...r('Perlas', '1', '0.00'), allergy: 'Sin: gluten' }]),
      r('Refresco', '1', '25.00'),
    ],
  };
  const pintar = (p: PedidoEntrante, plegada = false) => render(<Provider><TarjetaEntrante p={p} ahora={Date.now()} zona="America/Mexico_City"
    plegada={plegada} aceptando={false} ocupada={false} onAceptar={vi.fn()} onRechazar={vi.fn()} /></Provider>);

  it('el aviso va bajo el platillo y bajo la opción que lo trae', () => {
    pintar(conAlergia);
    const avisos = screen.getAllByRole('note');
    expect(avisos[0]).toHaveTextContent('Alergia Sin: lácteos · «soy alérgico a la leche»');
    expect(avisos[1]).toHaveTextContent('Alergia Perlas: Sin: gluten');
    expect(avisos).toHaveLength(2);
  });

  it('plegada, el botón anuncia la alergia', () => {
    pintar(conAlergia, true);
    const boton = screen.getByRole('button', { name: /3 productos · Alergia · Instrucciones/ });
    expect(within(boton).getByText('Alergia').className).not.toBe('');
    expect(screen.queryByRole('note')).toBeNull();
  });

  it('abierta, una línea fija cuenta los productos con alergia y queda fuera del scroll', () => {
    pintar(conAlergia);
    const linea = screen.getByText('Alergia en 2 productos');
    const lista = screen.getByRole('list');
    expect(lista).not.toContainElement(linea);
    expect(linea.compareDocumentPosition(lista) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('las instrucciones del pedido van arriba de los platillos y fuera del scroll', () => {
    pintar(conAlergia);
    const instr = screen.getByText('Instrucciones del pedido: Sin cubiertos');
    const lista = screen.getByRole('list');
    expect(lista).not.toContainElement(instr);
    expect(instr.compareDocumentPosition(lista) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('sin alergia ni instrucciones no aparece nada nuevo, ni plegada', () => {
    const { unmount } = pintar(pedido);
    expect(screen.queryByRole('note')).toBeNull();
    expect(screen.queryByText(/Alergia/)).toBeNull();
    expect(screen.queryByText(/Instrucciones/)).toBeNull();
    unmount();
    pintar(pedido, true);
    expect(screen.getByRole('button', { name: /^2 productos$/ })).toBeInTheDocument();
  });
});

// Uno para las 5:15 llegó a las 4:34 y se veía como uno normal: cocina lo prepararía antes de tiempo.
describe('TarjetaEntrante: pedido programado', () => {
  const pintar = (extra: Partial<PedidoEntrante>, plegada: boolean) => render(<Provider><TarjetaEntrante p={{ ...pedido, ...extra }}
    ahora={Date.parse('2026-12-30T10:34:00Z')} zona="America/Mexico_City" plegada={plegada} aceptando={false} ocupada={false}
    onAceptar={vi.fn()} onRechazar={vi.fn()} /></Provider>);

  it.each([false, true])('dice para qué hora es (plegada: %s)', (plegada) => {
    pintar({ scheduledFrom: '2026-12-30T11:15:00Z', scheduledTo: '2026-12-30T11:45:00Z' }, plegada);
    expect(screen.getByText(/^Programado · Entrega 05:15.*a 05:45/)).toBeInTheDocument();
  });

  it('uno normal no dice nada', () => {
    pintar({}, false);
    expect(screen.queryByText(/Programado/)).toBeNull();
  });
});
