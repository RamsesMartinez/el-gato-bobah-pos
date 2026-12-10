import { useState, type KeyboardEvent } from 'react';
import { Badge, Box, Button, HStack, Table, Text } from '@chakra-ui/react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router';
import { settlementsApi, type SettlementRow, type SettlementsPreset } from '../../api/settlements';
import { can } from '../../app/permissions';
import { CifrasDePlataforma } from '../../components/CifrasDePlataforma';
import { Picker, type PickerOption } from '../../components/Picker';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { LiquidacionSheet } from '../../shared/LiquidacionSheet';
import { useSessionStore } from '../../stores/session';
import { moneyExact } from '../../utils/format';
import { diaCortoYHora } from '../../utils/horaDelNegocio';
import { PlatformSection } from './PestanasDePlataforma';

const PERIODS: PickerOption[] = [
  { value: 'hoy', label: 'Hoy' },
  { value: 'ayer', label: 'Ayer' },
  { value: 'semana', label: 'Esta semana' },
  { value: 'mes', label: 'Este mes' },
  { value: '30d', label: 'Últimos 30 días' },
];
const DEFAULT_PERIOD: SettlementsPreset = 'semana';
const PAGE_SIZE = 50;

// «Liquidaciones»: los pedidos de una plataforma con lo que dice su documento de pago.
//
// Las cifras y la tabla salen del MISMO predicado en el servidor (periodo, plataforma, tienda): con
// los mismos parámetros, lo vendido de arriba cuenta los pedidos de abajo. Si divergieran, uno de
// los dos mentiría y quien lo lee no tendría forma de saber cuál (constitución III).
export function LiquidacionesPage() {
  const [params, setParams] = useSearchParams();
  const raw = params.get('preset');
  // Un preset que el servidor no conoce no se manda: rechazarlo dejaría la pantalla vacía por un
  // enlace viejo, y caer al de omisión lo dice el propio Picker.
  const preset = PERIODS.some((p) => p.value === raw) ? (raw as SettlementsPreset) : DEFAULT_PERIOD;
  const setPreset = (v: string) => setParams((prev) => {
    const next = new URLSearchParams(prev);
    next.set('preset', v);
    return next;
  }, { replace: true });

  return (
    <PlatformSection title="Liquidaciones" fill allStores
      toolbar={(
        <Box w="200px" flexShrink={0}>
          <Picker size="sm" value={preset} options={PERIODS} onChange={setPreset} title="Periodo" />
        </Box>
      )}>
      {({ platform, brand, store, stores, loading }) => (
        // `key`: cambiar de periodo, plataforma o tienda vuelve a la primera página.
        <Settlements key={`${platform.id}-${store?.id ?? 'all'}-${preset}`} platformId={platform.id} label={brand.label}
          connectionId={store?.id ?? null} storeLabel={store?.label} preset={preset} hasStores={stores.length > 0} ready={!loading} />
      )}
    </PlatformSection>
  );
}

