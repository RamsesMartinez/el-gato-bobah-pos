import type { ReactNode } from 'react';
import { Box, Button, HStack } from '@chakra-ui/react';

export interface SegmentedOption<T extends string> {
  value: T;
  label: string;
  icon?: ReactNode;
  // count va en un globito junto al nombre (spec 107: tiendas de una plataforma). Solo se pinta con
  // más de uno: con uno solo no distingue nada y le quita ancho a la fila.
  count?: number;
  // countLabel dice qué cuenta el globito («2 tiendas»): el número solo no se entiende con lector de
  // pantalla ni al pasar el dedo.
  countLabel?: string;
}

// Segmented es la fila de botones pegados para elegir una opción entre pocas (2 a 4): almacén,
// estado de un renglón, a dónde se guarda. Lo activo va sólido con el color de la paleta del negocio
// (heredado de Apariencia, no fijo en `brand`), y lo demás sin fondo: con el rojo de marca en un
// `subtle` lo elegido se leía como un aviso de error junto a «Revisar» (revisión de la 094). Con
// nombres largos la fila se desplaza a lo ancho en vez de salirse de la pantalla.
export function Segmented<T extends string>({ label, value, options, onChange, disabled }: {
  label: string;
  value: T;
  options: SegmentedOption<T>[];
  onChange: (v: T) => void;
  // Se ve pero no se cambia (quien no tiene el permiso).
  disabled?: boolean;
}) {
  return (
    <HStack gap={0} borderWidth="1px" borderRadius="md" role="group" aria-label={label}
      overflowX="auto" maxW="100%" flexShrink={0} alignSelf="start">
      {options.map((o) => {
        const on = o.value === value;
        return (
          <Button key={o.value} minH="44px" flexShrink={0} variant={on ? 'solid' : 'ghost'}
            colorPalette={on ? undefined : 'gray'} aria-pressed={on} disabled={disabled} onClick={() => onChange(o.value)}>
            {o.icon}{o.label}
            {(o.count ?? 0) > 1 && (
              <Box as="span" data-testid={`segmented-count-${o.value}`} aria-label={o.countLabel} title={o.countLabel} minW="22px" h="22px" px={1.5} borderRadius="full"
                display="inline-flex" alignItems="center" justifyContent="center" fontSize="xs" fontWeight="700"
                bg={on ? 'bg' : 'bg.emphasized'} color="fg">
                {o.count}
              </Box>
            )}
          </Button>
        );
      })}
    </HStack>
  );
}
