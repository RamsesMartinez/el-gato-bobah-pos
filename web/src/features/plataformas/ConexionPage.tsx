import { useState } from 'react';
import { Badge, Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { LuLink2, LuListChecks, LuPlug, LuPlus, LuSettings2, LuTrash2 } from 'react-icons/lu';
import { useNavigate } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { borrarConexion, getCredentialsState, isDiDi, parejasDeLaConexion, type ConexionDePlataforma } from '../../api/plataformas';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import type { MenuPlatform } from '../../types/pos';
import { Alta, DiDiAuthorization, LlaveDePedidos, PlatformConnection } from './conexion';
import { PlatformSection } from './PestanasDePlataforma';
import { CONNECTIONS_KEY, storeQuery } from './usePlatformTabs';
import { storeStatus } from './estadoDeTienda';
import { IntegracionDeTienda } from './IntegracionDeTienda';
import { empezarConexion, textoDeFalla } from './conectarConUber';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';

/**
 * «Conexión»: solo la plataforma de la pestaña. Primero el acceso a la app —sin él no hay lista de
 * tiendas ni menú que leer—, la llave de los pedidos en cuanto hay una tienda, y las tiendas.
 * Los chips de tienda no van: la lista de tiendas ya es eso.
 */
export function ConexionPage() {
  return (
    <PlatformSection title="Conexión" storeChips={false}>
      {({ platform, brand, stores, loading }) => (
        // `key`: cambiar de pestaña desmonta el alta abierta y descarta su respuesta tardía.
        <PlatformConnectionPanel key={platform.id} platform={platform} label={brand.label} stores={stores} loading={loading} />
      )}
    </PlatformSection>
  );
}

function PlatformConnectionPanel({ platform, label, stores, loading }: {
  platform: MenuPlatform;
  label: string;
  stores: ConexionDePlataforma[];
  loading: boolean;
}) {
  const qc = useQueryClient();
  const navegar = useNavigate();
  const [abrirAlta, setAbrirAlta] = useState(false);
  // `parejas` null = no se pudo contar: la hoja lo dice y no ofrece quitar a ciegas.
  const [porQuitar, setPorQuitar] = useState<{ c: ConexionDePlataforma; parejas: number | null } | null>(null);
  const [quitando, setQuitando] = useState(false);
  const [errorAlQuitar, setErrorAlQuitar] = useState(false);
  // Cambia al guardar credenciales: cambiar el secreto de DiDi abre una rotación que la fila de la
  // llave tiene que mostrar sin recargar.
  const [refreshKey, setRefreshKey] = useState(0);
  const didi = isDiDi(platform.name);
  // Uber se conecta y se desconecta desde aquí (spec 116); una tienda conectada no se «quita».
  const uber = platform.name.trim().toLowerCase() === 'uber eats';
  const puedeConectar = can('platforms.credentials', useSessionStore((s) => s.user));
  const [enUber, setEnUber] = useState<ConexionDePlataforma | null>(null);
  const [fallaAlConectar, setFallaAlConectar] = useState<string | null>(null);

  // Sin acceso posible a la app (este sistema no sabe hablar con esa plataforma), dar de alta una
  // tienda lleva a «primero conecta», donde no hay nada que hacer: se dice qué sí se puede.
  const cred = useQuery({
    queryKey: ['platform-credentials', platform.id],
    queryFn: () => getCredentialsState(platform.id),
    retry: false,
  });
  const connectable = !!cred.data?.available;
  const handManaged = platform.name.trim().toLowerCase() === 'rappi';

  // Con Uber, conectar se hace iniciando sesión en Uber: es el camino principal y el alta de siempre
  // (tiendas que el soporte de Uber ya conectó a la app) queda plegada. Sin tiendas, abierta por
  // omisión, escondía el camino nuevo (prueba con usuario nuevo).
  const conectarDesdeUber = uber && puedeConectar && !!cred.data?.configured && !cred.data.needsRecapture;

  const refrescar = () => qc.invalidateQueries({ queryKey: CONNECTIONS_KEY });

  // El borrado se lleva las lecturas Y el emparejamiento. Se dice CUÁNTAS parejas se pierden antes
  // de confirmar: son decisiones manuales de una sesión completa y no se reconstruyen.
  const preguntar = async (c: ConexionDePlataforma) => {
    setErrorAlQuitar(false);
    const parejas = await parejasDeLaConexion(c.id).catch(() => null);
    setPorQuitar({ c, parejas });
  };

  const quitar = async () => {
    if (!porQuitar) return;
    setQuitando(true);
    setErrorAlQuitar(false);
    try {
      await borrarConexion(porQuitar.c.id);
      setPorQuitar(null);
      await refrescar();
    } catch {
      // La hoja sigue abierta: cerrarla haría creer que la tienda ya no está.
      setErrorAlQuitar(true);
    } finally {
      setQuitando(false);
    }
  };

  const emparejar = (c: ConexionDePlataforma) => navegar(`/plataformas/${c.id}/emparejar`);

  return (
    <VStack align="stretch" gap={4}>
      <Box>
        <PlatformConnection platformId={platform.id} platformName={platform.name} label={label}
          onSaved={() => { setRefreshKey((n) => n + 1); void refrescar(); }} />
        {stores.length > 0 && (
          <LlaveDePedidos key={refreshKey} platformId={platform.id} platformName={label} rotationOnly={didi} />
        )}
      </Box>

      <Box>
        <HStack justify="space-between" wrap="wrap" gap={2}>
          <Text fontWeight="bold">Tus tiendas</Text>
          {/* Arriba de la lista y no al final: con dos o tres tiendas, al final queda fuera de los 600 px. */}
          {!loading && conectarDesdeUber && (
            <Button minH="44px"
              onClick={() => { setFallaAlConectar(null); void empezarConexion().catch((e: unknown) => setFallaAlConectar(textoDeFalla(e))); }}>
              <LuPlug /> Conectar una tienda desde Uber Eats
            </Button>
          )}
        </HStack>
        {fallaAlConectar && <Text color="fg.error">{fallaAlConectar}</Text>}
        {loading && <Text color="fg.muted">Cargando…</Text>}
        {!loading && stores.length === 0 && (
          <Text color="fg.muted">Todavía no hay ninguna tienda de {label}.</Text>
        )}
        {stores.map((c) => {
          const estado = storeStatus(c);
          return (
          <HStack key={c.id} data-testid="tienda" justify="space-between" borderBottomWidth="1px" py={3} wrap="wrap" gap={2}>
            <VStack align="start" gap={0} minW={0}>
              <HStack gap={2}>
                <Text fontWeight="semibold">{c.label}</Text>
                <Badge colorPalette={estado.ok ? 'green' : 'orange'}>{estado.label}</Badge>
              </HStack>
              {c.branchName && <Text fontSize="sm" color="fg.muted">{c.branchName}</Text>}
            </VStack>
            <HStack gap={2} wrap="wrap">
              {uber && c.active && c.credentialsConfigured && (
                <Button minH="44px" variant="outline" aria-label={`En Uber Eats: ${c.label}`} onClick={() => setEnUber(c)}>
                  <LuSettings2 /> En Uber Eats
                </Button>
              )}
              {didi ? (
                <DiDiAuthorization connectionId={c.id} conectada={c.credentialsConfigured} onMatch={() => emparejar(c)} />
              ) : (
                <Button minH="44px" variant="outline" onClick={() => emparejar(c)}>
                  <LuLink2 /> Emparejar
                </Button>
              )}
              {/* Apartada de lo demás: el dedo que se resbala no cae en quitar una tienda. Una de Uber
                  conectada no se quita: Uber le seguiría mandando pedidos (se desconecta en su hoja). */}
              {!(uber && c.active && c.credentialsConfigured) && (
                <Button minH="44px" ml={6} variant="ghost" colorPalette="red" aria-label={`Quitar ${c.label}`}
                  onClick={() => void preguntar(c)}>
                  <LuTrash2 /> Quitar
                </Button>
              )}
            </HStack>
          </HStack>
          );
        })}
      </Box>

      {/* EL FORMULARIO NO OCUPA ALTO CUANDO NO SE VA A USAR. Conectar una tienda se hace una vez
          por sucursal; con el formulario siempre desplegado, la ocasional le cobra 250 px a la
          tableta. Sin ninguna tienda no hay nada más que hacer aquí, así que ahí va abierto. */}
      {!loading && !cred.isPending && !connectable && (
        handManaged ? (
          <HStack gap={3} wrap="wrap">
            <Text>{label} se lleva a mano: sus precios se capturan en Menú y precios.</Text>
            <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/menu${storeQuery(platform.id)}`)}>
              <LuListChecks /> Menú y precios
            </Button>
          </HStack>
        ) : (
          <Text>{label} todavía no se puede conectar desde aquí. Pídeselo a quien te instaló el sistema.</Text>
        )
      )}

      {!loading && connectable && ((stores.length === 0 && !conectarDesdeUber) || abrirAlta ? (
        <Alta platformId={platform.id} platformName={platform.name} label={label}
          onListo={() => { setAbrirAlta(false); void refrescar(); }} />
      ) : (
        <Button minH="44px" variant="outline" alignSelf="flex-start" onClick={() => setAbrirAlta(true)}>
          {/* Con Uber el camino es «Conectar una tienda desde Uber Eats»; esto es para la tienda que el
              soporte de Uber ya conectó a la app (spec 116). */}
          <LuPlus /> {conectarDesdeUber ? 'Agregar una tienda que Uber ya conectó' : 'Conectar otra tienda'}
        </Button>
      ))}

      {enUber && (
        <IntegracionDeTienda tienda={enUber} onClose={() => setEnUber(null)} onDisconnected={() => void refrescar()} />
      )}

      {porQuitar && porQuitar.parejas === null ? (
        <ConfirmSheet
          isOpen
          title={`¿Quitar ${porQuitar.c.label}?`}
          description="No se pudo comprobar cuántos platillos emparejados se pierden. Vuelve a intentarlo antes de quitar la tienda."
          confirmLabel="Reintentar"
          cancelLabel="Mejor no"
          onConfirm={() => void preguntar(porQuitar.c)}
          onCancel={() => setPorQuitar(null)}
        />
      ) : (
        <ConfirmSheet
          isOpen={porQuitar !== null}
          title={porQuitar ? `¿Quitar ${porQuitar.c.label}?` : ''}
          description={porQuitar && (porQuitar.parejas ?? 0) > 0
            ? `Se pierden ${porQuitar.parejas} platillos ya emparejados y hay que volver a hacerlos uno por uno.`
            : 'No hay platillos emparejados que perder.'}
          confirmLabel="Quitar"
          cancelLabel="Mejor no"
          destructive
          loading={quitando}
          onConfirm={() => void quitar()}
          onCancel={() => setPorQuitar(null)}
        >
          {errorAlQuitar && <Text color="fg.error" mt={2}>No se pudo quitar la tienda. Intenta de nuevo en un momento.</Text>}
        </ConfirmSheet>
      )}
    </VStack>
  );
}
