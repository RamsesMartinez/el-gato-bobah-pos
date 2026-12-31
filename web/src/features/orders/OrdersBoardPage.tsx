import { useState } from 'react';
import { useNavigate } from 'react-router';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import {
  Box, SimpleGrid, Text, Badge, HStack, VStack, Center, Spinner, Flex, Button, IconButton, Tabs,
} from '@chakra-ui/react';
import { MenuRoot, MenuTrigger, MenuContent, MenuItem, MenuSeparator } from '../../components/ui/menu';
import { LuStore, LuBike, LuEllipsisVertical, LuMinus, LuPlus, LuCheck, LuShoppingBag, LuTrash2, LuPrinter } from 'react-icons/lu';
import type { IconType } from 'react-icons';
import { toaster } from '../../components/ui/toaster';
import { mensajeDeError } from '../../api/mensajes';
import { posApi } from '../../api/pos';
import { medirAccion } from '../../api/uso';
import type { BoardLine, BoardOrder } from '../../types/pos';
import { resumenPorCobrar } from './porCobrar';
import { entregados, faltante, pendientes, renglonesDe } from './entrega';
import { money } from '../../utils/format';
import { buildKitchenHtml } from '../../utils/printKitchen';
import { printHtmlOffscreen } from '../../utils/printReceipt';
import { useOrderEvents } from '../../hooks/useOrderEvents';
import { ReprintTicket } from '../../shared/tickets/ReprintTicket';
import { CobrarSheet } from '../../shared/CobrarSheet';
import { AvisoDeAlergia } from '../../components/AvisoDeAlergia';
import { DevolucionSheet } from './DevolucionSheet';
import { NoEntregados } from './NoEntregados';
import { CancelarRenglonDialog } from '../../shared/CancelarRenglonDialog';
import { CancelPendingSheet } from './CancelPendingSheet';
import { useSessionStore } from '../../stores/session';
import { can } from '../../app/permissions';
import { round2 } from '../../domain/numeros';
import { quedaPorDevolver } from '../../domain/devolucion';
import { Programado } from '../../components/Programado';
import { diaCortoYHora } from '../../utils/horaDelNegocio';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { tituloDeEntregadas, vacioDeEntregadas } from './ventanaDeEntregadas';
import { ColumnaPorAceptar } from '../../shared/entrantes/ColumnaPorAceptar';
import { useEntrantes } from '../../shared/entrantes/useEntrantes';
import { usePestanaDePedidos, type PestanaDePedidos } from '../../shared/entrantes/estado';
import { orderRef, orderRefShort } from '../../utils/orderRef';
import { esPlataforma, platformBrand, type PlatformBrand } from '../plataformas/marca';
import { estadoDeCerrado, renglonDeSeguimiento, type Tono } from './seguimiento';
import { ACCENT_W } from '../../theme/ui';
import { AvisoDeCajaCerrada, useCobrarConCaja } from '../../shared/cajaCerrada';
import { BotonDeTienda } from '../../shared/tienda-plataforma/BotonDeTienda';
import { FranjaDeTiendaPausada } from '../../shared/tienda-plataforma/FranjaDeTiendaPausada';

// para_llevar ya no se ofrece al cobrar, pero hay pedidos históricos con ese tipo y sin su etiqueta
// la tarjeta los mostraría como "para_llevar", con guion bajo.
const SERVICE_META: Record<string, { label: string; icon: IconType }> = {
  mostrador: { label: 'Mostrador', icon: LuStore },
  para_llevar: { label: 'Llevar', icon: LuShoppingBag },
  domicilio: { label: 'Domicilio', icon: LuBike },
};

// Alto mínimo de todo lo que se toca. Por debajo el dedo falla, y aquí fallar significa dar por
// entregado o por cobrado lo que no fue.
const TAP = '44px';

// La marca de la plataforma (spec 109, maqueta A «Franja y marca»): nombre, iniciales y color, sin
// logo oficial (marca.ts). «Propio» es reparto del negocio y se ve como pedido del local.
const marcaDe = (o: BoardOrder): PlatformBrand | null => (esPlataforma(o.platformName) ? platformBrand(o.platformName!) : null);

// El título: el número que el cliente y el repartidor dicen («AC537») si el pedido vino de una
// plataforma; si no, el nombre o la referencia, como siempre.
const numeroDeApp = (o: BoardOrder): string => (marcaDe(o) ? (o.platformDisplayId ?? '').trim() : '');
const tituloDe = (o: BoardOrder): string => numeroDeApp(o) || o.folioName || orderRef(o) || '';

// La plataforma en el renglón gris. Sin el número: ya es el título.
function Origen({ o }: { o: BoardOrder }) {
  const marca = marcaDe(o);
  if (!marca) return null;
  return <>{marca.label}{' · '}</>;
}

// El cuadro de iniciales. Informativo: no se toca.
function Iniciales({ marca }: { marca: PlatformBrand }) {
  return (
    <Center role="img" aria-label={marca.label} boxSize="24px" flexShrink={0} borderRadius="md" bg={marca.bg} color={marca.fg}
      borderWidth="1px" borderColor={marca.border} fontSize="2xs" fontWeight="800">
      {marca.initials}
    </Center>
  );
}

const TONO_SEGUIMIENTO: Record<Tono, string> = { neutro: 'fg.muted', normal: 'fg', bien: 'fg.success', mal: 'fg.error' };

