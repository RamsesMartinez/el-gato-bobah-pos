import { useState } from 'react';
import { Box, Button, Text } from '@chakra-ui/react';

import type { EstadoDeTienda } from '../../api/tiendasDePlataforma';
import { can } from '../../app/permissions';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useSessionStore } from '../../stores/session';
import { HojaDeTienda } from './HojaDeTienda';
import { estaPausada } from './textos';
import { useEstadoDeTiendas } from './useEstadoDeTiendas';

/**
 * BotonDeTienda vive en el renglón del título de Pedidos (spec 115, maqueta C): dice si Uber Eats
 * recibe pedidos y abre la hoja para pausar o reabrir. Lo ve quien puede pausar o configurar; la
 * franja de pausa, en cambio, la ve cualquiera.
 */
export function BotonDeTienda() {
  const user = useSessionStore((s) => s.user);
  const tiendas = useEstadoDeTiendas();
  const hora = useHoraDelNegocio();
  const [abierta, setAbierta] = useState(false);
  if (!(can('platforms.store_pause', user) || can('platforms.configure', user)) || tiendas.length === 0) return null;

  const { texto, tono } = resumen(tiendas, hora.soloHora);
  return (
    <>
      <Button ml="auto" minH="44px" variant="outline" colorPalette="gray" onClick={() => setAbierta(true)}>
        <Box w="10px" h="10px" borderRadius="full" bg={tono} flexShrink={0} aria-hidden />
        <Text>Uber Eats · {texto}</Text>
      </Button>
      <HojaDeTienda abierta={abierta} onClose={() => setAbierta(false)} tiendas={tiendas} />
    </>
  );
}

function resumen(tiendas: EstadoDeTienda[], soloHora: (v: string) => string): { texto: string; tono: string } {
  if (tiendas.length === 1) {
    const t = tiendas[0];
    if (t.problem) return { texto: 'Sin respuesta', tono: 'gray.solid' };
    if (t.state === 'open') return { texto: 'Abierta', tono: 'green.solid' };
    if (estaPausada(t)) return { texto: t.pausedUntil ? `Pausada hasta ${soloHora(t.pausedUntil)}` : 'Pausada', tono: 'orange.solid' };
    return { texto: t.reason === 'out_of_hours' ? 'Fuera de horario' : 'Cerrada', tono: 'orange.solid' };
  }
  const pausadas = tiendas.filter(estaPausada).length;
  if (pausadas > 0) return { texto: pausadas === 1 ? '1 pausada' : `${pausadas} pausadas`, tono: 'orange.solid' };
  if (tiendas.every((t) => t.state === 'open')) return { texto: 'Abiertas', tono: 'green.solid' };
  return { texto: 'Revisar', tono: 'gray.solid' };
}
