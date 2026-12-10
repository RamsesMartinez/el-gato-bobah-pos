import { render, screen, waitFor, within } from '@testing-library/react';
import { vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { Provider } from '../../components/ui/provider';
import { Text } from '@chakra-ui/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { IngresosEgresosCard, Plegable, CorteSummary, VentasDelCorte, VoidedPaymentsList, RefundsList } from './reporte';
import { TotalsTable } from './conciliacion';
import { MovementsTable, MovementsPanel, ExpensesTable } from './movimientos';
import { TablaDelCierre, DiferenciaDelCierre, DesgloseDelConteo, ArqueoDelCorte } from './arqueo';
import type { CashMovement, CashExpenseLine, MethodTotal, CorteBreakdown, CashSessionDetail, CorteSale, ConteosDelTurno, ArqueoDelCajon, VoidedPayment, SessionRefund, CashSession } from '../../api/backoffice';
import { CuentasDelCierre, BotonCerrarCaja } from './turno';
import { ControlesDelHistorico, TerminalesYPropinasDelCorte } from './reporte';
import { ManageRegistersTab } from './administrar';
import { CashPage } from './CashPage';
import { backofficeApi } from '../../api/backoffice';
import { ApiError } from '../../api/client';
import { toaster } from '../../components/ui/toaster';
import { diferenciaDelHistorico } from './historicoDeCaja';
import type { AccountItem } from '../../types/pos';
import { diferenciasDelCierre } from './cierreDeCaja';
import { money } from '../../utils/format';
import type { ResultadoDelConteo } from './conteo';

// Render con el Provider de Chakra (los componentes usan su sistema de temas).
function wrap(ui: React.ReactElement) {
  return render(<Provider>{ui}</Provider>);
}

const mov = (o: Partial<CashMovement>): CashMovement => ({
  id: 1, kind: 'entrada', amount: '0', concept: '', createdAt: new Date().toISOString(),
  userName: 'Ana', transferId: null, expenseId: null, ...o,
});

test('IngresosEgresosCard renderiza la jerarquía con Ventas y Propinas', () => {
  const breakdown: CorteBreakdown = {
    ingresos: [{ method: 'Efectivo', total: '115', items: [{ concept: 'Ventas', amount: '100' }, { concept: 'Propinas', amount: '15' }] }],
    ingresosTotal: '115',
    egresos: [{ concept: 'Gastos', amount: '20' }],
    egresosTotal: '20',
    plataformas: [],
  };
  wrap(<IngresosEgresosCard openingCash="100" breakdown={breakdown} currency="MXN" />);
  for (const label of ['Monto inicial', 'Ingresos', 'Efectivo', 'Ventas', 'Propinas', 'Egresos', 'Gastos']) {
    expect(screen.getByText(label)).toBeInTheDocument();
  }
});

test('IngresosEgresosCard no revienta si el breakdown viene incompleto (shape-drift)', () => {
  // @ts-expect-error: simula un backend viejo sin breakdown (guarda defensiva).
  wrap(<IngresosEgresosCard openingCash="0" breakdown={undefined} currency="MXN" />);
  expect(screen.getByText('Sin ingresos')).toBeInTheDocument();
  expect(screen.getByText('Sin egresos')).toBeInTheDocument();
});

test('MovementsTable excluye la salida de gasto y etiqueta los tipos', () => {
  const moves = [
    mov({ id: 1, kind: 'entrada', amount: '50', concept: 'Fondo extra' }),
    mov({ id: 2, kind: 'salida', amount: '20', concept: 'Gasto: Servilletas', expenseId: 9 }), // gasto → excluido
    mov({ id: 3, kind: 'salida', amount: '30', concept: 'Traspaso a Caja fuerte', transferId: 7 }),
    mov({ id: 4, kind: 'salida', amount: '25', concept: 'Retiro parcial' }), // salida manual
  ];
  wrap(<MovementsTable movements={moves} currency="MXN" />);
  expect(screen.getByText('Fondo extra')).toBeInTheDocument();
  expect(screen.getByText('Traspaso a Caja fuerte')).toBeInTheDocument();
  expect(screen.getByText('Retiro parcial')).toBeInTheDocument();
  expect(screen.queryByText('Gasto: Servilletas')).not.toBeInTheDocument(); // el gasto no va aquí
  // Las 3 etiquetas de tipo (movementType) se ejercitan vía el render:
  expect(screen.getByText('Entrada')).toBeInTheDocument();
  expect(screen.getByText('Salida')).toBeInTheDocument();
  expect(screen.getByText('Traspaso')).toBeInTheDocument();
});

test('TotalsTable con withTotalRow agrega la fila Total', () => {
  const totals: MethodTotal[] = [
    { methodId: 1, name: 'Efectivo', kind: 'efectivo', expected: '115', declared: '115', difference: '0', autoDeclare: false, requiresEntry: false },
    { methodId: 2, name: 'Tarjeta', kind: 'tarjeta', expected: '50', declared: '50', difference: '0', autoDeclare: true, requiresEntry: false },
  ];
  wrap(<TotalsTable totals={totals} currency="MXN" withTotalRow />);
  expect(screen.getByText('Efectivo')).toBeInTheDocument();
  expect(screen.getByText('Total')).toBeInTheDocument();
});

test('ExpensesTable muestra filas y total (o nada si vacío)', () => {
  // Cada fila es un PAGO, no un gasto: el importe es el del pago (un gasto liquidado con dos
  // medios aparece en dos renglones, posiblemente en cortes distintos).
  const exps: CashExpenseLine[] = [
    { id: 1, expenseId: 9, category: 'Insumos', supplier: 'Prov A', paymentMethod: 'Efectivo', amount: '46', currency: 'MXN', status: 'pagada' },
  ];
  const { rerender } = wrap(<ExpensesTable expenses={exps} currency="MXN" />);
  expect(screen.getByText('Insumos')).toBeInTheDocument();
  expect(screen.getByText('Total gastos')).toBeInTheDocument();
  // Vacío → no renderiza nada (ahorra espacio).
  rerender(<Provider><ExpensesTable expenses={[]} currency="MXN" /></Provider>);
  expect(screen.queryByText('Total gastos')).not.toBeInTheDocument();
});

// El subtotal por plataforma suma sus DOS métodos, y ese total no está en ningún renglón de arriba:
// es el número que se concilia contra el depósito que la plataforma manda después.
test('IngresosEgresosCard muestra el subtotal por plataforma', () => {
  const breakdown: CorteBreakdown = {
    ingresos: [
      { method: 'Uber Eats en línea', total: '270', items: [{ concept: 'Ventas', amount: '270' }] },
      { method: 'Uber Eats efectivo', total: '135', items: [{ concept: 'Ventas', amount: '135' }] },
    ],
    ingresosTotal: '405',
    egresos: [],
    egresosTotal: '0',
    plataformas: [{ platform: 'Uber Eats', total: '405' }],
  };
  wrap(<IngresosEgresosCard openingCash="0" breakdown={breakdown} currency="MXN" />);
  expect(screen.getByText('Por plataforma')).toBeInTheDocument();
  expect(screen.getByText('Uber Eats')).toBeInTheDocument();
});

// Un turno sin ventas de plataforma no muestra la sección: un encabezado vacío en el corte es una
// pregunta más que el operador se hace mientras busca un descuadre.
test('sin ventas de plataforma la sección no aparece', () => {
  const breakdown: CorteBreakdown = {
    ingresos: [{ method: 'Efectivo', total: '100', items: [{ concept: 'Ventas', amount: '100' }] }],
    ingresosTotal: '100',
    egresos: [],
    egresosTotal: '0',
    plataformas: [],
  };
  wrap(<IngresosEgresosCard openingCash="0" breakdown={breakdown} currency="MXN" />);
  expect(screen.queryByText('Por plataforma')).not.toBeInTheDocument();
});

// UN RECORTE SILENCIOSO SE LEE COMO "ESTO ES TODO".
//
// El detalle de un corte trae hasta 200 ventas. Si el corte cobró más, la pantalla tiene que decir
// cuántas hay en total: sin eso, quien revisa un arqueo concluye que faltan ventas o que sobran, y
// no tiene forma de saber cuál de las dos.
test('el detalle dice cuántas ventas hay cuando muestra solo una parte', () => {
  render(
    <Provider>
      <VentasDelCorte session={corteCon({ salesCount: 340, salesShown: 2 })} />
    </Provider>,
  );
  expect(screen.getByText(/340 ventas/)).toBeInTheDocument();
  expect(screen.getByText(/se muestran las 2 más recientes/)).toBeInTheDocument();
});

// El total del corte NO incluye canceladas, reembolsadas ni propinas, y la pantalla lo dice. Una
// cifra agregada que no declara qué incluye invita a sumarla con otra y a reportar dinero que el
// negocio no tuvo.
test('el total de las ventas del corte declara qué deja fuera', () => {
  render(
    <Provider>
      <VentasDelCorte session={corteCon({ salesCount: 2, salesShown: 2, salesTotal: '200.00' })} />
    </Provider>,
  );
  expect(screen.getByText(/sin canceladas, reembolsadas ni propinas/i)).toBeInTheDocument();
  // Spec 029: es lo VENDIDO, con lo que falta por cobrar adentro. Sin decirlo, $1,166 vendido
  // contradecía a $480 de ingresos dos renglones arriba.
  expect(screen.getByText(/importe vendido, incluye lo que falta por cobrar/i)).toBeInTheDocument();
  expect(screen.getByText('Pedidos del corte')).toBeInTheDocument();
});

// El corte ya cerrado nombra lo dado por perdido («cancelar lo que falta», 2026-10-09): es la cifra
// que cierra la resta vendido = cobrado + sin cobrar + perdido semanas después, cuando se audita.
test('el detalle de un corte cerrado nombra lo perdido', () => {
  render(
    <Provider>
      <VentasDelCorte session={{ ...corteCon({ salesCount: 1, salesShown: 1, salesTotal: '100.00' }), writtenOff: '60.00' }} />
    </Provider>,
  );
  expect(screen.getByText(/Perdido: \$60\.00 \(se canceló lo que faltaba\)/)).toBeInTheDocument();
});

// Un corte sin ventas lo dice con una frase. Una tabla con encabezados y cero renglones parece un
// error de carga, y manda a quien revisa a recargar en vez de a seguir.
test('un corte sin ventas lo dice en vez de pintar una tabla vacía', () => {
  render(
    <Provider>
      <VentasDelCorte session={corteCon({ salesCount: 0, salesShown: 0, sales: [] })} />
    </Provider>,
  );
  expect(screen.getByText(/no cobró ninguna venta/i)).toBeInTheDocument();
  expect(screen.queryByRole('table')).not.toBeInTheDocument();
});

function corteCon(over: Partial<CashSessionDetail>): CashSessionDetail {
  const ventas: CorteSale[] = [
    { id: 2, dailyNumber: 12, folioName: 'Chartreux', openedAt: '2026-09-04T19:10:00Z', status: 'entregada', serviceType: 'mostrador', total: '100.00', refund: '0.00' },
    { id: 1, dailyNumber: 11, folioName: null, openedAt: '2026-09-04T18:40:00Z', status: 'cancelada', serviceType: 'mostrador', total: '80.00', refund: '0.00' },
  ];
  return {
    id: 1, registerName: 'Caja principal', status: 'cerrada', openingCash: '0', currency: 'MXN',
    openedAt: '2026-09-04T16:00:00Z', closedAt: null, openedByName: 'Ana', closedByName: null,
    notes: null, totals: [], movements: [], expenses: [],
    breakdown: { ingresos: [], ingresosTotal: '0', egresos: [], egresosTotal: '0', plataformas: [] },
    sales: ventas, salesCount: 2, salesShown: 2, salesTotal: '100.00',
    // Los cortes anteriores a la 0066 no tienen desglose, y son la mayoría de los que existen.
    counts: null,
    drawer: null,
    ...over,
  };
}

// "EL CAMPO NO VINO" NO ES "VINO EN CERO".
//
// El front de producción sale ~7 minutos antes que el backend. En esa ventana el detalle del corte
// llega sin `sales`, y tratarlo como una lista vacía hacía que un corte que sí cobró jurara que no
// cobró nada. Una pantalla que miente sobre dinero es peor que una pantalla incompleta.
test('sin los campos del backend la sección no se dibuja, en vez de decir que no hubo ventas', () => {
  const viejo = corteCon({});
  delete (viejo as Partial<CashSessionDetail>).sales;
  delete (viejo as Partial<CashSessionDetail>).salesCount;
  const { container } = render(<Provider><VentasDelCorte session={viejo} /></Provider>);
  expect(screen.queryByText(/no cobró ninguna venta/i)).not.toBeInTheDocument();
  expect(container.querySelector('table')).toBeNull();
});


// LA DIFERENCIA SE VE ANTES DE TOCAR «CERRAR CAJA» (FR-005), Y EL CAJÓN ES UNO SOLO (spec 015).
//
// Antes de la 003 la única tabla con columna de diferencia se pintaba en el diálogo POSTERIOR al
// cierre: el operador firmaba y se enteraba después. Y hasta la 015 esa diferencia se repartía por
// método, así que un turno real quedó con «Efectivo» en $0.00 y «Didi efectivo» en −$64.80 — dos
// diferencias del mismo montón de billetes.
describe('el cierre en vivo', () => {
  const delCierre: MethodTotal[] = [
    { methodId: 1, name: 'Efectivo', kind: 'efectivo', expected: '200', declared: '0', difference: '0', autoDeclare: false, requiresEntry: false },
    { methodId: 8, name: 'Didi efectivo', kind: 'plataforma', expected: '140', declared: '0', difference: '0', autoDeclare: false, requiresEntry: false },
    { methodId: 2, name: 'Tarjeta', kind: 'tarjeta', expected: '80', declared: '0', difference: '0', autoDeclare: true, requiresEntry: false },
  ];
  // Los dos de efectivo caen en el mismo cajón: $340 esperados.
  const cajon: ArqueoDelCajon = {
    expected: '340', counted: null, difference: null, methodIds: [1, 8], requiresCount: true,
  };

  function pintaCierre(conteo: ResultadoDelConteo | null, elCajon: ArqueoDelCajon | null = cajon) {
    const diferencias = diferenciasDelCierre(delCierre, {});
    return wrap(
      <>
        <TablaDelCierre totals={delCierre} currency="MXN" declared={{}}
          onDeclared={() => {}} cajon={elCajon} conteo={conteo} onContar={() => {}}
          diferencias={diferencias} />
        <DiferenciaDelCierre diferencias={diferencias} cajon={elCajon} conteo={conteo} currency="MXN" />
      </>,
    );
  }

  test('con piezas que suman menos de lo esperado, el faltante ya está en pantalla', () => {
    // El cajón debía tener $340 y se contaron $290.
    pintaCierre({ counts: [{ denominationId: 6, pieces: 5 }], total: 290 });
    expect(screen.getByLabelText('Diferencia del cajón')).toHaveTextContent('Faltante−$50.00');
    expect(screen.getByLabelText('Diferencia del arqueo')).toHaveTextContent('Faltante−$50.00');
  });

  test('el faltante es UNO: ningún método de cajón reporta el suyo', () => {
    pintaCierre({ counts: [], total: 290 });
    for (const nombre of ['Efectivo', 'Didi efectivo']) {
      expect(screen.getByLabelText(`Diferencia de ${nombre}`)).toHaveTextContent('—');
    }
  });

  test('los métodos del cajón dicen que van al cajón, y no reusan «Automático»', () => {
    pintaCierre(null);
    // Dos renglones informativos, uno por cada método de efectivo.
    expect(screen.getAllByText('Va al cajón')).toHaveLength(2);
    // «Automático» es otra cosa: lo resuelve el servidor, no se cuenta físicamente.
    expect(screen.getAllByText('Automático')).toHaveLength(1);
    expect(screen.queryByLabelText('Declarado de Efectivo')).not.toBeInTheDocument();
  });

  test('un conteo exacto dice que el arqueo cuadra', () => {
    pintaCierre({ counts: [], total: 340 });
    expect(screen.getByLabelText('Diferencia del arqueo')).toHaveTextContent('Cuadra');
  });

  test('sin conteo no se muestra una diferencia inventada', () => {
    // Un cajón sin contar valdría cero y reportaría -$340 de faltante: es el defecto del corte de
    // $1,662, que mandó a buscar dinero que estaba en el cajón.
    pintaCierre(null);
    expect(screen.getByLabelText('Diferencia del cajón')).toHaveTextContent('—');
    expect(screen.queryByLabelText('Diferencia del arqueo')).not.toBeInTheDocument();
  });

  test('con el arqueo ciego no existe la columna «Esperado»', () => {
    // No es solo que no haya cifras: la columna entera sobra, y a 1024×600 el ancho que libera se
    // lo devuelve a lo que el operador vino a leer.
    const ciego: ArqueoDelCajon = { ...cajon, expected: null };
    const sinEsperado = delCierre.map((m) => ({ ...m, expected: null }));
    wrap(
      <TablaDelCierre totals={sinEsperado} currency="MXN" declared={{}} onDeclared={() => {}}
        cajon={ciego} conteo={null} onContar={() => {}}
        diferencias={diferenciasDelCierre(sinEsperado, {})} />,
    );
    expect(screen.queryByRole('columnheader', { name: 'Esperado' })).not.toBeInTheDocument();
    // Y el resto de la tabla sigue en pie: se puede contar.
    expect(screen.getByText('Contar efectivo')).toBeInTheDocument();
  });

  test('con el arqueo ciego no se ve el esperado ni la diferencia', () => {
    // El esperado llega en null: lo que la pantalla no debe mostrar no se le manda.
    const ciego: ArqueoDelCajon = { ...cajon, expected: null };
    pintaCierre({ counts: [], total: 290 }, ciego);
    expect(screen.getByLabelText('Diferencia del cajón')).toHaveTextContent('—');
    expect(screen.queryByLabelText('Diferencia del arqueo')).not.toBeInTheDocument();
    // Y sí se ve lo que el operador contó.
    expect(screen.getByRole('button', { name: '$290.00' })).toBeInTheDocument();
  });

  test('el cajón se cuenta desde un botón, no se teclea', () => {
    pintaCierre(null);
    expect(screen.getByText('Contar efectivo')).toBeInTheDocument();
    expect(screen.getByText('Cajón')).toBeInTheDocument();
  });

  test('con el conteo hecho, el botón muestra la cifra contada', () => {
    pintaCierre({ counts: [], total: 340 });
    expect(screen.getByRole('button', { name: '$340.00' })).toBeInTheDocument();
  });

  test('una caja sin efectivo no pinta renglón de cajón', () => {
    pintaCierre(null, null);
    expect(screen.queryByText('Cajón')).not.toBeInTheDocument();
    expect(screen.queryByText('Contar efectivo')).not.toBeInTheDocument();
  });
});

// EL DESGLOSE, QUE ES LA RAZÓN DE GUARDARLO (US3).
describe('el desglose de lo contado', () => {
  const conPiezas: ConteosDelTurno = {
    apertura: null,
    cierre: {
      total: '290', manualReason: null,
      lines: [
        { value: '100.00', isCoin: false, pieces: 2, subtotal: '200.00' },
        { value: '20.00', isCoin: false, pieces: 4, subtotal: '80.00' },
        { value: '10.00', isCoin: true, pieces: 1, subtotal: '10.00' },
      ],
    },
  };

  test('un corte contado muestra piezas y subtotal por denominación', async () => {
    wrap(<DesgloseDelConteo counts={conPiezas} currency="MXN" />);
    await userEvent.click(screen.getByText('Efectivo contado'));
    expect(screen.getByText('Al cerrar')).toBeInTheDocument();
    // La denominación se nombra como el billete ($100); el subtotal, con centavos ($80.00).
    expect(screen.getByText('$100')).toBeInTheDocument();
    expect(screen.getByText('$80.00')).toBeInTheDocument();
  });

  test('la moneda de menos de un peso se nombra en centavos', async () => {
    const cincuenta: ConteosDelTurno = {
      apertura: { total: '3.5', manualReason: null, lines: [{ value: '0.50', isCoin: true, pieces: 7, subtotal: '3.50' }] },
      cierre: null,
    };
    wrap(<DesgloseDelConteo counts={cincuenta} currency="MXN" />);
    await userEvent.click(screen.getByText('Efectivo contado'));
    expect(screen.getByText('50¢')).toBeInTheDocument();
  });

  test('un arqueo capturado a mano muestra el motivo en vez de piezas', async () => {
    const aMano: ConteosDelTurno = {
      apertura: null,
      cierre: { total: '340', manualReason: 'había un billete que no está en la lista', lines: [] },
    };
    wrap(<DesgloseDelConteo counts={aMano} currency="MXN" />);
    await userEvent.click(screen.getByText('Efectivo contado'));
    expect(screen.getByText(/había un billete que no está en la lista/)).toBeInTheDocument();
    expect(screen.queryByText('Denominación')).not.toBeInTheDocument();
  });

  // El caso de TODOS los cortes que ya existen: no se pinta nada, y menos un aviso que hable del
  // sistema. Que el corte no tenga desglose no es algo que el operador pueda accionar.
  test('un corte anterior a la funcionalidad no pinta nada', () => {
    wrap(<DesgloseDelConteo counts={null} currency="MXN" />);
    // Ni la sección, ni un aviso de que no hay desglose: es una historia del sistema que quien
    // audita no puede accionar.
    expect(screen.queryByText('Efectivo contado')).not.toBeInTheDocument();
  });

  test('un corte con los dos momentos en null tampoco', () => {
    wrap(<DesgloseDelConteo counts={{ apertura: null, cierre: null }} currency="MXN" />);
    expect(screen.queryByText('Efectivo contado')).not.toBeInTheDocument();
  });
});


// EL CORTE CERRADO TIENE QUE SEGUIR MOSTRANDO SU FALTANTE (T016).
//
// Desde la spec 015 los métodos que comparten el cajón guardan su declarado igual a su esperado, así
// que la tabla por método reporta CERO en todos. Si el arqueo del cajón no se pinta, un corte con
// faltante se lee cuadrado justo en la pantalla donde alguien audita.
describe('el arqueo en el corte cerrado', () => {
  test('un corte con faltante lo muestra, aunque la tabla por método esté en ceros', () => {
    wrap(<ArqueoDelCorte drawer={{
      expected: '340', counted: '290', difference: '-50', methodIds: [1, 8], requiresCount: false,
    }} currency="MXN" />);
    expect(screen.getByLabelText('Esperado del cajón')).toHaveTextContent('$340.00');
    expect(screen.getByLabelText('Contado del cajón')).toHaveTextContent('$290.00');
    expect(screen.getByLabelText('Diferencia del arqueo del corte')).toHaveTextContent('Faltante−$50.00');
  });

  test('un corte anterior a la feature no pinta arqueo ni inventa un cero', () => {
    wrap(<ArqueoDelCorte drawer={null} currency="MXN" />);
    expect(screen.queryByText('Arqueo del cajón')).not.toBeInTheDocument();
  });

  test('un turno abierto todavía no tiene qué mostrar', () => {
    wrap(<ArqueoDelCorte drawer={{
      expected: '340', counted: null, difference: null, methodIds: [1], requiresCount: true,
    }} currency="MXN" />);
    expect(screen.queryByText('Arqueo del cajón')).not.toBeInTheDocument();
  });
});

// ---- Pagos devueltos (spec 027) ----

const devuelto = (o: Partial<VoidedPayment>): VoidedPayment => ({
  method: 'Tarjeta', amount: '120', tip: '0', orderFolio: 'Mesa 3 #14', voidedBy: 'Ana',
  voidedAt: '2026-10-08T20:15:00Z', reason: 'Se cobró a la tarjeta equivocada', ...o,
});

test('VoidedPaymentsList lista método, monto, folio, quién y por qué', () => {
  wrap(<VoidedPaymentsList payments={[devuelto({})]} currency="MXN" zona="America/Mexico_City" />);
  expect(screen.getByText('Pagos devueltos')).toBeInTheDocument();
  expect(screen.getByText('Tarjeta')).toBeInTheDocument();
  expect(screen.getByText('$120.00')).toBeInTheDocument();
  expect(screen.getByText(/Mesa 3 #14/)).toBeInTheDocument();
  expect(screen.getByText(/Ana/)).toBeInTheDocument();
  expect(screen.getByText(/Se cobró a la tarjeta equivocada/)).toBeInTheDocument();
  expect(screen.getByText(/02:15/)).toBeInTheDocument();
});

// Un turno sin devoluciones es el caso normal: una sección vacía le quita alto a la tableta y
// sugiere que algo se devolvió. Y un backend viejo que no manda el campo no debe tumbar la caja.
test('VoidedPaymentsList no pinta nada sin devoluciones, ni con el campo ausente', () => {
  const { rerender } = wrap(<VoidedPaymentsList payments={[]} currency="MXN" />);
  expect(screen.queryByText('Pagos devueltos')).not.toBeInTheDocument();
  rerender(<Provider><VoidedPaymentsList payments={undefined} currency="MXN" /></Provider>);
  expect(screen.queryByText('Pagos devueltos')).not.toBeInTheDocument();
  expect(screen.queryByRole('list', { name: 'Pagos devueltos' })).not.toBeInTheDocument();
});

// El pago devuelto NO es una salida de caja ni dinero del turno: si la lista trajera un total,
// invitaría a restarlo (o sumarlo) del esperado, que ya lo excluye en el servidor.
test('VoidedPaymentsList no suma: sin renglón de total aunque haya varios', () => {
  wrap(<VoidedPaymentsList payments={[devuelto({ amount: '100' }), devuelto({ amount: '50', method: 'Efectivo' })]} currency="MXN" />);
  expect(screen.queryByText(/total/i)).not.toBeInTheDocument();
  expect(screen.queryByText('$150')).not.toBeInTheDocument();
});

test('VoidedPaymentsList muestra la propina devuelta cuando la hubo', () => {
  wrap(<VoidedPaymentsList payments={[devuelto({ tip: '15' })]} currency="MXN" />);
  expect(screen.getByText(/propina \$15\b/)).toBeInTheDocument();
});

// En 600 px de alto, una lista que crece sin tope empuja fuera la tabla del cierre.
test('VoidedPaymentsList acota su alto en dvh para no empujar el cierre fuera de la pantalla', () => {
  const muchos = Array.from({ length: 30 }, (_, i) => devuelto({ orderFolio: `#${i + 1}` }));
  wrap(<VoidedPaymentsList payments={muchos} currency="MXN" />);
  const lista = screen.getByRole('list', { name: 'Pagos devueltos' });
  const estilo = getComputedStyle(lista);
  expect(estilo.maxHeight).toMatch(/dvh/);
  expect(estilo.overflowY).toBe('auto');
});

// ---------------------------------------------------------------------------------------------
// CERRAR CAJA CON CUENTAS VIVAS (spec 030, US8; lienzo V2-7).
// ---------------------------------------------------------------------------------------------

const viva = (over: Partial<AccountItem> & { key: string }): AccountItem => ({
  kind: 'order', draftId: null, orderId: 2, number: 2, folioName: 'Bosque de Noruega', state: 'delivered_owes',
  group: 'delivered_owes', kitchenReady: false, platformId: null, serviceType: 'mostrador', customerName: null,
  openedAt: '2026-10-08T15:01:00Z', updatedAt: '2026-10-08T15:01:00Z', businessDate: '2026-10-08',
  total: '195.00', paid: '0.00', outstanding: '195.00', lineCount: 3, pendingDraftId: null, pendingCount: 0,
  closedWithPending: false, ...over,
});

describe('las cuentas vivas en el cierre', () => {
  const VIVAS = [
    viva({ key: 'o:2' }),
    viva({ key: 'd:a', kind: 'draft', draftId: 'a', draftVersion: 3, orderId: null, number: null, folioName: 'Levkoy', state: 'capturing', group: 'capturing', total: '74.00', outstanding: '74.00' }),
  ];

  test('lo que bloquea va arriba y «Abrir» lleva a su cuenta', async () => {
    const onAbrir = vi.fn();
    wrap(<CuentasDelCierre pending={[{ number: 1, name: 'Khao Manee', id: 11 }]} cuentas={[]} onAbrir={onAbrir} onDescartar={vi.fn()} />);
    expect(screen.getByText(/Falta entregar 1 pedido/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Abrir Khao Manee' }));
    expect(onAbrir).toHaveBeenCalledWith('/pos?pedido=11');
  });

  // «Falta entregar 3 pedidos» sin montos obligaba a abrir cada uno (validación como usuario nuevo).
  test('cada pedido que falta entregar dice de cuánto es', () => {
    wrap(<CuentasDelCierre pending={[{ number: 1, name: 'Khao Manee', id: 11, total: '165.00' }]} cuentas={[]} onAbrir={vi.fn()} onDescartar={vi.fn()} />);
    expect(screen.getByText('$165.00')).toBeInTheDocument();
  });

  // Las que deben y las que se capturan NO bloquean (D-10): van plegadas, para no empujar el botón
  // de cerrar fuera de la pantalla de 600 px.
  test('las que no bloquean van en una sección plegada con su conteo', async () => {
    wrap(<CuentasDelCierre pending={[]} cuentas={VIVAS} onAbrir={vi.fn()} onDescartar={vi.fn()} />);
    const plegada = screen.getByRole('button', { name: /Cuentas pendientes \(2\)/ });
    expect(screen.queryByText('Levkoy')).toBeNull();
    await userEvent.click(plegada);
    expect(screen.getByText('Levkoy')).toBeInTheDocument();
    expect(screen.getByText('Bosque de Noruega')).toBeInTheDocument();
  });

  // Spec 089: el cierre nombra cada cuenta con lo que le falta, igual que Vender.
  test('cada cuenta pendiente dice lo que le falta, con el mismo texto que Vender', async () => {
    wrap(<CuentasDelCierre pending={[]} cuentas={VIVAS} onAbrir={vi.fn()} onDescartar={vi.fn()} />);
    await userEvent.click(screen.getByRole('button', { name: /Cuentas pendientes/ }));
    // Sin la cifra: el monto ya va a la derecha del renglón (revisión de la 089).
    expect(screen.getByText('#2 · Falta cobrar')).toBeInTheDocument();
    expect(screen.getByText('Sin enviar')).toBeInTheDocument();
    expect(screen.queryByText(/Entregada · debe|Capturando/)).toBeNull();
  });

  // Pedido 478 (7-nov-2026): cobrado y entregado, con algo «Nuevo» colgando. La fila decía «Cerrada»
  // y $0, y el equipo creyó que eso no lo dejaba cerrar y pidió soporte.
  test('un pedido cerrado con algo sin mandar dice cuántos productos y no un saldo de $0', async () => {
    const cerrada = viva({ key: 'o:478', orderId: 478, number: 12, folioName: 'Ural Rex', state: 'closed_with_new',
      group: 'capturing', total: '75.00', paid: '75.00', outstanding: '0.00', pendingCount: 2, closedWithPending: true });
    wrap(<CuentasDelCierre pending={[]} cuentas={[cerrada]} onAbrir={vi.fn()} onDescartar={vi.fn()} />);
    await userEvent.click(screen.getByRole('button', { name: /Cuentas pendientes/ }));
    expect(screen.getByText('2 sin mandar')).toBeInTheDocument();
    expect(screen.queryByText('$0')).toBeNull();
  });

  test('«No impiden cerrar» se sigue leyendo con la sección abierta', async () => {
    wrap(<CuentasDelCierre pending={[]} cuentas={VIVAS} onAbrir={vi.fn()} onDescartar={vi.fn()} />);
    expect(screen.getByText(/No impiden cerrar/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Cuentas pendientes/ }));
    expect(screen.getByText(/No impiden cerrar/)).toBeInTheDocument();
  });

  test('«Abrir» y «Descartar» miden 44 px, van separados, y solo se descarta lo que se captura', async () => {
    const onAbrir = vi.fn();
    wrap(<CuentasDelCierre pending={[]} cuentas={VIVAS} onAbrir={onAbrir} onDescartar={vi.fn()} />);
    await userEvent.click(screen.getByRole('button', { name: /Cuentas pendientes/ }));
    const abrir = screen.getByRole('button', { name: 'Abrir Levkoy' });
    const descartar = screen.getByRole('button', { name: 'Descartar Levkoy' });
    expect(parseInt(getComputedStyle(abrir).minHeight, 10)).toBeGreaterThanOrEqual(44);
    expect(parseInt(getComputedStyle(descartar).minHeight, 10)).toBeGreaterThanOrEqual(44);
    expect(abrir.parentElement).not.toBe(descartar.parentElement);
    expect(screen.queryByRole('button', { name: 'Descartar Bosque de Noruega' })).toBeNull();
    await userEvent.click(abrir);
    expect(onAbrir).toHaveBeenCalledWith('/pos?cuenta=a');
    await userEvent.click(screen.getByRole('button', { name: 'Abrir Bosque de Noruega' }));
    expect(onAbrir).toHaveBeenLastCalledWith('/pos?pedido=2');
  });

  test('«Descartar» pregunta en una hoja de la app antes de descartar', async () => {
    const onDescartar = vi.fn();
    const confirmar = vi.spyOn(window, 'confirm');
    wrap(<CuentasDelCierre pending={[]} cuentas={VIVAS} onAbrir={vi.fn()} onDescartar={onDescartar} />);
    await userEvent.click(screen.getByRole('button', { name: /Cuentas pendientes/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Descartar Levkoy' }));
    expect(onDescartar).not.toHaveBeenCalled();
    await userEvent.click(await screen.findByRole('button', { name: 'Descartar' }));
    expect(onDescartar).toHaveBeenCalledWith('a', 3);
    expect(confirmar).not.toHaveBeenCalled();
  });

  // NO HAY FIADOS (decisión del dueño, 2026-10-09): un entregado que debe bloquea el cierre. La
  // lista sale de `owing`, el mismo predicado que la guardia del servidor.
  describe('los entregados que deben', () => {
    const DEBEN = [
      { id: 5, number: 5, name: 'Persa', total: '120.00', paid: '0.00' },
      { id: 6, number: 6, name: '', total: '80.00', paid: '30.00' },
    ];

    test('bloquean arriba, con lo que debe cada uno', () => {
      wrap(<CuentasDelCierre pending={[]} owing={DEBEN} cuentas={[]} onAbrir={vi.fn()} onDescartar={vi.fn()} onCancelar={vi.fn()} />);
      expect(screen.getByText(/Falta cobrar 2 pedidos/)).toBeInTheDocument();
      expect(screen.getByText(/no cierra hasta que se cobren o se cancelen/)).toBeInTheDocument();
      expect(screen.getByText('$120.00')).toBeInTheDocument();
      expect(screen.getByText('$50.00')).toBeInTheDocument();
    });

    test('«Cobrar» lleva a su cuenta y mide 44 px', async () => {
      const onAbrir = vi.fn();
      wrap(<CuentasDelCierre pending={[]} owing={DEBEN} cuentas={[]} onAbrir={onAbrir} onDescartar={vi.fn()} onCancelar={vi.fn()} />);
      const cobrar = screen.getByRole('button', { name: 'Cobrar Persa' });
      expect(parseInt(getComputedStyle(cobrar).minHeight, 10)).toBeGreaterThanOrEqual(44);
      await userEvent.click(cobrar);
      expect(onAbrir).toHaveBeenCalledWith('/pos?pedido=5');
    });

    test('«Cancelar» pide el motivo en una hoja y solo existe si no hay pagos', async () => {
      const onCancelar = vi.fn();
      wrap(<CuentasDelCierre pending={[]} owing={DEBEN} cuentas={[]} onAbrir={vi.fn()} onDescartar={vi.fn()} onCancelar={onCancelar} />);
      expect(screen.queryByRole('button', { name: 'Cancelar #6' })).toBeNull();
      const cancelar = screen.getByRole('button', { name: 'Cancelar Persa' });
      expect(parseInt(getComputedStyle(cancelar).minHeight, 10)).toBeGreaterThanOrEqual(44);
      expect(cancelar.parentElement).not.toBe(screen.getByRole('button', { name: 'Cobrar Persa' }).parentElement);
      await userEvent.click(cancelar);
      expect(onCancelar).not.toHaveBeenCalled();
      await userEvent.type(await screen.findByRole('textbox', { name: 'Motivo' }), 'se fue sin pagar');
      await userEvent.click(screen.getByRole('button', { name: 'Cancelar pedido' }));
      expect(onCancelar).toHaveBeenCalledWith(5, 'se fue sin pagar');
    });

    // Opción A del dueño (2026-10-09): el pagado a medias cuyo cliente se fue da por perdido el resto.
    test('«Cancelar lo que falta» en el pagado a medias, con motivo', async () => {
      const onCancelarResto = vi.fn();
      wrap(<CuentasDelCierre pending={[]} owing={DEBEN} cuentas={[]} onAbrir={vi.fn()} onDescartar={vi.fn()}
        onCancelar={vi.fn()} onCancelarResto={onCancelarResto} />);
      expect(screen.queryByRole('button', { name: 'Cancelar lo que falta de Persa' })).toBeNull();
      const resto = screen.getByRole('button', { name: 'Cancelar lo que falta de #6' });
      expect(parseInt(getComputedStyle(resto).minHeight, 10)).toBeGreaterThanOrEqual(44);
      await userEvent.click(resto);
      // Dice cuánto se pierde y que lo cobrado se queda, antes de confirmar (dueño, 2026-10-09).
      expect(await screen.findByText(/Se dan por perdidos \$50\.00\. Lo cobrado \(\$30\.00\) se queda como venta/)).toBeInTheDocument();
      await userEvent.type(await screen.findByRole('textbox', { name: 'Motivo' }), 'se fue sin pagar');
      await userEvent.click(screen.getByRole('button', { name: 'Cancelar lo que falta' }));
      expect(onCancelarResto).toHaveBeenCalledWith(6, 'se fue sin pagar');
    });

    test('un entregado que debe no se lista dos veces', async () => {
      wrap(<CuentasDelCierre pending={[]} owing={[{ id: 2, number: 2, name: 'Bosque de Noruega', total: '195.00', paid: '0.00' }]}
        cuentas={VIVAS} onAbrir={vi.fn()} onDescartar={vi.fn()} onCancelar={vi.fn()} />);
      expect(screen.getByRole('button', { name: /Cuentas pendientes \(1\)/ })).toBeInTheDocument();
    });
  });

  test('sin nada vivo no pinta nada', () => {
    wrap(<CuentasDelCierre pending={[]} cuentas={[]} onAbrir={vi.fn()} onDescartar={vi.fn()} />);
    expect(screen.queryByText(/Falta entregar|Cuentas pendientes/)).toBeNull();
  });
});

describe('«Cerrar caja» confirma en una hoja de la app', () => {
  test('pregunta y solo cierra al confirmar, sin confirm() del navegador', async () => {
    const onCerrar = vi.fn();
    const confirmar = vi.spyOn(window, 'confirm');
    wrap(<BotonCerrarCaja nombre="Caja principal" disabled={false} loading={false} onCerrar={onCerrar} />);
    await userEvent.click(screen.getByRole('button', { name: 'Cerrar caja' }));
    expect(onCerrar).not.toHaveBeenCalled();
    expect(await screen.findByText('¿Cerrar «Caja principal»?')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Volver' }));
    expect(onCerrar).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await userEvent.click(screen.getByRole('button', { name: 'Cerrar caja' }));
    const hoja = await screen.findByRole('dialog');
    await userEvent.click(within(hoja).getByRole('button', { name: 'Cerrar caja' }));
    expect(onCerrar).toHaveBeenCalledTimes(1);
    expect(confirmar).not.toHaveBeenCalled();
  });
});

// «TOTAL DIF.» DICE LO MISMO QUE EL HISTÓRICO (spec 031, D13).
//
// LA FILA TOTAL DE LA CONCILIACIÓN NO MEZCLA EL CAJÓN (#290).
//
// Sumaba la diferencia del cajón solo en la columna Diferencia: un corte con el cajón $200 corto
// salía «Sistema $2,500 = Declarado $2,500, Dif. −$200» en el mismo renglón, y quien lo leía no
// sabía cuál de las tres cifras creer. El cajón se lee en el arqueo; el efectivo dice «ver arqueo» y
// la fila Total es solo lo que se concilia aquí.
test('el efectivo dice «ver arqueo» y la fila Total no suma el cajón', () => {
  const totals: MethodTotal[] = [
    { methodId: 1, name: 'Efectivo', kind: 'efectivo', expected: '2000', declared: '2000', difference: '0', autoDeclare: false, requiresEntry: false },
    { methodId: 2, name: 'Tarjeta', kind: 'tarjeta', expected: '500', declared: '490', difference: '-10', autoDeclare: false, requiresEntry: true },
  ];
  wrap(<TotalsTable totals={totals} currency="MXN" withTotalRow drawerMethodIds={[1]}
    difference={{ drawer: '-200', otherMethods: '-10', total: '-210', drawerCovered: true }} />);
  const efectivo = screen.getByText('Efectivo').closest('tr') as HTMLElement;
  expect(within(efectivo).getByText('ver arqueo')).toBeInTheDocument();
  const fila = screen.getByText('Total sin el cajón').closest('tr') as HTMLElement;
  expect(within(fila).getByText('$500.00')).toBeInTheDocument();
  expect(within(fila).getByText('$490.00')).toBeInTheDocument();
  expect(within(fila).getByLabelText('Diferencia de la conciliación')).toHaveTextContent('Faltante−$10.00');
});

const devolucion = (o: Partial<SessionRefund>): SessionRefund => ({
  method: 'Tarjeta débito', amount: '300', tip: '0', orderFolio: '#12', fromDrawer: false,
  refundedBy: 'Ana', refundedAt: new Date().toISOString(), reason: 'No llegó', ...o,
});

// LAS DEVOLUCIONES DEL TURNO SE VEN, PLEGADAS (spec 031, D6/D7).
//
// Sin la lista, una devolución por tarjeta solo se notaba como un esperado más bajo; plegada para no
// empujar fuera de los 600 px de la tableta la tabla donde se declara el cierre.
test('la lista de devoluciones va plegada con su contador y se abre con un toque', async () => {
  wrap(<RefundsList refunds={[devolucion({}), devolucion({ method: 'Efectivo', amount: '40', fromDrawer: true })]} currency="MXN" />);
  const boton = screen.getByRole('button', { name: /Devoluciones \(2\)/ });
  expect(screen.queryByText('Tarjeta débito')).not.toBeInTheDocument();
  await userEvent.click(boton);
  expect(screen.getByText('Tarjeta débito')).toBeInTheDocument();
  expect(screen.getByText('salió del cajón')).toBeInTheDocument();
});

test('sin devoluciones la lista no se pinta', () => {
  wrap(<RefundsList refunds={[]} currency="MXN" />);
  expect(screen.queryByRole('button', { name: /Devoluciones/ })).not.toBeInTheDocument();
});

// UN CONCEPTO QUE RESTA SE LEE COMO RESTA: «Devoluciones» va en rojo, no en el gris de los ingresos.
test('el concepto Devoluciones del desglose se pinta como resta', () => {
  const breakdown: CorteBreakdown = {
    ingresos: [{ method: 'Tarjeta débito', total: '200', items: [{ concept: 'Ventas', amount: '500' }, { concept: 'Devoluciones', amount: '-300' }] }],
    ingresosTotal: '200', egresos: [], egresosTotal: '0', plataformas: [],
  };
  wrap(<IngresosEgresosCard openingCash="0" breakdown={breakdown} currency="MXN" />);
  const monto = screen.getByText(/-\$300/);
  expect(monto).toHaveAttribute('data-negative', 'true');
});

// ---- Spec 029: el corte en la tableta ----

// Un medio en negativo sin explicación deja al cajero buscando un faltante que no existe.
test('un medio en negativo trae la nota que lo explica', () => {
  const breakdown: CorteBreakdown = {
    ingresos: [{ method: 'Tarjeta débito', total: '-300', items: [{ concept: 'Devoluciones', amount: '-300' }],
      note: 'Negativo porque se devolvió dinero de ventas cobradas en otro turno.' }],
    ingresosTotal: '-300', egresos: [], egresosTotal: '0', plataformas: [],
  };
  wrap(<IngresosEgresosCard openingCash="0" breakdown={breakdown} currency="MXN" />);
  expect(screen.getByText(/se devolvió dinero de ventas cobradas en otro turno/)).toBeInTheDocument();
});

// El concepto se cortaba a 220 px con ancho de sobra: «Devolución: Producto en mal est…».
test('el concepto de un movimiento no se corta a un ancho fijo', () => {
  wrap(<MovementsTable movements={[mov({ concept: 'Devolución: Producto en mal estado' })]} currency="MXN" />);
  expect(getComputedStyle(screen.getByText('Devolución: Producto en mal estado')).maxWidth).not.toBe('220px');
});

// La lista ya va plegada: abierta, un scroll propio de 3.5 renglones dentro de una página que ya
// hace scroll obliga a adivinar cuál de los dos mover.
test('la lista de devoluciones abierta no tiene scroll propio', async () => {
  const muchas = Array.from({ length: 12 }, (_, i) => devolucion({ orderFolio: `#${i + 1}` }));
  wrap(<RefundsList refunds={muchas} currency="MXN" />);
  await userEvent.click(screen.getByRole('button', { name: /Devoluciones \(12\)/ }));
  const lista = screen.getByRole('list', { name: 'Devoluciones' });
  expect(getComputedStyle(lista).overflowY).not.toBe('auto');
});

// Todo control tocable mide al menos 44 px (constitución, restricciones del producto).
test('los plegables del corte miden 44 px', () => {
  wrap(<Plegable title="Efectivo contado"><Text>x</Text></Plegable>);
  expect(getComputedStyle(screen.getByRole('button', { name: /Efectivo contado/ })).minHeight).toBe('44px');
});

test('el formulario de movimientos de efectivo mide 44 px', async () => {
  const qc = new QueryClient();
  const sesion = { registerId: 1, currency: 'MXN', movements: [] } as unknown as CashSession;
  render(<QueryClientProvider client={qc}><Provider><MovementsPanel session={sesion} /></Provider></QueryClientProvider>);
  await userEvent.click(screen.getByRole('button', { name: /Entrada/ }));
  for (const campo of [screen.getByPlaceholderText('Monto'), screen.getByPlaceholderText(/Concepto/)]) {
    expect(getComputedStyle(campo).minHeight).toBe('44px');
  }
});

// UNA SALIDA SIN CONCEPTO NO SE GUARDA (spec 032, punto 3): el concepto se elige de la lista, no se
// teclea suelto, y la salida viaja con su id.
test('la salida pide el concepto de la lista y lo manda por id', async () => {
  const { backofficeApi } = await import('../../api/backoffice');
  vi.spyOn(backofficeApi, 'cashConcepts').mockResolvedValue({ items: [{ id: 7, name: 'Hielo', categoryId: null, categoryName: null, supplierId: null, supplierName: null }] });
  const registrar = vi.spyOn(backofficeApi, 'cashMovement').mockResolvedValue({} as CashSession);
  const qc = new QueryClient();
  const sesion = { registerId: 1, currency: 'MXN', movements: [] } as unknown as CashSession;
  render(<QueryClientProvider client={qc}><Provider><MovementsPanel session={sesion} /></Provider></QueryClientProvider>);
  await userEvent.type(screen.getByPlaceholderText('Monto'), '45');
  expect(screen.getByRole('button', { name: 'Registrar' })).toBeDisabled();
  expect(screen.queryByPlaceholderText(/Concepto/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: /Concepto de la salida/ }));
  await userEvent.click(await screen.findByRole('button', { name: /Hielo/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Registrar' }));
  expect(registrar).toHaveBeenCalledWith(1, { kind: 'salida', amount: 45, conceptId: 7 });
});

// «Corregir» aparece solo en una salida capturada a mano que no se ha corregido (EB-16).
test('MovementsTable ofrece Corregir solo en salidas a mano sin corregir', () => {
  const onCorregir = vi.fn();
  wrap(<MovementsTable onCorregir={onCorregir} currency="MXN" movements={[
    mov({ id: 1, kind: 'salida', amount: '10', concept: 'Hielo' }),
    mov({ id: 2, kind: 'salida', amount: '20', concept: 'Basura', reversed: true }),
    mov({ id: 3, kind: 'salida', amount: '30', concept: 'Traspaso', transferId: 4 }),
    mov({ id: 4, kind: 'reverso', amount: '20', concept: 'Corrección: Basura', reversesId: 2 }),
  ]} />);
  expect(screen.getAllByRole('button', { name: 'Corregir' })).toHaveLength(1);
  expect(screen.getByText('Corrección')).toBeInTheDocument();
});

// La salida de caja de una devolución se llama Devolución, igual que en el desglose: decía «Salida»
// mientras el desglose ya no la contaba en «Salidas de efectivo».
test('la salida de caja de una devolución se etiqueta Devolución', () => {
  wrap(<MovementsTable movements={[mov({ kind: 'salida', amount: '73', concept: 'Devolución: Cliente se fue', isRefund: true })]} currency="MXN" />);
  expect(screen.getByText('Devolución')).toBeInTheDocument();
  expect(screen.queryByText('Salida')).not.toBeInTheDocument();
});

// Un turno abierto no tiene nada declarado: una conciliación con «Declarado $0 · Dif. $0» se lee
// como un corte cuadrado.
test('el detalle de un turno abierto no pinta la conciliación', () => {
  const totals: MethodTotal[] = [
    { methodId: 1, name: 'Efectivo', kind: 'efectivo', expected: '800', declared: '0', difference: '0', autoDeclare: false, requiresEntry: false },
  ];
  const data = { openingCash: '500', currency: 'MXN', breakdown: { ingresos: [], ingresosTotal: '0', egresos: [], egresosTotal: '0', plataformas: [] },
    totals, movements: [], expenses: [] };
  render(<QueryClientProvider client={new QueryClient()}><Provider><CorteSummary data={data} abierto /></Provider></QueryClientProvider>);
  expect(screen.queryByText(/Conciliación/)).not.toBeInTheDocument();
});

// EL HISTÓRICO DE CAJA SE PAGINA (auditoría): solo traía los 50 cortes más recientes y uno más viejo
// no se podía abrir desde la pantalla. La paginación va abajo, junto a «N cortes» (spec 103), y mide 44 px.
describe('la paginación del histórico de cortes', () => {
  const base = { page: 0, total: 55, pageSize: 20, onPage: vi.fn() };

  test('dice cuántos cortes, en qué página va y llega a la última, donde está el corte más viejo', async () => {
    const onPage = vi.fn();
    wrap(<ControlesDelHistorico {...base} page={1} onPage={onPage} />);
    expect(screen.getByText('55 cortes')).toBeInTheDocument();
    expect(screen.getByText('Página 2 de 3')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Página siguiente' }));
    expect(onPage).toHaveBeenCalledWith(2);
    await userEvent.click(screen.getByRole('button', { name: 'Página anterior' }));
    expect(onPage).toHaveBeenCalledWith(0);
  });

  test('en la primera no retrocede y en la última no avanza', () => {
    const { unmount } = wrap(<ControlesDelHistorico {...base} page={0} />);
    expect(screen.getByRole('button', { name: 'Página anterior' })).toBeDisabled();
    unmount();
    wrap(<ControlesDelHistorico {...base} page={2} />);
    expect(screen.getByRole('button', { name: 'Página siguiente' })).toBeDisabled();
  });

  test('los botones miden 44 px y no hay select nativo', () => {
    const { container } = wrap(<ControlesDelHistorico {...base} />);
    for (const b of screen.getAllByRole('button')) {
      expect(parseInt(getComputedStyle(b).minHeight, 10)).toBeGreaterThanOrEqual(44);
    }
    expect(container.querySelector('select')).toBeNull();
  });
});

// EL PERIODO DEL HISTÓRICO (spec 103): el selector común, arranque en el mes en curso, «Todos» en vez
// de «Quitar fechas», y la liga del correo del cierre (`?desde&hasta`) abre ese periodo.
describe('el periodo del histórico de cortes', () => {
  const hoy = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Mexico_City' });
  async function pintar(entrada: string) {
    const { MemoryRouter } = await import('react-router');
    const { HistoryTab } = await import('./reporte');
    const historial = vi.spyOn(backofficeApi, 'cashHistory').mockResolvedValue({ items: [], total: 0 } as never);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={qc}><Provider><MemoryRouter initialEntries={[entrada]}>
      <HistoryTab corteId={null} onCorte={vi.fn()} />
    </MemoryRouter></Provider></QueryClientProvider>);
    return historial;
  }
  afterEach(() => vi.restoreAllMocks());

  test('arranca en el mes en curso del negocio', async () => {
    const historial = await pintar('/caja/historico');
    await waitFor(() => expect(historial).toHaveBeenCalledWith(expect.objectContaining({ from: `${hoy().slice(0, 8)}01`, to: hoy() })));
  });

  test('la liga del correo abre en «Rango» con ese día', async () => {
    const historial = await pintar('/caja/historico?desde=2026-11-03&hasta=2026-11-03');
    await waitFor(() => expect(historial).toHaveBeenCalledWith(expect.objectContaining({ from: '2026-11-03', to: '2026-11-03' })));
    expect(await screen.findByRole('button', { name: 'Rango' })).toHaveAttribute('aria-pressed', 'true');
  });

  // Una liga mal escrita no cae en silencio al mes: se abre en «Rango» y dice qué está mal.
  test('una liga con una fecha que no existe no consulta y lo dice', async () => {
    const historial = await pintar('/caja/historico?desde=2026-02-31&hasta=2026-03-01');
    expect(await screen.findByText('Esa fecha no existe. Revísala.')).toBeInTheDocument();
    expect(historial).not.toHaveBeenCalledWith(expect.objectContaining({ from: '2026-02-31' }));
  });

  // Revisión de código de la 103: un mes fuera de 1–12 o un texto tumbaban la pantalla al pintar la
  // fecha en el botón.
  test.each(['2026-13-01', 'ayer'])('una liga con «%s» no tumba la pantalla', async (malo) => {
    const historial = await pintar(`/caja/historico?desde=${malo}&hasta=2026-03-01`);
    expect(await screen.findByText('Esa fecha no existe. Revísala.')).toBeInTheDocument();
    expect(historial).not.toHaveBeenCalledWith(expect.objectContaining({ from: malo }));
  });

  test('«Todos» vuelve a todos los cortes', async () => {
    const historial = await pintar('/caja/historico');
    await userEvent.click(await screen.findByRole('button', { name: 'Todos' }));
    await waitFor(() => expect(historial).toHaveBeenLastCalledWith(expect.objectContaining({ from: '', to: '' })));
  });
});

// La propina entregada sale del cajón pero no es una salida del negocio: se nombra aparte (spec 032).
test('MovementsTable etiqueta la propina entregada como Propina, no como Salida', () => {
  wrap(<MovementsTable movements={[mov({ id: 9, kind: 'propina', amount: '62', concept: 'Propina a Ana' })]} currency="MXN" />);
  expect(screen.getByText('Propina')).toBeInTheDocument();
  expect(screen.queryByText('Salida')).not.toBeInTheDocument();
});

// Histórico → Ver de un corte cerrado: lo que el turno abierto mostraba de terminales y propinas.
// Un faltante de $2 en una terminal no se veía en ningún lado una vez cerrado el turno.
test('el corte cerrado muestra declarado, esperado y diferencia por terminal y las propinas', () => {
  wrap(<TerminalesYPropinasDelCorte currency="MXN" session={{
    terminalCounts: [{ terminalId: 3, name: 'Terminal B', expected: '250', declared: '248', difference: '-2' }],
    tipsPaidOut: '40', cardTipsPaidInCash: '15', tipsCarriedOver: '12.40',
  }} />);
  const fila = screen.getByText('Terminal B').closest('tr') as HTMLElement;
  expect(within(fila).getByText('$248.00')).toBeInTheDocument();
  expect(within(fila).getByText('$250.00')).toBeInTheDocument();
  expect(within(fila).getByText('−$2.00')).toBeInTheDocument();
  expect(screen.getByText(/Propinas entregadas/).closest('tr')?.textContent).toContain('$40');
  expect(screen.getByText(/Se quedó en caja/).closest('tr')?.textContent).toContain('$12.40');
  expect(screen.getByText(/tarjeta pagada en efectivo/).closest('tr')?.textContent).toContain('$15');
});

// Si alguien corrigió la terminal de un pago después del arqueo (spec 036), lo firmado no cambia y
// el corte lo dice terminal por terminal. Sin el aviso, el faltante de Terminal A real seguiría
// viéndose como faltante aunque el dinero ya esté en Terminal B.
test('el corte cerrado avisa qué terminal cambió después del arqueo, y solo esa', () => {
  wrap(<TerminalesYPropinasDelCorte currency="MXN" session={{
    terminalCounts: [
      { terminalId: 2, name: 'Terminal A', expected: '250', declared: '0', difference: '-250', expectedNow: '0', differenceNow: '0' },
      { terminalId: 3, name: 'Terminal B', expected: '0', declared: '0', difference: '0', expectedNow: '250', differenceNow: '-250' },
      { terminalId: 4, name: 'Clip', expected: '50', declared: '50', difference: '0', expectedNow: '50', differenceNow: '0' },
    ],
  }} />);
  const avisos = screen.getAllByRole('status').map((n) => n.textContent);
  expect(avisos).toEqual([
    'Terminal A: el esperado pasó de $250.00 a $0.00 después del arqueo. Diferencia ahora: $0.00',
    'Terminal B: el esperado pasó de $0.00 a $250.00 después del arqueo. Diferencia ahora: -$250.00',
  ]);
});

test('un backend sin «expectedNow» no inventa avisos', () => {
  wrap(<TerminalesYPropinasDelCorte currency="MXN" session={{
    terminalCounts: [{ terminalId: 3, name: 'Terminal B', expected: '250', declared: '248', difference: '-2' }],
  }} />);
  expect(screen.queryByRole('status')).toBeNull();
});

test('sin terminales arqueadas ni propinas, el corte no agrega la sección', () => {
  const { container } = wrap(<TerminalesYPropinasDelCorte currency="MXN" session={{
    terminalCounts: [], tipsPaidOut: '0', cardTipsPaidInCash: '0', tipsCarriedOver: '0',
  }} />);
  expect(container.textContent).not.toMatch(/Terminales|Propinas/);
});

// Spec 035 (Maquetas: «Hoja de cierre», A). El retiro no es una salida del negocio: se nombra
// «Retiro» con quién se lo llevó, y la confirmación del cierre lo dice antes de volverlo definitivo.
describe('retiro al cierre', () => {
  test('el movimiento de retiro se nombra «Retiro» y dice quién se lo llevó', () => {
    wrap(<MovementsTable movements={[mov({ id: 9, kind: 'retiro', amount: '4300', concept: 'Retiro al cierre', recipientName: 'Luis' })]} currency="MXN" />);
    expect(screen.getByText('Retiro')).toBeInTheDocument();
    expect(screen.queryByText('Salida')).toBeNull();
    expect(screen.getByText(/Retiro al cierre · Luis/)).toBeInTheDocument();
  });

  test('la hoja de «¿Cerrar caja?» muestra el resumen del retiro', async () => {
    wrap(<BotonCerrarCaja nombre="Caja principal" disabled={false} loading={false} onCerrar={vi.fn()}
      descripcion="Se retiran $4,300 · se los lleva Luis. Lo contado queda firmado; un error se corrige en el Histórico, con su motivo." />);
    await userEvent.click(screen.getByRole('button', { name: 'Cerrar caja' }));
    expect(await screen.findByText(/Se retiran \$4,300 · se los lleva Luis/)).toBeInTheDocument();
  });
});

// Con arqueo ciego, el último cierre de una caja no reabierta llega sin arqueo para el cajero (spec
// 035, R8). Lo vacío es oculto, no cero: pintar «Ingresos $0» o «Diferencia $0.00» se leería como un
// turno sin ventas o cuadrado.
describe('el último cierre con el arqueo oculto', () => {
  test('el resumen dice que está oculto y no pinta ingresos en cero', () => {
    const data = { openingCash: '0', currency: 'MXN', arqueoHidden: true,
      breakdown: { ingresos: [], ingresosTotal: '0', egresos: [], egresosTotal: '0', plataformas: [] },
      totals: [], movements: [], expenses: [], counts: null, drawer: null };
    render(<QueryClientProvider client={new QueryClient()}><Provider><CorteSummary data={data} /></Provider></QueryClientProvider>);
    expect(screen.getByText(/se ve cuando se vuelva a abrir la caja/i)).toBeInTheDocument();
    expect(screen.queryByText(/Ingresos/)).not.toBeInTheDocument();
  });

  test('el histórico dice «Oculto» en vez de una diferencia', () => {
    const fila = { status: 'cerrada', totalDifference: null, arqueoHidden: true, currency: 'MXN' };
    expect(diferenciaDelHistorico(fila)).toBe('Oculto');
    expect(diferenciaDelHistorico({ ...fila, arqueoHidden: false, totalDifference: '-50' })).toBe(money('-50', 'MXN'));
    expect(diferenciaDelHistorico({ ...fila, status: 'abierta' })).toBe('—');
  });
});

// Spec 047 (US2): «Lleva arqueo» decide si el efectivo de una caja se cuenta en un turno. La
// principal recibe las ventas y siempre lo lleva; los 409 del servidor se dicen en su idioma.
describe('«Lleva arqueo» en la gestión de cajas', () => {
  const cajas = [
    { id: 1, name: 'Mostrador', isPrimary: true, isActive: true, countsCash: true },
    { id: 2, name: 'Caja fuerte', isPrimary: false, isActive: true, countsCash: true },
  ];
  function montarGestion() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(<QueryClientProvider client={qc}><Provider><ManageRegistersTab /></Provider></QueryClientProvider>);
  }
  afterEach(() => { vi.restoreAllMocks(); });

  test('la columna existe y en la principal no se puede apagar', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    montarGestion();
    expect(await screen.findByText('Lleva arqueo')).toBeInTheDocument();
    expect(screen.getByLabelText('Lleva arqueo: Mostrador')).toBeDisabled();
    expect(screen.getByLabelText('Lleva arqueo: Caja fuerte')).toBeEnabled();
  });

  test('apagarlo manda el arqueo sin cambiar nombre ni estado', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    const update = vi.spyOn(backofficeApi, 'updateCashRegister').mockResolvedValue(cajas[1] as never);
    montarGestion();
    await userEvent.click(await screen.findByLabelText('Lleva arqueo: Caja fuerte'));
    await waitFor(() => expect(update).toHaveBeenCalledWith(2, { name: 'Caja fuerte', isActive: true, countsCash: false }));
  });

  test.each([
    ['REGISTER_HAS_OPEN_SHIFT', 'Cierra el turno de esta caja primero.'],
    ['PRIMARY_REGISTER_COUNTS', 'La caja principal siempre lleva arqueo.'],
  ])('el 409 %s se dice como «%s»', async (code, texto) => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    vi.spyOn(backofficeApi, 'updateCashRegister').mockRejectedValue(new ApiError(409, code, 'conflict', 'r1'));
    const toast = vi.spyOn(toaster, 'create');
    montarGestion();
    await userEvent.click(await screen.findByLabelText('Lleva arqueo: Caja fuerte'));
    await waitFor(() => expect(toast).toHaveBeenCalledWith(expect.objectContaining({ title: texto })));
  });
});

// Spec 049 (R11): «Tipo» se vuelve «Vende». La que vende va encendida y fija; encender otra pide
// confirmación y pasa las ventas.
describe('«Vende» en la gestión de cajas', () => {
  const cajas = [
    { id: 1, name: 'Mostrador', isPrimary: true, isActive: true, countsCash: true },
    { id: 2, name: 'Barra', isPrimary: false, isActive: true, countsCash: true },
  ];
  function montarGestion() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(<QueryClientProvider client={qc}><Provider><ManageRegistersTab /></Provider></QueryClientProvider>);
  }
  afterEach(() => { vi.restoreAllMocks(); });

  test('la que vende va encendida y fija; ya no hay columna «Tipo»', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    montarGestion();
    expect(await screen.findByLabelText('Vende: Mostrador')).toBeChecked();
    expect(screen.getByLabelText('Vende: Mostrador')).toBeDisabled();
    expect(screen.getByLabelText('Vende: Barra')).not.toBeChecked();
    expect(screen.queryByText('Tipo')).toBeNull();
  });

  test('encender otra confirma y pasa las ventas', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    const sells = vi.spyOn(backofficeApi, 'makeRegisterSell').mockResolvedValue(undefined);
    montarGestion();
    await userEvent.click(await screen.findByLabelText('Vende: Barra'));
    expect(sells).not.toHaveBeenCalled();
    await userEvent.click(await screen.findByRole('button', { name: 'Pasar las ventas a Barra' }));
    await waitFor(() => expect(sells).toHaveBeenCalledWith(2));
  });

  test('con un turno abierto lo dice en su idioma', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    vi.spyOn(backofficeApi, 'makeRegisterSell').mockRejectedValue(new ApiError(409, 'REGISTERS_MUST_BE_CLOSED', 'x', 'r1'));
    const toast = vi.spyOn(toaster, 'create');
    montarGestion();
    await userEvent.click(await screen.findByLabelText('Vende: Barra'));
    await userEvent.click(await screen.findByRole('button', { name: 'Pasar las ventas a Barra' }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'Cierra los turnos de las dos cajas primero.' })));
  });
});

