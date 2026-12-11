import { Box, Text } from '@chakra-ui/react';

// El aviso de alergia bajo el platillo. Es el mismo en «Por aceptar» y en el tablero: una alergia
// se reconoce por su forma, y dos pantallas con dos formas obligan a aprender las dos. Colores del
// tema (no hex) para que se lea también en tema oscuro. Envuelve y nunca se recorta: un texto cortado
// esconde justo lo que importa.
export function AvisoDeAlergia({ texto }: { texto: string }) {
  return (
    <Box role="note" colorPalette="red" bg="colorPalette.subtle" color="colorPalette.fg"
      borderRadius="md" px={1.5} py={0.5} mt={0.5}>
      <Text fontSize="sm" lineHeight="1.3">
        <Text as="strong" fontWeight="800">Alergia</Text> {texto}
      </Text>
    </Box>
  );
}
