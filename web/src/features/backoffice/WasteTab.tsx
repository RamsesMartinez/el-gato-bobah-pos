import { useEffect, useState } from 'react';
import { Box, Button, Flex, HStack, Text, VStack } from '@chakra-ui/react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import { RangoDeFechas } from '../../components/RangoDeFechas';
import { validarRango } from '../../domain/rangoDeFechas';
import { usePeriodo } from '../../hooks/usePeriodo';
import { medirAccion } from '../../api/uso';
import { WASTE_STATUS_WORDS as STATUS_WORDS, wasteApi } from '../../api/waste';
import { moneyExact } from '../../utils/format';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { formatBaseQty } from '../../shared/units';
import { useWarehousePick } from './warehouses/WarehousePicker';

// Lo que se echó a perder, por motivo (spec 039, maqueta B): fichas con el total de cada motivo en
// una sola fila que se desplaza a lo ancho, y debajo los registros del periodo. Tocar una ficha
// filtra. La comida del personal sale aparte: no es una pérdida del negocio. Pesos al costo de
// cuando se registró.

const money = (v: string) => moneyExact(v);
const PRESETS = [{ id: '7d', label: '7 días' }];

function daysBefore(iso: string, n: number): string {
  const d = new Date(`${iso}T12:00:00Z`);
  d.setUTCDate(d.getUTCDate() - n);
  return d.toISOString().slice(0, 10);
}

export function WasteTab() {
  const hora = useHoraDelNegocio();
  const navigate = useNavigate();
  const user = useSessionStore((s) => s.user);
  const canRecord = can('inventory.write_off', user);
  // Con dos o más almacenes cada registro dice de cuál salió; con uno sería ruido.
  const { multi } = useWarehousePick();
  // «Hoy» del negocio: con el reloj de la tableta, la noche del último día del mes abría en el mes siguiente.
  const today = hora.diaDelNegocio(new Date());
  const periodo = usePeriodo(today);
  const range = periodo.preset === '7d' ? { from: daysBefore(today, 6), to: today } : { from: periodo.desde, to: periodo.hasta };
  const ready = periodo.preset !== 'rango' || validarRango(range.from, range.to, today) === null;
  const [reasonId, setReasonId] = useState<number | null>(null);
  useEffect(() => { medirAccion('inventario', 'ver-merma'); }, []);

  const { data: totals = [] } = useQuery({
    queryKey: ['merma', 'por-motivo', range.from, range.to], queryFn: () => wasteApi.byReason(range.from, range.to),
    // Con el rango a medias se queda lo que se veía (como Ventas): sin esto la lista quedaba vacía y
    // decía «no se registró nada» de un periodo que nunca se consultó.
    enabled: ready, placeholderData: keepPreviousData,
  });
  const { data: rows = [] } = useQuery({
    queryKey: ['merma', 'registros', range.from, range.to, reasonId], queryFn: () => wasteApi.list(range.from, range.to, reasonId),
    enabled: ready, placeholderData: keepPreviousData,
  });

  return (
    <VStack align="stretch" gap={2} flex="1" minH={0} py={2}>
      <HStack gap={2} minH="44px" align="flex-start">
        <Box flex="1" minW={0}>
          <RangoDeFechas presets={PRESETS} preset={periodo.preset} onPreset={periodo.setPreset}
            desde={periodo.desde} hasta={periodo.hasta} onRango={periodo.setRango} hoy={today} />
        </Box>
        {canRecord && (
          // Se llama igual que la captura, y quien buscaba dónde registrar llegaba aquí.
          <Button minH="44px" ms="auto" colorPalette="brand" onClick={() => navigate('/merma')}>Registrar</Button>
        )}
      </HStack>
      <Flex gap={2} overflowX="auto" flexShrink={0} pb={1}>
        {totals.map((t) => {
          const active = reasonId === t.reasonId;
          return (
            <Button key={`${t.reasonId}-${t.isStaffMeal}`} minH="56px" flexShrink={0} flexDirection="column" alignItems="flex-start"
              aria-pressed={active} variant={active ? 'solid' : 'outline'} onClick={() => setReasonId(active ? null : t.reasonId)}>
              <Text fontSize="xs" fontWeight="500">{t.name}{t.isStaffMeal ? ' · no cuenta como pérdida' : ''}</Text>
              <Text fontVariantNumeric="tabular-nums">{money(t.totalCost)}</Text>
            </Button>
          );
        })}
      </Flex>
      <Box flex="1" minH={0} overflowY="auto">
        {ready && rows.length === 0 && <Text color="fg.muted" py={3}>En este periodo no se registró nada.</Text>}
        {rows.map((r) => (
          <Flex key={r.id} minH="52px" align="center" justify="space-between" gap={3} borderBottomWidth="1px">
            <Box minW={0}>
              <Text fontWeight="600">{r.itemName} · {formatBaseQty(r.quantity, r.unitCode)}</Text>
              <Text fontSize="sm" color="fg.muted">
                {r.reason} · {r.recordedBy} · {hora.fechaYHora(r.recordedAt)}
                {multi && r.warehouseName ? ` · ${r.warehouseName}` : ''}
                {' · '}{STATUS_WORDS[r.status] ?? r.status}
              </Text>
            </Box>
            <Text fontVariantNumeric="tabular-nums" flexShrink={0}>{r.totalCost ? money(r.totalCost) : 'sin costo'}</Text>
          </Flex>
        ))}
      </Box>
    </VStack>
  );
}