// Spec 050 (US2): los interruptores de Administrar se aciertan con el dedo, y el botón que pasa las
// ventas es del color de las acciones principales.
describe('tacto en la gestión de cajas (spec 050)', () => {
  const cajas = [
    { id: 1, name: 'Mostrador', isPrimary: true, isActive: true, countsCash: true },
    { id: 2, name: 'Barra', isPrimary: false, isActive: true, countsCash: true },
  ];
  function montarGestion() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(<QueryClientProvider client={qc}><Provider><ManageRegistersTab /></Provider></QueryClientProvider>);
  }
  afterEach(() => { vi.restoreAllMocks(); });

  test('cada interruptor tiene su nombre y una zona de toque de 44 px', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    montarGestion();
    await screen.findByLabelText('Vende: Barra');
    for (const nombre of ['Vende: Barra', 'Activa: Barra', 'Lleva arqueo: Barra']) {
      const zona = screen.getByLabelText(nombre).closest('label')!;
      expect(getComputedStyle(zona).minHeight, nombre).toBe('44px');
      expect(getComputedStyle(zona).minWidth, nombre).toBe('44px');
    }
    expect(screen.queryByText('Para cambiarla, enciende otra')).toBeNull();
    expect(screen.getByLabelText('Vende: Mostrador').closest('label')).toHaveAttribute('title', 'Para cambiarla, enciende otra');
  });

  test('«Pasar las ventas a…» usa el color de las acciones principales', async () => {
    vi.spyOn(backofficeApi, 'allCashRegisters').mockResolvedValue({ items: cajas });
    montarGestion();
    await userEvent.click(await screen.findByLabelText('Vende: Barra'));
    const boton = await screen.findByRole('button', { name: 'Pasar las ventas a Barra' });
    expect(getComputedStyle(boton).getPropertyValue('--chakra-colors-color-palette-solid')).toContain('brand');
  });
});

