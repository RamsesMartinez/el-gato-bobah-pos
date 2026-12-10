import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Provider } from './ui/provider';
import { CifrasDePlataforma, type PlatformFigures } from './CifrasDePlataforma';

const cifra = (amount: string, orders: number) => ({ amount, orders, incluye: 'pedidos entregados', excluye: 'cancelados' });
const cifras = (sinLiquidar = 2, sinFolio = 1): PlatformFigures => ({
  vendido: cifra('3000', 4), seQuedoLaPlataforma: cifra('900', 3), llegoAlBanco: cifra('2100', 3),
  sinLiquidar: { orders: sinLiquidar }, sinFolio: { orders: sinFolio },
});

const montar = (c: PlatformFigures, alwaysShowCounts = false) =>
  render(<Provider><CifrasDePlataforma cifras={c} alwaysShowCounts={alwaysShowCounts} /></Provider>);

describe('CifrasDePlataforma', () => {
  // Cada importe con SOBRE CUÁNTOS PEDIDOS habla: sin el conteo, las tres cifras se restan a ojo.
  it('las tres cifras de dinero llevan su conteo de pedidos a la vista', () => {
    montar(cifras());
    expect(screen.getByText('Vendido por plataformas')).toBeInTheDocument();
    expect(screen.getByText('Se quedó la plataforma')).toBeInTheDocument();
    expect(screen.getByText('Llegó al banco')).toBeInTheDocument();
    expect(screen.getByText('4 pedidos')).toBeInTheDocument();
    expect(screen.getAllByText('3 pedidos')).toHaveLength(2);
  });

  // En tableta no hay hover: el «incluye/excluye» se abre con un toque.
  it('qué incluye cada cifra se abre con un botón de 44 px, no con hover', async () => {
    montar(cifras());
    const boton = screen.getByRole('button', { name: 'Qué incluye Llegó al banco' });
    expect(parseInt(getComputedStyle(boton).minHeight, 10)).toBeGreaterThanOrEqual(44);
    expect(screen.queryByText(/Incluye: pedidos entregados/)).not.toBeInTheDocument();
    await userEvent.click(boton);
    expect(screen.getByText(/Incluye: pedidos entregados\. Excluye: cancelados\./)).toBeInTheDocument();
  });

  it('en Ventas los conteos en cero no ocupan lugar; en Liquidaciones van siempre', () => {
    const { unmount } = montar(cifras(0, 0));
    expect(screen.queryByText('Sin liquidar')).not.toBeInTheDocument();
    expect(screen.queryByText('Sin folio de plataforma')).not.toBeInTheDocument();
    unmount();
    montar(cifras(0, 0), true);
    expect(screen.getByText('Sin liquidar')).toBeInTheDocument();
    expect(screen.getByText('Sin folio de plataforma')).toBeInTheDocument();
  });
});
