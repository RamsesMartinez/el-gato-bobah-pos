import { useEffect, useRef, useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack } from '@chakra-ui/react';
import { LuCheck, LuChevronLeft, LuChevronRight } from 'react-icons/lu';

import {
  DrawerRoot, DrawerBackdrop, DrawerContent, DrawerBody, DrawerHeader, DrawerFooter,
} from '../../components/ui/drawer';
import { Field } from '../../components/ui/field';
import { Segmented } from '../../components/Segmented';
import { toaster } from '../../components/ui/toaster';
import { can } from '../../app/permissions';
import { useMenu } from '../../hooks/useMenu';
import { usePlatformOptionPrice, usePlatformPrice } from '../../hooks/usePlatformPrice';
import { montoTecleado } from '../../domain/numeros';
import { round2 } from '../../domain/cobro';
import type { DiscountAbsorbedBy, DraftHeader } from '../../types/pos';
import { moneyExact as money } from '../../utils/format';
import { TAP_LG } from '../../theme/ui';
import type { VistaCuenta } from './cuentaEnPantalla';
import { diferenciaConPortal, leerPortal, preciosDeLaCuenta, type PrecioEnCuenta } from './cuadreConPortal';
import { nombreDeLista } from './precioPlataforma';

// CUADRAR LA CUENTA DE PLATAFORMA CON EL PORTAL (spec 100, opción A de las maquetas).
//
// Quien captura teclea el total que dice el portal y la cuenta dice cuánto se aleja. La diferencia
// lleva a su causa: un precio viejo de la plataforma (se corrige ahí, para los pedidos siguientes) o
// una promoción (se registra con quién la paga). No se bloquea nada: la decisión del dueño es que el
// camino fácil sea el correcto, no prohibir el descuento.

export function Diferencia({ dif }: { dif: number }) {
  if (Math.abs(dif) < 0.005) {
    return <HStack gap={1} color="fg.muted" fontWeight="600" fontSize="sm"><LuCheck aria-hidden /><Text>Cuadra</Text></HStack>;
  }
  return (
    // Tono de aviso en los dos sentidos: el verde de diffColor es el del sobrante de caja y aquí
    // «de más» no es buena noticia, es algo por revisar (issue #408).
    <Text color="fg.warning" data-tono="aviso" fontWeight="700" fontSize="sm" whiteSpace="nowrap">
      {money(Math.abs(dif))} {dif > 0 ? 'de más' : 'de menos'}
    </Text>
  );
}

// EncabezadoDePlataforma: «Total del portal [269] · $18 de más ›». El total se guarda en la cuenta
// al salir del campo, así que sobrevive a una recarga y a otra tableta. `onTecleado` le avisa al ticket
// lo que hay en el campo antes de guardarse: «Enviar y cobrar» con el cursor todavía en el campo decide
// con lo tecleado, no con lo que el servidor aún no recibe.
export function EncabezadoDePlataforma({ vista, onCabecera, onAbrir, onTecleado }: {
  vista: VistaCuenta;
  onCabecera: (h: DraftHeader) => void;
  onAbrir: () => void;
  onTecleado?: (texto: string) => void;
}) {
  const { data: menu } = useMenu();
  const plataforma = nombreDeLista(menu, vista.platformId);
  // Quien lo monta le pone `key` con la cuenta y el total guardado: otra cuenta, u otra tableta que lo
  // cambió, vuelve a montar el campo con lo del servidor.
  const guardado = vista.portal === null ? '' : Number(vista.portal).toFixed(2);
  const [texto, setTexto] = useState(guardado);
  // Mal escrito se marca y se queda: revertirlo en silencio dejaba creer que se guardó.
  const [mal, setMal] = useState(false);
  const guardar = () => {
    const v = texto.trim() === '' ? null : leerPortal(texto);
    if (v === undefined || (v !== null && v < 0)) { setMal(true); return; }
    const nuevo = v === null ? null : v.toFixed(2);
    if (nuevo !== (vista.portal === null ? null : Number(vista.portal).toFixed(2))) onCabecera({ platformPortalTotal: nuevo });
  };
  // Mientras se teclea, la diferencia sale de lo tecleado (se guarda al salir del campo).
  const tecleado = texto.trim() === '' ? null : leerPortal(texto);
  const dif = tecleado !== undefined && tecleado !== null
    ? diferenciaConPortal(vista.totalNuevo, tecleado.toFixed(2))
    : diferenciaConPortal(vista.totalNuevo, vista.portal);
  return (
    <HStack px={3} py={1} gap={2} minH="52px" bg="bg.muted" data-testid="encabezado-plataforma">
      {/* Corta y fija: la plataforma ya se lee arriba, y con su nombre la etiqueta se cortaba. */}
      <Text fontSize="sm" color="fg.muted" truncate flexShrink={1} minW={0}>Portal</Text>
      <Input w="128px" flexShrink={0} minH="44px" inputMode="decimal" aria-label={`Total en ${plataforma}`}
        placeholder="Total del portal"
        aria-invalid={mal || undefined} borderColor={mal ? 'border.error' : undefined}
        value={texto} onChange={(e) => { setTexto(e.target.value); setMal(false); onTecleado?.(e.target.value); }} onBlur={guardar}
        onKeyDown={(e) => { if (e.key === 'Enter') (e.target as HTMLInputElement).blur(); }} />
      <Box flex="1" />
      {dif !== null && (
        <Button variant="outline" colorPalette="gray" minH="44px" px={2} gap={1} flexShrink={0} onClick={onAbrir}
          aria-label={Math.abs(dif) < 0.005 ? 'Cuadra con el portal' : `${money(Math.abs(dif))} ${dif > 0 ? 'de más' : 'de menos'}: ver por qué no cuadra`}>
          <Diferencia dif={dif} /><LuChevronRight />
        </Button>
      )}
    </HStack>
  );
}