// Dónde va el repartidor: el estado, quién viene y a qué hora recoge. Hasta dos renglones: en uno, el
// nombre y el vehículo quedaban fuera en una columna de 1024 px (prueba con usuario nuevo).
function Seguimiento({ o, zona }: { o: BoardOrder; zona: string }) {
  // Solo con marca: un pedido del local o de reparto propio no tiene repartidor de plataforma.
  const marca = marcaDe(o);
  const r = marca ? renglonDeSeguimiento(o.platformTracking, zona, marca.label) : null;
  if (!r) return null;
  return (
    <HStack data-testid="seguimiento" fontSize="xs" color={TONO_SEGUIMIENTO[r.tono]} gap={1} mt={0.5} minW={0}>
      <LuBike size={12} style={{ flexShrink: 0 }} />
      <Text as="span" lineClamp={2}>
        <Text as="span" fontWeight="700">{r.estado}</Text>{r.detalle ? ` · ${r.detalle}` : ''}
      </Text>
    </HStack>
  );
}

// Los 6 caracteres del final de la referencia en el renglón gris (spec 104, maqueta «Tablero» C):
// lo que distingue al pedido del día sin gastar ancho; la completa va en el cobro, el ticket y Ventas.
// Solo cuando el título es el nombre: sin nombre, el título ya es la referencia completa.
function RefCorta({ o }: { o: BoardOrder }) {
  if (!o.folioName || !orderRef(o) || numeroDeApp(o)) return null;
  return <><span title={orderRef(o)} aria-label={`Referencia ${orderRef(o)}`}>{orderRefShort(o)}</span>{' · '}</>;
}

