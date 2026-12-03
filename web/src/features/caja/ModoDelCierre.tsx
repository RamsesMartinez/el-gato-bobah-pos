import { useState } from 'react';
import { Box, HStack, Text } from '@chakra-ui/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { backofficeApi } from '../../api/backoffice';
import { Segmented } from '../../components/Segmented';
import { toaster } from '../../components/ui/toaster';
import { mensajeDeError } from '../../api/mensajes';

type Modo = 'warn' | 'block';

const QUE_HACE: Record<Modo, string> = {
  warn: 'Se puede cerrar y queda en la bitácora. Su entrada sigue abierta para que marque su salida.',
  block: 'No se cierra hasta que marque su salida, o hasta que alguien con permiso cierre sin ella y escriba el motivo.',
};

// ModoDelCierre (spec 101, maqueta A): qué hace el cierre si quien abrió no marcó su salida. Se
// guarda al tocar, a diferencia de la tolerancia: no hay número que teclear ni nada que confirmar, y
// otro toque lo deshace. Mientras guarda no se puede tocar, y si falla vuelve al valor del servidor.
export function ModoDelCierre() {
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ['cash', 'close-settings'], queryFn: backofficeApi.cashCloseSettings });
  const [elegido, setElegido] = useState<Modo | null>(null);
  const guardar = useMutation({
    mutationFn: (m: Modo) => backofficeApi.setCashCloseOpenerMode(m),
    // Lo guardado entra a la caché antes de soltar lo elegido: sin eso, entre soltarlo y la nueva
    // lectura se ve un instante el valor anterior.
    onSuccess: (r) => {
      qc.setQueryData<{ tolerance: string; openerClockOutMode?: Modo }>(['cash', 'close-settings'],
        (old) => (old ? { ...old, openerClockOutMode: r.openerClockOutMode } : old));
      qc.invalidateQueries({ queryKey: ['cash'] });
      toaster.create({ title: 'Ajuste guardado', type: 'success' });
    },
    onError: (e) => toaster.create({ title: 'No se pudo guardar el ajuste', description: mensajeDeError(e), type: 'error' }),
    onSettled: () => setElegido(null),
  });
  // Sin el modo (la API anterior durante una subida) no se adivina uno.
  const servidor = data?.openerClockOutMode;
  if (!servidor) return null;
  const modo = elegido ?? servidor;
  const titulo = 'Al cerrar, si quien abrió no marcó su salida';
  return (
    <Box borderWidth="1px" borderRadius="lg" p={4} bg="bg.panel">
      <Text fontWeight="700" mb={1}>{titulo}</Text>
      <Text fontSize="sm" color="fg.muted" mb={3} maxW="70ch">{QUE_HACE[modo]}</Text>
      <HStack>
        <Segmented label={titulo} value={modo} disabled={guardar.isPending}
          onChange={(m) => { if (m === modo) return; setElegido(m); guardar.mutate(m); }}
          options={[{ value: 'warn', label: 'Avisar' }, { value: 'block', label: 'Bloquear' }]} />
      </HStack>
    </Box>
  );
}
