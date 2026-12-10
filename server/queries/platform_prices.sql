-- Precios por plataforma digital (spec 002). Todo bajo RLS: las queries no filtran por company_id
-- porque la política tenant_isolation ya lo hace, igual que el resto del repo.

-- name: GetPlatformByID :one
-- Resuelve la plataforma de un pedido DENTRO de la empresa. Va por aquí y no por la llave foránea
-- de orders: los chequeos de FK de Postgres saltan RLS, así que un id de otra empresa pasaría el
-- insert y el pedido se cobraría a precio de mostrador con el ticket bien impreso.
select id, name, price_markup_pct, is_active from delivery_platforms where id = $1;

-- name: ListPlatformsWithMarkup :many
-- Las plataformas que el POS ofrece como lista de precios. 'Propio' queda fuera: es reparto del
-- propio negocio, sin comisión que absorber ni depósito que conciliar, y no tiene método de pago.
select id, name, price_markup_pct from delivery_platforms
where is_active and name <> 'Propio' order by name;


-- name: UpsertProductPlatformPrice :exec
insert into product_platform_prices (product_id, platform_id, price, updated_by)
values ($1, $2, $3, $4)
on conflict (product_id, platform_id)
-- `source = 'manual'` también al actualizar: una fila vieja que copió la plataforma (antes de la 107)
-- y que alguien captura a mano pasa a ser suya; si no, la regla de precio la seguiría ignorando y el
-- POS cobraría con el margen creyendo que el precio quedó fijado.
do update set price = excluded.price, updated_by = excluded.updated_by, source = 'manual', synced_at = null;

-- name: DeleteProductPlatformPrice :execrows
-- :execrows y no :exec para distinguir "se borró" de "no había nada". El handler invalida el menú
-- cacheado y publica menu.updated, que hace refetch a todas las tablets; sin el conteo, peticiones
-- que no cambian nada provocan esa tormenta en bucle.
delete from product_platform_prices where product_id = $1 and platform_id = $2;

-- name: UpsertOptionPlatformPrice :exec
insert into modifier_option_platform_prices (option_id, platform_id, price_delta, updated_by)
values ($1, $2, $3, $4)
on conflict (option_id, platform_id)
do update set price_delta = excluded.price_delta, updated_by = excluded.updated_by, source = 'manual', synced_at = null;

-- name: DeleteOptionPlatformPrice :execrows
delete from modifier_option_platform_prices where option_id = $1 and platform_id = $2;

-- name: CountProductPlatformPrices :one
-- Para los tests de aislamiento: cuenta lo que la empresa activa alcanza a ver.
select count(*) from product_platform_prices;

-- name: ProductExists :one
-- Comprobación de PERTENENCIA bajo RLS antes de escribir un precio. La llave foránea no alcanza:
-- sus chequeos saltan RLS por diseño, así que un product_id de otra empresa entraba y ocupaba la
-- PK global (product_id, platform_id) — dejando al dueño legítimo sin poder capturar ni borrar.
select exists(select 1 from products where id = $1);

-- name: OptionExists :one
select exists(select 1 from modifier_options where id = $1);


-- PRECIO POR TIENDA (spec 107). La regla de la captura manual, en dos lecturas que une una sola
-- función de app (effectivePlatformPrices): precio de la tienda activa de esa plataforma en la
-- sucursal de precios —la dada de alta primero si varias tienen el producto—; si no, el capturado a
-- mano para la plataforma; si no, el margen. Las filas `source = 'platform'` de la tabla por
-- plataforma ya no cuentan: las escribió la sincronía anterior y se borran en una subida posterior.

-- name: ListBranchStoreProductPrices :many
select distinct on (sp.product_id) sp.product_id, sp.price, sp.synced_at
  from platform_store_product_prices sp
  join platform_connections c on c.id = sp.connection_id and c.company_id = sp.company_id
 where c.delivery_platform_id = @platform_id::smallint and c.is_active
   and c.branch_id = pricing_branch_id(nullif(current_setting('app.company_id', true), '')::bigint)
 order by sp.product_id, c.id;