export function OrdersBoardPage() {
  const horaNegocio = useHoraDelNegocio();
  const live = useOrderEvents();
  const [ticketOrderID, setTicketOrderID] = useState<number | null>(null);
  // «En curso» y «Cerrados» (093, M-Pedidos): los entregados ya no se apilan bajo el tablero. La
  // pestaña es compartida para que «Ver pedido» de la franja pueda volver a «En curso».
  const pestana = usePestanaDePedidos((s) => s.pestana);
  const setPestana = (p: PestanaDePedidos) => usePestanaDePedidos.setState({ pestana: p });
  const { pedidos: porAceptar } = useEntrantes();
  const [cobrando, setCobrando] = useState<BoardOrder | null>(null);
  const cobroConCaja = useCobrarConCaja();
  const [devolviendo, setDevolviendo] = useState<{ pedido: BoardOrder; cancelando: boolean } | null>(null);
  // En qué terminal se devuelve lo cobrado con tarjeta, y si pedirá su folio (spec 032).
  const { data: infoDevolucion } = useQuery({
    queryKey: ['refund-info', devolviendo?.pedido.id],
    queryFn: () => posApi.refundInfo(devolviendo!.pedido.id),
    enabled: devolviendo !== null,
  });
  const [quitando, setQuitando] = useState<{ orderId: number; linea: BoardLine } | null>(null);
  const [quitandoFaltante, setQuitandoFaltante] = useState<BoardOrder | null>(null);
  const qc = useQueryClient();
  // Ver los entregados y devolver dinero son dos permisos (068): desde la lista el mostrador
  // reimprime el ticket de un pedido que cerró otro usuario, y devolver saca dinero del corte. El
  // servidor aplica el 403; esto solo evita ofrecer lo que rebotaría.
  const user = useSessionStore((s) => s.user);
  const puedeVerEntregadas = can('orders.delivered_view', user);
  const puedeDevolverDinero = can('payments.void', user);

  // COBRAR ES DE LA CUENTA, NO DEL TABLERO (spec 030, caso 25). El tablero tenía su propia puerta
  // de cobro y con ella eran tres; ahora cada tarjeta lleva a la cuenta en Vender —«Abrir cuenta»—,
  // donde se agrega o se cobra con los tres modos. Vender está abierto a toda sesión, así que
  // «Abrir cuenta» no lleva puerta (spec 068). El ajuste «el tablero puede cobrar» se quitó el 2026-10-09 (decisión del dueño): no tenía efecto en la
  // operación de hoy y era una cuarta puerta de cobro.
  const { data: settings } = useQuery({ queryKey: ['business-settings'], queryFn: posApi.businessSettings });
  const navigate = useNavigate();

  const { data, isLoading } = useQuery({
    queryKey: ['orders', 'active'],
    queryFn: posApi.activeOrders,
    refetchInterval: 10_000, // respaldo si SSE se cae
  });
  const { data: deliveredData } = useQuery({
    queryKey: ['orders', 'delivered'],
    queryFn: posApi.deliveredOrders,
    enabled: puedeVerEntregadas,
    refetchInterval: 15_000, // SSE solo invalida 'active'; refrescamos entregadas aparte
  });
  // Lo que la plataforma canceló o dejó vencer, para que no desaparezca sin rastro. Bajo 'orders':
  // el aviso de un pedido cancelado después de aceptado la refresca al momento.
  const { data: noEntregados } = useQuery({
    queryKey: ['orders', 'platform-not-delivered'],
    queryFn: posApi.platformOrdersNotDelivered,
    enabled: puedeVerEntregadas,
    refetchInterval: 15_000,
  });

  // El prefijo entero: `active`, `delivered` y también `open`, que es la barra del POS. Cobrar
  // desde aquí dejaba a esa barra contando el dinero ya cobrado hasta su siguiente refresco.
  const invalidateAll = () => qc.invalidateQueries({ queryKey: ['orders'] });
  // El MENSAJE del servidor, no el objeto de error crudo. `String(e)` pintaba
  // "TypeError: Failed to fetch" al caerse la red y "Error: ..." delante de cada rechazo — el mismo
  // defecto que la hoja de cobro documenta como corregido, vivo todavía en entregar, cancelar y
  // reembolsar. La constitución lo prohíbe: en pantalla no van internals.
  const conError = (titulo: string) => (e: unknown) =>
    toaster.create({ title: titulo, description: mensajeDeError(e), type: 'error' });

  const entregarLinea = useMutation({
    mutationFn: ({ id, lineId, qty }: { id: number; lineId: number; qty: number }) =>
      posApi.deliverLine(id, lineId, qty),
    onSuccess: invalidateAll,
    onError: conError('No se pudo entregar'),
  });
  const entregarTodo = useMutation({
    mutationFn: (id: number) => posApi.deliverOrder(id),
    onSuccess: invalidateAll,
    onError: conError('No se pudo entregar'),
  });
  const cancelMut = useMutation({
    mutationFn: ({ id, reason, devolver, cardFolio, plataforma }: {
      id: number; reason: string; devolver: boolean; cardFolio?: string; plataforma?: { reason: string; details?: string };
    }) => posApi.cancelOrder(id, reason, devolver, cardFolio, plataforma?.reason, plataforma?.details),
    onSuccess: invalidateAll,
    // Un pedido del que ya salió comida no se cancela: reponer el stock de lo que el cliente se
    // llevó le inventaría existencias al almacén. El servidor lo rechaza y aquí se dice por qué.
    onError: conError('No se pudo cancelar'),
  });
  // Cancelar UN renglón. El servidor responde si repuso el inventario, y eso se le dice al operador:
  // lo que ya salió a cocina baja de la cuenta pero no devuelve el ingrediente.
  const cancelarRenglonMut = useMutation({
    mutationFn: ({ id, lineId, reason, qty }: { id: number; lineId: number; reason: string; qty: number }) =>
      posApi.cancelOrderLine(id, lineId, reason, qty),
    onSuccess: (r) => {
      invalidateAll();
      toaster.create({
        title: 'Producto quitado',
        description: r.repusoInventario
          ? 'El ingrediente volvió al almacén.'
          : 'Ya se estaba preparando: el ingrediente no vuelve al almacén.',
        type: 'success',
      });
    },
    onError: conError('No se pudo quitar'),
  });

  // Quitar lo que falta. La hoja espera la respuesta para cerrarse, así que aquí no se atrapa el
  // error: lo pinta la hoja, que sigue abierta.
  const quitarFaltante = (o: BoardOrder, reason: string) =>
    posApi.cancelPendingLines(o.id, reason).then((r) => {
      invalidateAll();
      medirAccion('pedidos', 'cancel-pending');
      toaster.create({
        title: r.removed === 1 ? 'Producto quitado' : `${r.removed} productos quitados`,
        type: 'success',
      });
    });
  // Cerrar un pedido que ya no tiene productos ni pagos. Sin motivo: lo pone el servidor.
  const cerrarVacio = useMutation({
    mutationFn: (id: number) => posApi.cancelPendingLines(id),
    onSuccess: () => { invalidateAll(); medirAccion('pedidos', 'close-order'); },
    onError: conError('No se pudo cerrar'),
  });

  const refundMut = useMutation({
    mutationFn: ({ id, reason, amount, cardFolio }: { id: number; reason: string; amount?: number; cardFolio?: string }) =>
      posApi.refundOrder(id, reason, amount, undefined, cardFolio),
    onSuccess: () => { invalidateAll(); toaster.create({ title: 'Devolución registrada', type: 'success' }); },
    onError: conError('No se pudo devolver'),
  });

  if (isLoading) return <Center h="60vh"><Spinner size="xl" /></Center>;
  const orders = data?.items ?? [];
  const preparando = orders.filter((o) => o.status === 'abierta');
  const listos = orders.filter((o) => o.status === 'lista');
  const entregadas = deliveredData?.items ?? [];
  // Cuenta las entregadas también: es donde un pendiente deja de tener remedio, porque el cliente
  // ya se fue con la comida.
  const pendiente = resumenPorCobrar([...orders, ...entregadas]);

  // La hoja reemplaza al `window.prompt` que pedía el motivo. Ese diálogo lo pinta el sistema
  // operativo: caja de texto por debajo de 44 px, los motivos listados entre paréntesis sin poder
  // tocarlos, y —lo peor— tras varios Chrome ofrece suprimirlos, y a partir de ahí `prompt` devuelve
  // null y la acción deja de hacer nada, en silencio y sin aviso.
  //
  // La misma hoja para las dos: con cobros pide cuánto devolver, sin ellos solo el motivo.
  //
  // Con algo ya entregado, cancelar el pedido entero lo rechaza el servidor —reponer lo que el
  // cliente se llevó le inventaría existencias al almacén—, así que «Cancelar pedido» lleva a lo que
  // sí se puede hacer: quitar lo que falta.
  const cancel = (o: BoardOrder) => {
    const algoEntregado = renglonesDe(o).some((l) => Number(l.delivered) > 0);
    if (algoEntregado && pendientes(o).length > 0) setQuitandoFaltante(o);
    else setDevolviendo({ pedido: o, cancelando: true });
  };
  const refund = (o: BoardOrder) => setDevolviendo({ pedido: o, cancelando: false });

  // La comanda COMPLETA, como acción explícita. La que sale sola al agregar lleva solo lo nuevo
  // —cocina ya está preparando lo anterior—, así que cuando un papel se pierde o la impresora falla
  // hace falta poder pedir el pedido entero. Es el camino de recuperación, y el que nadie ejercita
  // a diario: por eso tiene su test.
  const reimprimirComanda = async (o: BoardOrder) => {
    const detalle = await posApi.order(o.id);
    const salio = await printHtmlOffscreen(buildKitchenHtml(detalle as never, undefined, horaNegocio.zona));
    if (!salio) {
      toaster.create({
        title: 'No salió la comanda',
        description: 'Revisa la impresora e inténtalo otra vez.',
        type: 'warning',
      });
    }
  };

  const acciones: Acciones = {
    abrirCuenta: (o) => navigate(`/pos?pedido=${o.id}`),
    entregarLinea: (id, lineId, qty) => entregarLinea.mutate({ id, lineId, qty }),
    quitarRenglon: (id, linea) => setQuitando({ orderId: id, linea }),
    entregarTodo: (o) => entregarTodo.mutate(o.id),
    // La misma petición que «Entregar todo», pero se cuenta aparte: cerrar es la salida que el
    // incidente no tenía, y medir cada entrega normal como cierre la ahogaría.
    cerrarEntregado: (o) => entregarTodo.mutate(o.id, {
      onSuccess: () => medirAccion('pedidos', 'close-order'),
    }),
    // Con la caja cerrada, el aviso en vez de la hoja de cobro (spec 108).
    cobrar: (o) => void cobroConCaja.intentar(() => setCobrando(o)),
    ticket: (o) => setTicketOrderID(o.id),
    comanda: reimprimirComanda,
    cancelar: cancel,
    quitarFaltante: setQuitandoFaltante,
    cerrarVacio: (o) => cerrarVacio.mutate(o.id),
    // Por pedido, no global: la petición de una tarjeta no tiene por qué congelar las demás.
    cerrando: (o) =>
      (entregarTodo.isPending && entregarTodo.variables === o.id) ||
      (cerrarVacio.isPending && cerrarVacio.variables === o.id),
    puedeDevolverPagos: can('payments.void', user),
    puedeCancelar: can('orders.cancel', user),
    puedeQuitarFaltante: can('orders.cancel_pending', user),
    zona: horaNegocio.zona,
  };

  return (
    // p={3} y no p={4}: cada píxel de margen es un píxel menos de comida a la vista, y esta
    // pantalla vive en 600 px de alto.
    // La franja de caja cerrada va FUERA del área que se desplaza: dentro se iba con el tablero al bajar.
    // Solo en «En curso», que es donde se cobra (spec 108).
    <Flex direction="column" h="100%">
    {/* La pausa de Uber va arriba de la caja cerrada: es la que cuesta pedidos (spec 115, maqueta C). */}
    {pestana === 'curso' && <FranjaDeTiendaPausada />}
    {pestana === 'curso' && <AvisoDeCajaCerrada />}
    <Box p={3} flex="1" minH={0} overflowY="auto">
      {/* Encabezado de un solo renglón. Antes ocupaba dos con el título en xl. */}
      <HStack mb={3} gap={2} flexWrap="wrap">
        <Text fontSize="lg" fontWeight="800">Pedidos</Text>
        {/* Las pestañas van en el renglón del título: no le quitan alto al tablero. Sin permiso de
            ver entregados no hay segunda pestaña, y entonces tampoco hay pestañas. */}
        {puedeVerEntregadas && (
          <Tabs.Root value={pestana} onValueChange={(e) => setPestana(e.value as PestanaDePedidos)} size="sm">
            <Tabs.List>
              <Tabs.Trigger value="curso" minH={TAP}>
                En curso
                {porAceptar.length > 0 && (
                  <Badge colorPalette="red" variant="solid" borderRadius="full" px={2} aria-label={`${porAceptar.length} por aceptar`}>{porAceptar.length}</Badge>
                )}
              </Tabs.Trigger>
              <Tabs.Trigger value="cerrados" minH={TAP}>
                Cerrados <Badge borderRadius="full" px={2}>{entregadas.length + (noEntregados?.length ?? 0)}</Badge>
              </Tabs.Trigger>
            </Tabs.List>
          </Tabs.Root>
        )}
        <Badge colorPalette={live ? 'green' : 'gray'}>{live ? 'En vivo' : 'Sin conexión'}</Badge>
        {pendiente.cuantos > 0 && (
          <Badge colorPalette="orange" px={2} py={1}>
            {pendiente.cuantos} por cobrar · {money(String(pendiente.monto))}
          </Badge>
        )}
        <BotonDeTienda />
      </HStack>

      {/* «Por aceptar» a la izquierda (093, M-PorAceptar): solo existe con pedidos esperando, y no
          le quita tarjetas al tablero, que se angosta en vez de bajar. Montada SIEMPRE en el mismo
          lugar, oculta en «Cerrados»: una comanda en vuelo al cambiar de pestaña no se pierde. */}
      <Flex gap={3} align="stretch">
        <ColumnaPorAceptar oculta={pestana !== 'curso'} />
        {pestana === 'curso' && (
          <>
            {/* Dos columnas en pantalla ancha, una sola abajo de 900 px: en una tableta de 7" dos
                columnas dejan tarjetas donde el nombre del producto ya no cabe. */}
            {/* Con la columna «Por aceptar» a la vista, dos columnas más a 1024 px dejaban tarjetas de
                ~290 px donde el nombre del producto ya no cabía: el tablero pasa a una sola hasta 1280. */}
            <SimpleGrid flex="1" minW={0} columns={porAceptar.length > 0 ? { base: 1, xl: 2 } : { base: 1, md: 2 }}
              gap={3} alignItems="stretch">
              <Columna titulo="En preparación" orders={preparando} acciones={acciones} />
              <Columna titulo="A entregar" orders={listos} acciones={acciones} />
            </SimpleGrid>
          </>
        )}
      </Flex>

      {puedeVerEntregadas && pestana === 'cerrados' && (
        <Entregadas orders={entregadas} corteDeVista={settings?.corteDeVista} zona={horaNegocio.zona}
          onRefund={puedeDevolverDinero ? refund : undefined} onTicket={acciones.ticket}
          onAbrirCuenta={acciones.abrirCuenta} />
      )}
      {puedeVerEntregadas && pestana === 'cerrados' && (
        <NoEntregados pedidos={noEntregados ?? []} zona={horaNegocio.zona} />
      )}

      <ReprintTicket orderId={ticketOrderID} onClose={() => setTicketOrderID(null)} />
      {/* `key` por pedido: la hoja lleva estado de cobro y con otro pedido nada de eso aplica. */}
      {quitando && (
        <CancelarRenglonDialog
          nombre={quitando.linea.name}
          pendientes={faltante(quitando.linea)}
          yaSalioACocina={quitando.linea.enviadoACocina === true}
          enviando={cancelarRenglonMut.isPending}
          onCerrar={() => setQuitando(null)}
          onConfirmar={(motivo, qty) => {
            cancelarRenglonMut.mutate({ id: quitando.orderId, lineId: quitando.linea.id, reason: motivo, qty });
            setQuitando(null);
          }}
        />
      )}

      {quitandoFaltante && (
        <CancelPendingSheet
          key={quitandoFaltante.id}
          order={quitandoFaltante}
          onClose={() => setQuitandoFaltante(null)}
          onConfirm={(reason) => quitarFaltante(quitandoFaltante, reason)}
        />
      )}

      {/* La pantalla sigue montada debajo del bloqueo: si entra con su PIN alguien que no puede
          hacer lo que el diálogo ofrece, el diálogo desaparece en vez de rebotar con el cliente
          enfrente. */}
      {devolviendo && (devolviendo.cancelando ? can('orders.cancel', user) : puedeDevolverDinero) && (
        <DevolucionSheet
          key={devolviendo.pedido.id}
          pedido={devolviendo.pedido}
          cancelando={devolviendo.cancelando}
          enviando={cancelMut.isPending || refundMut.isPending}
          onCerrar={() => setDevolviendo(null)}
          tarjeta={infoDevolucion ? { terminales: infoDevolucion.cardTerminals, pideFolio: infoDevolucion.needsFolio } : undefined}
          onConfirmar={(monto, motivo, folio, plataforma) => {
            const { pedido, cancelando } = devolviendo;
            const cardFolio = folio || undefined;
            if (cancelando) {
              cancelMut.mutate({ id: pedido.id, reason: motivo, devolver: monto > 0, cardFolio, plataforma });
            } else {
              refundMut.mutate({ id: pedido.id, reason: motivo, amount: monto, cardFolio });
            }
            setDevolviendo(null);
          }}
        />
      )}

      <CobrarSheet key={cobrando?.id} order={cobrando} pantalla="pedidos"
        onClose={() => setCobrando(null)} onCobrado={() => invalidateAll()} />
      {cobroConCaja.aviso}
    </Box>
    </Flex>
  );
}

