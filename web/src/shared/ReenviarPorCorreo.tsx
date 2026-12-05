import { useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack, Wrap } from '@chakra-ui/react';
import { ApiError } from '../api/client';
import { reportesApi, type ReporteReenviable } from '../api/reportes';
import { DatePickerButton } from '../components/DatePickerButton';
import { DrawerBackdrop, DrawerCloseTrigger, DrawerContent, DrawerRoot } from '../components/ui/drawer';
import { textoDelPeriodo } from '../domain/rangoDeFechas';

// Una revisión de forma, nada más: quien decide es el servidor (domain.ValidateResend). Sirve para
// decir junto al campo que al correo le falta algo, antes de mandar.
const CORREO = /^[^\s@,;]+@[^\s@,;]+\.[^\s@,;]{2,}$/;

const lista = (xs: string[]) => (xs.length < 2 ? xs.join('') : `${xs.slice(0, -1).join(', ')} y ${xs[xs.length - 1]}`);

function ayerDe(hoy: string): string {
  const d = new Date(`${hoy}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() - 1);
  return d.toISOString().slice(0, 10);
}

// El servidor manda el motivo en minúsculas («ya se mandó hace un momento»); en pantalla va como frase.
function frase(m: string): string {
  const s = m.charAt(0).toUpperCase() + m.slice(1);
  return /[.!?]$/.test(s) ? s : `${s}.`;
}

// El 429 trae en Retry-After cuántos segundos faltan; el texto del servidor no es para quien opera.
function motivo(e: unknown): string {
  if (!(e instanceof ApiError)) return 'No se pudo mandar; vuelve a intentar.';
  if (e.status === 429) {
    const min = Math.max(1, Math.ceil((e.retryAfter ?? 60) / 60));
    return `Ya se mandaron muchos reenvíos en la última hora; vuelve a intentar en ${min === 1 ? '1 minuto' : `${min} minutos`}.`;
  }
  return frase(e.message);
}

interface Props {
  titulo: string;
  // hoy: el día del NEGOCIO; topa el calendario y decide qué es «Ayer».
  hoy: string;
  // cierreDelDia: con él, la hoja reenvía el resumen del cierre de ese día (el del corte) y no
  // pregunta reporte ni día. Sin él, es la de avisos: resumen de la mañana o avisos del día.
  cierreDelDia?: string;
  // deSiempre: quiénes lo reciben normalmente, si la sesión puede verlos; null = no se sabe aquí.
  deSiempre: string[] | null;
  onCerrar: () => void;
}

// Hoja «Reenviar por correo» (spec 103, maqueta «Reenviar por correo», opción A).
export function ReenviarPorCorreo({ titulo, hoy, cierreDelDia, deSiempre, onCerrar }: Props) {
  const esCierre = cierreDelDia !== undefined;
  const ayer = ayerDe(hoy);
  const [reporte, setReporte] = useState<ReporteReenviable>(esCierre ? 'daily_close' : 'morning');
  const [dia, setDia] = useState(cierreDelDia ?? hoy);
  const [destino, setDestino] = useState<'siempre' | 'otro'>('siempre');
  const [otro, setOtro] = useState('');
  const [malEscrito, setMalEscrito] = useState(false);
  // Sin caché a propósito: es una acción de una vez, y el resultado solo describe este envío.
  const [envio, setEnvio] = useState<{ estado: 'listo' | 'mandando' | 'enviado' | 'error'; texto: string }>({ estado: 'listo', texto: '' });
  // Cambiar algo borra el «Se mandó»: ya no describe lo que está en pantalla.
  const cambiar = (f: () => void) => { f(); setEnvio({ estado: 'listo', texto: '' }); };
  const intentar = async () => {
    if (envio.estado === 'mandando') return;
    if (destino === 'otro' && !CORREO.test(otro.trim())) { setMalEscrito(true); return; }
    setEnvio({ estado: 'mandando', texto: '' });
    try {
      const r = await reportesApi.reenviar(reporte, dia, destino === 'otro' ? otro.trim() : 'configured');
      setEnvio({ estado: 'enviado', texto: `Se mandó a ${lista(r.sentTo)}.` });
    } catch (e) {
      setEnvio({ estado: 'error', texto: motivo(e) });
    }
  };
  const chip = (activo: boolean, texto: string, onClick: () => void) => (
    <Button size="sm" minH="44px" px={4} variant={activo ? 'solid' : 'outline'} colorPalette={activo ? undefined : 'gray'}
      aria-pressed={activo} onClick={onClick}>{texto}</Button>
  );
  const otroDia = dia !== hoy && dia !== ayer;

  return (
    <DrawerRoot open placement="bottom" onOpenChange={(e) => { if (!e.open) onCerrar(); }} size="md">
      <DrawerBackdrop />
      <DrawerContent borderTopRadius="2xl" maxH="90dvh" aria-label={titulo}>
        <DrawerCloseTrigger />
        <Box maxW="560px" w="100%" mx="auto" px={4} pt={4} pb={6} overflowY="auto">
          <Text fontWeight="700" fontSize="lg" mb={3}>{titulo}</Text>
          <VStack align="stretch" gap={4}>
            {!esCierre && (
              <Box>
                <Text fontWeight="700" mb={2}>Qué mandar</Text>
                <Wrap gap={2}>
                  {chip(reporte === 'morning', 'Resumen de la mañana', () => cambiar(() => setReporte('morning')))}
                  {chip(reporte === 'stock_alerts', 'Avisos del día', () => cambiar(() => setReporte('stock_alerts')))}
                </Wrap>
              </Box>
            )}
            <Box>
              <Text fontWeight="700" mb={2}>Día</Text>
              {esCierre ? <Text>{textoDelPeriodo(dia, dia)}</Text> : (
                <Wrap gap={2} align="center">
                  {chip(dia === hoy, 'Hoy', () => cambiar(() => setDia(hoy)))}
                  {chip(dia === ayer, 'Ayer', () => cambiar(() => setDia(ayer)))}
                  <DatePickerButton label={otroDia ? textoDelPeriodo(dia, dia) : 'Otro día'} value={otroDia ? dia : ''} max={hoy}
                    onChange={(v) => cambiar(() => setDia(v))} />
                </Wrap>
              )}
            </Box>
            <Box>
              <Text fontWeight="700" mb={2}>A quién</Text>
              <Wrap gap={2}>
                {chip(destino === 'siempre', 'A los de siempre', () => cambiar(() => setDestino('siempre')))}
                {chip(destino === 'otro', 'A otro correo', () => cambiar(() => setDestino('otro')))}
              </Wrap>
              {destino === 'siempre' ? (
                <Text fontSize="sm" color="fg.muted" mt={2}>
                  {deSiempre === null ? 'A quienes reciben este reporte.' : deSiempre.length ? lista(deSiempre) : 'Nadie lo recibe todavía.'}
                </Text>
              ) : (
                <Box mt={2}>
                  <Input aria-label="Correo" placeholder="nombre@correo.com" minH="48px" maxW="420px" type="email" autoComplete="off"
                    value={otro} aria-invalid={malEscrito || undefined}
                    onChange={(e) => { setOtro(e.target.value); setMalEscrito(false); setEnvio({ estado: 'listo', texto: '' }); }} />
                  {malEscrito && (
                    <Text fontSize="sm" color="fg.error" mt={1} role="alert">
                      Revisa el correo: le falta la @ o lo que va después, por ejemplo nombre@correo.com
                    </Text>
                  )}
                </Box>
              )}
            </Box>
            <HStack gap={3} borderTopWidth="1px" pt={3}>
              {envio.texto
                ? <Text flex="1" role="status" color={envio.estado === 'error' ? 'fg.error' : 'fg.success'}>{envio.texto}</Text>
                : <Box flex="1" />}
              {/* Mandado se queda en el mismo lugar y no hace nada: un segundo toque justo después de mandar
                  no debe cerrar la hoja ni volver a mandar. Se cierra con la X o deslizando. */}
              <Button minH="48px" colorPalette="brand" loading={envio.estado === 'mandando'} loadingText="Mandando…"
                disabled={envio.estado === 'enviado' || (destino === 'siempre' && deSiempre !== null && deSiempre.length === 0)}
                onClick={intentar}>{envio.estado === 'enviado' ? 'Mandado' : 'Mandar'}</Button>
            </HStack>
          </VStack>
        </Box>
      </DrawerContent>
    </DrawerRoot>
  );
}
