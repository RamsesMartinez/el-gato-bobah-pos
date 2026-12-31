import { Button, Text, VStack } from '@chakra-ui/react';
import { useMutation } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import type { ConexionDePlataforma } from '../../api/plataformas';
import { platformMenuApi, type UploadResult } from '../../api/platformMenu';
import { useRefreshStore } from './useRefreshStore';

// CheckUpload: la plataforma no contestó una subida y se comprueba leyendo su menú (spec 123).
export function CheckUpload({ store, uploadId, onResolved }: {
  store: ConexionDePlataforma;
  uploadId: number;
  onResolved?: (r: UploadResult) => void;
}) {
  const refresh = useRefreshStore(store.id);
  const check = useMutation({
    mutationFn: () => platformMenuApi.check(store.id, uploadId),
    onSuccess: (r) => { refresh(); if (r.status !== 'unconfirmed') onResolved?.(r); },
  });
  return (
    <VStack align="stretch" gap={2}>
      <Text fontWeight="600">No sabemos si llegó a Uber Eats</Text>
      <Button minH="52px" loading={check.isPending} onClick={() => check.mutate()}>Comprobar</Button>
      {check.data?.status === 'unconfirmed' && (
        <Text role="status" fontSize="sm">Todavía no aparece. Comprueba otra vez en unos minutos.</Text>
      )}
      {check.error && (
        <Text role="alert" fontSize="sm" color="fg.error">
          {check.error instanceof ApiError ? check.error.message : 'No se pudo comprobar. Intenta de nuevo.'}
        </Text>
      )}
    </VStack>
  );
}
