import { useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack } from '@chakra-ui/react';
import { LuLink2, LuLock, LuSearch } from 'react-icons/lu';
import { useNavigate } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { preciosDeLaTienda, type ConexionDePlataforma } from '../../api/plataformas';
import { posApi } from '../../api/pos';
import { can } from '../../app/permissions';
import { NumericKeypad } from '../../components/NumericKeypad';
import { useKeypadField } from '../../components/useKeypadField';
import { parseMonto } from '../../domain/cobro';
import { precioDeLista } from '../../domain/precioPlataforma';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useMenu } from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';
import type { MenuPlatform, MenuProduct } from '../../types/pos';
import { moneyExact, normalize } from '../../utils/format';
import { MenuDePlataformaPage } from './MenuDePlataformaPage';
import { PlatformSection } from './PestanasDePlataforma';

// «Menú y precios». Con una tienda conectada: la comparación de su menú y los precios que copió de
// la plataforma (solo lectura: los pone la plataforma). Sin tiendas (Rappi u otra que se lleva a
// mano): la lista de precios de esa plataforma, que se captura aquí.
export function MenuYPreciosPage() {
  return (
    <PlatformSection title="Menú y precios">
      {({ platform, brand, store, loading }) =>
        loading ? <Text color="fg.muted">Cargando…</Text>
          : store ? <ConnectedStore key={store.id} store={store} label={brand.label} />
            : <ManualPrices key={platform.id} platform={platform} label={brand.label} />}
    </PlatformSection>
  );
}

