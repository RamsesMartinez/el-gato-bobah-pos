import { Badge, Box, Flex, HStack, Text, VStack } from '@chakra-ui/react';
import type { NotDeliveredOutcome, PlatformOrderNotDelivered } from '../../api/pos';
import { money } from '../../utils/format';
import { diaCortoYHora } from '../../utils/horaDelNegocio';

// Cómo terminó, en palabras de quien opera. El motivo (si lo hay) va después.
function etiquetaDeNoEntregado(p: Pick<PlatformOrderNotDelivered, 'outcome' | 'platform'>): { texto: string; color: string } {
  const porOutcome: Record<NotDeliveredOutcome, { texto: string; color: string }> = {
    expired: { texto: 'Venció sin aceptar', color: 'orange' },
    rejected: { texto: 'Rechazado', color: 'gray' },
    cancelled: { texto: `Cancelado en ${p.platform}`, color: 'red' },
    cancelled_after_accept: { texto: 'Cancelado después de aceptarlo', color: 'red' },
  };
  return porOutcome[p.outcome] ?? { texto: 'No se entregó', color: 'gray' };
}

/**
 * NoEntregados es la lista de «Cerrados» con lo que entró de una plataforma y no llegó al cliente:
 * el que venció sin decidir, el rechazado y el cancelado allá, antes o después de aceptarlo. Sin
 * ella esos pedidos desaparecían de la tableta sin rastro (pruebas con Uber del 2026-12-10).
 *
 * Solo lectura: no hay nada que decidir sobre ellos. El total va apagado porque no es venta.
 */
export function NoEntregados({ pedidos, zona }: { pedidos: PlatformOrderNotDelivered[]; zona: string }) {
  if (pedidos.length === 0) return null;
  return (
    <Box mt={4} data-no-entregados>
      <HStack mb={2} gap={2}>
        <Text fontWeight="700">De plataformas, no entregados</Text>
        <Badge borderRadius="full" px={2}>{pedidos.length}</Badge>
      </HStack>
      <VStack align="stretch" gap={1.5}>
        {pedidos.map((p) => {
          const e = etiquetaDeNoEntregado(p);
          return (
            <Flex key={p.incomingId} bg="bg.panel" borderWidth="1px" borderColor="border" borderRadius="lg"
              px={3} py={1.5} justify="space-between" align="center" gap={2} minH="44px">
              <Box minW={0}>
                <Text fontWeight="700" lineHeight="1.2" lineClamp={1}>{p.platform} · {p.displayId}</Text>
                <Text fontSize="xs" color="fg.muted" lineClamp={1}>
                  {diaCortoYHora(p.closedAt, zona)}
                  {p.customerName ? ` · ${p.customerName}` : ''}
                  {/* El motivo que repite la etiqueta («Cancelado en Uber Eats») no se dice dos veces. */}
                  {p.reason && p.reason !== `Cancelado en ${p.platform}` ? ` · ${p.reason}` : ''}
                </Text>
              </Box>
              <HStack gap={2} flexShrink={0}>
                <Badge colorPalette={e.color} variant="subtle">{e.texto}</Badge>
                <Text color="fg.muted" textDecoration="line-through" aria-label={`${money(p.total)}, no se cobró`}>
                  {money(p.total)}
                </Text>
              </HStack>
            </Flex>
          );
        })}
      </VStack>
    </Box>
  );
}