interface Acciones {
  // Lleva a la cuenta en Vender, que está abierta a toda sesión.
  abrirCuenta: (o: BoardOrder) => void;
  entregarLinea: (id: number, lineId: number, qty: number) => void;
  quitarRenglon: (id: number, linea: BoardLine) => void;
  entregarTodo: (o: BoardOrder) => void;
  cerrarEntregado: (o: BoardOrder) => void;
  cobrar: (o: BoardOrder) => void;
  ticket: (o: BoardOrder) => void;
  comanda: (o: BoardOrder) => void;
  cancelar: (o: BoardOrder) => void;
  quitarFaltante: (o: BoardOrder) => void;
  cerrarVacio: (o: BoardOrder) => void;
  cerrando: (o: BoardOrder) => boolean;
  // Se pregunta por permiso, nunca por nombre de rol (app/permissions.ts).
  puedeCancelar: boolean;
  puedeDevolverPagos: boolean;
  puedeQuitarFaltante: boolean;
  // La zona del negocio: la hora del pedido se lee en la del local, no en la de la tableta.
  zona: string;
}

// Lo ya devuelto de un pedido, si hubo algo.
const devueltoDe = (o: BoardOrder) => round2(Number(o.refund ?? 0));

// MarcaDeDevolucion: que se vea que ya se devolvió, y cuánto, antes de que alguien lo intente
// otra vez con el cliente enfrente.
function MarcaDeDevolucion({ o }: { o: BoardOrder }) {
  const devuelto = devueltoDe(o);
  if (devuelto <= 0) return null;
  return (
    <Badge colorPalette="red" variant="subtle" flexShrink={0}>Devuelto {money(devuelto, o.currency)}</Badge>
  );
}

