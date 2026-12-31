import { useState } from 'react';
import { Box, Button, HStack, Input, Text, VStack } from '@chakra-ui/react';
import { LuLink2, LuLock, LuSearch } from 'react-icons/lu';
import { useNavigate, useSearchParams } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { preciosDeLaTienda, type ConexionDePlataforma } from '../../api/plataformas';
import { menuUploadsKey, platformMenuApi, publishedMenuKey, type MenuManager } from '../../api/platformMenu';
import { posApi } from '../../api/pos';
import { can } from '../../app/permissions';
import { ConfirmSheet } from '../../components/ConfirmSheet';
import { Segmented } from '../../components/Segmented';
import { precioDeLista } from '../../domain/precioPlataforma';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { useMenu } from '../../hooks/useMenu';
import { useSessionStore } from '../../stores/session';
import type { MenuPlatform, MenuProduct } from '../../types/pos';
import { moneyExact, normalize } from '../../utils/format';
import { MenuDePlataformaPage } from './MenuDePlataformaPage';
import { MenuReview } from './MenuReview';
import { MenuUploads } from './MenuUploads';
import { PlatformSection } from './PestanasDePlataforma';
import { PriceSheet } from './PriceSheet';
import { PublishedMenu } from './PublishedMenu';
import { useAlive } from './useAlive';
import { CONNECTIONS_KEY } from './usePlatformTabs';