// PorQueNoCuadra es la hoja: los precios de la plataforma en la cuenta y la promoción. Con
// `onCobrarAsi` la abrió «Enviar y cobrar» con diferencia: ofrece cobrar de todos modos.
export function PorQueNoCuadra({ open, vista, onCabecera, onClose, onCobrarAsi }: {
  open: boolean;
  vista: VistaCuenta;
  onCabecera: (h: DraftHeader) => void;
  onClose: () => void;
  onCobrarAsi?: () => void;
}) {
  const { data: menu } = useMenu();
  const plataformaId = vista.platformId ?? 0;
  const plataforma = nombreDeLista(menu, vista.platformId);
  const [corrigiendo, setCorrigiendo] = useState<PrecioEnCuenta | null>(null);
  const [promoAbierta, setPromoAbierta] = useState(false);
  const dif = diferenciaConPortal(vista.totalNuevo, vista.portal) ?? 0;
  const cuadra = Math.abs(dif) < 0.005;
  const precios = preciosDeLaCuenta(vista.nuevos, menu, plataformaId);
  const puedeCorregir = can('platform_prices.capture');

  // Se cierra sola al cuadrar, salvo con la promoción abierta o si la abrió «Cobrar».
  const cuadraba = useRef(cuadra);
  useEffect(() => {
    if (open && cuadra && !cuadraba.current && !onCobrarAsi && !promoAbierta) onClose();
    cuadraba.current = cuadra;
  }, [open, cuadra, onClose, onCobrarAsi, promoAbierta]);
  // Se vacía al SALIR, no con un efecto al abrir (como ReasonSheet: la hoja queda montada).
  const cerrar = () => { setCorrigiendo(null); setPromoAbierta(false); onClose(); };

  const titulo = corrigiendo ? `${corrigiendo.nombre} en ${plataforma}` : '¿Por qué no cuadra?';
  return (
    <DrawerRoot open={open} placement="bottom" onOpenChange={(e) => { if (!e.open) cerrar(); }}>
      <DrawerBackdrop />
      {/* Ancho acotado y centrado: en una pantalla 2K, a todo lo ancho el precio quedaba a 2,000 px de
          su nombre y no se sabía de qué renglón era. */}
      <DrawerContent borderTopRadius="l3" maxH="85dvh" display="flex" flexDirection="column" maxW="720px" mx="auto">
        <DrawerHeader pb={1}>
          <HStack gap={2}>
            {corrigiendo && (
              <Button variant="ghost" minH="44px" minW="44px" px={0} aria-label="Volver a la lista" onClick={() => setCorrigiendo(null)}>
                <LuChevronLeft />
              </Button>
            )}
            <Text fontSize="lg" fontWeight="700" truncate>{titulo}</Text>
          </HStack>
        </DrawerHeader>
        <DrawerBody flex="1" minH={0} overflowY="auto" pb={2} data-testid="lista-cuadre">
          {corrigiendo ? (
            <CorregirPrecio key={`${corrigiendo.kind}${corrigiendo.id}`} precio={corrigiendo} plataforma={plataforma}
              plataformaId={plataformaId} onListo={() => setCorrigiendo(null)} />
          ) : (
            <VStack align="stretch" gap={3}>
              <HStack justify="space-between" bg="bg.muted" borderRadius="lg" px={3} py={2} gap={2}>
                <Text fontSize="sm" color="fg.muted" minW={0}>
                  La cuenta da {money(vista.totalNuevo)} · {plataforma} dice {money(Number(vista.portal ?? 0))}
                </Text>
                <Diferencia dif={dif} />
              </HStack>
              {dif < -0.005 && (
                <Text fontSize="sm">Faltan {money(-dif)}: revisa los precios de {plataforma}.</Text>
              )}
              <Text fontSize="sm" fontWeight="600">Precios de {plataforma} en esta cuenta</Text>
              <VStack align="stretch" gap={0}>
                {precios.map((p) => {
                  const fijo = p.loPoneLaPlataforma || !puedeCorregir;
                  return (
                    <Button key={`${p.kind}${p.id}`} variant="ghost" colorPalette="gray" size="lg" minH={TAP_LG}
                      justifyContent="space-between" fontWeight="500" borderBottomWidth="1px" borderRadius={0}
                      disabled={fijo} aria-label={`${p.kind === 'opcion' ? 'Extra: ' : ''}${p.nombre} · ${money(p.vigente)}`}
                      onClick={() => setCorrigiendo(p)}>
                      <Text truncate textAlign="left">
                        {p.kind === 'opcion' ? `Extra: ${p.nombre}` : p.nombre}
                        {p.en && <Text as="span" color="fg.muted" fontSize="sm"> · {p.en}</Text>}
                      </Text>
                      <HStack gap={1} flexShrink={0}>
                        {p.loPoneLaPlataforma && <Text fontSize="xs" color="fg.muted">Lo pone {plataforma}</Text>}
                        <Text fontWeight="700">{money(p.vigente)}</Text>
                        {!fijo && <LuChevronRight />}
                      </HStack>
                    </Button>
                  );
                })}
              </VStack>
            </VStack>
          )}
        </DrawerBody>
        {!corrigiendo && (
          <DrawerFooter borderTopWidth="1px" pt={3} data-testid="pie-cuadre">
            <VStack align="stretch" w="100%" gap={2}>
              {(promoAbierta || vista.promoAbsorbe) ? (
                <Promocion vista={vista} dif={dif} plataforma={plataforma} onCabecera={onCabecera}
                  onListo={() => setPromoAbierta(false)} />
              ) : dif > 0.005 && (
                <Button variant="outline" minH="48px" onClick={() => setPromoAbierta(true)}>Es promoción de {plataforma}</Button>
              )}
              {onCobrarAsi && (
                <Button minH="52px" colorPalette="green" variant={cuadra ? 'solid' : 'outline'}
                  onClick={() => { setCorrigiendo(null); setPromoAbierta(false); onCobrarAsi(); }}>
                  {cuadra ? `Enviar y cobrar ${money(vista.falta)}` : `Cobrar así, por ${money(vista.falta)}`}
                </Button>
              )}
            </VStack>
          </DrawerFooter>
        )}
      </DrawerContent>
    </DrawerRoot>
  );
}