// Spec 050 (R4): lo que salió del cajón y no es del negocio es su propio renglón de egresos.
test('el desglose del corte muestra «No es del negocio» aparte de «Gastos»', () => {
  render(<Provider><IngresosEgresosCard openingCash="500" currency="MXN" breakdown={{
    ingresos: [], ingresosTotal: '0', plataformas: [], egresosTotal: '500',
    egresos: [{ concept: 'Gastos', amount: '380' }, { concept: 'No es del negocio', amount: '120' }],
  }} /></Provider>);
  expect(screen.getByText('No es del negocio')).toBeInTheDocument();
  expect(screen.getByText('−$120.00')).toBeInTheDocument();
  expect(screen.getByText('−$380.00')).toBeInTheDocument();
});

test('la tabla de gastos del corte dice cuánto del pago no era del negocio', () => {
  render(<Provider><ExpensesTable currency="MXN" expenses={[
    { id: 1, expenseId: 9, category: 'Insumos', supplier: null, paymentMethod: 'Efectivo', amount: '380', currency: 'MXN', status: 'pagada', drawerExtra: '120' },
  ]} /></Provider>);
  expect(screen.getByText('+ $120.00 no es del negocio')).toBeInTheDocument();
});

// Roles por empresa (spec 068): «Administrar» cajas es de quien tiene cash.configure. Un admin cuyo
// rol lo perdió no ve la pestaña; un rol propio con el permiso, sí.
describe('la pestaña «Administrar» de Caja', () => {
  async function pintarCon(role: string, permissions: string[]) {
    const { useSessionStore } = await import('../../stores/session');
    const { MemoryRouter } = await import('react-router');
    // Las pestañas piden datos al montar; aquí solo importa qué pestañas hay.
    vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {})));
    useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role, permissions } });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(<QueryClientProvider client={qc}><Provider><MemoryRouter><CashPage /></MemoryRouter></Provider></QueryClientProvider>);
  }
  afterEach(() => vi.unstubAllGlobals());

  test('sin cash.configure no aparece, aunque el rol se llame admin', async () => {
    await pintarCon('admin', ['cash.operate']);
    expect(screen.getByRole('tab', { name: 'Cajas' })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Administrar' })).toBeNull();
  });

  test('con cash.configure aparece, aunque el rol sea propio', async () => {
    await pintarCon('', ['cash.operate', 'cash.configure']);
    expect(screen.getByRole('tab', { name: 'Administrar' })).toBeInTheDocument();
  });
});

