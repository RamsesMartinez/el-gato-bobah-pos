import { useRef, useState } from 'react';
import { Button, HStack, Text, VStack } from '@chakra-ui/react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router';
import { posApi } from '../api/pos';
import { backofficeApi } from '../api/backoffice';
import { can } from '../app/permissions';
import { useSessionStore } from '../stores/session';
import { FranjaDeAviso } from '../components/FranjaDeAviso';
import { DialogRoot, DialogBackdrop, DialogContent, DialogBody } from '../components/ui/dialog';

// Con la caja cerrada se toman pedidos y se mandan a cocina, pero no se cobra (spec 108: «tomar
// pedidos sí, cobrar no»). Lo que el servidor rechaza al cobrar, la pantalla lo dice antes.

// useEstadoDeCaja es la misma consulta en Vender y en Pedidos: una sola llave de caché.
export function useEstadoDeCaja() {
  return useQuery({ queryKey: ['cash', 'status'], queryFn: posApi.cashStatus, refetchInterval: 30000 });
}

// useAbrirCaja lleva directo a la caja PRINCIPAL, la que vende: en la prueba con usuario nuevo, «/caja»
// abría con otra caja abierta en pantalla y su «Cerrar caja» grande, y casi se cierra la equivocada.
// Si no se puede leer la lista, cae a la pantalla de cajas.
function useAbrirCaja() {
  const navigate = useNavigate();
  return async () => {
    try {
      const { items } = await backofficeApi.cashRegisters();
      const principal = items.find((c) => c.isPrimary && c.isActive);
      navigate(principal ? `/caja/${principal.id}` : '/caja');
    } catch {
      navigate('/caja');
    }
  };
}

function usePuedeAbrirCaja() {
  return can('cash.operate', useSessionStore((s) => s.user));
}

// AvisoDeCajaCerrada es la franja de arriba mientras la caja esté cerrada (maqueta A).
export function AvisoDeCajaCerrada() {
  const estado = useEstadoDeCaja();
  const puede = usePuedeAbrirCaja();
  const abrirCaja = useAbrirCaja();
  // Cobrando sin abrir caja (spec 110) no hay caja cerrada que avisar.
  if (!estado.data || estado.data.open || estado.data.chargeWithoutRegister) return null;
  return (
    <FranjaDeAviso acciones={puede ? (
      <Button size="xs" variant="outline" minH="44px" px={3} onClick={() => void abrirCaja()}>Abrir caja</Button>
    ) : undefined}>
      {/* Sin el permiso, corto: sin botón, la franja trunca y se perdía justo la instrucción. */}
      <b>La caja está cerrada.</b>{puede ? ' Puedes vender; para cobrar hay que abrirla.' : ' Puedes vender; para cobrar, pide que la abran.'}
    </FranjaDeAviso>
  );
}

// useCobrarConCaja envuelve cada «Cobrar» de una pantalla: pregunta al servidor si la caja sigue
// abierta (el dato en caché puede tener hasta 30 s) y, si no, abre el aviso en vez de la hoja de cobro.
//
// Sin respuesta (sin red, error) se deja pasar: el servidor rechaza el cobro igual y la hoja lo dice.
// Por eso no se usa `refetch`: pausado sin red no resuelve nunca (el toque se quedaba mudo y la hoja
// se abría sola al volver la red), y con error devuelve el último dato bueno, que puede ser «cerrada»
// con la caja ya abierta. Un toque mientras otro pregunta se ignora: dos respuestas abrían la hoja
// dos veces y la segunda borraba lo tecleado.
export function useCobrarConCaja() {
  const qc = useQueryClient();
  const [avisando, setAvisando] = useState(false);
  const enVuelo = useRef(false);
  const intentar = async (cobrar: () => void) => {
    if (enVuelo.current) return;
    enVuelo.current = true;
    let cerrada = false;
    try {
      const estado = await qc.fetchQuery({
        queryKey: ['cash', 'status'], queryFn: posApi.cashStatus, staleTime: 0, networkMode: 'always',
      });
      cerrada = !estado.open && !estado.chargeWithoutRegister;
    } catch {
      // Sin respuesta: decide el servidor al cobrar.
    } finally {
      enVuelo.current = false;
    }
    if (cerrada) setAvisando(true);
    else cobrar();
  };
  return { intentar, aviso: <AvisoCobrarSinCaja abierto={avisando} onCerrar={() => setAvisando(false)} /> };
}

// AvisoCobrarSinCaja es el diálogo al tocar «Cobrar» con la caja cerrada (maqueta A).
export function AvisoCobrarSinCaja({ abierto, onCerrar }: { abierto: boolean; onCerrar: () => void }) {
  const puede = usePuedeAbrirCaja();
  const abrirCaja = useAbrirCaja();
  return (
    <DialogRoot open={abierto} onOpenChange={(e) => { if (!e.open) onCerrar(); }} placement="center" size="sm">
      <DialogBackdrop />
      <DialogContent mx={4} borderRadius="2xl">
        <DialogBody py={6}>
          <VStack align="stretch" gap={3}>
            <Text fontSize="xl" fontWeight="800">La caja está cerrada</Text>
            <Text>Para cobrar este pedido hay que abrir la caja. El pedido ya está en cocina y se queda guardado.</Text>
            {!puede && <Text color="fg.muted">Pídele a alguien que pueda abrir la caja.</Text>}
            <HStack justify="flex-end" gap={2} pt={2}>
              {puede ? (
                <>
                  <Button variant="outline" minH="48px" px={5} onClick={onCerrar}>Ahora no</Button>
                  <Button minH="48px" px={5} onClick={() => { onCerrar(); void abrirCaja(); }}>Abrir caja</Button>
                </>
              ) : (
                <Button minH="48px" px={5} onClick={onCerrar}>Entendido</Button>
              )}
            </HStack>
          </VStack>
        </DialogBody>
      </DialogContent>
    </DialogRoot>
  );
}