// Con más pendientes que esto, la lista de la tarjeta se recorta y hace scroll propio.
const PENDIENTES_A_LA_VISTA = 5;

function Columna({ titulo, orders, acciones }: { titulo: string; orders: BoardOrder[]; acciones: Acciones }) {
  return (
    // Cada columna sobre su panel: sin él, las columnas no se distinguían entre sí (093).
    <Box bg="bg.muted" borderRadius="lg" p={2}>
      <HStack mb={2} gap={2}>
        <Text fontWeight="700">{titulo}</Text>
        <Badge borderRadius="full" px={2}>{orders.length}</Badge>
      </HStack>
      <VStack align="stretch" gap={2}>
        {orders.length === 0 && <Text color="fg.subtle" fontSize="sm">Sin pedidos</Text>}
        {orders.map((o) => <Tarjeta key={o.id} o={o} acciones={acciones} />)}
      </VStack>
    </Box>
  );
}

// La tarjeta de un pedido, con sus productos SIEMPRE a la vista.
//
// Antes venían plegados detrás de un tap. Lo que falta por entregar es justo lo que el operador
// vino a leer: esconderlo le cobraba un tap por pedido y dejaba la tarjeta llena de encabezado.
function Tarjeta({ o, acciones }: { o: BoardOrder; acciones: Acciones }) {
  const Svc = SERVICE_META[o.serviceType]?.icon;
  const faltan = pendientes(o);
  const conAlergia = faltan.filter((l) => !!l.allergy).length;
  const sinProductos = renglonesDe(o).length === 0;
  const listo = faltan.length === 0;
  const debe = Number(o.outstanding) > 0;
  // El tablero no trae los pagos; lo cobrado sale de lo que el pedido ya no debe, menos lo devuelto.
  // Basta para un pedido sin productos, cuyo total es a lo más el envío: si algo queda cobrado, hay
  // que devolverlo antes de cerrarlo, y si la cifra se equivoca el servidor lo rechaza con su texto.
  const tienePagos = quedaPorDevolver(o) > 0;
  const algoEntregado = renglonesDe(o).some((l) => Number(l.delivered) > 0);
  // Con todo entregado, cancelar el pedido lo rechaza el servidor y la salida es «Cerrar pedido».
  const ofreceCancelar = acciones.puedeCancelar && !(listo && algoEntregado);
  const ofreceQuitarFaltante = acciones.puedeQuitarFaltante && faltan.length > 0;
  const marca = marcaDe(o);

  return (
    // La franja de la plataforma va en su propio borde izquierdo: el naranja de «debe» no la pisa.
    <Box data-order-card data-platform={marca?.label} bg="bg.panel" borderWidth="1px" borderColor={debe ? 'orange.300' : 'border'}
      {...(marca ? { borderLeftWidth: ACCENT_W, borderLeftColor: marca.accent } : {})} borderRadius="lg" p={2.5}>
      <Flex justify="space-between" align="start" gap={2} mb={2}>
        <Box minW={0}>
          {/* El nombre manda: es con lo que se canta el pedido; en uno de plataforma, su número. Lo
              demás queda en el renglón de abajo, junto a lo que solo se consulta. */}
          <HStack gap={1.5} minW={0}>
            {marca && <Iniciales marca={marca} />}
            <Text fontWeight="800" fontSize="lg" lineHeight="1.2" lineClamp={1}>
              {tituloDe(o)}
            </Text>
          </HStack>
          <HStack fontSize="xs" color="fg.muted" gap={1}>
            {Svc && <Svc size={12} />}
            <Text as="span" lineClamp={1}>
              <Origen o={o} /><RefCorta o={o} />{SERVICE_META[o.serviceType]?.label ?? o.serviceType}
              {o.customerName ? ` · ${o.customerName}` : ''}
              {renglonesDe(o).length > 1 ? ` · ${entregados(o)}/${renglonesDe(o).length}` : ''}
              {` · ${diaCortoYHora(o.openedAt, acciones.zona)}`}
            </Text>
          </HStack>
          <Seguimiento o={o} zona={acciones.zona} />
        </Box>
        <HStack gap={1} align="start" flexShrink={0}>
          {/* El ticket a un toque (093, M-Pedidos): antes vivía dentro del ⋮ y costaba dos. Va junto
              al total y no encima de él: un dedo que busca el total no debe abrir el ticket. */}
          <IconButton aria-label="Ticket" variant="ghost" minH={TAP} minW={TAP} onClick={() => acciones.ticket(o)}>
            <LuPrinter />
          </IconButton>
          <VStack align="end" gap={0}>
            <Text fontWeight="700" lineHeight="1.2">{money(o.total, o.currency)}</Text>
            {debe && (
              <Text fontSize="xs" fontWeight="700" color="orange.600">
                debe {money(o.outstanding, o.currency)}
              </Text>
            )}
            <MarcaDeDevolucion o={o} />
          </VStack>
        </HStack>
      </Flex>

      <Programado p={o} zona={acciones.zona} ahora={new Date()} />

      {/* Con muchos pendientes la lista se recorta y hace scroll propio: una tarjeta de once
          productos medía ~620 px y en una tableta de 600 los botones quedaban fuera, sin salida a
          la vista. El alto en dvh porque lo que se reparte es el alto de la tableta. */}
      {o.notes && (
        <Text fontSize="sm" fontWeight="600" mb={1.5} maxH="6.5em" overflowY="auto">Instrucciones del pedido: {o.notes}</Text>
      )}
      {/* Fuera de la lista: con muchos renglones la lista desplaza y una alergia quedaría bajo el pliegue. */}
      {conAlergia > 0 && (
        <Text fontSize="sm" fontWeight="800" color="red.fg" mb={1.5}>
          {conAlergia === 1 ? 'Alergia en 1 producto' : `Alergia en ${conAlergia} productos`}
        </Text>
      )}
      <VStack role="list" aria-label="Falta por entregar" align="stretch" gap={1} mb={2}
        {...(faltan.length > PENDIENTES_A_LA_VISTA ? { maxH: '40dvh', overflowY: 'auto' } : {})}>
        {faltan.map((l) => (
          // La clave lleva lo ya entregado a propósito: el contador del renglón es estado local, y
          // sin esto seguiría en 3 después de entregar 3 de 5 — el botón mandaría al servidor una
          // cantidad mayor a la que falta y el operador vería un error por haber acertado.
          <Renglon key={`${l.id}-${l.delivered}`} l={l}
            onEntregar={(qty) => acciones.entregarLinea(o.id, l.id, qty)}
            onQuitar={() => acciones.quitarRenglon(o.id, l)} />
        ))}
        {listo && !sinProductos && (
          <HStack color="fg.success" py={1} gap={1}>
            <LuCheck size={16} />
            <Text fontSize="sm" fontWeight="600">Todo entregado</Text>
          </HStack>
        )}
        {sinProductos && <Text fontSize="sm" color="fg.muted" py={1}>Sin productos</Text>}
      </VStack>

      {/* Toda combinación ofrece algo que cierra el pedido o dice dónde se cierra. El incidente fue
          una tarjeta con todo entregado, sin deuda y sin un solo botón: la única salida era
          cancelar, y el servidor la rechaza porque ya salió comida. */}
      <HStack gap={2}>
        {/* Entregar todo desaparece cuando ya no falta nada: un botón que no hace nada enseña a
            ignorar el que sí hace. */}
        {!listo && (
          <Button flex="1" minH={TAP} colorPalette="green" onClick={() => acciones.entregarTodo(o)}>
            Entregar todo
          </Button>
        )}
        {/* Lo vivo entregado y sin deuda: entregar el pedido lo cierra. */}
        {listo && !sinProductos && !debe && (
          <Button flex="1" minH={TAP} colorPalette="green" loading={acciones.cerrando(o)}
            disabled={acciones.cerrando(o)} onClick={() => acciones.cerrarEntregado(o)}>
            Cerrar pedido
          </Button>
        )}
        {listo && !sinProductos && debe && (
          <Text flex="1" fontSize="sm" fontWeight="700" color="orange.600">
            Falta cobrar {money(o.outstanding, o.currency)}
          </Text>
        )}
        {!sinProductos && (
          <Button flex="1" minH={TAP} colorPalette="orange" variant={debe ? 'solid' : 'outline'}
            onClick={() => acciones.abrirCuenta(o)}>
            Abrir cuenta
          </Button>
        )}
        {sinProductos && !tienePagos && (
          <Button flex="1" minH={TAP} colorPalette="gray" loading={acciones.cerrando(o)}
            disabled={acciones.cerrando(o)} onClick={() => acciones.cerrarVacio(o)}>
            Cerrar pedido
          </Button>
        )}
        {sinProductos && tienePagos && (
          <Text flex="1" fontSize="sm" fontWeight="700" color="orange.600">
            {acciones.puedeDevolverPagos ? 'Tiene pagos por devolver' : 'Tiene pagos por devolver: avisa a quien encargue la caja'}
          </Text>
        )}
        {/* El camino para devolverlos: la hoja de cobro con las fichas de sus pagos. Solo con el
            permiso; sin él, el texto de arriba dice a quién acudir. */}
        {sinProductos && tienePagos && acciones.puedeDevolverPagos && (
          <Button minH={TAP} variant="outline" colorPalette="gray" onClick={() => acciones.cobrar(o)}>
            Devolver pagos
          </Button>
        )}
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton aria-label="Más" variant="outline" minH={TAP} minW={TAP}>
              <LuEllipsisVertical />
            </IconButton>
          </MenuTrigger>
          {/* Los renglones del menú eran los únicos controles tappables de esta pantalla sin el
              piso de 44 px: la receta `md` de Chakra da 12 px de padding sobre 20 px de texto, o sea
              32. El tercero cancela el pedido y repone inventario, y estaba pegado al segundo.
              Va con separador y con aire: la constitución pide separar las acciones destructivas, y
              aquí un dedo que erra por 6 px repone stock que no se repuso. */}
          <MenuContent minW="220px">
            <MenuItem value="comanda" minH={TAP} px={3} onClick={() => acciones.comanda(o)}>Reimprimir comanda</MenuItem>
            {(ofreceQuitarFaltante || ofreceCancelar) && <MenuSeparator />}
            {ofreceQuitarFaltante && (
              <MenuItem value="cancel-pending" minH={TAP} px={3} mt={1}
                onClick={() => acciones.quitarFaltante(o)}>Quitar lo que falta</MenuItem>
            )}
            {ofreceQuitarFaltante && ofreceCancelar && <MenuSeparator />}
            {ofreceCancelar && (
              <MenuItem value="cancel" minH={TAP} px={3} mt={1} color="fg.error"
                onClick={() => acciones.cancelar(o)}>Cancelar pedido</MenuItem>
            )}
          </MenuContent>
        </MenuRoot>
      </HStack>
    </Box>
  );
}

