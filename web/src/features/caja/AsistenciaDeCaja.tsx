import { useState, type ReactNode } from 'react';
import { Badge, Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import type { CashAttendanceGate } from '../../api/backoffice';
import { ClockPinSheet } from '../../shared/attendance/ClockPinSheet';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { CierreAutorizadoSheet } from './CierreAutorizadoSheet';

// La caja exige la asistencia de quien la abre (spec 046). Lo que se pide lo decide el servidor
// (`GET /cash-sessions/attendance`, con la misma regla que aplica al confirmar); aquí solo se pinta.
//
// Si esa consulta falla (la API anterior durante una subida, la red), no se decide nada con el
// error: se pinta la caja de siempre y manda el 409 del servidor al confirmar.

export interface EstadoDeAsistencia {
  gate?: CashAttendanceGate;
  failed: boolean;
}

// ---- Caja cerrada (maqueta A de la apertura) ----

export function AperturaConAsistencia({ nombreCaja, estado, abriendo, onContar, onActualizar }: {
  nombreCaja: string;
  estado: EstadoDeAsistencia;
  abriendo: boolean;
  onContar: () => void;
  onActualizar: () => void;
}) {
  const { soloHora } = useHoraDelNegocio();
  const [marcando, setMarcando] = useState(false);
  const { gate, failed } = estado;
  const cargando = !gate && !failed;
  const falta = gate !== undefined && gate.applies && !gate.ready;

  return (
    <VStack align="stretch" gap={4} bg="bg.panel" p={6} borderRadius="lg" borderWidth="1px" maxW="420px">
      <Text fontWeight="600">«{nombreCaja}» está cerrada.</Text>
      {falta ? (
        <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={3} colorPalette="orange" bg="colorPalette.subtle">
          <Text fontWeight="700">Para abrir la caja, primero marca tu entrada.</Text>
          <Text fontSize="sm" color="fg.muted">
            {gate.stale ? `${gate.person.name}, tu entrada anterior ya venció.` : `${gate.person.name}, ahora no tienes una entrada marcada.`}
          </Text>
        </Box>
      ) : (
        <>
          {gate?.applies && gate.openSince && (
            <Badge alignSelf="flex-start" colorPalette="green" variant="subtle" size="lg">
              Entrada marcada {soloHora(gate.openSince)}
            </Badge>
          )}
          <Text fontSize="sm" color="fg.muted">Cuenta el efectivo con el que arranca el cajón.</Text>
        </>
      )}
      {falta && <Button minH="52px" onClick={() => setMarcando(true)}>Marcar entrada</Button>}
      {/* El conteo NO va aquí. Medido a 1024×600, esta pantalla mide 1,494 px de alto: una
          rejilla de once denominaciones en este punto nace 200 px debajo del fold. */}
      <Button minH="52px" variant={falta ? 'outline' : 'solid'} disabled={falta || cargando}
        onClick={onContar} loading={abriendo}>
        Contar el efectivo
      </Button>
      {gate && (
        <ClockPinSheet open={marcando} person={gate.person} kind="in" onClose={() => setMarcando(false)}
          onDone={() => { setMarcando(false); onActualizar(); }}
          onStateChanged={() => { setMarcando(false); onActualizar(); }} />
      )}
    </VStack>
  );
}

// ---- Caja abierta: el aviso arriba y el cierre que espera (maqueta A del cierre, aviso subido) ----

// AvisoDelCierre va ARRIBA de la caja abierta, debajo del nombre: a 1024×600 se ve sin desplazar
// (decisión del dueño, 2026-10-30, tras la prueba con usuario: en la sección del cierre quedaba en
// y≈590 y quien llegaba a cerrar no veía ni el aviso ni el botón). Resuelto, queda una franja verde.
export function AvisoDelCierre({ estado, autorizacion, onAutorizar, onQuitarAutorizacion, onActualizar }: {
  estado: EstadoDeAsistencia;
  autorizacion: string | null;
  onAutorizar: (reason: string) => void;
  onQuitarAutorizacion: () => void;
  onActualizar: () => void;
}) {
  const hora = useHoraDelNegocio();
  const [hoja, setHoja] = useState<'pin' | 'autorizar' | null>(null);
  const [salida, setSalida] = useState<string | null>(null);
  const { gate } = estado;
  if (!gate || !gate.applies) return null;

  const nombre = gate.person.name;
  // Solo con el cierre listo: si vuelve a esperar (otra entrada en otra tableta), el aviso regresa
  // con sus salidas en vez de quedarse en verde.
  if (salida && gate.ready) return <FranjaResuelta titulo={`Salida de ${nombre} marcada ${hora.soloHora(salida)}`} />;
  const conPin = !gate.stale && gate.person.active;
  const desde = gate.openSince
    ? (hora.diaDelNegocio(gate.openSince) === hora.diaDelNegocio(new Date())
      ? `desde las ${hora.soloHora(gate.openSince)}`
      : `desde el ${hora.soloFecha(gate.openSince)} a las ${hora.soloHora(gate.openSince)}`)
    : '';
  const hojaDePin = (
    <ClockPinSheet open={hoja === 'pin'} person={gate.person} kind="out" onClose={() => setHoja(null)}
      onDone={(r) => { setHoja(null); setSalida(r.at); onActualizar(); }}
      onStateChanged={() => { setHoja(null); onActualizar(); }} />
  );
  if (gate.ready && gate.warning) {
    // «Avisar» (spec 101, maqueta A): el mismo lugar y fondo del bloqueo, pero no pide resolver nada.
    // Los pasos los manda el servidor: ya distinguen dada de baja, más de 16 h y «tú», y una frase
    // fija aquí prometería «marca su salida» a quien ya no puede.
    return (
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={4} bg="orange.subtle">
        <Text fontWeight="700">{gate.reason || `${nombre} abrió esta caja y no ha marcado su salida`}</Text>
        {desde && <Text fontSize="sm" mt={1}>Sigue con la entrada abierta {desde}</Text>}
        {(gate.nextSteps ?? []).map((paso) => <Text key={paso} fontSize="sm" mt={1}>{paso}</Text>)}
        {conPin && (
          // Secundario: en la prueba con usuario nuevo, sólido competía con «Siguiente» y quien cerraba
          // lo tocaba creyendo que era su paso, para toparse con el PIN de otra persona.
          <Button mt={3} minH="52px" variant="outline" borderColor="border.emphasized" bg="bg.panel" onClick={() => setHoja('pin')}>
            {gate.isSelf ? 'Marcar mi salida' : `Marcar salida de ${nombre}`}
          </Button>
        )}
        {hojaDePin}
      </Box>
    );
  }
  if (gate.ready) return null;
  if (autorizacion !== null) {
    return (
      <FranjaResuelta titulo={`Se cerrará sin la salida de ${nombre}`}
        detalle={`Motivo: ${autorizacion}. Su entrada quedará «sin salida».`}
        accion={<Button size="sm" minH="44px" variant="ghost" onClick={onQuitarAutorizacion}>Quitar autorización</Button>} />
    );
  }

  const situacion = !gate.person.active ? `${nombre} ya no está activa: solo se puede cerrar con autorización.`
    : gate.stale ? 'Su entrada es muy antigua: solo se puede cerrar con autorización.'
      : `${nombre} sigue con la entrada abierta ${desde}`;
  return (
    // El naranja va en el fondo y no como `colorPalette` de la caja: heredado, pintaría de naranja
    // también los botones, que son los de siempre.
    <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={4} bg="orange.subtle">
      <Text fontWeight="700">{nombre} abrió esta caja y no ha marcado su salida</Text>
      <Text fontSize="sm" mt={1}>{situacion}</Text>
      <Text fontSize="sm" mt={1}>Para cerrar la caja, primero hay que resolverlo.</Text>
      {/* Quien abrió con su entrada de hoy marca su salida; a cualquier otro sin el permiso le
          toca pedirlo. */}
      {!gate.canAuthorize && !(gate.isSelf && conPin) && (
        <Text fontSize="sm" mt={1}>{aQuienPedirlo(gate)}</Text>
      )}
      {/* Separados: «Cerrar sin la salida» deja horas «sin salida», y pegado al camino normal un dedo
          grueso lo toca por error. */}
      <HStack mt={3} gap={6} flexWrap="wrap">
        {conPin && <Button minH="52px" onClick={() => setHoja('pin')}>Marcar salida de {nombre}</Button>}
        {gate.canAuthorize && (
          <Button minH="52px" variant="outline" onClick={() => setHoja('autorizar')}>Cerrar sin la salida de {nombre}</Button>
        )}
      </HStack>
      {hojaDePin}
      <CierreAutorizadoSheet isOpen={hoja === 'autorizar'} nombre={nombre} onVolver={() => setHoja(null)}
        onConfirmar={(reason) => { setHoja(null); onAutorizar(reason); }} />
    </Box>
  );
}

// aQuienPedirlo nombra a quienes pueden cerrar sin la salida. Sin la lista (la API anterior, durante
// una subida) queda el texto general; una lista vacía es que nadie tiene el permiso.
function aQuienPedirlo(gate: CashAttendanceGate): string {
  const su = gate.isSelf ? 'tu' : 'su';
  if (gate.authorizers === undefined || gate.authorizers === null) {
    return 'Si ya se fue, pide a alguien con permiso que cierre la caja.';
  }
  if (gate.authorizers.length === 0) {
    return `Nadie tiene permiso para cerrarla sin ${su} salida: quien administra el personal se lo da a un rol en Empleados › Roles.`;
  }
  const lista = `pueden cerrarla sin ${su} salida: ${listaDeNombres(gate.authorizers)}.`;
  return gate.isSelf ? `P${lista.slice(1)}` : `Si ya se fue, ${lista}`;
}

// Más de cinco nombres en un renglón del aviso ya no se leen.
function listaDeNombres(nombres: string[]): string {
  if (nombres.length <= 5) return nombres.join(', ');
  return `${nombres.slice(0, 5).join(', ')} y ${nombres.length - 5} más`;
}

function FranjaResuelta({ titulo, detalle, accion }: { titulo: string; detalle?: string; accion?: ReactNode }) {
  return (
    <HStack borderWidth="1px" borderColor="border.success" bg="bg.success" borderRadius="lg" p={3}
      justify="space-between" gap={2} flexWrap="wrap">
      <Box>
        <Text fontWeight="700" color="fg.success">{titulo}</Text>
        {detalle && <Text fontSize="sm" color="fg.muted">{detalle}</Text>}
      </Box>
      {accion}
    </HStack>
  );
}
