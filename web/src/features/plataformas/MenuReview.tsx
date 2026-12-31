import { useState } from 'react';
import { Box, Button, Grid, HStack, Spinner, Text, VStack } from '@chakra-ui/react';
import { LuArrowLeft, LuCircleAlert, LuCircleCheck, LuUpload } from 'react-icons/lu';
import { useMutation, useQuery } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import type { ConexionDePlataforma } from '../../api/plataformas';
import { platformMenuApi, type MenuReviewResult, type MenuReviewRow, type UploadStatus } from '../../api/platformMenu';
import { Page } from '../../components/Page';
import { moneyExact } from '../../utils/format';
import { CheckUpload } from './CheckUpload';
import { useRefreshStore } from './useRefreshStore';

const GROUPS: { kind: MenuReviewRow['kind']; title: string; total: string }[] = [
  { kind: 'price', title: 'Cambian de precio', total: 'Precios que cambian' },
  { kind: 'removed', title: 'Salen', total: 'Salen' },
  { kind: 'added', title: 'Entran', total: 'Entran' },
  { kind: 'other', title: 'Otros cambios', total: 'Otros cambios' },
];
const SKIPPED: Record<MenuReviewResult['skipped'][number]['reason'], string> = {
  product_inactive: 'Producto inactivo',
  item_gone: 'Ya no está en Uber Eats',
  already_published: 'Ya está publicado',
};

type Notice = 'changed' | 'rejected' | string;

// MenuReview es el último paso antes de escribir en la plataforma (spec 123, maqueta B): qué cambia
// contra lo publicado en este momento, y el botón que lo sube. Con `restore`, qué cambia al volver al
// menú que había antes de esa subida. Ocupa la pantalla completa: mientras sube no hay nada que tocar.
export function MenuReview({ store, restore, onClose }: {
  store: ConexionDePlataforma;
  restore?: { id: number; label: string };
  onClose: () => void;
}) {
  const refresh = useRefreshStore(store.id);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [done, setDone] = useState<{ id: number; status: UploadStatus } | null>(null);
  const review = useQuery({
    queryKey: ['menu-review', store.id, restore?.id ?? null],
    queryFn: () => platformMenuApi.review(store.id, restore?.id),
    // Lo revisado es de este momento: ni se guarda ni se cambia solo bajo el dedo de quien confirma.
    gcTime: 0, staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false, retry: false,
  });
  const upload = useMutation({
    mutationFn: (fingerprint: string) => platformMenuApi.upload(store.id, fingerprint, restore?.id),
    onMutate: () => setNotice(null),
    onSuccess: (r) => { setDone(r); refresh(); },
    onError: (e) => {
      const code = e instanceof ApiError ? e.code : '';
      setNotice(code === 'MENU_REVIEW_STALE' ? 'changed' : code === 'PLATFORM_MENU_REJECTED' ? 'rejected'
        : e instanceof ApiError ? e.message : 'No se pudo subir. Revisa otra vez.');
      // Sin respuesta del servidor tampoco se sabe si subió: la revisión nueva lo dice.
      void review.refetch();
      refresh();
    },
  });

  const title = restore ? `Volver al menú anterior al ${restore.label}` : 'Revisar y subir';
  const data = review.data;
  return (
    <Page fill py={4}>
      <HStack gap={3} mb={3}>
        <Button minH="44px" variant="outline" disabled={upload.isPending} onClick={onClose}><LuArrowLeft /> Volver al menú</Button>
        <Text fontSize="lg" fontWeight="700" lineClamp={1}>{title} · {store.label}</Text>
      </HStack>
      {upload.isPending ? (
        <VStack py={10} gap={3} borderWidth="1px" borderRadius="lg" role="status">
          <Spinner size="xl" /><Text fontSize="lg" fontWeight="700">Subiendo a Uber Eats…</Text>
        </VStack>
      ) : done?.status === 'uploaded' ? (
        <VStack py={10} gap={4} borderWidth="1px" borderRadius="lg" role="status">
          <Box color="fg.success"><LuCircleCheck size={48} /></Box>
          <Text fontSize="lg" fontWeight="700">{restore ? 'Menú anterior restaurado' : 'Uber Eats ya tiene el menú nuevo'}</Text>
          <Button minH="52px" px={10} onClick={onClose}>Listo</Button>
        </VStack>
      ) : done?.status === 'unconfirmed' ? (
        <Box p={6} borderWidth="1px" borderRadius="lg" maxW="420px" mx="auto" w="100%">
          <CheckUpload store={store} uploadId={done.id} onResolved={(r) => {
            if (r.status === 'uploaded') { setDone(r); return; }
            setDone(null);
            setNotice('rejected');
            void review.refetch();
          }} />
        </Box>
      ) : review.isFetching ? (
        <Text color="fg.muted">Leyendo el menú de Uber Eats…</Text>
      ) : !data || review.isError ? (
        <HStack gap={3} wrap="wrap">
          <Text color="fg.muted">{review.error instanceof ApiError ? review.error.message : 'No se pudo leer el menú'}.</Text>
          <Button minH="44px" variant="outline" onClick={() => void review.refetch()}>Reintentar</Button>
        </HStack>
      ) : (
        <>
          {notice && (
            <HStack role="alert" bg={notice === 'changed' ? 'orange.subtle' : 'red.subtle'} borderRadius="lg" px={3} minH="44px" mb={3}>
              <LuCircleAlert />
              <Text fontWeight="700">
                {notice === 'changed' ? 'El menú cambió, revisa otra vez'
                  : notice === 'rejected' ? `Uber Eats no aceptó la subida.${restore ? '' : ' Tus cambios siguen por subir.'}` : notice}
              </Text>
            </HStack>
          )}
          <Grid templateColumns="minmax(0, 1fr) 300px" gap={4} flex="1" minH={0}>
            <Box data-testid="revision" minH={0} overflowY="auto" borderWidth="1px" borderRadius="lg">
              <Rows data={data} />
            </Box>
            <VStack align="stretch" gap={3} borderWidth="1px" borderRadius="lg" p={4} alignSelf="start">
              {GROUPS.map((g) => ({ ...g, n: data.changes.filter((c) => c.kind === g.kind).length }))
                .filter((g) => g.kind !== 'other' || g.n > 0)
                .map((g) => (
                  <HStack key={g.kind} justify="space-between">
                    <Text color="fg.muted">{g.total}</Text><Text fontSize="2xl" fontWeight="800">{g.n}</Text>
                  </HStack>
                ))}
              {data.wouldBeEmpty && <Text color="fg.error" fontWeight="600">La tienda se quedaría sin platillos.</Text>}
              <Button minH="52px" disabled={data.changes.length === 0 || data.wouldBeEmpty} onClick={() => upload.mutate(data.fingerprint)}>
                <LuUpload /> {restore ? 'Restaurar en Uber Eats' : 'Subir a Uber Eats'}
              </Button>
            </VStack>
          </Grid>
        </>
      )}
    </Page>
  );
}