-- name: ListBranchStoreOptionPrices :many
select distinct on (sp.modifier_option_id) sp.modifier_option_id, sp.price_delta, sp.synced_at
  from platform_store_option_prices sp
  join platform_connections c on c.id = sp.connection_id and c.company_id = sp.company_id
 where c.delivery_platform_id = @platform_id::smallint and c.is_active
   and c.branch_id = pricing_branch_id(nullif(current_setting('app.company_id', true), '')::bigint)
 order by sp.modifier_option_id, c.id;

-- name: ListManualProductPlatformPrices :many
select product_id, price from product_platform_prices where platform_id = $1 and source = 'manual';

-- name: ListManualOptionPlatformPrices :many
select option_id, price_delta from modifier_option_platform_prices where platform_id = $1 and source = 'manual';

-- name: ProductHasBranchStorePrice :one
-- El candado de la captura a mano: el precio efectivo viene de una tienda (mismo predicado que
-- ListBranchStoreProductPrices, que es el que pinta «Lo pone {plataforma}» en el POS).
select exists (
  select 1 from platform_store_product_prices sp
    join platform_connections c on c.id = sp.connection_id and c.company_id = sp.company_id
   where sp.product_id = @product_id and c.delivery_platform_id = @platform_id::smallint and c.is_active
     and c.branch_id = pricing_branch_id(nullif(current_setting('app.company_id', true), '')::bigint));

-- name: OptionHasBranchStorePrice :one
select exists (
  select 1 from platform_store_option_prices sp
    join platform_connections c on c.id = sp.connection_id and c.company_id = sp.company_id
   where sp.modifier_option_id = @option_id and c.delivery_platform_id = @platform_id::smallint and c.is_active
     and c.branch_id = pricing_branch_id(nullif(current_setting('app.company_id', true), '')::bigint));

-- name: ListStoreProductPrices :many
select product_id, price from platform_store_product_prices where connection_id = $1;

-- name: ListStoreOptionPrices :many
select modifier_option_id, price_delta from platform_store_option_prices where connection_id = $1;

-- name: SyncStoreProductPrice :exec
-- Lo escribe la lectura del menú de ESA tienda; no toca las demás.
insert into platform_store_product_prices (connection_id, product_id, price, synced_at)
values (@connection_id, @product_id, @price, @synced_at)
on conflict (connection_id, product_id)
do update set price = excluded.price, synced_at = excluded.synced_at;

-- name: SyncStoreOptionPrice :exec
insert into platform_store_option_prices (connection_id, modifier_option_id, price_delta, synced_at)
values (@connection_id, @modifier_option_id, @price_delta, @synced_at)
on conflict (connection_id, modifier_option_id)
do update set price_delta = excluded.price_delta, synced_at = excluded.synced_at;

-- name: ListStoreProductPricesWithNames :many
-- «Menú y precios»: lo que esa tienda tiene copiado, con el precio de mostrador al lado.
select sp.product_id, p.name, p.price as base_price, sp.price, sp.synced_at
  from platform_store_product_prices sp
  join products p on p.id = sp.product_id and p.company_id = sp.company_id
 where sp.connection_id = $1
 order by p.name, sp.product_id;

-- name: ListStoreOptionPricesWithNames :many
select sp.modifier_option_id, o.name, o.price_delta as base_price, sp.price_delta, sp.synced_at
  from platform_store_option_prices sp
  join modifier_options o on o.id = sp.modifier_option_id and o.company_id = sp.company_id
 where sp.connection_id = $1
 order by o.name, sp.modifier_option_id;

-- name: DropStoreProductPriceWithoutCapture :exec
-- Al deshacer o mover una pareja: si ninguna pareja de la tienda da ya el precio de captura de ese
-- producto, su precio copiado deja de cobrarse (si no, seguiría ganando con «lo pone la plataforma»
-- un producto que la tienda ya no vende, y bloquearía la captura a mano).
delete from platform_store_product_prices sp
 where sp.connection_id = @connection_id and sp.product_id = @product_id
   and not exists (select 1 from platform_item_links l
                    where l.connection_id = sp.connection_id and l.product_id = sp.product_id
                      and l.is_capture_price);

-- name: DropStoreOptionPriceWithoutCapture :exec
delete from platform_store_option_prices sp
 where sp.connection_id = @connection_id and sp.modifier_option_id = @modifier_option_id
   and not exists (select 1 from platform_item_links l
                    where l.connection_id = sp.connection_id and l.modifier_option_id = sp.modifier_option_id
                      and l.is_capture_price);
