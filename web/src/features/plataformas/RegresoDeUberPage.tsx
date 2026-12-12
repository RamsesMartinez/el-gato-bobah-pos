import { useEffect, useRef, useState } from 'react';
import { Badge, Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { LuCheck, LuChevronRight, LuLink2, LuPlug } from 'react-icons/lu';
import { useNavigate, useSearchParams } from 'react-router';
import { Page } from '../../components/Page';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import { integracionUber, type RegresoDeUber, type TiendaConectada, type TiendaDeLaCuenta } from '../../api/integracionUber';
import { ApiError } from '../../api/client';
import { empezarConexion, textoDeFalla } from './conectarConUber';

/**
 * La pantalla a la que Uber regresa después de que la persona dueña inicia sesión (spec 116,
 * maqueta B): cada tienda de su cuenta con su «Conectar», una hoja que confirma con la sucursal, y
 * al final ir a emparejar el menú. De la liga de regreso solo se leen `code`, `state` y `error`.
 */
export function RegresoDeUberPage() {
  const [params] = useSearchParams();
  const navegar = useNavigate();
  const [cuenta, setCuenta] = useState<RegresoDeUber | null>(null);
  // Sin state no hay nada que canjear: ni se le pregunta al servidor.
  // Uber regresa sin state cuando la persona niega el permiso; sin state no hay nada que canjear.
  const [falla, setFalla] = useState<string | null>(() => {
    if (params.get('state')) return null;
    return textoDeFalla(new ApiError(400, params.get('error') ? 'PLATFORM_AUTHORIZATION_DENIED' : 'CONNECT_ATTEMPT_INVALID', '', ''));
  });
  // Un fallo al conectar UNA tienda: la autorización sigue vigente y se elige otra sin volver a Uber.
  const [fallaAlConectar, setFallaAlConectar] = useState<string | null>(null);
  const [elegida, setElegida] = useState<TiendaDeLaCuenta | null>(null);
  // Falta de rol: la sesión de Uber no sirve para esa tienda, y la salida es iniciar otra.
  const [sinRol, setSinRol] = useState(false);
  const [conectando, setConectando] = useState(false);
  const [listo, setListo] = useState<TiendaConectada | null>(null);
  // El regreso se canjea UNA vez: el state es de un solo uso, y StrictMode monta dos veces.
  const pedido = useRef(false);

  useEffect(() => {
    if (pedido.current) return;
    pedido.current = true;
    const state = params.get('state') ?? '';
    const code = params.get('code') ?? '';
    const error = params.get('error') ?? '';
    // El code y el state no se quedan en la barra ni en el historial.
    navegar('/plataformas/uber/regreso', { replace: true });
    if (!state) return;
    integracionUber
      .regresar({ state, code, error })
      .then(setCuenta)
      .catch((e: unknown) => setFalla(textoDeFalla(e)));
  }, [params, navegar]);

  const conectar = async () => {
    if (!cuenta || !elegida) return;
    setConectando(true);
    setFallaAlConectar(null);
    try {
      setListo(await integracionUber.activar(cuenta.attempt, elegida.externalStoreId));
      setElegida(null);
    } catch (e) {
      setElegida(null);
      if (e instanceof ApiError && e.code === 'PLATFORM_STORE_ROLE_REQUIRED') {
        setSinRol(true);
        setFalla(textoDeFalla(e));
      } else if (e instanceof ApiError && e.code === 'CONNECT_ATTEMPT_INVALID') setFalla(textoDeFalla(e));
      else setFallaAlConectar(textoDeFalla(e));
    } finally {
      setConectando(false);
    }
  };

  const otraVez = () => void empezarConexion().catch((e: unknown) => setFalla(textoDeFalla(e)));

  return (
    <Page fill py={4}>
      <Text fontSize="2xl" fontWeight="800" mb={4}>Conectar con Uber Eats</Text>

      {listo ? (
        <VStack align="start" gap={3} borderWidth="1px" borderRadius="lg" p={5} maxW="560px">
          <HStack>
            <Box color="fg.success"><LuCheck size={24} /></Box>
            <Text fontSize="lg" fontWeight="700">{listo.label} quedó conectada</Text>
          </HStack>
          <Text>
            Falta emparejar su menú y encender «Recibir pedidos en el POS» en Conexión › Pedidos y avisos.
          </Text>
          <HStack gap={3} wrap="wrap">
            <Button minH="52px" onClick={() => navegar(`/plataformas/${listo.connectionId}/emparejar`)}>
              <LuLink2 /> Emparejar el menú <LuChevronRight />
            </Button>
            <Button minH="52px" variant="outline" onClick={() => navegar('/plataformas/conexion')}>Volver a Conexión</Button>
          </HStack>
        </VStack>
      ) : (
        <>
          {falla && (
            <VStack align="start" gap={3} mb={4}>
              <Text color="fg.error">{falla}</Text>
              <Button minH="44px" onClick={otraVez}><LuPlug /> {sinRol ? 'Conectar desde Uber Eats' : 'Volver a intentar'}</Button>
            </VStack>
          )}
          {!falla && !cuenta && <Text color="fg.muted">Conectando con Uber Eats…</Text>}
          {cuenta && cuenta.stores.length === 0 && !falla && (
            <Text>Esa cuenta de Uber Eats no tiene tiendas. Intenta con la cuenta de la persona dueña de la tienda.</Text>
          )}
          {cuenta && cuenta.stores.length > 0 && !falla && (
            <>
              <Text mb={2}>Tus tiendas en Uber Eats</Text>
              {fallaAlConectar && <Text color="fg.error" mb={2}>{fallaAlConectar}</Text>}
              {/* Con scroll propio: una cuenta con muchas tiendas no empuja «Cancelar» fuera de la tableta. */}
              <Box flex="1" minH={0} overflowY="auto">
                {cuenta.stores.map((t) => (
                  <HStack key={t.externalStoreId} justify="space-between" borderBottomWidth="1px" py={3} gap={3}>
                    <VStack align="start" gap={0} minW={0}>
                      <Text fontWeight="semibold" truncate maxW="100%">{t.name}</Text>
                      {t.address && <Text fontSize="sm" color="fg.muted" truncate maxW="100%">{t.address}</Text>}
                    </VStack>
                    {t.alreadyConnected ? (
                      <Badge colorPalette="green" flexShrink={0}>Ya conectada</Badge>
                    ) : (
                      <Button minH="44px" variant="outline" flexShrink={0} aria-label={`Conectar ${t.name}`}
                        onClick={() => setElegida(t)}>
                        <LuPlug /> Conectar
                      </Button>
                    )}
                  </HStack>
                ))}
              </Box>
            </>
          )}
          <Button mt={3} minH="44px" variant="ghost" alignSelf="flex-start" onClick={() => navegar('/plataformas/conexion')}>
            Cancelar
          </Button>
        </>
      )}

      <ConfirmSheet
        isOpen={elegida !== null}
        title={elegida ? `¿Conectar ${elegida.name} a este POS?` : ''}
        description={elegida
          ? `Se liga a la sucursal ${elegida.branchName || 'del negocio'}.`
          : undefined}
        confirmLabel="Conectar"
        confirmPalette="gray"
        cancelLabel="Volver"
        loading={conectando}
        onConfirm={() => void conectar()}
        onCancel={() => setElegida(null)}
      />
    </Page>
  );
}
