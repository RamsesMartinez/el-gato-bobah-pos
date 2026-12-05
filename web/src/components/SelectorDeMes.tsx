import { useState } from 'react';
import { Box, Button, Flex, HStack, SimpleGrid, Text } from '@chakra-ui/react';
import { DrawerBackdrop, DrawerCloseTrigger, DrawerContent, DrawerRoot } from './ui/drawer';
import {
  mesAnterior, mesBloqueado, mesSiguiente, nombreCortoDelMes, nombreDelMes, rangoDelMes,
} from '../domain/rangoDeFechas';

// SelectorDeMes es el ‹ chip › del selector de periodo (spec 103, maqueta «Selector de mes», opción B):
// el mes que acaba de cerrar cuesta un toque en ‹, y cualquier otro abre la hoja de 12 meses (la base
// visual es la de ExpiryPickerButton). Lo que entrega es el rango del mes: ningún servidor entiende
// «mes X de Y».
export function SelectorDeMes({ anio, mes, activo, hoy, onMes }: {
  // anio y mes: el que dice el chip (mes de 1 a 12).
  anio: number;
  mes: number;
  // activo: el periodo elegido es ese mes.
  activo: boolean;
  // hoy: día del negocio. Apaga los meses futuros y topa el mes en curso.
  hoy: string;
  onMes: (desde: string, hasta: string) => void;
}) {
  const [abierta, setAbierta] = useState(false);
  const [anioHoja, setAnioHoja] = useState(anio);
  const anioDeHoy = Number(hoy.slice(0, 4));
  const elegir = (a: number, m: number) => {
    const r = rangoDelMes(a, m, hoy);
    onMes(r.desde, r.hasta);
    setAbierta(false);
  };
  const ant = mesAnterior(anio, mes);
  const sig = mesSiguiente(anio, mes);

  return (
    <>
      <HStack gap={1}>
        <Button variant="outline" colorPalette="gray" minH="44px" minW="44px" px={0} aria-label="Ver el mes anterior"
          onClick={() => elegir(ant.anio, ant.mes)}>‹</Button>
        <Button minH="44px" px={4} variant={activo ? 'solid' : 'outline'} colorPalette={activo ? undefined : 'gray'}
          aria-pressed={activo} onClick={() => { setAnioHoja(anio); setAbierta(true); }}>
          {nombreDelMes(anio, mes)}
        </Button>
        <Button variant="outline" colorPalette="gray" minH="44px" minW="44px" px={0} aria-label="Ver el mes siguiente"
          disabled={mesBloqueado(sig.anio, sig.mes, hoy)} onClick={() => elegir(sig.anio, sig.mes)}>›</Button>
      </HStack>
      <DrawerRoot open={abierta} placement="bottom" onOpenChange={(e) => { if (!e.open) setAbierta(false); }} size="md">
        <DrawerBackdrop />
        <DrawerContent borderTopRadius="2xl" maxH="90dvh" aria-label="Elegir mes">
          <DrawerCloseTrigger />
          <Box maxW="560px" w="100%" mx="auto" px={4} pt={4} pb={6}>
            <Text fontWeight="700" fontSize="lg" mb={2}>¿Qué mes quieres ver?</Text>
            <Flex justify="space-between" align="center" mb={2}>
              <Button variant="ghost" minH="44px" minW="44px" aria-label="Año anterior"
                onClick={() => setAnioHoja((a) => a - 1)}>‹</Button>
              <Text fontWeight="800">{anioHoja}</Text>
              <Button variant="ghost" minH="44px" minW="44px" aria-label="Año siguiente"
                disabled={anioHoja >= anioDeHoy} onClick={() => setAnioHoja((a) => a + 1)}>›</Button>
            </Flex>
            <SimpleGrid columns={4} gap={1}>
              {Array.from({ length: 12 }, (_, i) => i + 1).map((m) => (
                <Button key={m} minH="44px" variant={activo && anioHoja === anio && m === mes ? 'solid' : 'outline'}
                  colorPalette={activo && anioHoja === anio && m === mes ? undefined : 'gray'}
                  aria-label={`${nombreCortoDelMes(m)} ${anioHoja}`} disabled={mesBloqueado(anioHoja, m, hoy)}
                  onClick={() => elegir(anioHoja, m)}>
                  {nombreCortoDelMes(m)}
                </Button>
              ))}
            </SimpleGrid>
          </Box>
        </DrawerContent>
      </DrawerRoot>
    </>
  );
}