// El estado de una venta se nombra para quien opera, no como lo guarda la base (#290, hallazgo 21).
test('las ventas del corte muestran el estado traducido', () => {
  wrap(<VentasDelCorte session={corteCon({ salesCount: 2, salesShown: 2, salesTotal: '100.00' })} />);
  expect(screen.getByText('Entregada')).toBeInTheDocument();
  expect(screen.getByText('Cancelada')).toBeInTheDocument();
  expect(screen.queryByText('entregada')).not.toBeInTheDocument();
});

// UN BACKEND ANTERIOR NO MANDA `difference` (#290, revisión). Sin la regla de respaldo, el efectivo
// del cajón —que guarda contado = esperado— se pintaba «Cuadra» y la fila Total dejaba fuera el
// faltante del cajón: el defecto de la spec 031 D13, ahora con palabra e ícono.
test('sin difference del servidor, el efectivo con arqueo dice «ver arqueo» y no «Cuadra»', () => {
  const totals: MethodTotal[] = [
    { methodId: 1, name: 'Efectivo', kind: 'efectivo', expected: '2000', declared: '2000', difference: '0', autoDeclare: false, requiresEntry: false },
  ];
  wrap(<TotalsTable totals={totals} currency="MXN" withTotalRow
    drawer={{ expected: '2000', counted: '1800', difference: '-200', methodIds: [1], requiresCount: false }} />);
  const efectivo = screen.getByText('Efectivo').closest('tr') as HTMLElement;
  expect(within(efectivo).getByText('ver arqueo')).toBeInTheDocument();
  expect(within(efectivo).queryByText('Cuadra')).not.toBeInTheDocument();
});

