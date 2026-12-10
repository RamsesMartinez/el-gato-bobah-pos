import type { ReactNode } from 'react';
import { Box, HStack, Text } from '@chakra-ui/react';
import type { ConexionDePlataforma } from '../../api/plataformas';
import { Page } from '../../components/Page';
import { Segmented } from '../../components/Segmented';
import type { MenuPlatform } from '../../types/pos';
import { platformBrand, type PlatformBrand } from './marca';
import { usePlatformTabs, type PlatformTabs } from './usePlatformTabs';

// El distintivo de la plataforma: un cuadro de 32 px con sus iniciales (research R7, sin logo).
export function PlatformBadge({ name }: { name: string }) {
  const b = platformBrand(name);
  return (
    <Box as="span" data-testid="platform-badge" aria-hidden w="32px" h="32px" flexShrink={0} borderRadius="md"
      display="inline-flex" alignItems="center" justifyContent="center" fontSize="sm" fontWeight="800"
      borderWidth="1px" style={{ background: b.bg, color: b.fg, borderColor: b.border }}>
      {b.initials}
    </Box>
  );
}

export interface PlatformSectionContext extends PlatformTabs {
  platform: MenuPlatform;
  brand: PlatformBrand;
}

/**
 * La cáscara común de las cuatro secciones del módulo: el título y las pestañas por plataforma EN EL
 * MISMO RENGLÓN (a 1024×600 cada renglón es contenido que no se ve), y debajo los chips de tienda,
 * solo si la plataforma elegida tiene dos o más. Pone el único `Page` de la sección: las secciones
 * no anidan otro, que serían 48 px de relleno que no separa nada.
 */
export function PlatformSection({ title, fill, allStores, storeChips = true, toolbar, children }: {
  title: string;
  /** Columna flex de alto completo, para una tabla con scroll propio y paginador al pie. */
  fill?: boolean;
  /** Agrega el chip «Todas» y lo elige por omisión (Liquidaciones). */
  allStores?: boolean;
  /** Conexión ya lista todas las tiendas: ahí los chips repetirían la lista. */
  storeChips?: boolean;
  /** Va en el renglón de los chips, a su izquierda (el periodo de Liquidaciones). */
  toolbar?: ReactNode;
  children: (ctx: PlatformSectionContext) => ReactNode;
}) {
  const tabs = usePlatformTabs({ allStores });
  const { platforms, platform, stores, store } = tabs;
  const conteo = (id: number) => tabs.allConnections.filter((c) => c.platformId === id).length;
  const showChips = storeChips && stores.length > 1;

  return (
    <Page fill={fill} py={4}>
      <HStack gap={3} rowGap={2} wrap="wrap" mb={3} align="center">
        <Text fontSize="2xl" fontWeight="800" mr={2}>{title}</Text>
        {platform && (
          <Segmented label="Plataforma" value={String(platform.id)}
            onChange={(v) => tabs.selectPlatform(Number(v))}
            options={platforms.map((p) => ({
              value: String(p.id),
              label: platformBrand(p.name).label,
              icon: <PlatformBadge name={p.name} />,
              count: conteo(p.id),
            }))} />
        )}
      </HStack>
      {(toolbar || showChips) && (
        <HStack gap={3} rowGap={2} wrap="wrap" mb={3} align="center">
          {toolbar}
          {showChips && <StoreChips stores={stores} store={store} allStores={allStores} onChange={tabs.selectStore} />}
        </HStack>
      )}
      {platform ? (
        children({ ...tabs, platform, brand: platformBrand(platform.name) })
      ) : (
        <Text color="fg.muted">{tabs.loading ? 'Cargando…' : 'No hay plataformas de reparto dadas de alta.'}</Text>
      )}
    </Page>
  );
}

function StoreChips({ stores, store, allStores, onChange }: {
  stores: ConexionDePlataforma[];
  store: ConexionDePlataforma | null;
  allStores?: boolean;
  onChange: (id: number | null) => void;
}) {
  const options = [
    ...(allStores ? [{ value: 'all', label: 'Todas' }] : []),
    ...stores.map((s) => ({ value: String(s.id), label: s.label })),
  ];
  return (
    <Segmented label="Tienda" value={store ? String(store.id) : 'all'} options={options}
      onChange={(v) => onChange(v === 'all' ? null : Number(v))} />
  );
}
