import { useState } from 'react';
import { Box, Button, HStack, Input, Spinner, Tabs, Text, VStack } from '@chakra-ui/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { posApi } from '../../api/pos';
import type { SaleRow } from '../../api/sales';
import {
  DialogRoot, DialogBackdrop, DialogContent, DialogHeader, DialogBody,
  DialogTitle, DialogCloseTrigger,
} from '../../components/ui/dialog';
import { useUiStore } from '../../stores/ui';
import { LiquidacionSheet } from '../../shared/LiquidacionSheet';
import { settlementsApi } from '../../api/settlements';
import { money } from '../../utils/format';
import { round2 } from '../../domain/cobro';
import { etiquetaEstado, etiquetaTipo } from '../../domain/etiquetasDeVenta';
import { diaCortoYHora, fechaYHora } from '../../utils/horaDelNegocio';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import { OrderHistoryTimeline } from '../../shared/audit/OrderHistoryTimeline';
import type { PaymentView } from '../../types/pos';
import { CambiarTerminalSheet } from './CambiarTerminalSheet';
import { orderRef } from '../../utils/orderRef';

// El detalle de una venta: sus renglones con modificadores y de dónde salió el dinero.
//
// Reusa `GET /orders/{id}`, que ya devuelve exactamente esto. Un endpoint propio solo haría falta
// el día que el detalle lleve costo o margen por renglón — eso sí es información de gestión y el
// endpoint de órdenes no exige rol.
//
// Los datos de cabecera (folio, estado) salen del renglón que ya se tiene en la
// tabla, así que el diálogo pinta algo útil desde el primer cuadro y no una pantalla en blanco
// mientras carga.
export function SaleDetailDialog({ venta: sale, isOpen, onClose }: {
  venta: SaleRow;
  isOpen: boolean;
  onClose: () => void;
}) {
  const horaNegocio = useHoraDelNegocio();
  const palette = useUiStore((s) => s.palette);
  const qc = useQueryClient();
  const [folio, setFolio] = useState(sale.platformOrderRef);
  const [error, setError] = useState('');
  const [capturando, setCapturando] = useState(false);
  // La pestaña de historial existe solo con el permiso: sin él, el detalle se ve como siempre, sin
  // una fila de pestañas que le quite alto.
  const user = useSessionStore((s) => s.user);
  const canSeeHistory = can('audit.view', user);
  const [tab, setTab] = useState<'venta' | 'historial'>('venta');
  // La liquidación se consulta aparte del pedido: es otro momento y otro camino, y un pedido de
  // mostrador no la tiene. El 404 es la respuesta legítima de "todavía no llega el documento", así
  // que no se reintenta.
  const liquidacion = useQuery({
    queryKey: ['settlement', sale.id],
    queryFn: () => settlementsApi.get(sale.id),
    enabled: isOpen && !!sale.platform,
    retry: false,
  });
  const guardarFolio = useMutation({
    mutationFn: () => posApi.setPlatformRef(sale.id, folio.trim()),
    onSuccess: (r) => {
      setFolio(r.platformOrderRef);
      setError('');
      // Se invalida la LISTA y el RESUMEN: con el filtro de pendientes puesto, el pedido acaba de
      // salir del conjunto, y dejar la tabla con él dentro haría que el conteo de arriba y las
      // filas de abajo dejaran de cuadrar.
      void qc.invalidateQueries({ queryKey: ['sales'] });
    },
    onError: (e: Error) => setError(e.message),
  });
  const { data, isLoading } = useQuery({
    queryKey: ['orders', sale.id],
    queryFn: () => posApi.order(sale.id),
    enabled: isOpen,
  });
  // Los devueltos ya no son dinero del pedido: no se listan ni se corrigen aquí.
  const vivos = (data?.payments ?? []).filter((p) => !p.voided);
  // Con una sola terminal activa no hay a dónde mover un pago: no se ofrece.
  const terminales = useQuery({ queryKey: ['card-terminals'], queryFn: posApi.cardTerminals,
    enabled: isOpen && can('payments.change_terminal', user) });
  const canChangeTerminal = can('payments.change_terminal', user)
    && (terminales.data?.items ?? []).filter((t) => !t.archived).length >= 2;
  const [cambiando, setCambiando] = useState<PaymentView | null>(null);

  return (
    <DialogRoot open={isOpen} onOpenChange={(e) => { if (!e.open) onClose(); }} size="lg" scrollBehavior="inside">
      <DialogBackdrop />
      <DialogContent colorPalette={palette}>
        <DialogHeader>
          <Box>
            <DialogTitle>
              {sale.folioName || orderRef(sale) || 'Venta'} · {money(sale.total)}
            </DialogTitle>
            {/* La referencia en su renglón (spec 104): con un nombre largo, en la misma línea empujaba las pestañas. */}
            {sale.folioName && orderRef(sale) && <Text fontSize="sm" color="fg.muted">{orderRef(sale)}</Text>}
          </Box>
        </DialogHeader>
        <DialogCloseTrigger />
        {/* Las pestañas van FUERA del cuerpo con scroll: fijas bajo el encabezado. */}
        {canSeeHistory && (
          <Tabs.Root value={tab} onValueChange={(e) => setTab(e.value as 'venta' | 'historial')} px={6}>
            <Tabs.List>
              <Tabs.Trigger value="venta" minH="44px">Venta</Tabs.Trigger>
              <Tabs.Trigger value="historial" minH="44px">Historial</Tabs.Trigger>
            </Tabs.List>
          </Tabs.Root>
        )}
        <DialogBody minH={0}>
          {tab === 'historial' && canSeeHistory ? <OrderHistoryTimeline orderId={sale.id} /> : (
          <VStack align="stretch" gap={4}>
            <VStack align="stretch" gap={1}>
              <DetailRow k="Estado" v={etiquetaEstado(sale.status)} />
              <DetailRow k="Tipo" v={sale.platform || etiquetaTipo(sale.serviceType)} />
              <DetailRow k="Abierta" v={fechaHora(sale.openedAt, horaNegocio.zona)} />
              {sale.completedAt && <DetailRow k="Cerrada" v={fechaHora(sale.completedAt, horaNegocio.zona)} />}
              {sale.openedBy && <DetailRow k="Atendió" v={sale.openedBy} />}
              {sale.customer && <DetailRow k="Cliente" v={sale.customer} />}
              {/* El folio de la plataforma se ve COMPLETO aquí —en la tabla va truncado— y se
                  escribe o corrige desde aquí. Solo aparece en pedidos de plataforma: en uno de
                  mostrador el dato no existe. */}
              {sale.platform && (
                <HStack justify="space-between" align="center" gap={3} py={1}>
                  <Text fontSize="sm" color="fg.muted" flexShrink={0}>
                    Folio de {sale.platform}
                  </Text>
                  <HStack gap={2} flex="1" justify="flex-end">
                    <Input size="sm" minH="44px" maxW="260px"
                      aria-label={`Folio de ${sale.platform}`}
                      placeholder="Sin capturar"
                      value={folio}
                      onChange={(e) => { setFolio(e.target.value); setError(''); }}
                      autoComplete="off" autoCapitalize="off" spellCheck={false} />
                    <Button size="sm" minH="44px" px={4}
                      disabled={!folio.trim() || folio.trim() === sale.platformOrderRef || guardarFolio.isPending}
                      onClick={() => guardarFolio.mutate()}>
                      Guardar
                    </Button>
                  </HStack>
                </HStack>
              )}
              {error && <Text fontSize="sm" color="fg.error">{error}</Text>}
              {/* La liquidación: lo que la plataforma se quedó. NO se suma ni se resta de ninguna
                  cifra de arriba — es dinero que el negocio vendió y no recibió, y mezclarlo con el
                  total reescribiría lo que el POS cobró. */}
              {sale.platform && (
                <HStack justify="space-between" align="center" gap={3} py={1}>
                  <Text fontSize="sm" color="fg.muted" flexShrink={0}>Liquidación</Text>
                  <HStack gap={2} flex="1" justify="flex-end">
                    <Text fontSize="sm" fontWeight={liquidacion.data ? '700' : '400'}
                      color={liquidacion.data ? undefined : 'fg.muted'}>
                      {/* "Sin registrar" y no "$0": todavía no se sabe cuánto cobró la plataforma,
                          que es distinto de saber que no cobró nada. */}
                      {liquidacion.data
                        ? `Se quedó ${money(sumar(liquidacion.data.commissionAmount, liquidacion.data.withholdings))} · llegó ${money(liquidacion.data.netAmount)}`
                        : 'Sin registrar'}
                    </Text>
                    <Button size="sm" minH="44px" px={4} variant="outline"
                      onClick={() => setCapturando(true)}>
                      {liquidacion.data ? 'Corregir' : 'Registrar'}
                    </Button>
                  </HStack>
                </HStack>
              )}
              {/* Solo cuando hubo: un renglón que siempre dice $0 enseña a no leer esta zona, que
                  es donde vive el dinero. */}
              {Number(sale.discount) > 0 && (
                // Una promoción de plataforma se lee distinta de un descuento de mostrador (spec 100).
                // Sin quién la pagó dice «Descuento»: nulo es «no se registró», no «la tienda».
                <DetailRow k={data?.discountAbsorbedBy
                  ? `Promoción de ${sale.platform || 'la plataforma'} · la paga ${data.discountAbsorbedBy === 'store' ? 'la tienda' : sale.platform || 'la plataforma'}`
                  : 'Descuento'}
                  v={sale.discountBy
                    ? `-${money(sale.discount)} · ${sale.discountBy}`
                    : `-${money(sale.discount)}`} />
              )}
              {Number(sale.tips) > 0 && <DetailRow k="Propina" v={money(sale.tips)} />}
              {Number(sale.deliveryFee) > 0 && <DetailRow k="Envío" v={money(sale.deliveryFee)} />}
              {Number(sale.refund) > 0 && (
                <DetailRow k="Devuelto" v={sale.lastRefundAt
                  ? `${money(sale.refund)} · ${diaCortoYHora(sale.lastRefundAt, horaNegocio.zona)}`
                  : money(sale.refund)} />
              )}
              {Number(sale.paid ?? 0) < Number(sale.total) && sale.status !== 'cancelada' && sale.status !== 'reembolsada' && (
                <DetailRow k="Cobrado" v={money(sale.paid ?? '0')} />
              )}
              {Number(sale.paid ?? 0) < Number(sale.total) && sale.status !== 'cancelada' && sale.status !== 'reembolsada' && (
                <DetailRow k="Por cobrar" v={money(round2(Number(sale.total) - Number(sale.paid ?? 0) - Number(sale.writtenOff ?? 0)))} />
              )}
            </VStack>

            {/* Un renglón por pago, con la terminal donde se cobró: es lo que se compara contra el
                cierre de cada terminal. Reemplaza al «Medio de pago» que juntaba los nombres. */}
            <Box borderTopWidth="1px" pt={3}>
              <Text fontWeight="700" mb={2} id="pagos-de-la-venta">Pagos</Text>
              {!isLoading && vivos.length === 0 && <Text color="fg.muted" fontSize="sm">Sin cobrar</Text>}
              <VStack as="ul" aria-labelledby="pagos-de-la-venta" align="stretch" gap={2} listStyleType="none">
                {vivos.map((p) => {
                  const tarjeta = p.methodKind === 'tarjeta';
                  // Un pago rebotado ya no es dinero del pedido: no tiene terminal que corregir.
                  const conBoton = tarjeta && canChangeTerminal && !p.bounced;
                  return (
                    <HStack as="li" key={p.id} minH={conBoton ? '44px' : undefined} justify="space-between" gap={3}>
                      {/* En gris: un pago rebotado sigue en la historia de la venta, pero ya no es dinero cobrado. */}
                      <Text fontSize="sm" flex="1" minW={0} color={p.bounced ? 'fg.muted' : undefined}>
                        {tarjeta ? `${p.methodName} · ${p.terminalName ?? 'Sin terminal'}` : p.methodName}
                        {p.bounced && ' · rebotado'}
                      </Text>
                      <Text fontSize="sm" fontWeight="700" whiteSpace="nowrap" color={p.bounced ? 'fg.muted' : undefined}>{money(p.amount)}</Text>
                      {conBoton && (
                        <Button size="sm" minH="44px" px={3} variant="outline"
                          aria-label={`Cambiar terminal del pago ${p.number}`}
                          onClick={() => setCambiando(p)}>
                          Cambiar terminal
                        </Button>
                      )}
                    </HStack>
                  );
                })}
              </VStack>
            </Box>

            <Box borderTopWidth="1px" pt={3}>
              <Text fontWeight="700" mb={2}>Qué se vendió</Text>
              {isLoading && <HStack><Spinner size="sm" /><Text color="fg.muted">Cargando renglones…</Text></HStack>}
              {!isLoading && (data?.lines ?? []).length === 0 && (
                <Text color="fg.muted">Esta venta no tiene renglones.</Text>
              )}
              <VStack align="stretch" gap={2}>
                {(data?.lines ?? []).map((l, i) => (
                  <Box key={i}>
                    <HStack justify="space-between" align="baseline">
                      <Text fontWeight="600">{l.quantity}× {l.productName}</Text>
                      <Text fontWeight="600" whiteSpace="nowrap">{money(l.lineTotal)}</Text>
                    </HStack>
                    {(l.modifiers ?? []).map((m, j) => (
                      <HStack key={j} justify="space-between" pl={4}>
                        <Text fontSize="sm" color="fg.muted">
                          + {m.name}{m.quantity > 1 ? ` ×${m.quantity}` : ''}
                        </Text>
                        {Number(m.priceDelta) !== 0 && (
                          <Text fontSize="sm" color="fg.muted">{money(m.priceDelta)}</Text>
                        )}
                      </HStack>
                    ))}
                    {l.notes && <Text fontSize="sm" color="orange.fg" pl={4}>{l.notes}</Text>}
                  </Box>
                ))}
              </VStack>
            </Box>
          </VStack>
          )}
        </DialogBody>
        {cambiando && (
          <CambiarTerminalSheet orderId={sale.id} pago={cambiando} onCerrar={() => setCambiando(null)} />
        )}
        {sale.platform && (
          <LiquidacionSheet orderId={sale.id} plataforma={sale.platform}
            folio={sale.platformOrderRef || orderRef(sale) || undefined} total={sale.total}
            isOpen={capturando} onClose={() => setCapturando(false)} />
        )}
      </DialogContent>
    </DialogRoot>
  );
}

function DetailRow({ k, v }: { k: string; v: string }) {
  return (
    <HStack justify="space-between" align="baseline">
      <Text color="fg.muted" fontSize="sm">{k}</Text>
      <Text fontWeight="600" fontSize="sm" textAlign="end">{v}</Text>
    </HStack>
  );
}

// La zona llega como parámetro: esta es una función de módulo y el hook solo vive en un componente.
function fechaHora(iso: string, zone: string): string {
  return fechaYHora(iso, zone);
}

// sumar dos importes que vienen como string del servidor. Solo para PINTAR: ninguna cifra que se
// cobre o se guarde se calcula en el front.
function sumar(a: string, b: string): number {
  return (Number(a) || 0) + (Number(b) || 0);
}