// Dos cifras distintas no se llaman igual en la misma pantalla (constitución III): la fila de la
// conciliación no es el Total del corte cuando el cajón se lee aparte.
test('con el cajón aparte, la fila de la conciliación no se llama «Total»', () => {
  const totals: MethodTotal[] = [
    { methodId: 1, name: 'Efectivo', kind: 'efectivo', expected: '2000', declared: '2000', difference: '0', autoDeclare: false, requiresEntry: false },
    { methodId: 2, name: 'Tarjeta', kind: 'tarjeta', expected: '500', declared: '490', difference: '-10', autoDeclare: false, requiresEntry: true },
  ];
  wrap(<TotalsTable totals={totals} currency="MXN" withTotalRow drawerMethodIds={[1]}
    difference={{ drawer: '-200', otherMethods: '-10', total: '-210', drawerCovered: true }} />);
  expect(screen.queryByText('Total')).not.toBeInTheDocument();
  expect(screen.getByText('Total sin el cajón')).toBeInTheDocument();
});

// Un esperado que no viajó no se suma como cero: la fila diría un esperado parcial como si fuera
// completo.
test('la fila de totales pone raya si falta un esperado', () => {
  const totals: MethodTotal[] = [
    { methodId: 2, name: 'Tarjeta', kind: 'tarjeta', expected: null, declared: '490', difference: '-10', autoDeclare: false, requiresEntry: true },
  ];
  wrap(<TotalsTable totals={totals} currency="MXN" withTotalRow />);
  const fila = screen.getByText('Total').closest('tr') as HTMLElement;
  expect(fila.querySelectorAll('td')[1].textContent).toBe('—');
});

