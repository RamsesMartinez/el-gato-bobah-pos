import { useState } from 'react';
import { Button } from '@chakra-ui/react';

import { tiendasApi } from '../../api/tiendasDePlataforma';
import { can } from '../../app/permissions';
import { FranjaDeAviso } from '../../components/FranjaDeAviso';
import { toaster } from '../../components/ui/toaster';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useSessionStore } from '../../stores/session';
import { HojaDeTienda } from './HojaDeTienda';
import { errorDeAccion, estaPausada } from './textos';
import { useCambioDeTienda, useEstadoDeTiendas } from './useEstadoDeTiendas';

/**
 * FranjaDeTiendaPausada avisa arriba de Pedidos mientras una tienda de Uber está en pausa (spec
 * 115): el olvido que cuesta pedidos es una pausa que nadie quitó. Fuera de horario no pinta nada:
 * es lo normal de noche. La ve cualquiera; «Reabrir» solo quien puede pausar.
 */
export function FranjaDeTiendaPausada() {
  const user = useSessionStore((s) => s.user);
  const hora = useHoraDelNegocio();
  const tiendas = useEstadoDeTiendas();
  const [hoja, setHoja] = useState(false);
  const pausadas = tiendas.filter(estaPausada);
  const reabrir = useCambioDeTienda((id: number) => tiendasApi.reabrir(id));
  if (pausadas.length === 0) return null;

  const puede = can('platforms.store_pause', user);
  const una = pausadas.length === 1 ? pausadas[0] : null;
  const alReabrir = () => {
    if (!una) { setHoja(true); return; }
    reabrir.mutate(una.connectionId, {
      onError: (e) => toaster.create({ title: 'No se reabrió la tienda', description: errorDeAccion(e), type: 'error' }),
    });
  };
  return (
    <>
      <FranjaDeAviso acciones={puede ? (
        <Button size="xs" variant="outline" minH="44px" px={3} loading={reabrir.isPending} onClick={alReabrir}>Reabrir</Button>
      ) : undefined}>
        {una ? <b>Uber Eats está pausada.</b> : <b>{pausadas.length} tiendas de Uber Eats están pausadas.</b>}
        {una?.pausedUntil ? ` No entran pedidos hasta las ${hora.soloHora(una.pausedUntil)}.` : ' No entran pedidos.'}
        {!puede && ' Pide que la reabran.'}
      </FranjaDeAviso>
      <HojaDeTienda abierta={hoja} onClose={() => setHoja(false)} tiendas={pausadas} />
    </>
  );
}
