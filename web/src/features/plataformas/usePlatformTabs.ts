import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router';
import { listarConexiones, type ConexionDePlataforma } from '../../api/plataformas';
import { useMenu } from '../../hooks/useMenu';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import type { MenuPlatform } from '../../types/pos';
import { deliveryPlatforms } from './marca';

// La clave con la que todas las secciones comparten la lista de tiendas: dar de alta o quitar una
// la invalida y el conteo de la pestaña y los chips se mueven en las cuatro.
export const CONNECTIONS_KEY = ['platform-connections'] as const;

export interface PlatformTabs {
  platforms: MenuPlatform[];
  platform: MenuPlatform | null;
  /** Las tiendas de la plataforma elegida, en el orden del servidor (la dada de alta primero). */
  stores: ConexionDePlataforma[];
  /** null = «Todas» (solo con `allStores`) o la plataforma no tiene tiendas. */
  store: ConexionDePlataforma | null;
  allConnections: ConexionDePlataforma[];
  loading: boolean;
  /** No se pudo traer la lista de tiendas: no es lo mismo que «no hay ninguna». */
  error: boolean;
  retry: () => void;
  selectPlatform: (id: number) => void;
  selectStore: (id: number | null) => void;
}

// usePlatformTabs lee y escribe la plataforma y la tienda elegidas en la búsqueda de la URL
// (`?p=<plataforma>&t=<tienda>`): recargar no las pierde, y un acceso desde Resumen llega a la misma
// tienda. Por omisión, la primera plataforma y su primera tienda; con `allStores`, «Todas».
export function usePlatformTabs({ allStores = false, preferStores = false }: { allStores?: boolean; preferStores?: boolean } = {}): PlatformTabs {
  const [params, setParams] = useSearchParams();
  const { data: menu, isPending: menuPending } = useMenu();
  // La lista de tiendas la sirve el servidor a quien configura plataformas. Sin ese permiso
  // (quien solo ve ventas en Liquidaciones) no se pide —sería un 403 en cada visita— y queda «Todas».
  const canConfigure = can('platforms.configure', useSessionStore((s) => s.user));
  const conns = useQuery({ queryKey: CONNECTIONS_KEY, queryFn: listarConexiones, enabled: canConfigure });

  const platforms = deliveryPlatforms(menu?.platforms ?? []);
  const allConnections = conns.data ?? [];
  const tParam = params.get('t');
  const pParam = Number(params.get('p'));
  // Un enlace con solo la tienda (el «volver» de Emparejar) llega a la plataforma de esa tienda.
  const byStore = allConnections.find((c) => String(c.id) === tParam);
  const platform = platforms.find((p) => p.id === pParam)
    ?? platforms.find((p) => p.id === byStore?.platformId)
    ?? (preferStores ? platforms.find((p) => allConnections.some((c) => c.platformId === p.id)) : undefined)
    ?? platforms[0]
    ?? null;
  const stores = allConnections.filter((c) => c.platformId === platform?.id);
  const chosen = stores.find((s) => String(s.id) === tParam) ?? null;
  const store = chosen ?? (allStores ? null : stores[0] ?? null);

  const write = (change: (p: URLSearchParams) => void) =>
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      change(next);
      return next;
    }, { replace: true });

  return {
    platforms,
    platform,
    stores,
    store,
    allConnections,
    loading: menuPending || (canConfigure && conns.isPending),
    error: conns.isError,
    retry: () => void conns.refetch(),
    selectPlatform: (id) => write((p) => { p.set('p', String(id)); p.delete('t'); }),
    selectStore: (id) => write((p) => {
      if (platform) p.set('p', String(platform.id));
      if (id === null) p.delete('t');
      else p.set('t', String(id));
    }),
  };
}

// storeQuery arma `?p=&t=` para un enlace a otra sección que llegue a la misma tienda.
export function storeQuery(platformId: number, storeId?: number | null, extra: Record<string, string> = {}): string {
  const p = new URLSearchParams({ p: String(platformId) });
  if (storeId) p.set('t', String(storeId));
  for (const [k, v] of Object.entries(extra)) p.set(k, v);
  return `?${p.toString()}`;
}