// «Menú y precios». Con una tienda conectada, según quién maneja su menú (spec 123): la plataforma —la
// comparación y los precios que se copiaron de ella, solo lectura— o el POS —lo publicado y lo que está
// por subir—. Sin tiendas (Rappi u otra que se lleva a mano): la lista de precios que se captura aquí.
export function MenuYPreciosPage() {
  const navegar = useNavigate();
  // La revisión y las subidas ocupan la pantalla completa: ahí no se cambia de tienda ni de responsable.
  const [full, setFull] = useState<{ store: ConexionDePlataforma; view: 'uploads' | 'review'; restore?: { id: number; label: string } } | null>(null);
  if (full?.view === 'review') {
    return <MenuReview key={full.restore?.id ?? 'changes'} store={full.store} restore={full.restore} onClose={() => setFull(null)} />;
  }
  if (full) {
    return <MenuUploads store={full.store} onClose={() => setFull(null)} onRestore={(restore) => setFull({ ...full, view: 'review', restore })} />;
  }
  return (
    <PlatformSection title="Menú y precios" fill
      actions={({ store }) => store && (
        <Button minH="44px" variant="outline" onClick={() => navegar(`/plataformas/${store.id}/emparejar`)}>
          <LuLink2 /> Emparejar
        </Button>
      )}>
      {({ platform, brand, store, loading }) =>
        loading ? <Text color="fg.muted">Cargando…</Text>
          : !store ? <ManualPrices key={platform.id} platform={platform} label={brand.label} />
            : (
              <VStack key={store.id} align="stretch" gap={3} flex="1" minH={0}>
                {store.active && store.menuManager && platform.name.trim().toLowerCase() === 'uber eats' && (
                  <MenuManagerPicker store={store} label={brand.label} />
                )}
                {store.active && store.menuManager === 'pos'
                  ? <PublishedMenu store={store} label={brand.label}
                    onReview={() => setFull({ store, view: 'review' })} onUploads={() => setFull({ store, view: 'uploads' })} />
                  : <ConnectedStore store={store} label={brand.label} />}
              </VStack>
            )}
    </PlatformSection>
  );
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

// Quién maneja el menú de esta tienda, y con eso quién pone sus precios y de cuándo son (FR-005).
function MenuManagerPicker({ store, label }: { store: ConexionDePlataforma; label: string }) {
  const qc = useQueryClient();
  const hora = useHoraDelNegocio();
  const [leaving, setLeaving] = useState(false);
  const pos = store.menuManager === 'pos';
  const { data: uploads } = useQuery({ queryKey: menuUploadsKey(store.id), queryFn: () => platformMenuApi.uploads(store.id), enabled: pos });
  const { data: published, refetch: recount, isFetching: counting, failureCount, isError: uncounted } = useQuery({ queryKey: publishedMenuKey(store.id), queryFn: () => platformMenuApi.published(store.id), enabled: pos });
  const change = useMutation({
    mutationFn: (manager: MenuManager) => platformMenuApi.setManager(store.id, manager),
    onSuccess: async () => {
      setLeaving(false);
      // En este orden: quitarla con la pantalla todavía montada la vuelve a pedir, y ya no es del POS.
      await qc.invalidateQueries({ queryKey: CONNECTIONS_KEY });
      qc.removeQueries({ queryKey: publishedMenuKey(store.id) });
    },
  });
  const last = uploads?.find((u) => u.status === 'uploaded')?.at;
  const source = pos
    ? `Precios del POS${last ? ` · subidos el ${hora.fechaYHora(last)}` : ''}`
    : `Precios de ${label}${store.lastRead ? ` · leídos el ${hora.fechaYHora(store.lastRead.startedAt)}` : ''}`;
  const lost = uncounted ? 'Se descartan los cambios por subir y se reactiva lo que agotó el POS.' : [
    published && published.changes.length > 0 && `Se descarta${published.changes.length === 1 ? '' : 'n'} ${count(published.changes.length, 'cambio por subir', 'cambios por subir')}.`,
    published && published.outByPos > 0 && `Se reactiva${published.outByPos === 1 ? '' : 'n'} ${count(published.outByPos, 'platillo agotado', 'platillos agotados')}.`,
  ].filter(Boolean).join(' ');
  const error = change.error && (change.error instanceof ApiError ? change.error.message : 'No se pudo cambiar. Intenta de nuevo.');
  return (
    <HStack gap={3} rowGap={2} wrap="wrap">
      <Text fontWeight="600">Quién maneja el menú</Text>
      <Segmented<MenuManager> label="Quién maneja el menú" value={store.menuManager ?? 'platform'} disabled={change.isPending}
        options={[{ value: 'platform', label }, { value: 'pos', label: 'El POS' }]}
        onChange={(v) => { if (v === store.menuManager) return; change.reset(); if (v === 'platform') { setLeaving(true); void recount(); } else change.mutate(v); }} />
      <Text fontSize="sm" color="fg.muted">{source}</Text>
      {error && !leaving && <Text role="alert" color="fg.error" fontWeight="600">{error}</Text>}
      <ConfirmSheet isOpen={leaving} title={`¿Regresar el menú de ${store.label} a ${label}?`} description={lost || undefined}
        confirmLabel={`Regresar a ${label}`} loading={change.isPending} destructive confirmDisabled={counting && failureCount === 0} onCancel={() => setLeaving(false)} onConfirm={() => change.mutate('platform')}>
        {error && <Text role="alert" color="fg.error" mt={2}>{error}</Text>}
      </ConfirmSheet>
    </HStack>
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
// pone la plataforma (constitución, restricciones del producto) mientras ella maneje el menú, y la pantalla lo dice con su fecha.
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
      <HStack justify="flex-end" wrap="wrap" gap={2}>
        <SearchBox value={q} onChange={setQ} />
      </HStack>
      {isPending && <Text color="fg.muted">Cargando…</Text>}
      {isError && <Text color="fg.muted">No se pudieron traer los precios. Intenta de nuevo en un momento.</Text>}
      {data && (data.products ?? []).length === 0 && (data.options ?? []).length === 0 && (
        <Text color="fg.muted">Todavía no hay precios copiados de {label}.</Text>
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
  const [error, setError] = useState<string | null>(null);
  const alive = useAlive();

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
    mutationFn: (price: number) => posApi.setPlatformPrice(product.id, platform.id, price),
    onSuccess: done,
    onError: failed,
  });
  const remove = useMutation({
    mutationFn: () => posApi.removePlatformPrice(product.id, platform.id),
    onSuccess: done,
    onError: failed,
  });

  return (
    <PriceSheet title={`${product.name} en ${label}`} subtitle={`Mostrador ${moneyExact(base)}`} caption={`Precio en ${label}`}
      initial={String(current)} saving={save.isPending} error={error} onTouch={() => setError(null)}
      onSave={(price) => { setError(null); save.mutate(price); }} onClose={onClose}>
      {isException && (
        <Button mt={3} minH="44px" variant="ghost" colorPalette="gray" loading={remove.isPending}
          onClick={() => { setError(null); remove.mutate(); }}>
          Quitar precio (vuelve al calculado)
        </Button>
      )}
    </PriceSheet>
  );
}
