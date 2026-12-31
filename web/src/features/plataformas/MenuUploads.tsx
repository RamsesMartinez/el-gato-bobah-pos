import { Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { LuArrowLeft, LuUndo2 } from 'react-icons/lu';
import { useQuery } from '@tanstack/react-query';
import type { ConexionDePlataforma } from '../../api/plataformas';
import { menuUploadsKey, platformMenuApi, type MenuUpload, type UploadStatus } from '../../api/platformMenu';
import { Page } from '../../components/Page';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { CheckUpload } from './CheckUpload';

const STATUS: Record<UploadStatus, string> = {
  uploaded: 'Subido', rejected: 'Uber Eats no lo aceptó', unconfirmed: 'Sin confirmar', in_progress: 'Subiendo…',
};

// MenuUploads: las últimas subidas de la tienda. De cada una queda el menú que había antes, y se puede
// volver a él con la misma revisión y confirmación.
export function MenuUploads({ store, onRestore, onClose }: {
  store: ConexionDePlataforma;
  onRestore: (u: { id: number; label: string }) => void;
  onClose: () => void;
}) {
  const hora = useHoraDelNegocio();
  const { data, isPending, isError, refetch } = useQuery({
    queryKey: menuUploadsKey(store.id), queryFn: () => platformMenuApi.uploads(store.id),
    refetchInterval: (query) => (query.state.data?.some((u) => u.status === 'in_progress') ? 5000 : false),
  });
  const what = (u: MenuUpload) => (u.restoredFrom !== null ? 'Restauración' : u.changeCount === 1 ? '1 cambio' : `${u.changeCount} cambios`);
  const open = data?.some((u) => u.status === 'unconfirmed' || u.status === 'in_progress');
  return (
    <Page fill py={4}>
      <HStack gap={3} mb={3}>
        <Button minH="44px" variant="outline" onClick={onClose}><LuArrowLeft /> Volver al menú</Button>
        <Text fontSize="lg" fontWeight="700">Subidas · {store.label}</Text>
      </HStack>
      {isPending && <Text color="fg.muted">Cargando…</Text>}
      {isError && (
        <HStack gap={3}><Text color="fg.muted">No se pudieron traer las subidas.</Text>
          <Button minH="44px" variant="outline" onClick={() => void refetch()}>Reintentar</Button></HStack>
      )}
      {data?.length === 0 && <Text color="fg.muted">Todavía no se ha subido nada.</Text>}
      {data && data.length > 0 && (
        <Box flex="1" minH={0} overflowY="auto" borderWidth="1px" borderRadius="lg">
          {data.map((u) => (
            <HStack key={u.id} data-testid={`subida-${u.id}`} minH="60px" px={3} py={2} borderBottomWidth="1px" justify="space-between" gap={3}>
              <VStack align="start" gap={0}>
                <Text fontWeight="600">{hora.fechaYHora(u.at)} · {u.by}</Text>
                <Text fontSize="sm" color={u.status === 'uploaded' ? 'fg.muted' : 'fg.error'}>{what(u)}{u.status === 'unconfirmed' ? '' : ` · ${STATUS[u.status]}`}</Text>
              </VStack>
              <HStack gap={3}>
                {u.status === 'unconfirmed' && <CheckUpload store={store} uploadId={u.id} />}
                {(u.status === 'uploaded' || u.status === 'unconfirmed') && (
                  <Button minH="44px" variant="outline" disabled={open && u.status === 'uploaded'}
                    onClick={() => onRestore({ id: u.id, label: hora.fechaYHora(u.at) })}>
                    <LuUndo2 /> Volver a como estaba antes
                  </Button>
                )}
              </HStack>
            </HStack>
          ))}
        </Box>
      )}
    </Page>
  );
}
