import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { tiendasApi, type EstadoDeTienda } from '../../api/tiendasDePlataforma';
import { useSessionStore } from '../../stores/session';

/** La llave de caché: la invalidan el evento `platform.store.status_changed` y cada escritura. */
export const CLAVE_TIENDAS = ['platform-stores', 'status'] as const;

/** Con el caché de 15 s del servidor, un cambio sin aviso de Uber se ve en un minuto o menos. */
export const INTERVALO_DE_TIENDAS = 45_000;

/** Las tiendas de Uber de la empresa. Cualquiera que vea Pedidos ve la franja de pausa. */
export function useEstadoDeTiendas(): EstadoDeTienda[] {
  const user = useSessionStore((s) => s.user);
  const { data } = useQuery({
    queryKey: CLAVE_TIENDAS,
    queryFn: tiendasApi.estado,
    enabled: !!user,
    refetchInterval: INTERVALO_DE_TIENDAS,
    retry: false,
  });
  return data ?? [];
}

/** Lo que vuelve de una escritura es el estado releído: reemplaza esa tienda en la lista. */
export function useCambioDeTienda<A>(
  fn: (a: A) => Promise<EstadoDeTienda>,
  avisos: { onMutate?: () => void; onError?: (e: unknown) => void } = {},
) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    // Un sondeo en vuelo traería el estado de ANTES y pisaría lo que la escritura devuelve.
    onMutate: async () => {
      avisos.onMutate?.();
      await qc.cancelQueries({ queryKey: CLAVE_TIENDAS });
    },
    onError: (e) => avisos.onError?.(e),
    onSuccess: (nuevo) => {
      qc.setQueryData<EstadoDeTienda[]>(CLAVE_TIENDAS, (l) => l?.map((t) => (t.connectionId === nuevo.connectionId ? nuevo : t)));
    },
  });
}
