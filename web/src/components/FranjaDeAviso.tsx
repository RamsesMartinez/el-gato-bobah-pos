import type { ReactNode } from 'react';
import { Box, HStack, Text } from '@chakra-ui/react';
import { LuTriangleAlert } from 'react-icons/lu';

// FranjaDeAviso es el renglón naranja de arriba de las pantallas de venta: un aviso de una línea y,
// a la derecha, lo que se puede hacer. Mide 44 px con o sin botón, así no salta de alto entre un
// usuario que puede actuar y uno que solo lee, y no se encoge: quien la pone reparte el resto del
// alto (Page fill o flex="1" minH={0}).
export function FranjaDeAviso({ children, acciones }: { children: ReactNode; acciones?: ReactNode }) {
  return (
    <HStack role="status" bg="orange.subtle" borderBottomWidth="1px" borderColor="orange.emphasized"
      px={3} py={0} minH="44px" gap={3} justify="space-between" flexShrink={0}>
      <HStack gap={2} minW={0}>
        <Box color="orange.fg" flexShrink={0}><LuTriangleAlert size={18} /></Box>
        <Text fontSize="sm" truncate>{children}</Text>
      </HStack>
      {acciones && <HStack gap={1} flexShrink={0}>{acciones}</HStack>}
    </HStack>
  );
}
