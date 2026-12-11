import { useEffect, useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack } from '@chakra-ui/react';

import { DrawerRoot, DrawerBackdrop, DrawerContent, DrawerCloseTrigger } from '../../components/ui/drawer';
import { Picker } from '../../components/Picker';
import { montoDevolvible, porQueNoSeDevuelve, sePuedeDevolver } from '../../domain/devolucion';
import { parseMonto, round2 } from '../../domain/numeros';
import { money } from '../../utils/format';
import type { BoardOrder } from '../../types/pos';
import { orderRef } from '../../utils/orderRef';
import { DETALLE_MAX, DETALLE_MIN, MOTIVOS_DE_CANCELACION } from './motivosDeCancelacion';

// 44 px es el mínimo con el que un dedo acierta a la primera.
const TAP = '44px';

const MOTIVOS = [
  'Producto en mal estado',
  'Se equivocó el pedido',
  'El cliente se arrepintió',
  'Demora en la entrega',
  'Cobro duplicado',
];

interface Props {
  pedido: BoardOrder;
  // cancelando: la devolución es parte de cancelar el pedido, no una devolución suelta. Cambia el
  // texto, no las reglas: el dinero se resuelve igual.
  cancelando?: boolean;
  enviando: boolean;
  onCerrar: () => void;
  // `plataforma` solo viaja con un pedido de plataforma: la llave del motivo que ella entiende y,
  // con «Otro motivo», lo que escribió quien opera.
  onConfirmar: (monto: number, motivo: string, folio: string, plataforma?: { reason: string; details?: string }) => void;
  // Lo cobrado con tarjeta se devuelve en la terminal y pide su folio (spec 032, punto 10).
  tarjeta?: { terminales: string[]; pideFolio: boolean };
}

