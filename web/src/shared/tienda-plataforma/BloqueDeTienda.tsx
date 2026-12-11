import { useState } from 'react';
import { Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { useIsFetching, useQueryClient } from '@tanstack/react-query';

import { tiendasApi, type DuracionDePausa, type EstadoDeTienda } from '../../api/tiendasDePlataforma';
import { can } from '../../app/permissions';
import { Picker } from '../../components/Picker';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useSessionStore } from '../../stores/session';
import { errorDeAccion, estaPausada, motivo, problema } from './textos';
import { CLAVE_TIENDAS, useCambioDeTienda } from './useEstadoDeTiendas';

const DURACIONES: { valor: DuracionDePausa; texto: string }[] = [
  { valor: '15m', texto: '15 min' }, { valor: '30m', texto: '30 min' }, { valor: '1h', texto: '1 h' },
  { valor: '2h', texto: '2 h' }, { valor: 'rest_of_day', texto: 'Resto del día' },
];

// De 5 a 180 min en pasos de 5: el techo es el de Uber (3 h) y el paso evita mandar 7 por un dedazo.
const MINUTOS = Array.from({ length: 36 }, (_, i) => (i + 1) * 5).map((m) => ({ value: String(m), label: `${m} min` }));

/**
 * BloqueDeTienda es el control de UNA tienda de Uber (spec 115, maqueta C): el estado, pausar o
 * reabrir y el tiempo de preparación. El mismo componente vive en la hoja de Pedidos y en la tarjeta
 * de Plataformas › Resumen. El fallo va ARRIBA, bajo el estado: abajo quedaba bajo el pliegue a 600 px.
 */
export function BloqueDeTienda({ tienda }: { tienda: EstadoDeTienda }) {
  const user = useSessionStore((s) => s.user);
  const hora = useHoraDelNegocio();
  const qc = useQueryClient();
  const puedePausar = can('platforms.store_pause', user);
  const puedeConfigurar = can('platforms.configure', user);
  const consultando = useIsFetching({ queryKey: CLAVE_TIENDAS }) > 0;
  // Un solo fallo a la vista: el de la última acción. Con uno por mutación, el rojo de una pausa
  // fallida seguía ahí después de un cambio que sí salió.
  const [fallo, setFallo] = useState<unknown>(null);
  const alResponder = { onMutate: () => setFallo(null), onError: (e: unknown) => setFallo(e) };
  const pausar = useCambioDeTienda((d: DuracionDePausa) => tiendasApi.pausar(tienda.connectionId, d), alResponder);
  const reabrir = useCambioDeTienda(() => tiendasApi.reabrir(tienda.connectionId), alResponder);
  const tiempo = useCambioDeTienda((m: number) => tiendasApi.tiempo(tienda.connectionId, m), alResponder);
  const ocupado = pausar.isPending || reabrir.isPending || tiempo.isPending;

  if (tienda.problem) {
    return (
      <VStack align="stretch" gap={2}>
        <Text color="fg.warning" fontWeight="600">{problema(tienda.problem)}</Text>
        <HStack justify="space-between">
          <Text fontSize="sm" color="fg.muted">Intento de las {hora.soloHora(tienda.checkedAt)}</Text>
          <Button minH="44px" variant="outline" loading={consultando} onClick={() => void qc.invalidateQueries({ queryKey: CLAVE_TIENDAS })}>
            Reintentar
          </Button>
        </HStack>
      </VStack>
    );
  }

  const abierta = tienda.state === 'open';
  const m = motivo(tienda);
  const vuelve = estaPausada(tienda) && tienda.pausedUntil ? ` · vuelve a las ${hora.soloHora(tienda.pausedUntil)}` : '';
  return (
    <VStack align="stretch" gap={2}>
      <Box>
        <Text fontWeight="700" color={abierta ? 'fg.success' : 'fg.warning'}>
          {abierta ? 'Abierta: recibe pedidos' : `${m.texto}${vuelve}`}
        </Text>
        {!abierta && m.ayuda && <Text fontSize="sm">{m.ayuda}</Text>}
        <Text fontSize="sm" color="fg.muted">Actualizado {hora.soloHora(tienda.checkedAt)}</Text>
      </Box>
      {fallo != null && <Text role="alert" color="fg.error" fontWeight="600">{errorDeAccion(fallo)}</Text>}
      {puedePausar && abierta && (
        <Box>
          <Text fontSize="sm" fontWeight="600" color="fg.muted" mb={1}>Pausar por</Text>
          <HStack gap={2} wrap="wrap">
            {DURACIONES.map((d) => (
              <Button key={d.valor} minH="44px" minW="76px" variant="outline" disabled={ocupado}
                loading={pausar.isPending && pausar.variables === d.valor} onClick={() => pausar.mutate(d.valor)}>
                {d.texto}
              </Button>
            ))}
          </HStack>
        </Box>
      )}
      {puedePausar && tienda.reopenable && (
        <HStack>
          <Button minH="44px" px={6} disabled={ocupado} loading={reabrir.isPending} onClick={() => reabrir.mutate()}>
            Reabrir ahora
          </Button>
        </HStack>
      )}
      {tienda.prepTimeMinutes !== undefined && (puedeConfigurar ? (
        <HStack justify="space-between" borderTopWidth="1px" pt={2} gap={3}>
          <Text fontWeight="600">Tiempo de preparación</Text>
          <Box w="150px" flexShrink={0}>
            <Picker title="Tiempo de preparación" value={String(tienda.prepTimeMinutes)} options={opcionesCon(tienda.prepTimeMinutes)}
              searchThreshold={100} disabled={ocupado} onChange={(v) => tiempo.mutate(Number(v))} />
          </Box>
        </HStack>
      ) : (
        <Text fontSize="sm" color="fg.muted">Tiempo de preparación: {tienda.prepTimeMinutes} min</Text>
      ))}
    </VStack>
  );
}

// opcionesCon agrega el valor actual si no es múltiplo de 5: Uber lo acepta en segundos y alguien
// pudo ponerlo desde su app; sin él, el selector salía vacío y parecía que no había dato.
function opcionesCon(actual: number) {
  return MINUTOS.some((o) => o.value === String(actual))
    ? MINUTOS
    : [...MINUTOS, { value: String(actual), label: `${actual} min` }].sort((a, b) => Number(a.value) - Number(b.value));
}
