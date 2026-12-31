import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Button, Flex, Grid, HStack, IconButton, Input, Text, VStack } from '@chakra-ui/react';
import { LuHistory, LuPlus, LuSearch, LuTrash2, LuUndo2, LuUpload, LuX } from 'react-icons/lu';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import type { ConexionDePlataforma } from '../../api/plataformas';
import {
  platformMenuApi, publishedMenuKey, type MenuChange, type MenuChangeInput, type PublishedItem, type PublishedMenu as Published, type UploadResult,
} from '../../api/platformMenu';
import { ListRow } from '../../components/ListRow';
import {
  DrawerRoot, DrawerBackdrop, DrawerContent, DrawerBody, DrawerHeader,
} from '../../components/ui/drawer';
import { precioDeLista } from '../../domain/precioPlataforma';
import { useMenu } from '../../hooks/useMenu';
import type { MenuProduct } from '../../types/pos';
import { moneyExact, normalize } from '../../utils/format';
import { CheckUpload } from './CheckUpload';
import { PriceSheet } from './PriceSheet';
import { useAlive } from './useAlive';
import { useRefreshStore } from './useRefreshStore';

const matches = (name: string, q: string) => normalize(name).includes(normalize(q.trim()));

const Head = ({ children }: { children: ReactNode }) => (
  <Text px={3} pt={3} pb={1} fontSize="sm" fontWeight="700" color="fg.muted">{children}</Text>
);
const Mark = ({ color, children }: { color: string; children: ReactNode }) => (
  <Text as="span" fontSize="sm" fontWeight="700" color={color} flexShrink={0}>{children}</Text>
);
const Old = ({ v }: { v: string }) => (
  <Text as="span" color="fg.muted" textDecoration="line-through" fontSize="sm" flexShrink={0}>{moneyExact(v)}</Text>
);