function ConnectedStore({ store, label }: { store: ConexionDePlataforma; label: string }) {
  const navegar = useNavigate();
  return (
    <VStack align="stretch" gap={4}>
      <HStack justify="flex-end" mb={-2}>
        <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/${store.id}/emparejar`)}>
          <LuLink2 /> Emparejar
        </Button>
      </HStack>
      <MenuDePlataformaPage conexion={store} />
      <StorePrices store={store} label={label} />
    </VStack>
  );
}

function SearchBox({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <HStack borderWidth="1px" borderRadius="md" px={3} gap={2} maxW="360px">
      <LuSearch />
      <Input aria-label="Buscar producto" placeholder="Buscar producto" variant="flushed" border="none" minH="44px"
        value={value} onChange={(e) => onChange(e.target.value)} autoComplete="off" />
    </HStack>
  );
}

const matches = (name: string, q: string) => normalize(name).includes(normalize(q.trim()));

// Los precios que la tienda copió de su plataforma. Sin edición: con la API conectada el precio lo
// pone la plataforma (constitución, restricciones del producto), y la pantalla lo dice con su fecha.
function StorePrices({ store, label }: { store: ConexionDePlataforma; label: string }) {
  const hora = useHoraDelNegocio();
  const [q, setQ] = useState('');
  const { data, isPending, isError } = useQuery({
    queryKey: ['platform-store-prices', store.id],
    queryFn: () => preciosDeLaTienda(store.id),
  });
  const products = (data?.products ?? []).filter((p) => matches(p.name, q));
  const options = (data?.options ?? []).filter((o) => matches(o.name, q));

  return (
    <VStack align="stretch" gap={2}>
      <HStack justify="space-between" wrap="wrap" gap={2}>
        <Text fontWeight="bold">Precios de {store.label}</Text>
        <SearchBox value={q} onChange={setQ} />
      </HStack>
      {isPending && <Text color="fg.muted">Cargando…</Text>}
      {isError && <Text color="fg.muted">No se pudieron traer los precios. Intenta de nuevo en un momento.</Text>}
      {data && (data.products ?? []).length === 0 && (data.options ?? []).length === 0 && (
        <Text color="fg.muted">Todavía no hay precios copiados de {label}. Se copian al leer el menú de la tienda.</Text>
      )}
      {(products.length > 0 || options.length > 0) && (
        <Box maxH="45dvh" overflowY="auto" borderWidth="1px" borderRadius="lg">
          {products.map((p) => (
            <PriceRow key={`p${p.productId}`} testId={`precio-de-tienda-p${p.productId}`} name={p.name}
              base={p.basePrice} price={p.price} note={`Lo pone ${label} · ${hora.fechaYHora(p.syncedAt)}`} />
          ))}
          {options.length > 0 && (
            <Text px={3} pt={3} pb={1} fontSize="sm" fontWeight="700" color="fg.muted">Extras</Text>
          )}
          {options.map((o) => (
            <PriceRow key={`o${o.optionId}`} testId={`precio-de-tienda-o${o.optionId}`} name={o.name}
              base={o.basePrice} price={o.priceDelta} note={`Lo pone ${label} · ${hora.fechaYHora(o.syncedAt)}`} />
          ))}
        </Box>
      )}
    </VStack>
  );
}

function PriceRow({ testId, name, base, price, note }: { testId: string; name: string; base: string; price: string; note: string }) {
  return (
    <HStack data-testid={testId} minH="52px" px={3} py={2} borderBottomWidth="1px" justify="space-between" gap={3}>
      <VStack align="start" gap={0} minW={0}>
        <Text fontWeight="600" truncate maxW="100%">{name}</Text>
        <HStack gap={1} color="fg.muted" fontSize="xs"><LuLock size={12} /><Text>{note}</Text></HStack>
      </VStack>
      <HStack gap={4} flexShrink={0}>
        <Text color="fg.muted" fontSize="sm">Mostrador {moneyExact(base)}</Text>
        <Text fontWeight="800" minW="80px" textAlign="end">{moneyExact(price)}</Text>
      </HStack>
    </HStack>
  );
}

// La lista de precios de una plataforma sin API: el precio de mostrador y el de esa plataforma (la
// excepción capturada o el calculado con su margen, con la MISMA función que usa el POS para cobrar).
// Tocar el precio abre el teclado en pantalla; se guarda por renglón.
function ManualPrices({ platform, label }: { platform: MenuPlatform; label: string }) {
  const { data: menu } = useMenu();
  const qc = useQueryClient();
  const canCapture = can('platform_prices.capture', useSessionStore((s) => s.user));
  const [q, setQ] = useState('');
  const [value, setValue] = useState('');
  const [error, setError] = useState<string | null>(null);
  const keypad = useKeypadField<string>();
  const editing = keypad.field === null ? null : Number(keypad.field);

  const products = (menu?.products ?? []).filter((p) => matches(p.name, q));
  const synced = menu?.platformSynced?.[platform.id] ?? {};

  const typed = parseMonto(value);
  const valid = typed.estado === 'valido' && typed.valor > 0;

  const save = useMutation({
    mutationFn: (productId: number) => posApi.setPlatformPrice(productId, platform.id, typed.estado === 'valido' ? typed.valor : 0),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['menu'] });
      keypad.setField(null);
      setValue('');
    },
    onError: (e: unknown) => setError(
      e instanceof ApiError && e.code === 'PLATFORM_PRICE_MANAGED'
        ? `Este precio lo pone ${label} y no se cambia aquí.`
        : 'No se pudo guardar. Intenta de nuevo en un momento.',
    ),
  });

  const open = (p: MenuProduct, current: number) => {
    setError(null);
    setValue(String(current));
    keypad.setField(String(p.id));
  };

  return (
    <VStack align="stretch" gap={2}>
      <HStack justify="space-between" wrap="wrap" gap={2}>
        <Text fontWeight="bold">Precios en {label}</Text>
        <SearchBox value={q} onChange={setQ} />
      </HStack>
      {/* Acotada en dvh: `overflowY` sin alto no hace scroll, la caja crece y saca de la tableta lo
          que viene debajo. Con ~200 productos la lista larga es el caso normal. */}
      <Box data-testid="lista-de-precios-a-mano" maxH="60dvh" overflowY="auto" borderWidth="1px" borderRadius="lg">
        {products.length === 0 && <Text p={3} color="fg.muted">Ningún producto coincide.</Text>}
        {products.map((p) => {
          const base = Number(p.price);
          const current = precioDeLista(menu, platform.id, p.id, base);
          const locked = synced[p.id] !== undefined;
          const isEditing = editing === p.id;
          return (
            <Box key={p.id} borderBottomWidth="1px">
              <HStack data-testid={`precio-a-mano-${p.id}`} minH="52px" px={3} py={1} justify="space-between" gap={3}>
                <Text fontWeight="600" truncate minW={0}>{p.name}</Text>
                <HStack gap={4} flexShrink={0}>
                  <Text color="fg.muted" fontSize="sm">Mostrador {moneyExact(base)}</Text>
                  {canCapture && !locked ? (
                    <Button minH="44px" minW="96px" variant={isEditing ? 'solid' : 'outline'}
                      aria-label={`Cambiar el precio de ${p.name} en ${label}`}
                      onClick={() => (isEditing ? keypad.setField(null) : open(p, current))}>
                      {moneyExact(current)}
                    </Button>
                  ) : (
                    <HStack gap={1} minW="96px" justify="flex-end">
                      {locked && <LuLock size={12} />}
                      <Text fontWeight="800">{moneyExact(current)}</Text>
                    </HStack>
                  )}
                </HStack>
              </HStack>
              {isEditing && (
                <Box ref={keypad.ref(String(p.id))} px={3} pb={3}>
                  <HStack justify="space-between" mb={2}>
                    <Text color="fg.muted" fontSize="sm">Precio en {label}</Text>
                    <Text data-testid="precio-tecleado" fontSize="2xl" fontWeight="800">${value || '0'}</Text>
                  </HStack>
                  <Box maxW="360px" ml="auto">
                    <NumericKeypad allowDecimal onKey={(k) => { setError(null); setValue(keypad.apply(value, k, true)); }} />
                    {error && <Text color="fg.error" mt={2}>{error}</Text>}
                    <HStack gap={2} mt={2}>
                      <Button flex="1" minH="52px" variant="outline" onClick={() => keypad.setField(null)}>Cancelar</Button>
                      <Button flex="2" minH="52px" disabled={!valid} loading={save.isPending} onClick={() => save.mutate(p.id)}>
                        Guardar
                      </Button>
                    </HStack>
                  </Box>
                </Box>
              )}
            </Box>
          );
        })}
      </Box>
    </VStack>
  );
}
