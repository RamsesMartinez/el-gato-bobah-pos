import { useState } from 'react';
import { useNavigate } from 'react-router';
import { Box, Button, HStack, Text, VStack } from '@chakra-ui/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { posApi } from '../api/pos';
import { ApiError } from '../api/client';
import { mensajeDeError } from '../api/mensajes';
import { toaster } from '../components/ui/toaster';
import { ConfirmSheet } from '../components/ConfirmSheet';
import { Interruptor } from '../components/Interruptor';
import { LabelWithInfo } from '../components/LabelWithInfo';
import { can } from '../app/permissions';
import { useSessionStore } from '../stores/session';

// Lo que deja de existir al encenderlo. Se dice ANTES de encender: después ya no hay corte del día.
const LO_QUE_CAMBIA = [
  'Se cobra sin abrir ni cerrar caja.',
  'No habrá cortes ni diferencias de caja; las ventas y los gastos quedan en Ventas, por día.',
  'No sale el resumen diario por correo.',
  'Las propinas se reparten con Reportes › Propinas por persona.',
  'Un cobro mal hecho solo se puede devolver el mismo día.',
];

// CobrarSinAbrirCaja es el ajuste «Cobrar sin abrir caja» (spec 110, maqueta A): un renglón con su
// interruptor. Vive en Ajustes del negocio › Caja y en Caja › Administrar, así el aviso de Caja nunca
// lleva a una pantalla que el rol no puede abrir. Cambiarlo es configurar la caja.
export function CobrarSinAbrirCaja() {
  const user = useSessionStore((s) => s.user);
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ['business-settings'], queryFn: posApi.businessSettings });
  const [confirmando, setConfirmando] = useState(false);
  // El rechazo por caja abierta se queda en la tarjeta hasta el siguiente intento: dice qué cerrar.
  const [cajaAbierta, setCajaAbierta] = useState<string | null>(null);
  const cambiar = useMutation({
    mutationFn: (enabled: boolean) => posApi.setChargeWithoutRegister(enabled),
    onMutate: () => setCajaAbierta(null),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['business-settings'] });
      qc.invalidateQueries({ queryKey: ['cash'] });
    },
    onError: (e) => {
      if (e instanceof ApiError && e.code === 'CASH_SESSION_OPEN') setCajaAbierta(e.message);
      else toaster.create({ title: 'No se pudo cambiar', description: mensajeDeError(e), type: 'error' });
    },
  });
  if (!can('cash.configure', user)) return null;
  const encendido = data?.chargeWithoutRegister ?? false;

  return (
    <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
      <HStack justify="space-between" align="center" gap={4}>
        <LabelWithInfo label="Qué hace cobrar sin abrir caja" info="Para negocios que no cuentan su cajón: se cobra sin abrir caja y no hay cortes.">
          <Text fontWeight="700">Cobrar sin abrir caja</Text>
        </LabelWithInfo>
        <Interruptor checked={encendido} aria-label="Cobrar sin abrir caja" disabled={cambiar.isPending || !data}
          onCheckedChange={(e) => (e.checked ? setConfirmando(true) : cambiar.mutate(false))} />
      </HStack>
      {cajaAbierta && (
        <VStack align="start" gap={2} mt={3} p={3} borderRadius="lg" bg="orange.subtle" role="status">
          <Text fontSize="sm">{cajaAbierta}</Text>
          {can('cash.operate', user) && (
            <Button size="sm" minH="44px" variant="outline" onClick={() => navigate('/caja')}>Ir a la caja</Button>
          )}
        </VStack>
      )}
      <ConfirmSheet isOpen={confirmando} title="¿Cobrar sin abrir caja?" confirmLabel="Cobrar sin abrir caja"
        onCancel={() => setConfirmando(false)}
        onConfirm={() => { setConfirmando(false); cambiar.mutate(true); }}>
        <VStack as="ul" align="stretch" gap={1} ps={5} listStyleType="disc">
          {LO_QUE_CAMBIA.map((l) => <Text as="li" key={l}>{l}</Text>)}
        </VStack>
      </ConfirmSheet>
    </Box>
  );
}
