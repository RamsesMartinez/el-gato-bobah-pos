import { useState } from 'react';
import { Badge, Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { LuLink2, LuListChecks, LuPlug, LuPlus, LuSettings2, LuTrash2 } from 'react-icons/lu';
import { DrawerRoot, DrawerBackdrop, DrawerContent, DrawerBody, DrawerHeader, DrawerFooter } from '../../components/ui/drawer';
import { useNavigate } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { borrarConexion, isDiDi, parejasDeLaConexion, type ConexionDePlataforma } from '../../api/plataformas';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import type { MenuPlatform } from '../../types/pos';
import { Alta, DiDiAuthorization, LlaveDePedidos, PlatformConnection } from './conexion';
import { signingKeyKey, useCredentials, useSigningKey } from './accesoDePlataforma';
import { PlatformSection } from './PestanasDePlataforma';
import { CONNECTIONS_KEY, storeQuery } from './usePlatformTabs';
import { storeStatus } from './estadoDeTienda';
import { IntegracionDeTienda } from './IntegracionDeTienda';
import { ApiError } from '../../api/client';
import { empezarConexion, textoDeFalla } from './conectarConUber';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';

/**
 * «Conexión» (spec 119, maqueta A «Dos paneles»): solo la plataforma de la pestaña. Arriba el panel
 * «Acceso a …» —sin él no hay lista de tiendas ni menú que leer, ni pedidos sin la llave— y abajo el
 * de «Tiendas», con una sola entrada para agregar. Los chips de tienda no van: la lista ya es eso.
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
  const [elegirAlta, setElegirAlta] = useState(false);
  // `parejas` null = no se pudo contar: la hoja lo dice y no ofrece quitar a ciegas.
  const [porQuitar, setPorQuitar] = useState<{ c: ConexionDePlataforma; parejas: number | null } | null>(null);
  const [quitando, setQuitando] = useState(false);
  const [errorAlQuitar, setErrorAlQuitar] = useState<string | null>(null);
  const didi = isDiDi(platform.name);
  // Uber se conecta y se desconecta desde aquí (spec 116); una tienda conectada no se «quita».
  const uber = platform.name.trim().toLowerCase() === 'uber eats';
  const puedeConectar = can('platforms.credentials', useSessionStore((s) => s.user));
  const [enUber, setEnUber] = useState<ConexionDePlataforma | null>(null);
  const [fallaAlConectar, setFallaAlConectar] = useState<string | null>(null);

  // Sin acceso posible a la app (este sistema no sabe hablar con esa plataforma), dar de alta una
  // tienda lleva a «primero conecta», donde no hay nada que hacer: se dice qué sí se puede.
  const cred = useCredentials(platform.id);
  const connectable = !!cred?.available;
  const llave = useSigningKey(platform.id, connectable);
  // Listo = el POS puede leer la plataforma y recibir sus pedidos. En DiDi la llave es el secreto de
  // la app: con las credenciales basta.
  const credOk = !!cred?.configured && !cred.needsRecapture;
  const accesoListo = credOk && (didi || (!!llave?.configured && !llave.needsRecapture));
  // Sin la respuesta de la llave no se sabe: ni «Listo» ni «Falta» (decía «Falta» mientras cargaba).
  const accesoConocido = !!cred && (didi || llave !== undefined);
  const handManaged = platform.name.trim().toLowerCase() === 'rappi';

  // Con Uber, conectar se hace iniciando sesión en Uber: es el camino principal y el alta de siempre
  // (tiendas que el soporte de Uber ya conectó a la app) queda plegada. Sin tiendas, abierta por
  // omisión, escondía el camino nuevo (prueba con usuario nuevo).
  const conectarDesdeUber = uber && puedeConectar && credOk;

  const refrescar = () => qc.invalidateQueries({ queryKey: CONNECTIONS_KEY });

  // El borrado se lleva las lecturas Y el emparejamiento. Se dice CUÁNTAS parejas se pierden antes
  // de confirmar: son decisiones manuales de una sesión completa y no se reconstruyen.
  const preguntar = async (c: ConexionDePlataforma) => {
    setErrorAlQuitar(null);
    const parejas = await parejasDeLaConexion(c.id).catch(() => null);
    setPorQuitar({ c, parejas });
  };

  const quitar = async () => {
    if (!porQuitar) return;
    setQuitando(true);
    setErrorAlQuitar(null);
    try {
      await borrarConexion(porQuitar.c.id);
      setPorQuitar(null);
      await refrescar();
    } catch (e) {
      // La hoja sigue abierta: cerrarla haría creer que la tienda ya no está.
      const code = e instanceof ApiError ? e.code : '';
      setErrorAlQuitar(code === 'STORE_HAS_MENU_BACKUPS' ? 'Esta tienda guarda menús que se subieron desde el POS y no se puede quitar.'
        : code === 'MENU_STILL_MANAGED_HERE' ? textoDeFalla(e)
          : 'No se pudo quitar la tienda. Intenta de nuevo en un momento.');
    } finally {
      setQuitando(false);
    }
  };

  const emparejar = (c: ConexionDePlataforma) => navegar(`/plataformas/${c.id}/emparejar`);

  const agregar = () => {
    if (conectarDesdeUber) setElegirAlta(true);
    else setAbrirAlta(true);
  };

  return (
    <VStack align="stretch" gap={4}>
      {connectable && (
        <Box bg="bg.muted" borderRadius="l3" px={5} py={3}>
          <HStack justify="space-between" minH="44px">
            <Text fontWeight="bold">Acceso a {label}</Text>
            {accesoConocido && <Badge colorPalette={accesoListo ? 'green' : 'orange'}>{accesoListo ? 'Listo' : 'Falta'}</Badge>}
          </HStack>
          <PlatformConnection platformId={platform.id} platformName={platform.name} label={label}
            onSaved={() => { void qc.invalidateQueries({ queryKey: signingKeyKey(platform.id) }); void refrescar(); }} />
          {/* La llave es de la app y la necesita cualquier tienda: va aunque todavía no haya ninguna,
              para que el panel no pase de «Listo» a «Falta» al agregar la primera. */}
          <LlaveDePedidos platformId={platform.id} platformName={label} rotationOnly={didi} />
          {/* Un solo aviso para quien no puede cambiar nada, y solo si algo falta. */}
          {!puedeConectar && accesoConocido && !accesoListo && (
            <Text fontSize="sm" color="fg.muted" pb={2}>Pídele a quien tenga el acceso a las apps que lo conecte.</Text>
          )}
        </Box>
      )}

      {/* Rappi y lo que este sistema no sabe conectar: un renglón, sin panel de acceso vacío. */}
      {!loading && cred !== undefined && !connectable && (
        handManaged ? (
          <HStack gap={3} wrap="wrap">
            <Text>{label} se lleva a mano</Text>
            <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/menu${storeQuery(platform.id)}`)}>
              <LuListChecks /> Menú y precios
            </Button>
          </HStack>
        ) : (
          <Text>{label} todavía no se puede conectar desde aquí. Pídeselo a quien te instaló el sistema.</Text>
        )
      )}

      {/* Rappi sin tiendas: el renglón de arriba lo dice todo; un panel vacío debajo repetiría. */}
      {(connectable || stores.length > 0 || loading) && (
      <Box bg="bg.muted" borderRadius="l3" px={5} py={3}>
        <HStack justify="space-between" minH="44px" wrap="wrap" gap={2}>
          <Text fontWeight="bold">Tiendas</Text>
          {!loading && connectable && !abrirAlta && (
            <Button minH="44px" onClick={agregar}>
              <LuPlus /> Agregar tienda
            </Button>
          )}
        </HStack>
        {fallaAlConectar && <Text color="fg.error">{fallaAlConectar}</Text>}
        {/* El alta se usa una vez por sucursal: plegada hasta que se pide, también sin tiendas. Bajo
            el encabezado y no al final, donde con varias tiendas se abría fuera de la pantalla. */}
        {!loading && connectable && abrirAlta && (
          <Box mb={2}>
            <Alta platformId={platform.id} platformName={platform.name} label={label}
              onListo={() => { setAbrirAlta(false); void refrescar(); }} />
            <Button minH="44px" variant="ghost" mt={2} onClick={() => setAbrirAlta(false)}>Cancelar</Button>
          </Box>
        )}
        {loading && <Text color="fg.muted">Cargando…</Text>}
        {!loading && stores.length === 0 && (
          <Text color="fg.muted" py={2}>Todavía no hay ninguna tienda de {label}.</Text>
        )}
        {stores.map((c, i) => {
          const estado = storeStatus(c);
          const conectadaEnUber = uber && c.active && c.credentialsConfigured;
          return (
          <HStack key={c.id} data-testid="tienda" justify="space-between" borderTopWidth={i ? '1px' : 0} minH="64px" py={2} wrap="wrap" gap={2}>
            <VStack align="start" gap={0} minW={0}>
              <HStack gap={2}>
                <Text fontWeight="semibold">{c.label}</Text>
                {/* En DiDi una tienda «Conectada» puede faltar de autorizar: ese estado lo dice su
                    autorización a la derecha, y dos estados en la misma fila se contradecían. */}
                {!(didi && estado.ok) && <Badge colorPalette={estado.ok ? 'green' : 'orange'}>{estado.label}</Badge>}
              </HStack>
              {c.branchName && <Text fontSize="sm" color="fg.muted">{c.branchName}</Text>}
            </VStack>
            <HStack gap={2} wrap="wrap">
              {conectadaEnUber && (
                <Button minH="44px" variant="outline" aria-label={`Pedidos y avisos de ${c.label}`} onClick={() => setEnUber(c)}>
                  <LuSettings2 /> Pedidos y avisos
                </Button>
              )}
              {didi ? (
                <DiDiAuthorization connectionId={c.id} conectada={c.credentialsConfigured} onMatch={() => emparejar(c)} />
              ) : (
                <Button minH="44px" variant="outline" onClick={() => emparejar(c)}>
                  <LuLink2 /> Emparejar platillos
                </Button>
              )}
              {/* Columna propia y fija a la derecha, vacía donde no aplica: el dedo que repite el
                  toque del renglón de arriba no cae en quitar una tienda. Una de Uber conectada no se
                  quita: Uber le seguiría mandando pedidos (se desconecta en su hoja). */}
              <Box data-columna="quitar" w="110px" ml={4} display="flex" justifyContent="flex-end">
                {!conectadaEnUber && (
                  <Button minH="44px" variant="ghost" colorPalette="red" aria-label={`Quitar ${c.label}`}
                    onClick={() => void preguntar(c)}>
                    <LuTrash2 /> Quitar
                  </Button>
                )}
              </Box>
            </HStack>
          </HStack>
          );
        })}
      </Box>
      )}

      {/* Con Uber, conectar se hace iniciando sesión en Uber; la tienda que el soporte de Uber ya
          conectó a la app (spec 116) es el segundo camino de la misma entrada, no un botón hermano. */}
      {elegirAlta && (
        <DrawerRoot open placement="bottom" onOpenChange={(e) => { if (!e.open) setElegirAlta(false); }}>
          <DrawerBackdrop />
          <DrawerContent borderTopRadius="l3">
            <DrawerHeader pb={1}><Text fontSize="lg" fontWeight="700">Agregar tienda de {label}</Text></DrawerHeader>
            <DrawerBody>
              <VStack align="stretch" gap={2}>
                <Button minH="56px" size="lg" justifyContent="flex-start"
                  onClick={() => {
                    setElegirAlta(false);
                    setFallaAlConectar(null);
                    void empezarConexion().catch((e: unknown) => setFallaAlConectar(textoDeFalla(e)));
                  }}>
                  <LuPlug /> Conectar desde Uber Eats
                </Button>
                <Button minH="56px" size="lg" variant="outline" justifyContent="flex-start"
                  onClick={() => { setElegirAlta(false); setAbrirAlta(true); }}>
                  <LuPlus /> Ya la conectó el soporte de Uber
                </Button>
              </VStack>
            </DrawerBody>
            <DrawerFooter>
              <Button minH="52px" px={8} variant="outline" onClick={() => setElegirAlta(false)}>Cancelar</Button>
            </DrawerFooter>
          </DrawerContent>
        </DrawerRoot>
      )}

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
          {errorAlQuitar && <Text color="fg.error" mt={2}>{errorAlQuitar}</Text>}
        </ConfirmSheet>
      )}
    </VStack>
  );
}
