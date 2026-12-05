import { useState } from 'react';
import { Box, Button, HStack, Input, Spinner, Text, VStack } from '@chakra-ui/react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { backofficeApi, type BranchCode } from '../../../api/backoffice';
import { mensajeDeError } from '../../../api/mensajes';
import { toaster } from '../../../components/ui/toaster';
import {
  DialogRoot, DialogBackdrop, DialogContent, DialogHeader, DialogTitle, DialogBody, DialogFooter,
} from '../../../components/ui/dialog';

// Misma forma que domain.ValidBranchCode: el servidor es la barrera; esto solo apaga «Guardar».
const FORMA = /^[A-Z0-9]{3,6}$/;

// Cómo empezarán las referencias con ese código: completado a 6 con ceros, la fecha de hoy y un
// final de ejemplo. Los 6 al azar los pone el servidor en cada pedido.
function ejemplo(code: string): string {
  const hoy = new Date();
  const aammdd = `${String(hoy.getFullYear()).slice(2)}${String(hoy.getMonth() + 1).padStart(2, '0')}${String(hoy.getDate()).padStart(2, '0')}`;
  return `${code.padEnd(6, '0')}${aammdd}K7M3PX`;
}

// BranchCodesSection (spec 104, maqueta «Sucursales» B): renglón por sucursal con su código y
// «Cambiar», que abre un diálogo con el campo y la referencia de ejemplo en vivo. Se cambia rara vez.
export function BranchCodesSection() {
  const qc = useQueryClient();
  const sucursales = useQuery({ queryKey: ['branch-codes'], queryFn: backofficeApi.branchCodes });
  const [editando, setEditando] = useState<BranchCode | null>(null);
  const [codigo, setCodigo] = useState('');
  const limpio = codigo.trim().toUpperCase();

  const [guardando, setGuardando] = useState(false);
  const [error, setError] = useState('');
  const guardar = async () => {
    if (!editando) return;
    setGuardando(true);
    try {
      await backofficeApi.setBranchCode(editando.id, limpio);
      await qc.invalidateQueries({ queryKey: ['branch-codes'] });
      toaster.create({ title: `Código de ${editando.name} cambiado a ${limpio}`, type: 'success' });
      setEditando(null);
    } catch (e) {
      setError(mensajeDeError(e));
    } finally {
      setGuardando(false);
    }
  };

  const abrir = (b: BranchCode) => { setEditando(b); setCodigo(b.code); setError(''); };

  return (
    <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
      <Text fontWeight="700">Código de sucursal</Text>
      <Text fontSize="sm" color="fg.muted" mb={4}>Con él empieza la referencia de cada pedido nuevo.</Text>
      {sucursales.isError ? (
        <HStack role="alert" justify="space-between">
          <Text fontSize="sm">No se pudieron leer las sucursales.</Text>
          <Button variant="outline" minH="44px" onClick={() => sucursales.refetch()}>Reintentar</Button>
        </HStack>
      ) : !sucursales.data ? <Spinner aria-label="Cargando" /> : (
        <VStack align="stretch" gap={2}>
          {sucursales.data.items.map((b) => (
            <HStack key={b.id} gap={3} minH="44px">
              <Text flex="1" fontWeight="600" truncate>{b.name}</Text>
              <Text fontFamily="mono" fontWeight="700" w="6rem">{b.code}</Text>
              <Button size="lg" variant="outline" onClick={() => abrir(b)}>Cambiar</Button>
            </HStack>
          ))}
        </VStack>
      )}
      <DialogRoot open={editando !== null} onOpenChange={(e) => { if (!e.open) setEditando(null); }}>
        <DialogBackdrop />
        <DialogContent>
          <DialogHeader><DialogTitle>Código de {editando?.name}</DialogTitle></DialogHeader>
          <DialogBody>
            <Input size="lg" maxLength={6} autoFocus fontFamily="mono" textTransform="uppercase" aria-label="Código"
              autoComplete="off" autoCapitalize="characters" spellCheck={false}
              value={codigo} onChange={(e) => { setCodigo(e.target.value); setError(''); }} />
            <Text fontSize="sm" color="fg.muted" mt={2}>De 3 a 6 letras o números. Así empezarán las referencias:</Text>
            <Text fontFamily="mono" fontWeight="700" fontSize="lg">{ejemplo(limpio)}</Text>
            <Text fontSize="sm" color="fg.muted" mt={2}>Los pedidos anteriores conservan la suya.</Text>
            {error && <Text role="alert" fontSize="sm" color="fg.error" mt={2}>{error}</Text>}
          </DialogBody>
          <DialogFooter>
            <Button size="lg" variant="outline" onClick={() => setEditando(null)}>Cancelar</Button>
            <Button size="lg" disabled={!FORMA.test(limpio) || limpio === editando?.code} loading={guardando}
              onClick={() => { void guardar(); }}>Guardar</Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    </Box>
  );
}