function Settlements({ platformId, label, connectionId, storeLabel, preset, hasStores, ready }: {
  platformId: number;
  label: string;
  connectionId: number | null;
  storeLabel?: string;
  preset: SettlementsPreset;
  hasStores: boolean;
  /** Las tiendas ya llegaron: antes, la tienda de la URL todavía no se sabe y se pediría «Todas». */
  ready: boolean;
}) {
  const hora = useHoraDelNegocio();
  const canCapture = can('platform_settlements.capture', useSessionStore((s) => s.user));
  const [page, setPage] = useState(0);
  const [abierta, setAbierta] = useState<SettlementRow | null>(null);
  const filtro = { preset, platformId, connectionId };

  // Las dos llaves empiezan por 'platform-money': la hoja de liquidación invalida ese prefijo al
  // guardar, y así la lista y las cifras se refrescan juntas.
  const resumen = useQuery({
    queryKey: ['platform-money', 'summary', filtro],
    queryFn: () => settlementsApi.summary(filtro),
    enabled: ready,
  });
  const lista = useQuery({
    queryKey: ['platform-money', 'list', filtro, page],
    queryFn: () => settlementsApi.list({ ...filtro, page, pageSize: PAGE_SIZE }),
    placeholderData: (previa) => previa,
    enabled: ready,
  });

  const items = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const paginas = Math.max(1, Math.ceil(total / PAGE_SIZE));
  // Con «Todas» y solo si la plataforma tiene tiendas: sin ninguna, la columna no diría nada.
  const showStore = connectionId === null && hasStores;

  return (
    <>
      {/* Las cinco cifras en UNA fila con desplazamiento propio (patrón de Ventas): en dos filas, a
          1024×600 la tabla se quedaba en dos renglones. */}
      <Box position="relative" mb={2} flexShrink={0}>
        <HStack data-testid="cifras-de-plataforma" gap={2} overflowX="auto" pb={1} pr={8} align="stretch"
          css={{ scrollbarWidth: 'none' }}>
          {resumen.data
            ? <CifrasDePlataforma cifras={resumen.data} alwaysShowCounts />
            : <Text color="fg.muted" py={4}>{resumen.isError ? 'No se pudieron calcular las cifras.' : 'Calculando…'}</Text>}
        </HStack>
        <Box position="absolute" top={0} right={0} bottom={1} w={8} pointerEvents="none"
          bgGradient="to-l" gradientFrom="bg" gradientTo="transparent" />
      </Box>

      <Box flex="1" minH={0} overflowY="auto" borderWidth="1px" borderRadius="lg">
        <Table.Root size="sm" stickyHeader interactive={canCapture}>
          <Table.Header>
            <Table.Row>
              <Table.ColumnHeader>Fecha y hora</Table.ColumnHeader>
              <Table.ColumnHeader>Folio de la app</Table.ColumnHeader>
              {showStore && <Table.ColumnHeader>Tienda</Table.ColumnHeader>}
              <Table.ColumnHeader textAlign="end">Total</Table.ColumnHeader>
              <Table.ColumnHeader>Estado</Table.ColumnHeader>
            </Table.Row>
          </Table.Header>
          <Table.Body>
            {items.map((r) => (
              <Table.Row key={r.orderId} data-testid={`liquidacion-${r.orderId}`} h="52px"
                cursor={canCapture ? 'pointer' : undefined}
                {...(canCapture ? {
                  role: 'button',
                  tabIndex: 0,
                  'aria-label': `Liquidación del pedido ${r.platformOrderRef || r.reference}`,
                  onClick: () => setAbierta(r),
                  onKeyDown: (e: KeyboardEvent) => {
                    if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setAbierta(r); }
                  },
                } : {})}>
                <Table.Cell whiteSpace="nowrap">{diaCortoYHora(r.openedAt, hora.zona)}</Table.Cell>
                <Table.Cell maxW="220px">
                  <Text whiteSpace="nowrap" overflow="hidden" textOverflow="ellipsis">{r.platformOrderRef || '—'}</Text>
                </Table.Cell>
                {showStore && <Table.Cell color="fg.muted">{r.storeLabel ?? 'Sin tienda'}</Table.Cell>}
                <Table.Cell textAlign="end" fontWeight="700">{moneyExact(r.total)}</Table.Cell>
                <Table.Cell><Estado r={r} /></Table.Cell>
              </Table.Row>
            ))}
            {items.length === 0 && !lista.isPending && (
              <Table.Row>
                <Table.Cell colSpan={showStore ? 5 : 4}>
                  <Text color="fg.muted" py={8} textAlign="center">
                    {lista.isError ? 'No se pudo traer la lista. Intenta de nuevo en un momento.' : `No hay pedidos de ${storeLabel ?? label} en este periodo.`}
                  </Text>
                </Table.Cell>
              </Table.Row>
            )}
          </Table.Body>
        </Table.Root>
      </Box>

      <HStack justify="space-between" mt={3} flexShrink={0}>
        <Text fontSize="sm" color="fg.muted">{total} {total === 1 ? 'pedido' : 'pedidos'}</Text>
        <HStack gap={2}>
          <Button size="sm" minH="44px" px={4} variant="outline" disabled={page === 0}
            onClick={() => setPage((p) => Math.max(0, p - 1))}>Anterior</Button>
          <Text fontSize="sm">{page + 1} / {paginas}</Text>
          <Button size="sm" minH="44px" px={4} variant="outline" disabled={page + 1 >= paginas}
            onClick={() => setPage((p) => p + 1)}>Siguiente</Button>
        </HStack>
      </HStack>

      {abierta && (
        <LiquidacionSheet orderId={abierta.orderId} plataforma={label}
          folio={abierta.platformOrderRef || abierta.reference || undefined} total={abierta.total} isOpen onClose={() => setAbierta(null)} />
      )}
    </>
  );
}

// Liquidado gana: un pedido con documento ya no está pendiente aunque le falte el folio.
function Estado({ r }: { r: SettlementRow }) {
  if (r.settled) return <Badge colorPalette="green">Liquidado</Badge>;
  if (!r.platformOrderRef) return <Badge colorPalette="red">Sin folio</Badge>;
  return <Badge colorPalette="orange">Sin liquidar</Badge>;
}
