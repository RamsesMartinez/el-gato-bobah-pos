import { useState } from 'react';
import { Box, HStack, Text } from '@chakra-ui/react';
import { money } from '../utils/format';
import { InfoButton } from './InfoButton';

// La forma de las cifras de plataforma (el resumen de liquidaciones). Va aquí y no importada de
// `api`: un componente común no habla con la red, recibe lo que pinta.
export interface PlatformFigure {
  amount: string;
  orders: number;
  incluye: string;
  excluye: string;
}

export interface PlatformFigures {
  vendido: PlatformFigure;
  seQuedoLaPlataforma: PlatformFigure;
  llegoAlBanco: PlatformFigure;
  sinLiquidar: { orders: number };
  sinFolio: { orders: number };
}

/**
 * Las cinco cifras de plataforma, como tarjetas hermanas para una fila con desplazamiento propio.
 * Las usan Ventas y Liquidaciones: dos copias divergirían en lo que cada cifra incluye.
 *
 * Lo que impide que se resten entre sí es que cada importe lleva SOBRE CUÁNTOS PEDIDOS habla: los
 * conjuntos son distintos —hay pedidos vendidos cuyo documento todavía no llega— y tres importes
 * hermanos sin conteo se restan a ojo. Es la forma exacta del fondo de caja que dejó un turno con
 * $4,500 de faltante.
 */
export function CifrasDePlataforma({ cifras, alwaysShowCounts }: {
  cifras: PlatformFigures;
  /** Liquidaciones pinta los conteos aunque sean cero; en Ventas un cero no ocupa lugar. */
  alwaysShowCounts?: boolean;
}) {
  return (
    <>
      <MoneyTile c={cifras.vendido} label="Vendido por plataformas" />
      <MoneyTile c={cifras.seQuedoLaPlataforma} label="Se quedó la plataforma" />
      <MoneyTile c={cifras.llegoAlBanco} label="Llegó al banco" />
      {(alwaysShowCounts || cifras.sinLiquidar.orders > 0) && (
        <CountTile label="Sin liquidar" value={cifras.sinLiquidar.orders} note="falta su documento" />
      )}
      {(alwaysShowCounts || cifras.sinFolio.orders > 0) && (
        <CountTile label="Sin folio de plataforma" value={cifras.sinFolio.orders} note="no se pueden conciliar" />
      )}
    </>
  );
}

// El detalle de qué incluye y qué excluye va detrás de un botón de ayuda y no como texto fijo: cuatro
// líneas de prosa por tarjeta gastan el alto que la tabla necesita. Y botón, no tooltip: en tableta
// no hay hover.
function MoneyTile({ c, label }: { c: PlatformFigure; label: string }) {
  const [open, setOpen] = useState(false);
  return (
    <Box borderWidth="1px" borderRadius="lg" pl={3} pr={1} py={1} minW="170px" maxW="260px" bg="bg.panel" flexShrink={0}>
      <HStack gap={0} align="center" justify="space-between">
        <Text fontSize="xs" color="fg.muted" whiteSpace="nowrap">{label}</Text>
        <InfoButton label={`Qué incluye ${label}`} open={open} onToggle={() => setOpen((v) => !v)} />
      </HStack>
      <Text fontSize="xl" fontWeight="800" whiteSpace="nowrap" mt={-2}>{money(c.amount)}</Text>
      {/* El conteo SIEMPRE a la vista: es lo que impide restar las tres cifras. */}
      <Text fontSize="2xs" color="fg.muted" whiteSpace="nowrap">
        {c.orders} {c.orders === 1 ? 'pedido' : 'pedidos'}
      </Text>
      {open && (
        <Text fontSize="xs" color="fg.muted" pr={2} pb={1}>
          Incluye: {c.incluye}. Excluye: {c.excluye}.
        </Text>
      )}
    </Box>
  );
}

function CountTile({ label, value, note }: { label: string; value: number; note: string }) {
  return (
    <Box borderWidth="1px" borderRadius="lg" px={3} py={2} minW="120px" bg="bg.panel" flexShrink={0}>
      <Text fontSize="xs" color="fg.muted" whiteSpace="nowrap">{label}</Text>
      <Text fontSize="xl" fontWeight="800" whiteSpace="nowrap">{value}</Text>
      <Text fontSize="2xs" color="fg.muted" whiteSpace="nowrap">{note}</Text>
    </Box>
  );
}
