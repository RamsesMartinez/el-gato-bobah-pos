import { HStack, Text } from '@chakra-ui/react';
import { LuCalendarClock } from 'react-icons/lu';
import { textoProgramado } from '../utils/horaDelNegocio';

/** Para cuándo es un pedido programado; nada en uno normal. A la vista aunque la tarjeta esté plegada. */
export function Programado({ p, zona, ahora }: {
  p: { scheduledFrom?: string; scheduledTo?: string };
  zona: string;
  ahora: Date;
}) {
  const texto = textoProgramado(p, zona, ahora);
  if (!texto) return null;
  return (
    <HStack gap={1.5} mb={2} px={2} py={1} borderRadius="md" bg="blue.subtle" color="blue.fg">
      <LuCalendarClock size={16} style={{ flexShrink: 0 }} />
      <Text fontSize="sm" fontWeight="800">{texto}</Text>
    </HStack>
  );
}
