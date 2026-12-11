import { Badge, Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { LuListChecks, LuPlug, LuReceipt } from 'react-icons/lu';
import { useNavigate } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { diferencias, getCredentialsState, type ConexionDePlataforma } from '../../api/plataformas';
import { settlementsApi } from '../../api/settlements';
import { can } from '../../app/permissions';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useSessionStore } from '../../stores/session';
import type { MenuPlatform } from '../../types/pos';
import { PlatformSection } from './PestanasDePlataforma';
import { storeQuery } from './usePlatformTabs';
import { storeStatus } from './estadoDeTienda';
import { BloqueDeTienda } from '../../shared/tienda-plataforma/BloqueDeTienda';
import { useEstadoDeTiendas } from '../../shared/tienda-plataforma/useEstadoDeTiendas';

// «Resumen»: cómo está la tienda elegida y los accesos a lo que hay que hacer con ella.
export function ResumenPage() {
  return (
    <PlatformSection title="Resumen" preferStores>
      {({ platform, brand, store, loading }) =>
        loading ? <Text color="fg.muted">Cargando…</Text>
          : store ? <StoreCard store={store} platform={platform} />
            : <WithoutStores platform={platform} label={brand.label} />}
    </PlatformSection>
  );
}

function StoreCard({ store, platform }: { store: ConexionDePlataforma; platform: MenuPlatform }) {
  const navegar = useNavigate();
  const hora = useHoraDelNegocio();
  const canSeeSales = can('sales.view', useSessionStore((s) => s.user));
  const estado = storeStatus(store);

  const cmp = useQuery({
    queryKey: ['platform-differences', store.id],
    queryFn: () => diferencias(store.id),
    enabled: store.credentialsConfigured,
    retry: false,
  });
  // El MISMO endpoint y la misma semana que Liquidaciones: si los dos números salieran de consultas
  // distintas, el de aquí y el de allá podrían no coincidir y ninguno sabría cuál miente.
  const filtro = { preset: 'semana', platformId: platform.id, connectionId: store.id };
  const dinero = useQuery({
    queryKey: ['platform-money', 'summary', filtro],
    queryFn: () => settlementsApi.summary(filtro),
    enabled: canSeeSales,
  });

  const ultima = store.lastRead;
  const sinLiquidar = dinero.data?.sinLiquidar.orders;

  return (
    <Box borderWidth="1px" borderRadius="lg" p={4} bg="bg.panel" maxW="720px">
      <HStack justify="space-between" align="start" wrap="wrap" gap={2}>
        <VStack align="start" gap={0}>
          <Text fontSize="lg" fontWeight="800">{store.label}</Text>
          {store.branchName && <Text color="fg.muted">Sucursal: {store.branchName}</Text>}
        </VStack>
        <Badge colorPalette={estado.ok ? 'green' : 'orange'} size="lg">{estado.label}</Badge>
      </HStack>
      <VStack align="start" gap={1} mt={3}>
        <Text>
          {!ultima ? 'Nunca se ha leído su menú'
            : ultima.status === 'en_curso' ? 'Leyendo su menú…'
              : ultima.status === 'fallida' ? `La última lectura del menú falló (${hora.fechaYHora(ultima.startedAt)})`
                : `Menú leído el ${hora.fechaYHora(ultima.startedAt)}`}
        </Text>
        {cmp.data && (
          <Text color={cmp.data.unpaired > 0 ? 'fg.warning' : undefined}>
            {cmp.data.unpaired === 1 ? '1 platillo sin pareja' : `${cmp.data.unpaired} platillos sin pareja`}
          </Text>
        )}
        {sinLiquidar !== undefined && (
          <Text color={sinLiquidar > 0 ? 'fg.warning' : undefined}>
            {sinLiquidar === 1 ? '1 pedido sin liquidar esta semana' : `${sinLiquidar} pedidos sin liquidar esta semana`}
          </Text>
        )}
      </VStack>
      {platform.name === 'Uber Eats' && <EnUberEats connectionId={store.id} />}
      <HStack gap={2} mt={4} wrap="wrap">
        {!estado.ok && (
          <Button minH="44px" onClick={() => navegar(`/plataformas/conexion${storeQuery(platform.id)}`)}>
            <LuPlug /> Ir a Conexión
          </Button>
        )}
        <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/menu${storeQuery(platform.id, store.id)}`)}>
          <LuListChecks /> Menú y precios
        </Button>
        {canSeeSales && (
          <Button minH="44px" variant="outline"
            onClick={() => navegar(`/plataformas/liquidaciones${storeQuery(platform.id, store.id, { preset: 'semana' })}`)}>
            <LuReceipt /> Liquidaciones
          </Button>
        )}
      </HStack>
    </Box>
  );
}

// EnUberEats es el mismo control de la hoja de Pedidos (spec 115), dentro de la tarjeta de la tienda.
function EnUberEats({ connectionId }: { connectionId: number }) {
  const tienda = useEstadoDeTiendas().find((t) => t.connectionId === connectionId);
  if (!tienda) return null;
  return (
    <Box bg="bg.muted" borderRadius="md" p={3} mt={3}>
      <Text fontWeight="700" mb={1}>En Uber Eats</Text>
      <BloqueDeTienda tienda={tienda} />
    </Box>
  );
}

// Una plataforma sin tiendas: o falta conectarla, o es de las que se llevan a mano (sin API).
function WithoutStores({ platform, label }: { platform: MenuPlatform; label: string }) {
  const navegar = useNavigate();
  const cred = useQuery({
    queryKey: ['platform-credentials', platform.id],
    queryFn: () => getCredentialsState(platform.id),
    retry: false,
  });
  if (cred.isPending) return <Text color="fg.muted">Cargando…</Text>;
  const conectable = !!cred.data?.available;
  return (
    <Box borderWidth="1px" borderRadius="lg" p={4} bg="bg.panel" maxW="720px">
      <Text fontWeight="700">
        {conectable ? `${label} no está conectado` : `${label} se lleva a mano. Sus precios se capturan en Menú y precios.`}
      </Text>
      <HStack mt={3}>
        {conectable ? (
          <Button minH="44px" onClick={() => navegar(`/plataformas/conexion${storeQuery(platform.id)}`)}>
            <LuPlug /> Conectar
          </Button>
        ) : (
          <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/menu${storeQuery(platform.id)}`)}>
            <LuListChecks /> Menú y precios
          </Button>
        )}
      </HStack>
    </Box>
  );
}
