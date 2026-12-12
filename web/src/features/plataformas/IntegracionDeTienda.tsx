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
import { LabelWithInfo } from '../../components/LabelWithInfo';
import { textoDeFalla } from './conectarConUber';

// Lo mismo que compara el servidor (domain.DisconnectConfirmed): sin mayúsculas ni espacios de más.
const normal = (s: string) => s.trim().split(/\s+/).join(' ').toLowerCase();

/**
 * La hoja «Pedidos y avisos» de una tienda (spec 116, maqueta B; se abre así desde la 119): cómo está su integración, encender y
 * apagar los pedidos y los avisos de entrega, y desconectarla. Los interruptores muestran lo que
 * respondió el servidor, nunca el toque: si Uber no confirma, vuelven solos.
 */
export function IntegracionDeTienda({ tienda, onClose, onDisconnected }: {
  tienda: { id: number; label: string };
  onClose: () => void;
  onDisconnected: () => void;
}) {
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

  const avisoVisible = cfg && aviso(cfg, puede);

  return (
    <>
      <DrawerRoot open placement="bottom" onOpenChange={(e) => { if (!e.open) onClose(); }}>
        <DrawerBackdrop />
        <DrawerContent borderTopRadius="l3" maxH="85dvh" display="flex" flexDirection="column">
          <DrawerHeader pb={1}>
            <Text fontSize="lg" fontWeight="700">Pedidos y avisos de {tienda.label}</Text>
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
                <Fila label={<Text>Recibir pedidos en el POS</Text>}>
                  <Interruptor key={`p${vuelta}`} aria-label="Recibir pedidos en el POS" checked={cfg.ordersEnabled} disabled={!puede || guardando}
                    onCheckedChange={(e) => (e.checked ? void cambiar({ ordersEnabled: true }) : setApagar(true))} />
                </Fila>
                <Fila label={
                  <LabelWithInfo label="Qué son los avisos de entrega" info="Uber avisa al POS dónde va el repartidor.">
                    <Text>Avisos de entrega</Text>
                  </LabelWithInfo>
                }>
                  <Interruptor key={`a${vuelta}`} aria-label="Avisos de entrega" checked={cfg.deliveryNotices} disabled={!puede || guardando}
                    onCheckedChange={(e) => void cambiar({ deliveryNotices: e.checked })} />
                </Fila>
                {avisoVisible && <Text fontSize="sm" color="fg.warning">{avisoVisible}</Text>}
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
        title="¿Dejar de recibir pedidos en el POS?"
        description="Llegan solo a la tableta de Uber. La tienda sigue conectada."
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

// Un aviso a la vez (#466: dos avisos apilados «parecen revista»): el que más limita a quien mira.
// Sin permiso no puede tocar nada y un interruptor deshabilitado no dice por qué; aceptar en la
// tableta solo lo retrasa. No hay aviso de «otro sistema»: Uber no devuelve quién recibe los pedidos
// (#471), y el interruptor «Recibir pedidos en el POS» ya dice si este POS los recibe.
function aviso(cfg: ConfiguracionDeIntegracion, puede: boolean): string | null {
  if (!puede) return 'Solo quien administra las conexiones puede cambiar esto.';
  if (cfg.manualAcceptance) return 'La tienda tiene que aceptar primero en la tableta de Uber.';
  return null;
}

function Fila({ label, children }: { label: React.ReactNode; children: React.ReactNode }) {
  return (
    <HStack justify="space-between" minH="56px" gap={3}>
      <Box minW={0}>{label}</Box>
      {children}
    </HStack>
  );
}
