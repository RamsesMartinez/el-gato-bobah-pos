import { useState } from 'react';
import { Button } from '@chakra-ui/react';
import { useQuery } from '@tanstack/react-query';
import { backofficeApi } from '../../api/backoffice';
import { ApiError } from '../../api/client';
import { can } from '../../app/permissions';
import { textoDelPeriodo } from '../../domain/rangoDeFechas';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useSessionStore } from '../../stores/session';
import { ReenviarPorCorreo } from '../../shared/ReenviarPorCorreo';

// «Reenviar resumen del 3 dic» junto al título del corte (spec 103, maqueta «Reenviar por correo»,
// opción A). El resumen es del DÍA: con dos cajas, el mismo correo sale desde cualquiera de sus
// cortes, y por eso el botón dice el día y no «este corte».
export function ReenviarDelCorte({ id }: { id: number }) {
  const user = useSessionStore((s) => s.user);
  const horaNegocio = useHoraDelNegocio();
  const [abierto, setAbierto] = useState(false);
  // Las mismas opciones que CorteDetail, que comparte la consulta: un 404 no se reintenta.
  const { data } = useQuery({
    queryKey: ['cash', 'session', id], queryFn: () => backofficeApi.cashSession(id),
    retry: (n, e) => !(e instanceof ApiError && e.status === 404) && n < 3,
  });
  // La lista de siempre la ve quien configura el negocio; a los demás se les dice sin nombres.
  const verLista = can('business.configure', user);
  const correos = useQuery({ queryKey: ['daily-summary-emails'], queryFn: backofficeApi.summaryEmails, enabled: abierto && verLista });
  const dia = data?.businessDate;
  if (!can('reports.resend', user) || !data?.closedAt || !dia) return null;
  const texto = textoDelPeriodo(dia, dia).replace(/ \d{4}$/, '');
  return (
    <>
      <Button size="sm" minH="44px" px={4} variant="outline" onClick={() => setAbierto(true)}>Reenviar resumen del {texto}</Button>
      {abierto && (
        <ReenviarPorCorreo titulo={`Reenviar resumen del ${texto}`} hoy={horaNegocio.diaDelNegocio(new Date())} cierreDelDia={dia}
          deSiempre={verLista && correos.data ? correos.data.emails : null} onCerrar={() => setAbierto(false)} />
      )}
    </>
  );
}
