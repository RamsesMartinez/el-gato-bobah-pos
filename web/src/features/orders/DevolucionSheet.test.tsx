import { describe, it, expect, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { Provider } from '../../components/ui/provider';
import { DevolucionSheet } from './DevolucionSheet';
import type { BoardOrder } from '../../types/pos';

const pedido = (over: Partial<BoardOrder> = {}): BoardOrder => ({
  id: 1, number: 7, folioName: 'Tigre', status: 'entregada', serviceType: 'mostrador',
  deliveryPlatformId: null, customerName: null, total: '500', outstanding: '0',
  currency: 'MXN', paid: true, refund: '0', enPreparacion: false, renglones: 1,
  openedAt: '2026-09-03T18:00:00Z', lines: [], ...over,
});

function pintar(nodo: React.ReactElement) {
  return render(<Provider>{nodo}</Provider>);
}

describe('la hoja de devolución', () => {
  // ARRANCA CON TODO LO QUE QUEDA, que es el caso de casi siempre. Obligar a teclear el monto en la
  // devolución completa sería un paso de más en el gesto más común.
  it('propone devolver todo lo que queda', async () => {
    pintar(<DevolucionSheet pedido={pedido()} enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    expect(await screen.findByLabelText('Cuánto se devuelve')).toHaveValue('500');
  });

  // Y descuenta lo ya devuelto: sin eso ofrecería devolver dos veces lo mismo y el servidor la
  // rebotaría con el cliente enfrente.
  it('descuenta lo que ya se había devuelto', async () => {
    pintar(<DevolucionSheet pedido={pedido({ refund: '440' })} enviando={false}
      onCerrar={() => {}} onConfirmar={() => {}} />);
    expect(await screen.findByLabelText('Cuánto se devuelve')).toHaveValue('60');
    expect(screen.getByText('$440')).toBeInTheDocument();
  });

  // UN PEDIDO SIN COBROS NO SE DEVUELVE, Y SE DICE POR QUÉ.
  //
  // El tablero pintaba "Reembolsar" junto a "Cobrar $220" en la misma tarjeta, y tocarlo anotaba
  // $220 de pérdida por un ingreso que nunca ocurrió.
  it('un pedido sin cobrar no deja devolver, y dice por qué', async () => {
    pintar(<DevolucionSheet pedido={pedido({ outstanding: '500', paid: false })} enviando={false}
      onCerrar={() => {}} onConfirmar={() => {}} />);
    expect(await screen.findByText(/no se ha cobrado/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Devolver/ })).toBeDisabled();
  });

  it('no deja devolver más de lo que entró', async () => {
    const u = userEvent.setup();
    pintar(<DevolucionSheet pedido={pedido()} enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    const campo = await screen.findByLabelText('Cuánto se devuelve');
    await u.clear(campo);
    await u.type(campo, '600');

    expect(await screen.findByText(/No puedes devolver más/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Devolver/ })).toBeDisabled();
  });

  it('devuelve el monto y el motivo que se eligieron', async () => {
    const u = userEvent.setup();
    const onConfirmar = vi.fn();
    pintar(<DevolucionSheet pedido={pedido()} enviando={false} onCerrar={() => {}} onConfirmar={onConfirmar} />);
    const campo = await screen.findByLabelText('Cuánto se devuelve');
    await u.clear(campo);
    await u.type(campo, '60');
    await u.click(screen.getByRole('button', { name: /^Devolver/ }));

    await waitFor(() => expect(onConfirmar).toHaveBeenCalledWith(60, 'Producto en mal estado', ''));
  });

  // CANCELAR UN PEDIDO SIN COBROS NO PIDE MONTO.
  //
  // Exigirle un monto sería pedirle al cajero que devuelva un dinero que nunca entró, y el botón se
  // quedaría apagado sin que él pueda hacer nada al respecto.
  it('cancelar un pedido sin cobros solo pide el motivo', async () => {
    const onConfirmar = vi.fn();
    const u = userEvent.setup();
    pintar(<DevolucionSheet pedido={pedido({ outstanding: '500', paid: false })} cancelando
      enviando={false} onCerrar={() => {}} onConfirmar={onConfirmar} />);

    expect(await screen.findByRole('button', { name: 'Cancelar pedido' })).toBeEnabled();
    expect(screen.queryByLabelText('Cuánto se devuelve')).toBeNull();

    await u.click(screen.getByRole('button', { name: 'Cancelar pedido' }));
    await waitFor(() => expect(onConfirmar).toHaveBeenCalledWith(0, 'Producto en mal estado', ''));
  });

  // Y cancelar uno YA COBRADO sí lo pide: es la devolución que el arqueo necesita para cuadrar.
  it('cancelar un pedido cobrado pide cuánto devolver', async () => {
    pintar(<DevolucionSheet pedido={pedido({ status: 'abierta' })} cancelando
      enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    expect(await screen.findByLabelText('Cuánto se devuelve')).toHaveValue('500');
    expect(screen.getByRole('button', { name: /Cancelar y devolver/ })).toBeEnabled();
  });

  // 44 px es el mínimo con el que un dedo acierta a la primera.
  it('el campo del monto mide al menos 44 px', async () => {
    pintar(<DevolucionSheet pedido={pedido()} enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    expect(await screen.findByLabelText('Cuánto se devuelve')).toHaveStyle({ minHeight: '44px' });
  });
});

// CON TARJETA SE DEVUELVE EN LA TERMINAL Y SE ESCRIBE SU FOLIO (spec 032, punto 10). La hoja dice en
// cuál y no termina sin el folio; en blanco no cuenta.
describe('devolución con tarjeta', () => {
  it('dice la terminal y exige el folio', async () => {
    const onConfirmar = vi.fn();
    pintar(<DevolucionSheet pedido={pedido()} enviando={false} onCerrar={() => {}} onConfirmar={onConfirmar}
      tarjeta={{ terminales: ['Getnet'], pideFolio: true }} />);
    expect(await screen.findByText(/Devuélvelo en la terminal «Getnet»/)).toBeInTheDocument();
    const boton = screen.getByRole('button', { name: /^Devolver/ });
    expect(boton).toBeDisabled();
    await userEvent.type(screen.getByLabelText('Folio de la terminal'), '   ');
    expect(boton).toBeDisabled();
    await userEvent.type(screen.getByLabelText('Folio de la terminal'), 'A12');
    await userEvent.click(boton);
    expect(onConfirmar).toHaveBeenCalledWith(500, 'Producto en mal estado', 'A12');
  });
});

// CANCELAR UN PEDIDO DE UBER (spec 114): el motivo lo pide la plataforma, se elige de su lista y
// nunca arranca preseleccionado — un motivo puesto de antemano se confirma sin leerlo.
describe('cancelar un pedido de Uber Eats', () => {
  const deUber = () => pedido({ status: 'abierta', platformCancel: true, platformName: 'Uber Eats', total: '249', outstanding: '0' });
  const abrirMotivos = async (u: ReturnType<typeof userEvent.setup>) => {
    await u.click(await screen.findByRole('button', { name: /seleccionar/i }));
  };

  it('abre sin motivo, con el aviso en gris y el botón apagado', async () => {
    pintar(<DevolucionSheet pedido={deUber()} cancelando enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    const aviso = await screen.findByText('Elige el motivo');
    expect(aviso.className).not.toMatch(/error/);
    expect(screen.getByRole('button', { name: /Cancelar y devolver/ })).toBeDisabled();
    // El texto libre de siempre ya no está.
    expect(screen.queryByText('Producto en mal estado')).toBeNull();
  });

  it('ofrece los seis motivos en español, sin códigos', async () => {
    const u = userEvent.setup();
    pintar(<DevolucionSheet pedido={deUber()} cancelando enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    await abrirMotivos(u);
    for (const t of ['Se acabó un producto', 'La cocina ya cerró', 'El cliente pidió cancelar', 'Hay demasiados pedidos',
      'No se puede cumplir lo que pidió el cliente', 'Otro motivo']) {
      expect(await screen.findByText(t)).toBeInTheDocument();
    }
    expect(document.body.textContent).not.toMatch(/out_of_items|kitchen_closed|customer_asked|too_busy|cannot_meet_note/);
  });

  it('dice que el dinero lo devuelve la plataforma y no deja editar el monto', async () => {
    pintar(<DevolucionSheet pedido={deUber()} cancelando enviando={false} onCerrar={() => {}} onConfirmar={() => {}} />);
    expect(await screen.findByText('El dinero se devuelve por Uber Eats')).toBeInTheDocument();
    expect(screen.getByText('Se devuelve $249')).toBeInTheDocument();
    expect(screen.queryByLabelText('Cuánto se devuelve')).toBeNull();
  });

  it('entrega la llave del motivo elegido', async () => {
    const u = userEvent.setup();
    const onConfirmar = vi.fn();
    pintar(<DevolucionSheet pedido={deUber()} cancelando enviando={false} onCerrar={() => {}} onConfirmar={onConfirmar} />);
    await abrirMotivos(u);
    await u.click(await screen.findByText('Se acabó un producto'));
    const boton = screen.getByRole('button', { name: /Cancelar y devolver/ });
    await waitFor(() => expect(boton).toBeEnabled());
    await u.click(boton);
    expect(onConfirmar).toHaveBeenCalledWith(249, 'Se acabó un producto', '', { reason: 'out_of_items' });
  });

  it('«Otro motivo» exige escribir el motivo y lo entrega como detalle', async () => {
    const u = userEvent.setup();
    const onConfirmar = vi.fn();
    pintar(<DevolucionSheet pedido={deUber()} cancelando enviando={false} onCerrar={() => {}} onConfirmar={onConfirmar} />);
    await abrirMotivos(u);
    await u.click(await screen.findByText('Otro motivo'));
    expect(await screen.findByText('Escribe el motivo')).toBeInTheDocument();
    const boton = screen.getByRole('button', { name: /Cancelar y devolver/ });
    expect(boton).toBeDisabled();
    const campo = screen.getByLabelText('Detalle del motivo');
    expect(campo).toHaveStyle({ minHeight: '44px' });
    expect(campo).toHaveAttribute('maxlength', '180');
    await u.type(campo, 'ab');
    expect(boton).toBeDisabled();
    await u.type(campo, 'c');
    await waitFor(() => expect(boton).toBeEnabled());
    await u.click(boton);
    expect(onConfirmar).toHaveBeenCalledWith(249, 'abc', '', { reason: 'other', details: 'abc' });
  });

  it('un pedido de Uber sin cobros solo cancela, sin monto', async () => {
    const u = userEvent.setup();
    const onConfirmar = vi.fn();
    pintar(<DevolucionSheet pedido={{ ...deUber(), outstanding: '249' }} cancelando enviando={false}
      onCerrar={() => {}} onConfirmar={onConfirmar} />);
    await abrirMotivos(u);
    await u.click(await screen.findByText('El cliente pidió cancelar'));
    await u.click(await screen.findByRole('button', { name: 'Cancelar pedido' }));
    expect(onConfirmar).toHaveBeenCalledWith(0, 'El cliente pidió cancelar', '', { reason: 'customer_asked' });
    // Sin cobros no se devuelve nada: decir que el dinero se devuelve sería falso.
    expect(screen.queryByText(/se devuelve por/)).toBeNull();
  });
});