// PublishedMenu es el menú de una tienda a cargo del POS (spec 123, maqueta B): a la izquierda lo
// publicado, a la derecha lo que está por subir. Nada llega a la plataforma hasta «Revisar y subir».
export function PublishedMenu({ store, label, onReview, onUploads }: {
  store: ConexionDePlataforma;
  label: string;
  onReview: () => void;
  onUploads: () => void;
}) {
  const qc = useQueryClient();
  const { data: catalog } = useMenu();
  const [q, setQ] = useState('');
  const [pricing, setPricing] = useState<PublishedItem | null>(null);
  const [adding, setAdding] = useState(false);
  const [product, setProduct] = useState<{ id: number; price?: string } | null>(null);
  const [error, setError] = useState<string | null>(null);

  const { data, isPending, refetch, isFetching } = useQuery({
    queryKey: publishedMenuKey(store.id),
    queryFn: () => platformMenuApi.published(store.id),
    // Lo agotado cambia solo, segundos después de pedirlo en «Se acabó».
    staleTime: 0,
    // Mientras una subida viaja, la pantalla se entera sola de que terminó.
    refetchInterval: (query) => (query.state.data?.openUpload?.status === 'in_progress' ? 5000 : false),
  });
  // Una subida que terminó mientras se veía esta pantalla también cambió las subidas y los precios.
  const refreshStore = useRefreshStore(store.id);
  const uploading = data?.openUpload?.status === 'in_progress';
  const wasUploading = useRef(false);
  useEffect(() => {
    if (wasUploading.current && !uploading) refreshStore();
    wasUploading.current = uploading;
  }, [uploading, refreshStore]);
  const [checked, setChecked] = useState<string | null>(null);
  const refresh = () => qc.invalidateQueries({ queryKey: publishedMenuKey(store.id) });
  const failed = (e: unknown) => setError(e instanceof ApiError ? e.message : 'No se pudo guardar. Intenta de nuevo.');
  const save = useMutation({
    mutationFn: (c: MenuChangeInput) => platformMenuApi.saveChange(store.id, c),
    onMutate: () => setError(null), onSuccess: refresh, onError: failed,
  });
  const discard = useMutation({
    mutationFn: (id: number) => platformMenuApi.discardChange(store.id, id),
    onMutate: () => setError(null), onSettled: refresh, onError: failed,
  });
  const busy = save.isPending || discard.isPending;

  if (isPending) return <Text color="fg.muted">Leyendo el menú de {label}…</Text>;
  // Solo sin datos: un refresco que falla no quita el menú que ya se estaba viendo.
  if (!data) {
    return (
      <HStack gap={3} wrap="wrap">
        <Text color="fg.muted">No se pudo leer el menú de {label}.</Text>
        <Button minH="44px" variant="outline" loading={isFetching} onClick={() => void refetch()}>Reintentar</Button>
        <Button minH="44px" variant="ghost" colorPalette="gray" onClick={onUploads}><LuHistory /> Subidas</Button>
      </HStack>
    );
  }

  const changeOf = new Map(data.changes.filter((c) => c.externalId !== null).map((c) => [c.externalId, c]));
  const shown = data.items.filter((i) => matches(i.name, q));
  // Los platillos primero y los extras al final, cada uno bajo su categoría o su grupo.
  const groups = new Map<string, { title: string; items: PublishedItem[] }>();
  for (const i of shown) {
    const key = `${i.kind}:${i.category}`;
    const g = groups.get(key) ?? { title: i.kind === 'opcion' && i.category !== 'Extras' ? `Extras · ${i.category}` : i.category, items: [] };
    g.items.push(i);
    groups.set(key, g);
  }
  const edit = (c: MenuChange) => {
    setError(null);
    if (c.action === 'price') setPricing(data.items.find((i) => i.externalId === c.externalId) ?? null);
    else setProduct({ id: c.productId as number, price: c.price ?? undefined });
  };
  const productOf = product && catalog?.products.find((p) => p.id === product.id);
  const hasDishes = data.items.some((i) => i.kind === 'platillo');

  return (
    <VStack align="stretch" gap={3} flex="1" minH={0}>
      <HStack gap={2} wrap="wrap">
        <HStack flex="1" minW="240px" maxW="360px" borderWidth="1px" borderRadius="md" px={3} gap={2}>
          <LuSearch />
          <Input aria-label="Buscar platillo" placeholder="Buscar platillo" variant="flushed" border="none" minH="44px"
            value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" />
        </HStack>
        <Box flex="1" />
        <Button minH="44px" variant="ghost" colorPalette="gray" onClick={onUploads}><LuHistory /> Subidas</Button>
        <Button minH="44px" variant="outline" onClick={() => setAdding(true)}><LuPlus /> Agregar producto</Button>
      </HStack>
      {error && <Text role="alert" color="fg.error" fontWeight="600">{error}</Text>}
      {checked && <Text role="status" fontWeight="600">{checked}</Text>}
      <Grid templateColumns="minmax(0, 1fr) 300px" gap={3} flex="1" minH={0}>
        <Box data-testid="menu-publicado" minH={0} overflowY="auto" borderWidth="1px" borderRadius="lg">
          {!hasDishes && !q && (
            <VStack p={6} gap={3}>
              <Text color="fg.muted">La tienda no tiene platillos.</Text>
              <Button minH="44px" variant="outline" onClick={() => setAdding(true)}><LuPlus /> Agregar producto</Button>
            </VStack>
          )}
          {q && shown.length === 0 && <Text p={3} color="fg.muted">Ningún platillo coincide.</Text>}
          {[...groups.entries()].map(([key, g]) => (
            <Box key={key}>
              <Head>{g.title}</Head>
              {g.items.map((i) => (
                <ItemRow key={i.externalId} item={i} change={changeOf.get(i.externalId)} busy={busy}
                  onPrice={() => { setError(null); save.reset(); setPricing(i); }}
                  onRemove={() => save.mutate({ action: 'remove', externalId: i.externalId })}
                  onUndo={(id) => discard.mutate(id)} />
              ))}
            </Box>
          ))}
        </Box>
        <Pending data={data} store={store} busy={busy} onDiscard={(id) => discard.mutate(id)} onReview={onReview} onEdit={edit}
          onChecked={(r) => setChecked(r.status === 'uploaded' ? 'Uber Eats ya tiene el menú nuevo.' : 'Uber Eats no aceptó la subida. Tus cambios siguen por subir.')} />
      </Grid>

      {pricing && (
        <ItemPriceSheet key={pricing.externalId} item={pricing} change={changeOf.get(pricing.externalId)} store={store} label={label}
          onClose={() => setPricing(null)} />
      )}
      {adding && (
        <AddSheet data={data} store={store} onClose={() => setAdding(false)} onPick={(p) => { setAdding(false); setProduct({ id: p.id }); }} />
      )}
      {product && productOf && <NewDishSheet key={product.id} product={productOf} price={product.price} store={store} label={label} onClose={() => setProduct(null)} />}
    </VStack>
  );
}