// Promocion registra la diferencia como promoción de la plataforma con quién la paga, o cambia o
// quita la que ya está. El monto es el descuento TOTAL de la cuenta: lo que ya había más la diferencia.
function Promocion({ vista, dif, plataforma, onCabecera, onListo }: {
  vista: VistaCuenta;
  dif: number;
  plataforma: string;
  onCabecera: (h: DraftHeader) => void;
  onListo: () => void;
}) {
  const vigente = vista.promoAbsorbe !== null;
  // Lo que hace cuadrar la cuenta: el descuento de ahora más la diferencia de ahora, haya o no promoción.
  const sugerido = round2(Math.max(0, vista.descuentoNuevo + dif));
  const [texto, setTexto] = useState(sugerido > 0 ? sugerido.toFixed(2) : '');
  const [absorbe, setAbsorbe] = useState<'' | DiscountAbsorbedBy>(vista.promoAbsorbe ?? '');
  const monto = montoTecleado(texto);
  const ref = useRef<HTMLInputElement>(null);
  const registrar = () => {
    if (!absorbe || monto === undefined || monto <= 0) return;
    onCabecera({ discount: { amount: monto.toFixed(2) }, discountAbsorbedBy: absorbe });
    onListo();
  };
  return (
    <VStack align="stretch" gap={3} data-testid="promocion">
      <HStack gap={3} align="end">
        <Field label="Monto de la promoción" flex="1">
          <Input ref={ref} minH="44px" inputMode="decimal" aria-label="Monto de la promoción" value={texto}
            onFocus={() => ref.current?.scrollIntoView({ block: 'center' })} onChange={(e) => setTexto(e.target.value)} />
        </Field>
      </HStack>
      <VStack align="stretch" gap={1}>
        <Text fontSize="sm" fontWeight="500">¿Quién la paga?</Text>
        <Segmented label="Quién paga la promoción" value={absorbe}
          options={[{ value: 'store', label: 'La tienda' }, { value: 'platform', label: plataforma }]}
          onChange={(v) => setAbsorbe(v)} />
      </VStack>
      <Button minH="48px" disabled={!absorbe || monto === undefined || monto <= 0} onClick={registrar}>
        {vigente ? 'Guardar promoción' : 'Registrar promoción'}
      </Button>
      {/* Aparte y discreto: quitarla reabre la diferencia, y junto a «Guardar» el dedo se resbala. */}
      {vigente && (
        <Button minH="44px" variant="ghost" colorPalette="red" alignSelf="center"
          onClick={() => { onCabecera({ discount: null }); onListo(); }}>
          Quitar promoción
        </Button>
      )}
    </VStack>
  );
}