// Un producto que todavía debe salir.
//
// El botón verde entrega TODO lo que falta con un tap, que es el caso de siempre. El contador solo
// aparece cuando falta más de uno: es la excepción —salen 3 de 5 alitas y las otras 2 siguen en la
// freidora— y cobrarle un tap al caso común para servir a la excepción está al revés.
function Renglon({ l, onEntregar, onQuitar }: {
  l: BoardLine; onEntregar: (qty: number) => void; onQuitar: () => void;
}) {
  const falta = faltante(l);
  const [cantidad, setCantidad] = useState(falta);
  const parcial = falta > 1;
  // Con piezas pagadas el servidor rechaza quitarlo: primero se devuelve el pago. El bote se queda
  // en su lugar, apagado y diciendo por qué, para que la fila no cambie de forma.
  const pagado = Number(l.paidQty ?? 0) > 0;
  const extras = [...(l.modifiers ?? []), ...(l.notes ? [l.notes] : [])];

  return (
    <HStack role="listitem" gap={1.5} align="center" borderWidth="1px" borderColor="border" borderRadius="md" px={1.5} py={1}>
      <Text fontWeight="800" fontSize="sm" minW="1.75rem" textAlign="center" flexShrink={0}>
        {Number(l.qty)}
      </Text>
      <Box flex="1" minW={0}>
        <Text fontWeight="600" fontSize="sm" lineHeight="1.25" lineClamp={1}>{l.name}</Text>
        {/* En una cocina "Alitas" y "Alitas BBQ sin cebolla" son platillos distintos. Sin esto la
            tarjeta no alcanza a reemplazar la libreta. */}
        {extras.length > 0 && (
          <Text fontSize="2xs" color="fg.muted" lineHeight="1.25">{extras.join(' · ')}</Text>
        )}
        {l.allergy && <AvisoDeAlergia texto={l.allergy} />}
        {Number(l.delivered) > 0 && (
          <Text fontSize="2xs" color="orange.600" lineHeight="1.25">
            salieron {Number(l.delivered)} de {Number(l.qty)}
          </Text>
        )}
      </Box>
      {parcial && (
        <HStack gap={0.5} flexShrink={0}>
          <IconButton aria-label="Uno menos" size="sm" variant="ghost" minH={TAP} minW={TAP}
            disabled={cantidad <= 1} onClick={() => setCantidad((c) => Math.max(1, c - 1))}>
            <LuMinus />
          </IconButton>
          <Text minW="1.25rem" textAlign="center" fontWeight="700" fontSize="sm">{cantidad}</Text>
          <IconButton aria-label="Uno más" size="sm" variant="ghost" minH={TAP} minW={TAP}
            disabled={cantidad >= falta} onClick={() => setCantidad((c) => Math.min(falta, c + 1))}>
            <LuPlus />
          </IconButton>
        </HStack>
      )}
      <Button size="sm" minH={TAP} px={3} colorPalette="green" flexShrink={0}
        onClick={() => onEntregar(parcial ? cantidad : falta)}>
        <LuCheck />
      </Button>
      {/* Quitar el renglón. Va DESPUÉS de entregar y separado, porque es la acción destructiva de la
          fila y la constitución pide separarla. En una fila tan apretada no hay distancia que dé
          seguridad de verdad, así que la barrera real es el diálogo: no borra al tocar, pregunta —
          y de paso dice qué pasa con el ingrediente. */}
      {pagado ? (
        <Button aria-label={`Quitar ${l.name}`} size="sm" variant="ghost" colorPalette="gray"
          minH={TAP} minW={TAP} ml={1} px={1} flexShrink={0} disabled flexDirection="column" gap={0}>
          <LuTrash2 />
          <Text as="span" fontSize="2xs" lineHeight="1">Pagado</Text>
        </Button>
      ) : (
        <IconButton aria-label={`Quitar ${l.name}`} size="sm" variant="ghost" colorPalette="red"
          minH={TAP} minW={TAP} ml={1} flexShrink={0} onClick={onQuitar}>
          <LuTrash2 />
        </IconButton>
      )}
    </HStack>
  );
}

