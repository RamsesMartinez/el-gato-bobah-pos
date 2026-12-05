import { DatePickerButton } from './DatePickerButton';
import { Box, Button, HStack, Text, Wrap } from '@chakra-ui/react';

import { diaValido, mensajeDeRango, validarRango } from '../domain/rangoDeFechas';
import { SelectorDeMes } from './SelectorDeMes';

export interface PresetOpcion {
  id: string;
  label: string;
}

interface Props {
  presets: PresetOpcion[];
  preset: string;
  onPreset: (id: string) => void;
  desde: string;
  hasta: string;
  onRango: (desde: string, hasta: string) => void;
  // hoy: el día del NEGOCIO, no el del navegador. Topa los dos campos Y decide el rechazo: el
  // calendario no impide teclear la fecha, así que el `max` solo por sí mismo no es una barrera.
  hoy: string;
  // conTodos agrega «Todos» al final: el periodo sin fechas, para las listas que lo permiten (Caja ›
  // Histórico, Gastos).
  conTodos?: boolean;
}

// El selector de periodo de todas las pantallas que miran un periodo (Ventas, Reportes, Bitácora,
// Asistencia, Merma, Salud del inventario, Caja › Histórico y Gastos).
//
// Es UN componente para todas a propósito. Ventas y Reportes tenían cada una su propio encabezado de
// periodo —una con chips, la otra con la frase fija "últimos 30 días" que seguía diciéndolo pasara
// lo que pasara— y las reglas de qué rango se puede pedir viven en `domain/rangoDeFechas`, no aquí:
// esto solo las pinta.
//
// Las fechas se eligen con `DatePickerButton`, no con `input type="date"`: el calendario de ese
// campo lo pinta el sistema, con celdas de ~30 px en una tableta de 7", que es lo que la
// constitución prohíbe para cualquier control cuyo desplegable pinte el sistema (decisión del dueño,
// 2026-10-11). Los días posteriores a `hoy` no se pueden tocar.
//
// El ‹ mes › va después de los atajos de la pantalla y antes de «Rango» (spec 103, maqueta «Selector
// de mes», opción B): con preset 'mes', `desde` dice qué mes es; con cualquier otro, el chip ofrece el
// mes en curso.
export function RangoDeFechas({ presets, preset, onPreset, desde, hasta, onRango, hoy, conTodos }: Props) {
  const esRango = preset === 'rango';
  const motivo = esRango ? validarRango(desde, hasta, hoy) : null;
  const esMes = preset === 'mes' && diaValido(desde);
  const delChip = esMes ? desde : hoy;

  return (
    <Box>
      <Wrap gap={2}>
        {[...presets, { id: 'mes', label: '' }, { id: 'rango', label: 'Rango' }, ...(conTodos ? [{ id: 'todos', label: 'Todos' }] : [])].map((p) => p.id === 'mes' ? (
          <SelectorDeMes key="mes" anio={Number(delChip.slice(0, 4))} mes={Number(delChip.slice(5, 7))} activo={preset === 'mes'}
            hoy={hoy} onMes={(d, h) => { onRango(d, h); onPreset('mes'); }} />
        ) : (
          <Button
            key={p.id}
            size="sm"
            // 44 px es el mínimo con el que un dedo acierta a la primera; por debajo el operador
            // toca dos veces y la segunda cae en otra cosa.
            minH="44px"
            px={4}
            variant={preset === p.id ? 'solid' : 'outline'}
            colorPalette={preset === p.id ? undefined : 'gray'}
            aria-pressed={preset === p.id}
            onClick={() => onPreset(p.id)}
          >
            {p.label}
          </Button>
        ))}
      </Wrap>

      {esRango && (
        <HStack gap={2} mt={2} flexWrap="wrap" align="center">
          <DatePickerButton label="Desde" value={desde} max={hoy} onChange={(v) => onRango(v, hasta)} />
          <Text fontSize="sm" color="fg.muted">al</Text>
          <DatePickerButton label="Hasta" value={hasta} max={hoy} onChange={(v) => onRango(desde, v)} />
          {/* El aviso va JUNTO a los campos y no donde iría la tabla: mientras el rango está a
              medias la pantalla sigue mostrando el periodo anterior, y hay que poder ver de un
              vistazo que lo que se está capturando todavía no se aplicó. */}
          {motivo && (
            <Text fontSize="sm" color="fg.error" role="status">{mensajeDeRango(motivo)}</Text>
          )}
        </HStack>
      )}
    </Box>
  );
}
