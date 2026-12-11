import { Box, Text, VStack } from '@chakra-ui/react';

import type { EstadoDeTienda } from '../../api/tiendasDePlataforma';
import { DrawerBackdrop, DrawerBody, DrawerCloseTrigger, DrawerContent, DrawerHeader, DrawerRoot } from '../../components/ui/drawer';
import { BloqueDeTienda } from './BloqueDeTienda';

/** HojaDeTienda es la hoja inferior con el control de cada tienda de Uber (spec 115). */
export function HojaDeTienda({ abierta, onClose, tiendas }: { abierta: boolean; onClose: () => void; tiendas: EstadoDeTienda[] }) {
  return (
    <DrawerRoot open={abierta} placement="bottom" onOpenChange={(e) => { if (!e.open) onClose(); }}>
      <DrawerBackdrop />
      <DrawerContent borderTopRadius="l3" maxH="85dvh" display="flex" flexDirection="column">
        <DrawerCloseTrigger />
        <DrawerHeader pb={1}>
          <Text fontSize="lg" fontWeight="700">Tienda en Uber Eats</Text>
        </DrawerHeader>
        <DrawerBody flex="1" minH={0} overflowY="auto" pb={4}>
          <VStack align="stretch" gap={4}>
            {tiendas.map((t) => (
              <Box key={t.connectionId}>
                {tiendas.length > 1 && <Text fontWeight="800" mb={1}>{t.label}</Text>}
                <BloqueDeTienda tienda={t} />
              </Box>
            ))}
          </VStack>
        </DrawerBody>
      </DrawerContent>
    </DrawerRoot>
  );
}
