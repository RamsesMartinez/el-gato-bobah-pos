import { useState } from 'react';
import { inicioDeMes } from '../domain/rangoDeFechas';

// usePeriodo guarda el periodo de una pantalla con RangoDeFechas. Todas arrancan en el mes en curso
// del negocio (spec 103).
//
// 'mes' sin fechas guardadas ES el mes en curso, resuelto con el `hoy` de cada render: la zona del
// negocio llega después del primer render, y fijar las fechas al montar podía dejar el mes del
// navegador.
export function usePeriodo(hoy: string, inicial: { preset: string; desde?: string; hasta?: string } = { preset: 'mes' }) {
  const [preset, setPreset] = useState(inicial.preset);
  const [fechas, setFechas] = useState({ desde: inicial.desde ?? '', hasta: inicial.hasta ?? '' });
  const enCurso = preset === 'mes' && fechas.desde === '';
  return {
    preset,
    setPreset,
    desde: enCurso ? inicioDeMes(hoy) : fechas.desde,
    hasta: enCurso ? hoy : fechas.hasta,
    setRango: (desde: string, hasta: string) => setFechas({ desde, hasta }),
  };
}