function ItemRow({ item, change, busy, onPrice, onRemove, onUndo }: {
  item: PublishedItem;
  change?: MenuChange;
  busy: boolean;
  onPrice: () => void;
  onRemove: () => void;
  onUndo: (changeId: number) => void;
}) {
  const removed = change?.action === 'remove';
  return (
    <HStack data-testid={`publicado-${item.externalId}`} minH="52px" pl={3} pr={2} py={1} borderBottomWidth="1px" gap={2}
      bg={change ? 'bg.muted' : undefined}>
      <HStack flex="1" minW={0} gap={3}>
        <Text fontWeight="600" lineClamp={2} color={removed ? 'fg.muted' : undefined} textDecoration={removed ? 'line-through' : undefined}>
          {item.name}
        </Text>
        {removed && <Mark color="fg.error">Se quita</Mark>}
        {item.out && <Mark color="orange.fg">Agotado</Mark>}
      </HStack>
      {change?.action === 'price' && <Old v={item.price} />}
      <Button minH="44px" minW="96px" variant="outline" disabled={removed} aria-label={`Precio de ${item.name}`} onClick={onPrice}>
        {moneyExact(change?.price ?? item.price)}
      </Button>
      {/* 24 px entre el precio, que se toca seguido, y quitar. El hueco se queda en los extras, que no se
          quitan, para que los precios sigan en la misma columna. */}
      <Flex w="124px" pl={4} justify="flex-end" flexShrink={0}>
        {item.kind === 'platillo' && (removed ? (
          <Button minH="44px" variant="ghost" colorPalette="gray" disabled={busy} aria-label={`Deshacer: no quitar ${item.name}`}
            onClick={() => onUndo(change.id)}><LuUndo2 /> Deshacer</Button>
        ) : (
          <IconButton minH="44px" minW="44px" variant="ghost" colorPalette="gray" disabled={busy || change !== undefined} aria-label={`Quitar ${item.name}`}
            onClick={onRemove}><LuTrash2 /></IconButton>
        ))}
      </Flex>
    </HStack>
  );
}

function Pending({ data, store, busy, onDiscard, onEdit, onReview, onChecked }: {
  data: Published;
  store: ConexionDePlataforma;
  busy: boolean;
  onDiscard: (id: number) => void;
  onEdit: (c: MenuChange) => void;
  onReview: () => void;
  onChecked: (r: UploadResult) => void;
}) {
  const before = new Map(data.items.map((i) => [i.externalId, i.price]));
  return (
    <Flex direction="column" minH={0} borderWidth="1px" borderRadius="lg" data-testid="por-subir">
      <Head>Por subir ({data.changes.length})</Head>
      <Box flex="1" minH={0} overflowY="auto">
        {data.changes.length === 0 && <Text p={3} color="fg.muted">Nada por subir.</Text>}
        {data.changes.map((c) => (
          <HStack key={c.id} minH="60px" pl={3} pr={1} borderBottomWidth="1px" gap={2}>
            <Box flex="1" minW={0} minH="52px" alignContent="center" textAlign="left"
              {...(c.action === 'add' || before.has(c.externalId ?? '') && c.action === 'price'
                ? { as: 'button' as const, 'aria-label': `Cambiar precio de ${c.name}`, onClick: () => onEdit(c) } : {})}>
              <Text fontWeight="600" lineClamp={2}>{c.name}</Text>
              <HStack gap={2}>
                {c.action === 'remove' && <Mark color="fg.error">Sale</Mark>}
                {c.action === 'add' && <Mark color="fg.success">Entra</Mark>}
                {c.action === 'price' && before.has(c.externalId ?? '') && <><Old v={before.get(c.externalId ?? '') ?? ''} /><Text fontSize="sm" color="fg.muted">→</Text></>}
                {c.price !== null && <Text fontSize="sm" fontWeight="800">{moneyExact(c.price)}</Text>}
              </HStack>
            </Box>
            <IconButton minH="44px" minW="44px" variant="ghost" colorPalette="gray" disabled={busy}
              aria-label={`Descartar cambio de ${c.name}`} onClick={() => onDiscard(c.id)}><LuX /></IconButton>
          </HStack>
        ))}
      </Box>
      <Box p={2} borderTopWidth="1px">
        {data.openUpload?.status === 'unconfirmed' ? (
          <CheckUpload store={store} uploadId={data.openUpload.id} onResolved={onChecked} />
        ) : (
          <Button w="100%" minH="52px" disabled={data.changes.length === 0 || data.openUpload !== null} onClick={onReview}>
            <LuUpload /> {data.openUpload ? 'Subiendo…' : 'Revisar y subir'}
          </Button>
        )}
      </Box>
    </Flex>
  );
}

