import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Box, Button, HStack, SimpleGrid, Spinner, Text, VStack } from '@chakra-ui/react';
import { LuCheck, LuPlay, LuVolume2 } from 'react-icons/lu';
import { INCOMING_SOUND_KEY, saveIncomingSound, getIncomingSound, type IncomingSoundSettings } from '../../../api/incomingSound';
import { Picker } from '../../../components/Picker';
import { alarmaDeLaApp } from '../../../shared/entrantes/alarma';
import { SOUNDS, soundLabel } from '../../../shared/entrantes/sounds';

const CADA = [2, 3, 5, 10, 15].map((s) => ({ value: String(s), label: `Cada ${s} s` }));
const VOLUMEN = [100, 75, 50, 25].map((v) => ({ value: String(v), label: v === 100 ? 'Máximo' : `${v} %` }));
const BASE = 'base';

// IncomingAlertSection (spec 112, maqueta C): cómo suena el aviso de pedido entrante. Arriba, para
// quién se elige (el base o una plataforma, con lo que tiene); abajo, los sonidos con su botón para
// escucharlos, que se eligen de un toque. Cada toque guarda el ajuste entero, como Asistencia: lo
// marcado es siempre lo que respondió el servidor, nunca una elección que no se guardó.
export function IncomingAlertSection() {
  const qc = useQueryClient();
  // Se relee al abrir: otra persona pudo cambiar algo, o conectar una tienda, mientras tanto.
  const { data, isError, refetch } = useQuery({ queryKey: INCOMING_SOUND_KEY, queryFn: getIncomingSound, refetchOnMount: 'always' });
  const guardar = useMutation({
    mutationFn: saveIncomingSound,
    // El aviso del shell relee esta misma llave cada 15 s: una lectura que salió antes de guardar y
    // llega después desmarcaría lo recién guardado y regresaría la alarma al ajuste viejo.
    onMutate: () => qc.cancelQueries({ queryKey: INCOMING_SOUND_KEY }),
    onSuccess: (v) => qc.setQueryData(INCOMING_SOUND_KEY, v),
  });
  const [elegida, setElegida] = useState<string>(BASE);
  const [sonando, setSonando] = useState<string | null>(null);

  if (isError) {
    return (
      <HStack role="alert" justify="space-between" borderWidth="1px" borderColor="border" borderRadius="lg" px={5} py={3}>
        <Text fontSize="sm">No se pudo leer el aviso de pedidos.</Text>
        <Button variant="outline" minH="44px" onClick={() => refetch()}>Reintentar</Button>
      </HStack>
    );
  }
  if (!data) return <Spinner aria-label="Cargando" />;

  const plataformas = data.platforms ?? [];
  // Si la plataforma elegida ya no está (se desconectó su tienda), se vuelve a Base, marcada.
  const plataforma = plataformas.find((p) => String(p.id) === elegida);
  const para = plataforma ? elegida : BASE;
  const actual = plataforma ? (plataforma.sound ?? BASE) : data.sound;
  // Solo viaja la plataforma que cambió: el servidor deja como están las que no vienen, y así una
  // pantalla con la lista vieja no pisa lo que otra persona guardó en otra plataforma.
  const cambiar = (p: Partial<IncomingSoundSettings>) =>
    guardar.mutate({ sound: data.sound, everySeconds: data.everySeconds, volume: data.volume, platforms: [], ...p });
  const elegir = (id: string) => {
    if (!plataforma) cambiar({ sound: id });
    else cambiar({ platforms: [{ ...plataforma, sound: id === BASE ? null : id }] });
  };
  const escuchar = async (id: string) => {
    // «Sonando» solo si de verdad sonó: con el audio bloqueado el botón no finge.
    if (!(await alarmaDeLaApp.preview({ sound: id, everySeconds: data.everySeconds, volume: data.volume }))) return;
    setSonando(id);
    setTimeout(() => setSonando((s) => (s === id ? null : s)), 1500);
  };

  const pestañas = [
    { id: BASE, label: 'Base', resumen: soundLabel(data.sound) },
    ...plataformas.map((p) => ({ id: String(p.id), label: p.name, resumen: p.sound ? soundLabel(p.sound) : 'Igual que el base' })),
  ];

  return (
    <VStack align="stretch" gap={4}>
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        <HStack role="group" aria-label="Aviso para" gap={1} mb={3} overflowX="auto" flexWrap="nowrap">
          {pestañas.map((p) => {
            const on = p.id === para;
            return (
              <Button key={p.id} aria-pressed={on} minH="44px" h="auto" py={1} gap={0} flexShrink={0} flexDirection="column"
                variant={on ? 'subtle' : 'ghost'} colorPalette={on ? undefined : 'gray'} onClick={() => setElegida(p.id)}>
                <Text fontWeight="700">{p.label}</Text>
                <Text fontSize="xs" color="fg.muted">{p.resumen}</Text>
              </Button>
            );
          })}
        </HStack>
        {plataformas.length === 0 && (
          <Text fontSize="sm" color="fg.muted" mb={3}>
            Cuando conectes una tienda de una plataforma (Plataformas → Conexión), aquí podrás darle su propio sonido.
          </Text>
        )}
        <SimpleGrid columns={2} gap={2}>
          {plataforma && (
            <Button gridColumn="span 2" minH="52px" aria-pressed={actual === BASE} justifyContent="space-between"
              variant={actual === BASE ? 'subtle' : 'outline'} colorPalette={actual === BASE ? undefined : 'gray'}
              disabled={guardar.isPending} onClick={() => elegir(BASE)}>
              Igual que el base {actual === BASE && <LuCheck aria-hidden />}
            </Button>
          )}
          {SOUNDS.map((s) => {
            const on = actual === s.id;
            return (
              <HStack key={s.id} gap={1}>
                <Button flex="1" minH="52px" aria-pressed={on} justifyContent="space-between"
                  variant={on ? 'subtle' : 'outline'} colorPalette={on ? undefined : 'gray'}
                  disabled={guardar.isPending} onClick={() => elegir(s.id)}>
                  {s.label} {on && <LuCheck aria-hidden />}
                </Button>
                <Button minH="52px" minW="52px" variant="ghost" colorPalette="gray"
                  aria-label={`${sonando === s.id ? 'Sonando' : 'Escuchar'} ${s.label}`} onClick={() => void escuchar(s.id)}>
                  {sonando === s.id ? <LuVolume2 /> : <LuPlay />}
                </Button>
              </HStack>
            );
          })}
        </SimpleGrid>
      </Box>
      {guardar.isError && (
        <Text role="alert" fontSize="sm" color="fg.error">No se pudo guardar. Vuelve a intentarlo.</Text>
      )}
      <HStack gap={4} align="start">
        <Box flex="1">
          <Text fontSize="sm" color="fg.muted" mb={1}>Se repite</Text>
          <Picker title="Se repite" value={String(data.everySeconds)} options={CADA} focusSearch={false}
            disabled={guardar.isPending} onChange={(v) => cambiar({ everySeconds: Number(v) })} />
        </Box>
        <Box flex="1">
          <Text fontSize="sm" color="fg.muted" mb={1}>Volumen</Text>
          <Picker title="Volumen" value={String(data.volume)} options={VOLUMEN} focusSearch={false}
            disabled={guardar.isPending} onChange={(v) => cambiar({ volume: Number(v) })} />
          {data.volume < 100 && (
            <Text fontSize="sm" color="fg.muted" mt={1}>El aviso suena al {data.volume} % del volumen de la tableta.</Text>
          )}
        </Box>
      </HStack>
    </VStack>
  );
}