// Spec 110, maqueta A de «Caja con el ajuste encendido»: la pestaña «Cajas» dice que el negocio cobra
// sin abrir caja en vez de «No hay cajas configuradas». «Cambiar el ajuste» solo con cash.configure
// (lleva a Administrar, que lo exige) e «Ir a Ventas» solo con sales.view: un enlace que la ruta rebota
// es un toque perdido. Un servidor anterior no manda el campo: queda como hoy.
describe('la pestaña «Cajas» cobrando sin abrir caja', () => {
  async function pintar(permissions: string[], chargeWithoutRegister: boolean | undefined, colgado = false) {
    const { useSessionStore } = await import('../../stores/session');
    const { MemoryRouter } = await import('react-router');
    const { posApi } = await import('../../api/pos');
    const { RegistersTab } = await import('./turno');
    vi.spyOn(backofficeApi, 'cashRegisters').mockResolvedValue({ items: [
      { id: 4, name: 'Caja principal', isPrimary: true, isActive: true, openSessionId: null, countsCash: chargeWithoutRegister === undefined },
    ] } as never);
    if (colgado) vi.spyOn(posApi, 'cashStatus').mockReturnValue(new Promise(() => {}));
    else vi.spyOn(posApi, 'cashStatus').mockResolvedValue({ open: false, chargeWithoutRegister });
    useSessionStore.setState({ user: { id: 1, companyId: 2, name: 'Ana', role: '', permissions } });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(<QueryClientProvider client={qc}><Provider><MemoryRouter>
      <RegistersTab cajaId={null} onCaja={() => {}} onCajaNoEncontrada={() => {}} />
    </MemoryRouter></Provider></QueryClientProvider>);
  }
  afterEach(() => vi.restoreAllMocks());

  test('con cash.configure ofrece cambiar el ajuste', async () => {
    await pintar(['cash.operate', 'cash.configure', 'sales.view'], true);
    expect(await screen.findByText('Tu negocio cobra sin abrir caja')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Ir a Ventas' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Cambiar el ajuste' })).toBeInTheDocument();
    expect(screen.queryByText(/No hay cajas configuradas/)).toBeNull();
  });

  test('sin los permisos, solo el aviso', async () => {
    await pintar(['cash.operate'], true);
    expect(await screen.findByText('Tu negocio cobra sin abrir caja')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Cambiar el ajuste' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Ir a Ventas' })).toBeNull();
  });

  // Revisión de código: mientras no llega el estado de caja, no se pinta la lista con «Abrir caja»
  // que un instante después se cambia por el aviso; el dedo caería en un botón que desaparece.
  test('mientras se pregunta por la caja no ofrece abrir una', async () => {
    await pintar(['cash.operate'], undefined, true);
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByText('Caja principal')).toBeNull();
  });

  test('sin el campo (servidor anterior) la pestaña sigue como hoy', async () => {
    await pintar(['cash.operate'], undefined);
    expect(await screen.findByText('Caja principal')).toBeInTheDocument();
    expect(screen.queryByText('Tu negocio cobra sin abrir caja')).toBeNull();
  });
});