function useSaveFromSheet(store: ConexionDePlataforma, onClose: () => void) {
  const qc = useQueryClient();
  const alive = useAlive();
  return useMutation({
    mutationFn: (c: MenuChangeInput) => platformMenuApi.saveChange(store.id, c),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: publishedMenuKey(store.id) });
      if (alive.current) onClose();
    },
  });
}
const sheetError = (e: unknown) => (!e ? null : e instanceof ApiError ? e.message : 'No se pudo guardar. Intenta de nuevo.');

function ItemPriceSheet({ item, change, store, label, onClose }: {
  item: PublishedItem; change?: MenuChange; store: ConexionDePlataforma; label: string; onClose: () => void;
}) {
  const save = useSaveFromSheet(store, onClose);
  return (
    <PriceSheet title={item.name} caption={`Precio en ${label}`}
      subtitle={[`Publicado ${moneyExact(item.price)}`, item.counterPrice !== null && `Mostrador ${moneyExact(item.counterPrice)}`].filter(Boolean).join(' · ')}
      initial={String(Number(change?.price ?? item.price))} allowZero={item.kind === 'opcion'}
      saving={save.isPending} error={sheetError(save.error)} onTouch={save.reset} onClose={onClose}
      onSave={(price) => save.mutate({ action: 'price', externalId: item.externalId, price: price.toFixed(2) })} />
  );
}

// El precio que se propone es el que el POS ya usa para esa plataforma; se corrige en la misma hoja.
function NewDishSheet({ product, price, store, label, onClose }: {
  product: MenuProduct; price?: string; store: ConexionDePlataforma; label: string; onClose: () => void;
}) {
  const { data: menu } = useMenu();
  const save = useSaveFromSheet(store, onClose);
  const base = Number(product.price);
  return (
    <PriceSheet title={product.name} subtitle={`Mostrador ${moneyExact(base)}`} caption={`Precio en ${label}`} confirmLabel={price ? 'Guardar' : 'Agregar'}
      initial={String(price ? Number(price) : precioDeLista(menu, store.platformId, product.id, base))}
      saving={save.isPending} error={sheetError(save.error)} onTouch={save.reset} onClose={onClose}
      onSave={(price) => save.mutate({ action: 'add', productId: product.id, price: price.toFixed(2) })} />
  );
}

function AddSheet({ data, store, onPick, onClose }: {
  data: Published; store: ConexionDePlataforma; onPick: (p: MenuProduct) => void; onClose: () => void;
}) {
  const { data: menu } = useMenu();
  const [q, setQ] = useState('');
  const taken = new Set([...data.items.filter((i) => i.kind === 'platillo').map((i) => i.linkedProductId), ...data.changes.map((c) => c.productId)]);
  const products = (menu?.products ?? []).filter((p) => !taken.has(p.id) && matches(p.name, q));
  return (
    <DrawerRoot open placement="bottom" onOpenChange={(e) => { if (!e.open) onClose(); }}>
      <DrawerBackdrop />
      <DrawerContent borderTopRadius="l3" h="80dvh" display="flex" flexDirection="column">
        <DrawerHeader pb={1}><Text fontSize="lg" fontWeight="700">Agregar producto</Text></DrawerHeader>
        <DrawerBody flex="1" minH={0} display="flex" flexDirection="column" gap={2}>
          <HStack px={3} borderWidth="1px" borderRadius="lg" bg="bg.subtle" flexShrink={0}>
            <LuSearch />
            <Input aria-label="Buscar producto" placeholder="Buscar producto" variant="flushed" border="none" minH="44px"
              value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" />
          </HStack>
          <VStack align="stretch" gap={1} flex="1" minH={0} overflowY="auto">
            {products.length === 0 && <Text p={3} color="fg.muted">Ningún producto coincide.</Text>}
            {products.map((p) => (
              <ListRow key={p.id} label={p.name} hint={moneyExact(precioDeLista(menu, store.platformId, p.id, Number(p.price)))} onClick={() => onPick(p)} />
            ))}
          </VStack>
          <Button minH="52px" variant="outline" flexShrink={0} onClick={onClose}>Cancelar</Button>
        </DrawerBody>
      </DrawerContent>
    </DrawerRoot>
  );
}
