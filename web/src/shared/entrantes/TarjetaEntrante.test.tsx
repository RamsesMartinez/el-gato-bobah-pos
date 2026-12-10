import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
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
    render(<Provider><TarjetaEntrante p={pedido} ahora={Date.now()} plegada={false} aceptando={false} ocupada={false}
      onAceptar={vi.fn()} onRechazar={vi.fn()} /></Provider>);
    // Antes salía «Búfalo, BBQ, Bubble tea chico»: sin el 2× la cocina hace la mitad de búfalo, y
    // sin el 25% el bubble tea sale con el azúcar que sea.
    expect(screen.getByText('2× Búfalo · BBQ · Bubble tea chico (25%) (+$20.00)')).toBeInTheDocument();
    expect(screen.getByText('Grande (+$25.00) · 50%')).toBeInTheDocument();
  });
});
