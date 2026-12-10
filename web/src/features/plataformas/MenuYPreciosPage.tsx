import { useEffect, useRef, useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack } from '@chakra-ui/react';
import { LuLink2, LuLock, LuSearch } from 'react-icons/lu';
import { useNavigate, useSearchParams } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { preciosDeLaTienda, type ConexionDePlataforma } from '../../api/plataformas';
import { posApi } from '../../api/pos';
import { can } from '../../app/permissions';
import { NumericKeypad } from '../../components/NumericKeypad';
import { Segmented } from '../../components/Segmented';
import {
  DrawerRoot, DrawerBackdrop, DrawerContent, DrawerBody, DrawerHeader, DrawerFooter,
} from '../../components/ui/drawer';
import { pressKey } from '../../components/pressKey';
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
  const navegar = useNavigate();
  return (
    <PlatformSection title="Menú y precios" fill
      actions={({ store }) => store && (
        <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/${store.id}/emparejar`)}>
          <LuLink2 /> Emparejar
        </Button>
      )}>
      {({ platform, brand, store, loading }) =>
        loading ? <Text color="fg.muted">Cargando…</Text>
          : store ? <ConnectedStore key={store.id} store={store} label={brand.label} />
            : <ManualPrices key={platform.id} platform={platform} label={brand.label} />}
    </PlatformSection>
  );
}

type StoreView = 'differences' | 'prices';

// Dos vistas y no una debajo de otra: a 1024×600 la comparación empujaba los precios de la tienda
// fuera de la pantalla. Cada una acota su lista en dvh.
function ConnectedStore({ store, label }: { store: ConexionDePlataforma; label: string }) {
  // En la URL (`?v=precios`) y no en el estado del componente: cambiar de tienda lo vuelve a montar
  // (`key`), y la vista elegida tiene que sobrevivir a eso y a recargar.
  const [params, setParams] = useSearchParams();
  const view: StoreView = params.get('v') === 'precios' ? 'prices' : 'differences';
  const setView = (v: StoreView) => setParams((prev) => {
    const next = new URLSearchParams(prev);
    if (v === 'prices') next.set('v', 'precios');
    else next.delete('v');
    return next;
  }, { replace: true });
  return (
    <VStack align="stretch" gap={3} flex="1" minH={0} overflowY="auto">
      <Segmented<StoreView> label="Vista" value={view} onChange={setView}
        options={[{ value: 'differences', label: 'Diferencias' }, { value: 'prices', label: 'Precios de la tienda' }]} />
      {view === 'differences'
        ? <MenuDePlataformaPage conexion={store} />
        : <StorePrices store={store} label={label} />}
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
        <Box data-testid="lista-de-precios-de-tienda" maxH="50dvh" overflowY="auto" borderWidth="1px" borderRadius="lg">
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
// Tocar el precio abre una hoja con el teclado en pantalla; se guarda por renglón.
function ManualPrices({ platform, label }: { platform: MenuPlatform; label: string }) {
  const { data: menu } = useMenu();
  const canCapture = can('platform_prices.capture', useSessionStore((s) => s.user));
  const [q, setQ] = useState('');
  const [editing, setEditing] = useState<MenuProduct | null>(null);

  const products = (menu?.products ?? []).filter((p) => matches(p.name, q));
  const synced = menu?.platformSynced?.[platform.id] ?? {};

  return (
    <VStack align="stretch" gap={2} flex="1" minH={0}>
      <HStack justify="space-between" wrap="wrap" gap={2}>
        <Text fontWeight="bold">Precios en {label}</Text>
        <SearchBox value={q} onChange={setQ} />
      </HStack>
      {/* Ocupa el alto que queda de la página (`Page fill`) con scroll propio: `overflowY` sin alto
          no hace scroll —la caja crece—, y un tope fijo en dvh dejaba ~210 px en blanco a 1280×854. */}
      <Box data-testid="lista-de-precios-a-mano" flex="1" minH={0} overflowY="auto" borderWidth="1px" borderRadius="lg">
        {products.length === 0 && <Text p={3} color="fg.muted">Ningún producto coincide.</Text>}
        {products.map((p) => {
          const base = Number(p.price);
          const current = precioDeLista(menu, platform.id, p.id, base);
          const locked = synced[p.id] !== undefined;
          return (
            <HStack key={p.id} data-testid={`precio-a-mano-${p.id}`} minH="52px" px={3} py={1} borderBottomWidth="1px"
              justify="space-between" gap={3}>
              <Text fontWeight="600" truncate minW={0}>{p.name}</Text>
              <HStack gap={4} flexShrink={0}>
                <Text color="fg.muted" fontSize="sm">Mostrador {moneyExact(base)}</Text>
                {canCapture && !locked ? (
                  <Button minH="44px" minW="96px" variant="outline"
                    aria-label={`Cambiar el precio de ${p.name} en ${label}`} onClick={() => setEditing(p)}>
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
          );
        })}
      </Box>
      {editing && (
        <ManualPriceSheet key={editing.id} product={editing} platform={platform} label={label}
          onClose={() => setEditing(null)} />
      )}
    </VStack>
  );
}

// Dos decimales y no más: lo que se ve es lo que se guarda. Un tercero lo redondearía el servidor.
const twoDecimals = (v: string) => !/\.\d{3,}$/.test(v);

function ManualPriceSheet({ product, platform, label, onClose }: {
  product: MenuProduct;
  platform: MenuPlatform;
  label: string;
  onClose: () => void;
}) {
  const { data: menu } = useMenu();
  const qc = useQueryClient();
  const base = Number(product.price);
  const current = precioDeLista(menu, platform.id, product.id, base);
  const isException = menu?.platformPrices?.[platform.id]?.[product.id] !== undefined;
  const [value, setValue] = useState(String(current));
  const [error, setError] = useState<string | null>(null);
  // La hoja abierta ahora. Una respuesta que llega después de cerrar ESTA hoja (y abrir la de otro
  // producto) no debe cerrar la otra: cada hoja vive con su `key` y deja de estar vigente al cerrarse.
  const alive = useRef(true);
  useEffect(() => () => { alive.current = false; }, []);

  const typed = parseMonto(value);
  const valid = typed.estado === 'valido' && typed.valor > 0;

  const done = () => {
    void qc.invalidateQueries({ queryKey: ['menu'] });
    if (alive.current) onClose();
  };
  const failed = (e: unknown) => {
    if (!alive.current) return;
    setError(e instanceof ApiError && e.code === 'PLATFORM_PRICE_MANAGED'
      ? `Este precio lo pone ${label} y no se cambia aquí.`
      : 'No se pudo guardar. Intenta de nuevo en un momento.');
  };
  const save = useMutation({
    mutationFn: () => posApi.setPlatformPrice(product.id, platform.id, typed.estado === 'valido' ? typed.valor : 0),
    onSuccess: done,
    onError: failed,
  });
  const remove = useMutation({
    mutationFn: () => posApi.removePlatformPrice(product.id, platform.id),
    onSuccess: done,
    onError: failed,
  });

  // La primera tecla reemplaza el precio que la hoja trae precargado (como `useKeypadField`): teclear
  // 8 sobre «74.40» no debe dar «74.408».
  const fresh = useRef(true);
  const press = (k: string) => {
    setError(null);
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
          <Text fontSize="lg" fontWeight="700">{product.name} en {label}</Text>
          <Text fontSize="sm" color="fg.muted">Mostrador {moneyExact(base)}</Text>
        </DrawerHeader>
        <DrawerBody flex="1" minH={0} overflowY="auto" pb={2}>
          <HStack justify="space-between" mb={2}>
            <Text color="fg.muted" fontSize="sm">Precio en {label}</Text>
            <Text data-testid="precio-tecleado" fontSize="2xl" fontWeight="800">${value || '0'}</Text>
          </HStack>
          <Box maxW="360px" mx="auto">
            <NumericKeypad allowDecimal onKey={press} />
          </Box>
          {error && <Text color="fg.error" mt={2}>{error}</Text>}
          {isException && (
            <Button mt={3} minH="44px" variant="ghost" colorPalette="gray" loading={remove.isPending}
              onClick={() => { setError(null); remove.mutate(); }}>
              Quitar precio (vuelve al calculado)
            </Button>
          )}
        </DrawerBody>
        <DrawerFooter borderTopWidth="1px" pt={3}>
          <HStack gap={2} w="100%">
            <Button flex="1" minH="52px" variant="outline" onClick={onClose}>Cancelar</Button>
            <Button flex="2" minH="52px" disabled={!valid} loading={save.isPending} onClick={() => { setError(null); save.mutate(); }}>
              Guardar
            </Button>
          </HStack>
        </DrawerFooter>
      </DrawerContent>
    </DrawerRoot>
  );
}