function Rows({ data }: { data: MenuReviewResult }) {
  const head = (t: string, n: number) => <Text px={3} pt={3} pb={1} fontSize="sm" fontWeight="700" color="fg.muted">{t} ({n})</Text>;
  return (
    <>
      {data.changes.length === 0 && <Text p={3} color="fg.muted">Nada cambiaría en Uber Eats.</Text>}
      {data.skipped.length > 0 && (
        <Box bg="orange.subtle">
          {head('Ya no aplican', data.skipped.length)}
          {data.skipped.map((s) => (
            <HStack key={s.changeId} minH="44px" px={3} borderBottomWidth="1px" justify="space-between" gap={3}>
              <Text fontWeight="600" lineClamp={2}>{s.name}</Text>
              <Text fontSize="sm" flexShrink={0}>{SKIPPED[s.reason]}</Text>
            </HStack>
          ))}
        </Box>
      )}
      {GROUPS.map(({ kind, title }) => {
        const rows = data.changes.filter((c) => c.kind === kind);
        return rows.length > 0 && (
          <Box key={kind}>
            {head(title, rows.length)}
            {rows.map((c, i) => (
              <Box key={`${c.name}${i}`} borderBottomWidth="1px" px={3}>
              <HStack minH="44px" justify="space-between" gap={3}>
                <Text fontWeight="600" lineClamp={2}>{c.name}</Text>
                <HStack gap={3} flexShrink={0}>
                  {kind === 'price' && c.before !== null && (
                    <><Text color="fg.muted" textDecoration="line-through" fontSize="sm">{moneyExact(c.before)}</Text><Text color="fg.muted">→</Text></>
                  )}
                  {(c.after ?? c.before) !== null && (
                    <Text fontWeight="800" minW="80px" textAlign="end" color={kind === 'removed' ? 'fg.muted' : undefined}>
                      {moneyExact((c.after ?? c.before) as string)}
                    </Text>
                  )}
                </HStack>
              </HStack>
              {c.extras.length > 0 && (
                <Box pb={2} pl={4}>
                  <Text fontSize="sm" color="fg.muted">Con {c.extras.length === 1 ? '1 extra' : `${c.extras.length} extras`}</Text>
                  {c.extras.map((e, j) => (
                    <HStack key={`${e.name}${j}`} justify="space-between" gap={3} fontSize="sm">
                      <Text>{e.name}</Text><Text fontWeight="600">{moneyExact(e.price)}</Text>
                    </HStack>
                  ))}
                </Box>
              )}
              </Box>
            ))}
          </Box>
        );
      })}
    </>
  );
}
