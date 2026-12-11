import { useState } from 'react';
import { Button } from '@chakra-ui/react';

import { tiendasApi } from '../../api/tiendasDePlataforma';
import { can } from '../../app/permissions';
import { FranjaDeAviso } from '../../components/FranjaDeAviso';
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
  // El motivo de un «Reabrir» que Uber no aceptó se queda en la franja: un aviso que se va solo
  // dejaba a quien opera sin saber si volver a tocar.
  const [fallo, setFallo] = useState<unknown>(null);
  const reabrir = useCambioDeTienda((id: number) => tiendasApi.reabrir(id), {
    onMutate: () => setFallo(null), onError: (e) => setFallo(e),
  });
  if (pausadas.length === 0) {
    // Sin esto la hoja recordaba que estaba abierta y aparecía sola en la siguiente pausa.
    if (hoja) setHoja(false);
    return null;
  }

  const puede = can('platforms.store_pause', user);
  const una = pausadas.length === 1 ? pausadas[0] : null;
  const alReabrir = () => {
    if (!una) { setHoja(true); return; }
    reabrir.mutate(una.connectionId);
  };
  return (
    <>
      <FranjaDeAviso acciones={puede ? (
        <Button size="xs" variant="outline" minH="44px" px={3} loading={reabrir.isPending} onClick={alReabrir}>Reabrir</Button>
      ) : undefined}>
        {una ? <b>Uber Eats está pausada.</b> : <b>{pausadas.length} tiendas de Uber Eats están pausadas.</b>}
        {fallo != null ? ` ${errorDeAccion(fallo)}`
          : una?.pausedUntil ? ` No entran pedidos hasta las ${conPunto(hora.soloHora(una.pausedUntil))}` : ' No entran pedidos.'}
        {!puede && ' Pide que la reabran.'}
      </FranjaDeAviso>
      <HojaDeTienda abierta={hoja} onClose={() => setHoja(false)} tiendas={pausadas} />
    </>
  );
}

// conPunto cierra la frase sin duplicar el punto de «p.m.».
const conPunto = (s: string) => (s.endsWith('.') ? s : `${s}.`);
