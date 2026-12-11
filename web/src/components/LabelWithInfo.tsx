import { useState, type ReactNode } from 'react';
import { Box, HStack, Text } from '@chakra-ui/react';
import { InfoButton } from './InfoButton';

// LabelWithInfo es el nombre de un control con su (i) al lado: la explicación que antes iba como
// subtítulo se ve solo al tocarlo (constitución 1.33.0, «cada control lleva su nombre y nada más»).
export function LabelWithInfo({ label, info, children }: { label: string; info: ReactNode; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <Box>
      <HStack gap={1}>
        {children}
        <InfoButton label={label} open={open} onToggle={() => setOpen((v) => !v)} />
      </HStack>
      {open && <Text fontSize="sm" color="fg.muted">{info}</Text>}
    </Box>
  );
}