// Entregadas del día: quien tiene orders.delivered_view las ve para reimprimir y para cobrar lo que
// quedó pendiente; «Devolver» llega solo con payments.void.
// TOPADA para no competir con el flujo operativo de arriba: en una jornada llena son decenas.
function Entregadas({ orders, corteDeVista, zona, onRefund, onTicket, onAbrirCuenta }: {
  orders: BoardOrder[];
  zona: string;
  // El negocio elige cuándo se vacía esta lista; el rótulo tiene que decir esa misma ventana.
  corteDeVista?: string;
  // Sin el permiso de devolver dinero no llega, y el renglón no ofrece «Devolver».
  onRefund?: (o: BoardOrder) => void;
  onTicket: (o: BoardOrder) => void;
  // Una entregada que debe se cobra en su cuenta, en Vender (caso 25).
  onAbrirCuenta?: (o: BoardOrder) => void;
}) {
  return (
    <Box>
      <HStack mb={2} gap={2}>
        <Text fontWeight="700">{tituloDeEntregadas(corteDeVista)}</Text>
        <Badge borderRadius="full" px={2}>{orders.length}</Badge>
      </HStack>
      {orders.length === 0 ? (
        <Text color="fg.subtle" fontSize="sm">{vacioDeEntregadas(corteDeVista)}</Text>
      ) : (
        <VStack align="stretch" gap={1.5}>
          {orders.map((o) => {
            const debe = Number(o.outstanding) > 0;
            const marca = marcaDe(o);
            // En uno de plataforma el cliente va junto al número: es con lo que se busca.
            const conNumero = numeroDeApp(o) !== '';
            const estado = marca ? estadoDeCerrado(o.platformTracking, marca.label) : null;
            return (
              <Flex key={o.id} data-delivered-row data-platform={marca?.label} bg="bg.panel" borderWidth="1px"
                borderColor={debe ? 'orange.300' : 'border'}
                {...(marca ? { borderLeftWidth: ACCENT_W, borderLeftColor: marca.accent } : {})} borderRadius="lg"
                px={3} py={1.5} justify="space-between" align="center" gap={2}>
                <HStack gap={2} minW={0}>
                  {marca && <Iniciales marca={marca} />}
                  <Box minW={0}>
                    <Text fontWeight="700" lineHeight="1.2" lineClamp={1}>
                      {tituloDe(o)}{conNumero && o.customerName ? ` · ${o.customerName}` : ''}
                    </Text>
                    <Text fontSize="xs" color="fg.muted" lineClamp={1}>
                      <Origen o={o} /><RefCorta o={o} />{SERVICE_META[o.serviceType]?.label ?? o.serviceType}
                      {!conNumero && o.customerName ? ` · ${o.customerName}` : ''}
                      {` · ${diaCortoYHora(o.openedAt, zona)}`}
                    </Text>
                  </Box>
                </HStack>
                <HStack gap={2} flexShrink={0}>
                  {estado && <Badge colorPalette={estado.color} variant="subtle">{estado.texto}</Badge>}
                  <MarcaDeDevolucion o={o} />
                  <Text fontWeight="700">{money(o.total, o.currency)}</Text>
                  {/* Aquí es donde el pendiente deja de tener remedio: el cliente ya se fue con la
                      comida. Por eso el camino a su cuenta vive junto al aviso. */}
                  {debe && onAbrirCuenta && (
                    <Button size="sm" minH={TAP} colorPalette="orange" onClick={() => onAbrirCuenta(o)}>
                      Abrir cuenta · debe {money(o.outstanding, o.currency)}
                    </Button>
                  )}
                  <Button size="sm" minH={TAP} variant="outline" onClick={() => onTicket(o)}>Ticket</Button>
                  {/* Devolver solo lo que SE COBRÓ. El botón vivía al lado de "Cobrar $220" en la
                      misma tarjeta, y tocarlo anotaba $220 de pérdida por un ingreso que nunca
                      ocurrió — mientras la cuenta por cobrar desaparecía del contador sin haberse
                      cobrado. Ofrecer una acción que el servidor va a rechazar es peor que no
                      ofrecerla: el operador la toca con el cliente enfrente. Y lo cobrado se resta
                      de lo ya devuelto: devuelto todo, el botón solo podía rebotar. */}
                  {onRefund && quedaPorDevolver(o) > 0 && (
                    <Button size="sm" minH={TAP} variant="outline" colorPalette="red"
                      onClick={() => onRefund(o)}>Devolver</Button>
                  )}
                </HStack>
              </Flex>
            );
          })}
        </VStack>
      )}
    </Box>
  );
}