// CorregirPrecio corrige el precio de la plataforma de un producto o el cargo de una opción. Dice antes
// de guardar que el cambio es para los pedidos siguientes (FR-023): el lápiz del producto no lo decía,
// y quien corregía creía estar cambiando solo este pedido.
function CorregirPrecio({ precio, plataforma, plataformaId, onListo }: {
  precio: PrecioEnCuenta;
  plataforma: string;
  plataformaId: number;
  onListo: () => void;
}) {
  const producto = usePlatformPrice();
  const opcion = usePlatformOptionPrice();
  const [texto, setTexto] = useState(String(precio.vigente));
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => { const t = setTimeout(() => { ref.current?.focus(); ref.current?.select(); }, 50); return () => clearTimeout(t); }, []);
  const valor = montoTecleado(texto);
  const valido = valor !== undefined && (precio.kind === 'opcion' ? valor >= 0 : valor > 0);
  const guardando = producto.guardar.isPending || opcion.guardar.isPending;
  const guardar = () => {
    if (valor === undefined) return;
    const listo = {
      onSuccess: () => { toaster.create({ title: `${precio.nombre}: ${money(valor)} en ${plataforma}`, type: 'success' }); onListo(); },
      onError: () => toaster.create({ title: 'No se pudo guardar el precio. Intenta de nuevo.', type: 'error' }),
    };
    if (precio.kind === 'producto') producto.guardar.mutate({ productId: precio.id, platformId: plataformaId, price: valor }, listo);
    else opcion.guardar.mutate({ optionId: precio.id, platformId: plataformaId, priceDelta: valor }, listo);
  };
  return (
    <VStack align="stretch" gap={4} data-testid="corregir-precio">
      {precio.kind === 'producto' && (
        <HStack justify="space-between">
          <Text color="fg.muted">Precio de mostrador</Text>
          <Text fontWeight="600">{money(precio.base)}</Text>
        </HStack>
      )}
      <Field label={`${precio.kind === 'opcion' ? 'Cargo' : 'Precio'} en ${plataforma}`}>
        <Input ref={ref} inputMode="decimal" size="lg" minH={TAP_LG} fontSize="xl" fontWeight="700"
          aria-label={`Precio en ${plataforma}`} value={texto} onChange={(e) => setTexto(e.target.value)}
          onKeyDown={(e) => { if (e.key === 'Enter' && valido) guardar(); }} />
      </Field>
      {/* Botones pegados al campo y el aviso debajo: con el teclado del sistema abierto, «Guardar»
          quedaba bajo el aviso y se cortaba (issue #408). */}
      <HStack justify="flex-end" gap={3}>
        <Button variant="ghost" minH="48px" onClick={onListo}>Cancelar</Button>
        <Button minH="48px" disabled={!valido} loading={guardando} onClick={guardar}>Guardar</Button>
      </HStack>
      <Box bg="bg.muted" borderRadius="lg" p={3}>
        <Text fontSize="sm">
          Cambia el precio de {plataforma} para los pedidos siguientes, no solo para éste. Antes: {money(precio.vigente)}.
        </Text>
      </Box>
    </VStack>
  );
}