// La hoja con la que se devuelve dinero.
//
// Reemplaza al `window.prompt` que pedía el motivo. Ese diálogo lo pinta el sistema operativo: caja
// de texto muy por debajo de 44 px, los motivos listados entre paréntesis sin poder tocarlos, y —lo
// peor— tras varios diálogos Chrome ofrece suprimirlos, y a partir de ahí `prompt` devuelve null y
// la acción deja de hacer nada, en silencio.
//
// El monto se puede editar porque devolver una PARTE es un caso real: un platillo de tres. Arranca
// con todo lo que queda, que es lo de casi siempre.
export function DevolucionSheet({ pedido, cancelando, enviando, onCerrar, onConfirmar, tarjeta }: Props) {
  // Monta cerrada y se abre en el render siguiente: sin una transición de cerrado a abierto de
  // verdad, una hoja que nace con `open` puesto no se monta si otra se está cerrando en la misma
  // actualización (ver el comentario de CobrarSheet).
  const [visible, setVisible] = useState(false);
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { setVisible(true); }, []);

  const cobrado = round2(Number(pedido.total) - Number(pedido.outstanding));
  const yaDevuelto = round2(Number(pedido.refund ?? 0));
  const queda = montoDevolvible(cobrado, yaDevuelto);

  const [monto, setMonto] = useState(queda > 0 ? String(queda) : '');
  const [motivo, setMotivo] = useState(MOTIVOS[0]);
  const [folio, setFolio] = useState('');
  // Con la plataforma el motivo arranca VACÍO: uno puesto de antemano se confirma sin leerlo.
  const dePlataforma = cancelando === true && pedido.platformCancel === true;
  const [llave, setLlave] = useState('');
  const [detalle, setDetalle] = useState('');
  const motivoDePlataforma = MOTIVOS_DE_CANCELACION.find((x) => x.value === llave);
  const detalleOk = detalle.trim().length >= DETALLE_MIN;
  const faltaMotivo = dePlataforma && (!motivoDePlataforma || (llave === 'other' && !detalleOk));

  const m = parseMonto(monto);
  const valor = m.estado === 'valido' ? m.valor : NaN;
  // Cancelar un pedido SIN cobros no devuelve nada: solo pide el motivo. Exigirle un monto sería
  // pedirle al cajero que devuelva un dinero que nunca entró.
  const soloCancelar = cancelando === true && cobrado <= 0;
  // Con la plataforma el monto no se edita: cancelar devuelve todo lo cobrado, y lo hace ella.
  const impedimento = dePlataforma
    // El motivo de la plataforma se exige aparte (`faltaMotivo`); aquí solo cuenta el dinero.
    ? (soloCancelar ? null : sePuedeDevolver(queda, cobrado, yaDevuelto, 'plataforma'))
    : soloCancelar
      ? (motivo.trim() === '' ? 'sin-motivo' as const : null)
      : sePuedeDevolver(valor, cobrado, yaDevuelto, motivo);
  const faltaFolio = !dePlataforma && !soloCancelar && tarjeta?.pideFolio === true && folio.trim() === '';

  return (
    <DrawerRoot open={visible} placement="bottom" size="md"
      onOpenChange={(e) => { if (!e.open) onCerrar(); }}>
      <DrawerBackdrop />
      <DrawerContent borderTopRadius="2xl">
        <DrawerCloseTrigger />
        {/* Con el campo de detalle y el teclado, la hoja no cabe en 600 px: el cuerpo desplaza. */}
        <VStack align="stretch" gap={3} p={4} pb={5}
          {...(dePlataforma ? { maxH: '85dvh', overflowY: 'auto' } : {})}>
          <Box>
            <Text fontWeight="800" fontSize="lg">
              {soloCancelar ? 'Cancelar pedido' : cancelando ? 'Cancelar y devolver' : 'Devolver dinero'}
            </Text>
            <Text fontSize="sm" color="fg.muted">
              {pedido.folioName || orderRef(pedido)}
            </Text>
          </Box>

          {dePlataforma && !soloCancelar && (
            <Text fontSize="sm" fontWeight="700">{`Se devuelve ${money(queda, pedido.currency)}`}</Text>
          )}

          {!dePlataforma && !soloCancelar && (
          <>
          {/* De dónde sale el tope, a la vista. Un monto que se rechaza sin decir contra qué se
              comparó manda al operador a adivinar. */}
          <HStack justify="space-between" fontSize="sm">
            <Text color="fg.muted">Se cobró</Text>
            <Text fontWeight="700">{money(cobrado, pedido.currency)}</Text>
          </HStack>
          {yaDevuelto > 0 && (
            <HStack justify="space-between" fontSize="sm">
              <Text color="fg.muted">Ya se devolvió</Text>
              <Text fontWeight="700">{money(yaDevuelto, pedido.currency)}</Text>
            </HStack>
          )}

          <Box>
            <Text fontSize="sm" color="fg.muted" mb={1}>Cuánto se devuelve</Text>
            <Input inputMode="decimal" minH={TAP} fontSize="lg" fontWeight="700"
              aria-label="Cuánto se devuelve"
              value={monto} onChange={(e) => setMonto(e.target.value)} />
            {queda > 0 && round2(valor) !== queda && (
              <Button mt={2} size="sm" minH={TAP} px={4} variant="outline" colorPalette="gray"
                onClick={() => setMonto(String(queda))}>
                Todo lo que queda · {money(queda, pedido.currency)}
              </Button>
            )}
          </Box>

          </>
          )}

          {!dePlataforma && !soloCancelar && tarjeta?.pideFolio && (
            <Box>
              <Text fontSize="sm" fontWeight="600" mb={1}>
                {tarjeta.terminales.length > 0
                  ? `Devuélvelo en la terminal ${tarjeta.terminales.map((t) => `«${t}»`).join(' o ')} y escribe el folio que imprime.`
                  : 'Devuélvelo en la terminal con la que se cobró y escribe el folio que imprime.'}
              </Text>
              <Input minH={TAP} aria-label="Folio de la terminal" placeholder="Folio de la devolución" maxLength={60}
                value={folio} onChange={(e) => setFolio(e.target.value)} />
            </Box>
          )}

          {dePlataforma ? (
            <>
              <Box>
                <Text fontSize="sm" color="fg.muted" mb={1}>Motivo</Text>
                <Picker value={llave} onChange={setLlave} title="Motivo"
                  options={MOTIVOS_DE_CANCELACION.map((x) => ({ value: x.value, label: x.label }))} />
              </Box>
              {llave === 'other' && (
                <Input minH={TAP} aria-label="Detalle del motivo" placeholder="Escribe el motivo" maxLength={DETALLE_MAX}
                  value={detalle} onChange={(e) => setDetalle(e.target.value)}
                  // El teclado se come media pantalla: sin esto el campo queda tapado.
                  onFocus={(e) => e.currentTarget.scrollIntoView?.({ block: 'center' })} />
              )}
              {!soloCancelar && (
                <Text fontSize="sm" color="fg.muted">El dinero se devuelve por {pedido.platformName || 'la plataforma'}</Text>
              )}
            </>
          ) : (
            <Box>
              <Text fontSize="sm" color="fg.muted" mb={1}>Por qué</Text>
              <Picker value={motivo} onChange={setMotivo} title="Motivo"
                options={MOTIVOS.map((v) => ({ value: v, label: v }))} />
            </Box>
          )}

          {/* Por qué está apagado el botón. Un botón muerto sin razón visible es la peor forma de
              rechazar algo: el operador toca, no pasa nada, y vuelve a tocar. */}
          {faltaMotivo && (
            <Text fontSize="sm" color="fg.muted" role="status">
              {llave === 'other' ? 'Escribe el motivo' : 'Elige el motivo'}
            </Text>
          )}
          {impedimento && (
            <Text fontSize="sm" color="fg.error" role="status">
              {porQueNoSeDevuelve(impedimento)}
            </Text>
          )}

          <Button size="lg" h="56px" colorPalette="red" fontWeight="800"
            loading={enviando} disabled={impedimento !== null || faltaFolio || faltaMotivo}
            onClick={() => {
              if (dePlataforma && motivoDePlataforma) {
                const texto = llave === 'other' ? detalle.trim() : motivoDePlataforma.label;
                onConfirmar(soloCancelar ? 0 : queda, texto, '',
                  llave === 'other' ? { reason: llave, details: texto } : { reason: llave });
                return;
              }
              onConfirmar(soloCancelar ? 0 : round2(valor), motivo, folio.trim());
            }}>
            {soloCancelar
              ? 'Cancelar pedido'
              : `${cancelando ? 'Cancelar y devolver' : 'Devolver'} ${impedimento ? '' : money(dePlataforma ? queda : round2(valor), pedido.currency)}`}
          </Button>
        </VStack>
      </DrawerContent>
    </DrawerRoot>
  );
}
