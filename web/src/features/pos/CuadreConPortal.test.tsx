import { beforeEach, describe, expect, test, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import { Provider } from '../../components/ui/provider';
import { useSessionStore } from '../../stores/session';
import type { DraftView } from '../../types/pos';
import { armarVista } from './cuentaEnPantalla';
import { EncabezadoDePlataforma, PorQueNoCuadra } from './CuadreConPortal';

// LA CUENTA DE PLATAFORMA CONTRA EL PORTAL (spec 100, opción A de las maquetas).

const setPlatformPrice = vi.fn().mockResolvedValue({});
vi.mock('../../api/pos', () => ({ posApi: { setPlatformPrice: (...a: unknown[]) => setPlatformPrice(...a), setPlatformOptionPrice: vi.fn() } }));
const menuMock = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../hooks/useMenu', () => ({ useMenu: () => ({ data: menuMock.current }) }));

function linea(i: number, productId = 1) {
  return { id: `l-${i}`, version: 1, productId, productName: productId === 1 ? 'Ramen queso' : `Producto ${productId}`, qty: '1',
    unitPrice: '119.00', modifiers: [], notes: '', lineTotal: '119.00', available: true };
}

function cuenta(over: Partial<DraftView> = {}) {
  const draft: DraftView = {
    id: 'd-1', orderId: null, folioName: 'A3F9C', status: 'capturando', headerVersion: 1, version: 1, updatedAt: '', createdAt: '',
    openedBy: 'Ana', serviceType: 'domicilio', customerName: null, platformId: 6, platformOrderRef: null, deliveryFee: '0.00',
    discount: null, lines: [linea(1)], subtotal: '119.00', discountTotal: '0.00', total: '119.00', unavailable: [],
    platformPortalTotal: '110.00', ...over,
  };
  return armarVista({ draft, pendientes: [], guardando: false,
    cabeceraNueva: { serviceType: 'mostrador', platformId: null, platformOrderRef: '', customerName: '' } });
}

function pinta(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}><Provider>{ui}</Provider></QueryClientProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  menuMock.current = {
    products: [{ id: 1, name: 'Ramen queso', price: '100', groups: [] }],
    platforms: [{ id: 6, name: 'Uber Eats', markupPct: '0' }],
    platformPrices: { 6: { 1: '119' } }, platformModPrices: {},
  };
  useSessionStore.setState({ user: { id: 1, name: 'Ana', role: 'cajero', permissions: ['platform_prices.capture'] } as never });
});

describe('el encabezado de plataforma', () => {
  test('dice la diferencia contra el portal', () => {
    pinta(<EncabezadoDePlataforma vista={cuenta()} onCabecera={() => {}} onAbrir={() => {}} />);
    expect(screen.getByRole('textbox', { name: 'Total en Uber Eats' })).toHaveValue('110.00');
    expect(screen.getByRole('button', { name: /\$9\.00 de más/ })).toHaveTextContent('$9.00 de más');
  });

  // Prueba con usuario nuevo: la diferencia no cambiaba hasta salir del campo o tocar Enter.
  test('la diferencia cambia mientras se teclea', async () => {
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: null })} onCabecera={() => {}} onAbrir={() => {}} />);
    await userEvent.type(screen.getByRole('textbox', { name: 'Total en Uber Eats' }), '100');
    expect(screen.getByRole('button', { name: /\$19\.00 de más/ })).toBeInTheDocument();
  });

  // Issue #408: la etiqueta se cortaba a «Tota…» a 1024×600 y el campo no decía qué va ahí; y «de más»
  // salía en verde, el color del sobrante de caja, y no se leía como aviso.
  test('el campo dice qué va y la diferencia se lee como aviso', () => {
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: null })} onCabecera={() => {}} onAbrir={() => {}} />);
    expect(screen.getByRole('textbox', { name: 'Total en Uber Eats' })).toHaveAttribute('placeholder', 'Total del portal');
  });

  test('«de más» y «de menos» llevan el tono de aviso', () => {
    pinta(<EncabezadoDePlataforma vista={cuenta()} onCabecera={() => {}} onAbrir={() => {}} />);
    expect(screen.getByText('$9.00 de más')).toHaveAttribute('data-tono', 'aviso');
  });

  test('sin total del portal no hay diferencia que mostrar', () => {
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: null })} onCabecera={() => {}} onAbrir={() => {}} />);
    expect(screen.queryByRole('button', { name: /cuadra/i })).toBeNull();
  });

  test('cuadra', () => {
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: '119.00' })} onCabecera={() => {}} onAbrir={() => {}} />);
    expect(screen.getByRole('button', { name: 'Cuadra con el portal' })).toHaveTextContent('Cuadra');
  });

  test('guardar el total al salir del campo', async () => {
    const onCabecera = vi.fn();
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: null })} onCabecera={onCabecera} onAbrir={() => {}} />);
    const campo = screen.getByRole('textbox', { name: 'Total en Uber Eats' });
    await userEvent.type(campo, '269{Enter}');
    expect(onCabecera).toHaveBeenCalledWith({ platformPortalTotal: '269.00' });
  });

  test('un nombre de plataforma largo no saca el campo del panel', () => {
    menuMock.current = { ...menuMock.current, platforms: [{ id: 6, name: 'Plataforma de reparto con un nombre larguísimo', markupPct: '0' }] };
    pinta(<EncabezadoDePlataforma vista={cuenta()} onCabecera={() => {}} onAbrir={() => {}} />);
    // La etiqueta visible es corta y fija; el nombre completo queda en el nombre accesible del campo.
    expect(screen.getByText('Portal')).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Total en Plataforma de reparto con un nombre larguísimo' })).toBeInTheDocument();
  });
});

