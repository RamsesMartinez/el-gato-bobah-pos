import { Box, HStack, Text } from '@chakra-ui/react';

import type { SalesSummary } from '../../api/sales';
import type { PlatformMoney } from '../../api/settlements';
import { CifrasDePlataforma } from '../../components/CifrasDePlataforma';
import { money } from '../../utils/format';

// El resumen de arriba de la pantalla.
//
// Cada cifra dice qué incluye, y la separación no es estética: la propina es dinero del personal
// que pasa por la caja, la cancelada es ingreso que no ocurrió, y el envío ya está DENTRO del
// total. Ponerlos como renglones hermanos sin decirlo invita a sumarlos y a reportar una venta que
// el negocio no tuvo.
export function SalesSummaryTiles({ resumen, plataformas, cargando }: {
  resumen?: SalesSummary;
  /** Las tres cifras de plataformas. Solo se pintan si el periodo tiene alguna liquidación. */
  plataformas?: PlatformMoney;
  cargando?: boolean;
}) {
  if (!resumen) {
    return (
      <Box borderWidth="1px" borderRadius="lg" p={4}>
        <Text color="fg.muted">{cargando ? 'Calculando…' : 'Sin datos del periodo'}</Text>
      </Box>
    );
  }

  const pendiente = resumen.pending ?? { count: 0, amount: '0' };
  return (
    // UNA sola fila con scroll horizontal, en este orden: Total → Por cobrar → Perdido → medios → separador →
    // lo demás. Medido a 1024×600: dos filas (tiles y medios) dejaban la tabla en DOS renglones. Y
    // el orden no es estético: los medios son lo que prueba que el Total cuadra, así que van pegados
    // a él y no pasado el borde derecho. El degradado del borde avisa que la fila sigue.
    <Box position="relative">
      <HStack gap={2} overflowX="auto" pb={1} pr={8} css={{ scrollbarWidth: 'none' }} align="stretch">
        <Tile label="Total" valor={money(resumen.total)} nota="cobrado − devuelto" destacado />
        {pendiente.count > 0 && (
          <Tile label="Por cobrar" valor={money(pendiente.amount)} tono="orange"
            nota={`no entra al total · ${pendiente.count} ${pendiente.count === 1 ? 'pedido' : 'pedidos'}`} />
        )}
        {/* Junto a «Por cobrar» y antes de los medios: es la otra cifra que NO está en el total, y al
            final de la fila no se veía sin deslizar a 1024×600 (dueño, 2026-10-09). */}
        {(resumen.writtenOff?.count ?? 0) > 0 && resumen.writtenOff && (
          <Tile label="Perdido" valor={money(resumen.writtenOff.amount)}
            nota={`no entra al total · ${resumen.writtenOff.count} ${resumen.writtenOff.count === 1 ? 'pedido' : 'pedidos'}`} />
        )}
        {resumen.byMethod.map((m) => (
          <Medio key={m.methodId} m={m} />
        ))}

        <Box alignSelf="stretch" borderLeftWidth="1px" mx={1} flexShrink={0} />
        <Tile label="Ventas" valor={String(resumen.count)} nota="sin canceladas" />
        <Tile label="Ticket promedio" valor={money(resumen.average)} nota="de los pedidos" />
        {Number(resumen.tips) > 0 && <Tile label="Propinas" valor={money(resumen.tips)} nota="no entra al total" />}
        {resumen.cancelled.count > 0 && (
          <Tile label="Canceladas" valor={money(resumen.cancelled.amount)} nota={`${resumen.cancelled.count}`} />
        )}
        {resumen.refunded.count > 0 && (
          <Tile label="Devoluciones" valor={money(resumen.refunded.amount)} nota={`${resumen.refunded.count}`} />
        )}
        {resumen.cancelledLines.count > 0 && (
          <Tile label="Renglones cancelados" valor={money(resumen.cancelledLines.amount)} nota={`${resumen.cancelledLines.count}`} />
        )}

        {/* Lo que impide que las cifras de plataformas se resten con las de arriba es que cada una
            lleva SOBRE CUÁNTOS PEDIDOS habla: los conjuntos son distintos —hay pedidos vendidos
            cuyo documento todavía no llega— y sin el conteo tres importes hermanos se restan a ojo.
            Es la forma exacta del fondo de caja que dejó un turno con $4,500 de faltante. */}
        {plataformas && plataformas.llegoAlBanco.orders > 0 && (
          <>
            <Box alignSelf="stretch" borderLeftWidth="1px" mx={1} flexShrink={0} />
            <CifrasDePlataforma cifras={plataformas} />
          </>
        )}
      </HStack>
      <Box position="absolute" top={0} right={0} bottom={1} w={8} pointerEvents="none"
        bgGradient="to-l" gradientFrom="bg" gradientTo="transparent" />
    </Box>
  );
}

// Un medio de pago: lo cobrado neto. Lo devuelto se dice como YA RESTADO y en gris: en rojo y con
// un «−» se leía como algo pendiente de restar, y el operador lo restaba otra vez a ojo.
function Medio({ m }: { m: SalesSummary['byMethod'][number] }) {
  const devuelto = Number(m.refunds ?? 0);
  const propina = Number(m.tipRefunds ?? 0);
  const rebotado = Number(m.bounced ?? 0);
  return (
    <Box borderWidth="1px" borderRadius="lg" px={3} py={2} minW="130px" bg="bg.subtle" flexShrink={0}>
      <Text fontSize="xs" color="fg.muted" whiteSpace="nowrap">{m.method}</Text>
      <Text fontSize="lg" fontWeight="700" whiteSpace="nowrap" color={Number(m.total) < 0 ? 'fg.error' : undefined}>
        {money(m.total)}
      </Text>
      {devuelto > 0 && (
        <Text fontSize="2xs" color="fg.muted" whiteSpace="nowrap">ya restados {money(devuelto)} devueltos</Text>
      )}
      {propina > 0 && (
        <Text fontSize="2xs" color="fg.muted" whiteSpace="nowrap">+ {money(propina)} de propina devuelta</Text>
      )}
      {rebotado > 0 && (
        <Text fontSize="2xs" color="fg.muted" whiteSpace="nowrap">ya restados {money(rebotado)} rebotados</Text>
      )}
    </Box>
  );
}

function Tile({ label, valor, nota, destacado, tono }: {
  label: string; valor: string; nota?: string; destacado?: boolean; tono?: 'orange';
}) {
  return (
    <Box borderWidth="1px" borderRadius="lg" px={3} py={2} minW="120px" flexShrink={0}
      borderColor={tono === 'orange' ? 'orange.300' : undefined}
      bg={destacado ? 'colorPalette.subtle' : 'bg.panel'}>
      <Text fontSize="xs" color="fg.muted" whiteSpace="nowrap">{label}</Text>
      <Text fontSize={destacado ? '2xl' : 'xl'} fontWeight="800" whiteSpace="nowrap">{valor}</Text>
      {nota && <Text fontSize="2xs" color="fg.muted" whiteSpace="nowrap">{nota}</Text>}
    </Box>
  );
}
