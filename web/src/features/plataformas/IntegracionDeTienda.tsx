import { useEffect, useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack } from '@chakra-ui/react';
import { LuRefreshCw, LuUnplug } from 'react-icons/lu';
import { DrawerRoot, DrawerBackdrop, DrawerContent, DrawerBody, DrawerHeader, DrawerFooter } from '../../components/ui/drawer';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import { Interruptor } from '../../components/Interruptor';
import { integracionUber, type ConfiguracionDeIntegracion } from '../../api/integracionUber';
import { ApiError } from '../../api/client';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { textoDeFalla } from './conectarConUber';

// Lo mismo que compara el servidor (domain.DisconnectConfirmed): sin mayúsculas ni espacios de más.
const normal = (s: string) => s.trim().split(/\s+/).join(' ').toLowerCase();

/**
 * La hoja «En Uber Eats» de una tienda (spec 116, maqueta B): cómo está su integración, encender y
 * apagar los pedidos y los avisos de entrega, y desconectarla. Los interruptores muestran lo que
 * respondió el servidor, nunca el toque: si Uber no confirma, vuelven solos.
 */
export function IntegracionDeTienda({ tienda, onClose, onDisconnected }: {
  tienda: { id: number; label: string };
  onClose: () => void;
  onDisconnected: () => void;
}) {
  const hora = useHoraDelNegocio();
  const puede = can('platforms.credentials', useSessionStore((s) => s.user));
  const [cfg, setCfg] = useState<ConfiguracionDeIntegracion | null>(null);
  const [falla, setFalla] = useState<string | null>(null);
  const [guardando, setGuardando] = useState(false);
  const [apagar, setApagar] = useState(false);
  const [desconectar, setDesconectar] = useState(false);
  const [escrito, setEscrito] = useState('');
  const [intento, setIntento] = useState(0);
  // Se vuelven a montar los interruptores tras cancelar o fallar: el control del tema guarda el toque
  // aunque el valor no haya cambiado, y el interruptor tiene que mostrar lo que dice Uber.
  const [vuelta, setVuelta] = useState(0);

  useEffect(() => {
    let vivo = true;
    integracionUber.configuracion(tienda.id)
      .then((c) => { if (vivo) { setCfg(c); setFalla(null); } })
      .catch((e: unknown) => { if (vivo) setFalla(textoDeFalla(e)); });
    return () => { vivo = false; };
  }, [tienda.id, intento]);

  const cambiar = async (cambio: { ordersEnabled?: boolean; deliveryNotices?: boolean }) => {
    setGuardando(true);
    setFalla(null);
    try {
      const guardado = await integracionUber.cambiar(tienda.id, cambio);
      setCfg(guardado);
      // Uber puede responder 200 y conservar el valor de antes: se muestra lo que guardó, no lo pedido.
      const sinAplicar = [
        cambio.ordersEnabled !== undefined && cambio.ordersEnabled !== guardado.ordersEnabled
          ? ['Recibir pedidos en el POS', guardado.ordersEnabled] as const : null,
        cambio.deliveryNotices !== undefined && cambio.deliveryNotices !== guardado.deliveryNotices
          ? ['Avisos de entrega', guardado.deliveryNotices] as const : null,
      ].filter((x) => x !== null);
      if (sinAplicar.length > 0) {
        setFalla(sinAplicar.map(([n, on]) => `Uber Eats no lo aplicó: «${n}» sigue ${on ? 'encendido' : 'apagado'}.`).join(' '));
        setVuelta((n) => n + 1);
      }
    } catch (e) {
      setFalla(textoDeFalla(e));
      setVuelta((n) => n + 1);
    } finally {
      setGuardando(false);
    }
  };

  const cerrarDesconectar = () => { setDesconectar(false); setEscrito(''); };

  const confirmarDesconectar = async () => {
    setGuardando(true);
    try {
      await integracionUber.desconectar(tienda.id, escrito);
      cerrarDesconectar();
      onDisconnected();
      onClose();
    } catch (e) {
      cerrarDesconectar();
      setFalla(e instanceof ApiError && e.code === 'PLATFORM_STORE_HAS_PENDING_ORDERS'
        ? `Hay ${e.details?.count ?? 'algunos'} pedidos por aceptar de esta tienda. Acéptalos o recházalos antes de desconectarla.`
        : textoDeFalla(e));
    } finally {
      setGuardando(false);
    }
  };

  return (
    <>
      <DrawerRoot open placement="bottom" onOpenChange={(e) => { if (!e.open) onClose(); }}>
        <DrawerBackdrop />
        <DrawerContent borderTopRadius="l3" maxH="85dvh" display="flex" flexDirection="column">
          <DrawerHeader pb={1}>
            <Text fontSize="lg" fontWeight="700">{tienda.label} en Uber Eats</Text>
            {cfg && <Text fontSize="sm" color="fg.muted">Consultado a Uber a las {hora.soloHora(cfg.checkedAt)}</Text>}
          </DrawerHeader>
          <DrawerBody flex="1" minH={0} overflowY="auto" pb={2}>
            {falla && (
              <HStack justify="space-between" gap={2} mb={2} wrap="wrap">
                <Text color="fg.error">{falla}</Text>
                {!cfg && (
                  <Button minH="44px" variant="outline" onClick={() => setIntento((n) => n + 1)}>
                    <LuRefreshCw /> Reintentar
                  </Button>
                )}
              </HStack>
            )}
            {!cfg && !falla && <Text color="fg.muted">Consultando a Uber Eats…</Text>}
            {/* Separados: dos interruptores pegados se tocan uno por otro (prueba con usuario nuevo). */}
            {cfg && (
              <VStack align="stretch" gap={3}>
                <Fila label="Recibir pedidos en el POS"
                  nota={cfg.ordersEnabled ? 'Los pedidos de Uber entran al POS' : 'Apagado: los pedidos llegan solo a la tableta de Uber'}>
                  <Interruptor key={`p${vuelta}`} aria-label="Recibir pedidos en el POS" checked={cfg.ordersEnabled} disabled={!puede || guardando}
                    onCheckedChange={(e) => (e.checked ? void cambiar({ ordersEnabled: true }) : setApagar(true))} />
                </Fila>
                <Fila label="Avisos de entrega"
                  nota={cfg.deliveryNotices ? 'Uber avisa al POS dónde va el repartidor' : 'Apagados: el POS le pregunta a Uber cada minuto'}>
                  <Interruptor key={`a${vuelta}`} aria-label="Avisos de entrega" checked={cfg.deliveryNotices} disabled={!puede || guardando}
                    onCheckedChange={(e) => void cambiar({ deliveryNotices: e.checked })} />
                </Fila>
                {cfg.manualAcceptance && (
                  <Text fontSize="sm" color="fg.warning">La tienda tiene que aceptar primero en la tableta de Uber.</Text>
                )}
                {!cfg.orderManager && (
                  <Text fontSize="sm" color="fg.warning">Los pedidos de esta tienda los recibe otro sistema, no este POS.</Text>
                )}
                {!puede && (
                  <Text fontSize="sm" color="fg.muted">Solo quien administra las conexiones puede cambiar esto.</Text>
                )}
              </VStack>
            )}
          </DrawerBody>
          <DrawerFooter justifyContent="space-between" gap={3}>
            {puede ? (
              <Button minH="44px" variant="ghost" colorPalette="red" disabled={guardando} onClick={() => setDesconectar(true)}>
                <LuUnplug /> Desconectar de Uber Eats
              </Button>
            ) : <Box />}
            <Button minH="52px" px={8} onClick={onClose}>Listo</Button>
          </DrawerFooter>
        </DrawerContent>
      </DrawerRoot>

      {/* Montadas cerradas y abiertas después: una hoja que nace abierta mientras otra cambia no se
          monta con Chakra 3.37 (AGENTS.md §3). */}
      <ConfirmSheet
        isOpen={apagar}
        title="¿Dejar de recibir pedidos de Uber en el POS?"
        description="Los pedidos nuevos llegan solo a la tableta de Uber hasta que lo vuelvas a encender. La tienda sigue conectada."
        confirmLabel="Dejar de recibir"
        cancelLabel="Mejor no"
        destructive
        onConfirm={() => { setApagar(false); void cambiar({ ordersEnabled: false }); }}
        onCancel={() => { setApagar(false); setVuelta((n) => n + 1); }}
      />
      <ConfirmSheet
        isOpen={desconectar}
        title={`¿Desconectar ${tienda.label} de Uber Eats?`}
        description="Los pedidos de Uber dejan de entrar al POS. El menú emparejado se conserva."
        confirmLabel="Desconectar"
        cancelLabel="Mejor no"
        destructive
        loading={guardando}
        confirmDisabled={!normal(tienda.label) || normal(escrito) !== normal(tienda.label)}
        onConfirm={() => void confirmarDesconectar()}
        onCancel={cerrarDesconectar}
      >
        {/* Enter confirma: con el teclado abierto, el pie de la hoja puede quedar detrás de él. */}
        <form onSubmit={(e) => {
          e.preventDefault();
          if (normal(tienda.label) && normal(escrito) === normal(tienda.label) && !guardando) void confirmarDesconectar();
        }}>
          <Text fontSize="sm" mt={3} mb={1}>Para confirmar, escribe <b>{tienda.label}</b></Text>
          <Input minH="44px" value={escrito} onChange={(e) => setEscrito(e.target.value)} autoComplete="off" enterKeyHint="done" />
        </form>
      </ConfirmSheet>
    </>
  );
}

function Fila({ label, nota, children }: { label: string; nota: string; children: React.ReactNode }) {
  return (
    <HStack justify="space-between" minH="56px" gap={3}>
      <VStack align="start" gap={0} minW={0}>
        <Text>{label}</Text>
        <Text fontSize="sm" color="fg.muted">{nota}</Text>
      </VStack>
      {children}
    </HStack>
  );
}