describe('la hoja «¿Por qué no cuadra?»', () => {
  test('corregir el precio dice que es para los pedidos siguientes', async () => {
    pinta(<PorQueNoCuadra open vista={cuenta()} onCabecera={() => {}} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Ramen queso · $119.00' }));
    expect(screen.getByText(/para los pedidos siguientes, no solo para éste\. Antes: \$119\.00/)).toBeInTheDocument();
    const campo = screen.getByRole('textbox', { name: 'Precio en Uber Eats' });
    // El campo se enfoca y se selecciona solo al abrir: se teclea después, como haría quien opera.
    await waitFor(() => expect(campo).toHaveFocus());
    await userEvent.clear(campo);
    await userEvent.type(campo, '110');
    await userEvent.click(screen.getByRole('button', { name: 'Guardar' }));
    expect(setPlatformPrice).toHaveBeenCalledWith(1, 6, 110);
  });

  // Issue #408: con el teclado del sistema abierto, «Guardar» quedaba debajo del aviso y se cortaba.
  test('«Guardar» va pegado al campo, antes del aviso', async () => {
    pinta(<PorQueNoCuadra open vista={cuenta()} onCabecera={() => {}} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Ramen queso · $119.00' }));
    const guardar = screen.getByRole('button', { name: 'Guardar' });
    const aviso = screen.getByText(/para los pedidos siguientes/);
    expect(guardar.compareDocumentPosition(aviso) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  test('sin permiso de precios por plataforma se ve pero no se corrige', async () => {
    useSessionStore.setState({ user: { id: 1, name: 'Ana', role: 'mesero', permissions: [] } as never });
    pinta(<PorQueNoCuadra open vista={cuenta()} onCabecera={() => {}} onClose={() => {}} />);
    expect(await screen.findByRole('button', { name: 'Ramen queso · $119.00' })).toBeDisabled();
  });

  test('con la plataforma conectada el precio lo pone ella', async () => {
    menuMock.current = { ...menuMock.current, platformSynced: { 6: { 1: '2026-11-30T10:00:00Z' } } };
    pinta(<PorQueNoCuadra open vista={cuenta()} onCabecera={() => {}} onClose={() => {}} />);
    expect(await screen.findByRole('button', { name: 'Ramen queso · $119.00' })).toBeDisabled();
    expect(screen.getByText('Lo pone Uber Eats')).toBeInTheDocument();
  });

  test('la diferencia de más se registra como promoción con quién la paga', async () => {
    const onCabecera = vi.fn();
    pinta(<PorQueNoCuadra open vista={cuenta()} onCabecera={onCabecera} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Es promoción de Uber Eats' }));
    expect(screen.getByRole('textbox', { name: 'Monto de la promoción' })).toHaveValue('9.00');
    await userEvent.click(screen.getByRole('button', { name: 'La tienda' }));
    await userEvent.click(screen.getByRole('button', { name: 'Registrar promoción' }));
    expect(onCabecera).toHaveBeenCalledWith({ discount: { amount: '9.00' }, discountAbsorbedBy: 'store' });
  });

  test('la diferencia de menos no ofrece promoción y dice qué revisar', async () => {
    pinta(<PorQueNoCuadra open vista={cuenta({ platformPortalTotal: '145.00' })} onCabecera={() => {}} onClose={() => {}} />);
    expect(await screen.findByText('Faltan $26.00: revisa los precios de Uber Eats.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Es promoción de Uber Eats' })).toBeNull();
  });

  test('una promoción registrada se cambia o se quita', async () => {
    const onCabecera = vi.fn();
    pinta(<PorQueNoCuadra open vista={cuenta({ discount: { amount: '9.00' }, discountTotal: '9.00', total: '110.00', discountAbsorbedBy: 'store' })}
      onCabecera={onCabecera} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Uber Eats' }));
    await userEvent.click(screen.getByRole('button', { name: 'Guardar promoción' }));
    expect(onCabecera).toHaveBeenCalledWith({ discount: { amount: '9.00' }, discountAbsorbedBy: 'platform' });
    await userEvent.click(screen.getByRole('button', { name: 'Quitar promoción' }));
    expect(onCabecera).toHaveBeenCalledWith({ discount: null });
  });

  test('con diez renglones, la acción del pie sigue al alcance', async () => {
    const lines = Array.from({ length: 10 }, (_, i) => linea(i, i + 1));
    menuMock.current = { ...menuMock.current, products: lines.map((l) => ({ id: l.productId, name: l.productName, price: '100', groups: [] })) };
    pinta(<PorQueNoCuadra open vista={cuenta({ lines, total: '1190.00', subtotal: '1190.00' })} onCabecera={() => {}} onClose={() => {}}
      onCobrarAsi={() => {}} />);
    // El pie va fuera de la zona con scroll: la lista crece, el pie no se mueve.
    const cobrar = await screen.findByRole('button', { name: /Cobrar así/ });
    expect(cobrar.closest('[data-testid="pie-cuadre"]')).not.toBeNull();
    expect(cobrar.closest('[data-testid="lista-cuadre"]')).toBeNull();
    expect(getComputedStyle(screen.getByTestId('lista-cuadre')).overflowY).toBe('auto');
  });

  // Revisión de código: con una promoción ya registrada, el monto sugerido es el descuento más la
  // diferencia de AHORA (antes sugería la promoción vieja y la cuenta seguía sin cuadrar).
  test('con promoción vigente y diferencia nueva, sugiere lo que la hace cuadrar', async () => {
    pinta(<PorQueNoCuadra open vista={cuenta({ discount: { amount: '18.00' }, discountTotal: '18.00', total: '101.00', discountAbsorbedBy: 'platform',
      platformPortalTotal: '111.00' })} onCabecera={() => {}} onClose={() => {}} />);
    expect(await screen.findByRole('textbox', { name: 'Monto de la promoción' })).toHaveValue('8.00');
  });

  test('un descuento de mostrador previo se suma a la diferencia', async () => {
    pinta(<PorQueNoCuadra open vista={cuenta({ discount: { amount: '5.10' }, discountTotal: '5.10', total: '113.90', platformPortalTotal: '104.70' })}
      onCabecera={() => {}} onClose={() => {}} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Es promoción de Uber Eats' }));
    expect(screen.getByRole('textbox', { name: 'Monto de la promoción' })).toHaveValue('14.30');
  });
});

describe('el total del portal mal escrito', () => {
  test('se marca y no se descarta en silencio', async () => {
    const onCabecera = vi.fn();
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: null })} onCabecera={onCabecera} onAbrir={() => {}} />);
    const campo = screen.getByRole('textbox', { name: 'Total en Uber Eats' });
    await userEvent.type(campo, 'abc{Enter}');
    expect(onCabecera).not.toHaveBeenCalled();
    expect(campo).toHaveValue('abc');
    expect(campo).toHaveAttribute('aria-invalid', 'true');
  });

  test('acepta el total copiado del portal con signo y comas', async () => {
    const onCabecera = vi.fn();
    pinta(<EncabezadoDePlataforma vista={cuenta({ platformPortalTotal: null })} onCabecera={onCabecera} onAbrir={() => {}} />);
    await userEvent.type(screen.getByRole('textbox', { name: 'Total en Uber Eats' }), '$1,269.00{Enter}');
    expect(onCabecera).toHaveBeenCalledWith({ platformPortalTotal: '1269.00' });
  });
});
