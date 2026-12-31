import { useRef, useState, type ReactNode } from 'react';
import { Box, Button, HStack, Text } from '@chakra-ui/react';
import { NumericKeypad } from '../../components/NumericKeypad';
import {
  DrawerRoot, DrawerBackdrop, DrawerContent, DrawerBody, DrawerHeader, DrawerFooter,
} from '../../components/ui/drawer';
import { pressKey } from '../../components/pressKey';
import { parseMonto } from '../../domain/cobro';

// Dos decimales y no más: lo que se ve es lo que se guarda. Un tercero lo redondearía el servidor.
const twoDecimals = (v: string) => !/\.\d{3,}$/.test(v);

// PriceSheet es la hoja con teclado para poner un precio de plataforma: el capturado a mano y el que se
// va a subir a la tienda (spec 123). Guarda quien la usa.
export function PriceSheet({ title, subtitle, caption, initial, allowZero, confirmLabel = 'Guardar', saving, error, onTouch, onSave, onClose, children }: {
  title: string;
  subtitle?: string;
  caption: string;
  initial: string;
  /** Un extra puede costar $0; un platillo en $0 es un error de captura. */
  allowZero?: boolean;
  confirmLabel?: string;
  saving?: boolean;
  error?: string | null;
  /** Al teclear: el error anterior ya no aplica. */
  onTouch?: () => void;
  onSave: (price: number) => void;
  onClose: () => void;
  children?: ReactNode;
}) {
  const [value, setValue] = useState(initial);
  const typed = parseMonto(value);
  const valid = typed.estado === 'valido' && (typed.valor > 0 || !!allowZero);

  // La primera tecla reemplaza el precio que la hoja trae precargado (como `useKeypadField`): teclear
  // 8 sobre «74.40» no debe dar «74.408».
  const fresh = useRef(true);
  const press = (k: string) => {
    onTouch?.();
    const first = fresh.current;
    fresh.current = false;
    const next = first ? (k === 'back' ? '' : pressKey('', k, true)) : pressKey(value, k, true);
    if (twoDecimals(next)) setValue(next);
  };

  return (
    <DrawerRoot open placement="bottom" onOpenChange={(e) => { if (!e.open) onClose(); }}>
      <DrawerBackdrop />
      <DrawerContent borderTopRadius="l3" maxH="92dvh" display="flex" flexDirection="column">
        <DrawerHeader pb={1}>
          <Text fontSize="lg" fontWeight="700">{title}</Text>
          {subtitle && <Text fontSize="sm" color="fg.muted">{subtitle}</Text>}
        </DrawerHeader>
        <DrawerBody flex="1" minH={0} overflowY="auto" pb={2}>
          <HStack justify="space-between" mb={2}>
            <Text color="fg.muted" fontSize="sm">{caption}</Text>
            <Text data-testid="precio-tecleado" fontSize="2xl" fontWeight="800">${value || '0'}</Text>
          </HStack>
          <Box maxW="360px" mx="auto">
            <NumericKeypad allowDecimal onKey={press} />
          </Box>
          {error && <Text role="alert" color="fg.error" mt={2}>{error}</Text>}
          {children}
        </DrawerBody>
        <DrawerFooter borderTopWidth="1px" pt={3}>
          <HStack gap={2} w="100%">
            <Button flex="1" minH="52px" variant="outline" onClick={onClose}>Cancelar</Button>
            <Button flex="2" minH="52px" disabled={!valid} loading={saving}
              onClick={() => { if (typed.estado === 'valido') onSave(typed.valor); }}>
              {confirmLabel}
            </Button>
          </HStack>
        </DrawerFooter>
      </DrawerContent>
    </DrawerRoot>
  );
}
