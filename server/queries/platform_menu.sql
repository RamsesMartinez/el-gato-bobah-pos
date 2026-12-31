-- El menú de una tienda desde el POS (spec 123). RLS pone la empresa.

-- name: LockConnectionForMenu :one
-- Cambiar de responsable, apartar una subida y desconectar se esperan entre sí.
select id, menu_manager, is_active, label, branch_id from platform_connections where id = $1 for update;

-- name: SetMenuManager :exec
update platform_connections set menu_manager = $2 where id = $1;

-- name: ListMenuChanges :many
select ch.id, ch.action, ch.external_id, ch.product_id, ch.price, ch.created_at,
       p.name as product_name, p.is_active as product_active
  from platform_menu_changes ch
  left join products p on p.id = ch.product_id
 where ch.connection_id = $1
 order by ch.id;

-- name: SaveItemChange :one
-- Otro cambio sobre el mismo artículo reemplaza al anterior (de precio a quitar, y al revés).
insert into platform_menu_changes (connection_id, action, external_id, price, created_by)
values (@connection_id, @action, @external_id, sqlc.narg('price'), @created_by)
on conflict (connection_id, external_id) where external_id is not null
do update set action = excluded.action, price = excluded.price, created_by = excluded.created_by, created_at = now()
returning id;

-- name: SaveAddChange :one
insert into platform_menu_changes (connection_id, action, product_id, price, created_by)
values (@connection_id, 'add', @product_id, @price, @created_by)
on conflict (connection_id, product_id) where product_id is not null
do update set price = excluded.price, created_by = excluded.created_by, created_at = now()
returning id;

-- name: CountMenuChanges :one
select count(*) from platform_menu_changes where connection_id = $1;

-- name: DeleteMenuChange :execrows
delete from platform_menu_changes where connection_id = $1 and id = $2;

-- name: DeleteUploadedChange :exec
-- Solo si sigue como se subió: lo que alguien editó mientras tanto queda por subir.
delete from platform_menu_changes
 where id = @id and action = @action and price is not distinct from sqlc.narg('price');

-- name: DiscardMenuChanges :execrows
delete from platform_menu_changes where connection_id = $1;

-- name: ProductsForPublishing :many
select p.id, p.name, p.description, p.price, p.category_id, c.name as category_name, p.image_url, p.is_active
  from products p join categories c on c.id = p.category_id
 where p.id = any(@ids::bigint[]);

-- name: InsertMenuUpload :one
insert into platform_menu_uploads (connection_id, previous_menu, sent_menu, changes, change_count, restored_from, created_by)
values (@connection_id, @previous_menu, @sent_menu, @changes, @change_count, sqlc.narg('restored_from'), @created_by)
returning id;

-- name: StoreHasPublishedDishes :one
-- Si alguna vez se leyó con platillos o se le subió un menú, un menú vacío es sospechoso.
select (exists (select 1 from platform_menu_reads r where r.connection_id = @connection_id and r.status = 'ok' and r.item_count > 0)
     or exists (select 1 from platform_menu_uploads u where u.connection_id = @connection_id and u.status = 'uploaded'))::boolean;

-- name: LastPublishedNames :many
-- Cómo se llamaba lo que ya no está en el menú.
select distinct on (i.external_id) i.external_id, i.name
  from platform_menu_items i join platform_menu_reads r on r.id = i.read_id
 where r.connection_id = @connection_id and i.external_id = any(@ids::text[])
 order by i.external_id, r.started_at desc;

-- name: GetOpenMenuUpload :one
select id, status, previous_menu, sent_menu, changes, change_count, restored_from, created_by, created_at
  from platform_menu_uploads
 where connection_id = $1 and status in ('in_progress', 'unconfirmed');

-- name: OpenMenuUploadState :one
select id, status, created_at from platform_menu_uploads
 where connection_id = $1 and status in ('in_progress', 'unconfirmed');

-- name: FinishMenuUpload :execrows
-- Con el estado que se leyó: dos personas comprobando la misma no la cierran dos veces.
update platform_menu_uploads set status = @status, finished_at = now()
 where id = @id and status = @from_status;

-- name: LatestMenuUploadID :one
select coalesce(max(id), 0)::bigint from platform_menu_uploads where connection_id = $1;

-- name: GetMenuBackup :one
-- El menú que había antes de una subida DE ESA tienda.
select previous_menu from platform_menu_uploads where connection_id = $1 and id = $2;

-- name: GetMenuUploadStatus :one
select status from platform_menu_uploads where connection_id = $1 and id = $2;

-- name: ListMenuUploads :many
-- Sin los menús: cada uno pesa cientos de KB.
select u.id, u.status, u.change_count, u.restored_from, u.created_at, us.name as user_name
  from platform_menu_uploads u
  join users us on us.id = u.created_by
 where u.connection_id = $1
 order by u.id desc
 limit 50;

-- name: CountMenuUploads :one
select count(*) from platform_menu_uploads where connection_id = $1;

-- name: ListAvailability :many
select external_id, name, manual_out, sent_out, already_out, attempts, next_at, alerted_at
  from platform_item_availability where connection_id = $1;

-- name: CountSentOut :one
-- Lo que se intentó hasta avisarnos no cuenta: si la plataforma ya no autoriza la tienda no habrá cómo
-- reactivarlo, y no debe impedir desconectarla.
select count(*) from platform_item_availability where connection_id = $1 and sent_out and alerted_at is null;

-- name: ReleaseAvailability :exec
-- La tienda vuelve a la plataforma: nada queda agotado a mano y lo enviado se reactiva enseguida.
update platform_item_availability
   set manual_out = false, manual_by = null, manual_at = null, attempts = 0, next_at = now()
 where connection_id = $1;

-- name: ForgetUnsentAvailability :exec
delete from platform_item_availability where connection_id = $1 and not sent_out;

-- name: ForgetAvailability :exec
delete from platform_item_availability
 where connection_id = $1 and external_id = $2 and not sent_out and not manual_out;

-- name: ClaimAvailability :execrows
-- Aparta el artículo antes de llamar: con dos procesos (una subida de versión) solo uno lo manda.
insert into platform_item_availability (connection_id, external_id, name, attempts, next_at)
values (@connection_id, @external_id, @name, 1, @next_at)
on conflict (connection_id, external_id)
do update set attempts = platform_item_availability.attempts + 1, next_at = excluded.next_at
 where platform_item_availability.next_at <= @now::timestamptz;

-- name: MarkSendingOut :execrows
-- Sin renglón que marcar no se agota: entre leer el menú y esto la tienda pudo volver a la plataforma, y un
-- agotado sin registro no lo reactiva nadie.
update platform_item_availability a set sent_out = true
  from platform_connections c
 where a.connection_id = @connection_id and a.external_id = @external_id and not a.already_out
   and c.id = a.connection_id and c.is_active and c.menu_manager = 'pos';

-- name: SettleAvailability :exec
update platform_item_availability
   set sent_out = @sent_out, already_out = @already_out, attempts = 0, next_at = @next_at, alerted_at = null
 where connection_id = @connection_id and external_id = @external_id;

-- name: PostponeAvailability :exec
update platform_item_availability set next_at = @next_at
 where connection_id = @connection_id and external_id = @external_id;

-- name: MarkAvailabilityAlerted :execrows
update platform_item_availability set alerted_at = now()
 where connection_id = $1 and external_id = $2 and alerted_at is null;

-- name: AlignAvailability :exec
-- Tras subir, lo agotado es lo que llevaba el menú; lo que no coincide se vuelve a mandar enseguida.
update platform_item_availability
   set sent_out = (external_id = any(@out::text[])), attempts = 0, next_at = now()
 where connection_id = @connection_id and not already_out and sent_out <> (external_id = any(@out::text[]));

-- name: AdoptSentOut :exec
-- Un agotado del POS que viajó en el menú y ya no tenía renglón: se anota, o nadie lo reactivaría.
insert into platform_item_availability (connection_id, external_id, name, sent_out)
select @connection_id, unnest(@ids::text[]), unnest(@names::text[]), true
on conflict (connection_id, external_id) do nothing;

-- name: RecheckAvailability :exec
-- Una subida sin respuesta pudo pisar lo agotado: se vuelve a mandar.
update platform_item_availability set attempts = greatest(attempts, 1), next_at = now()
 where connection_id = $1 and sent_out;

-- name: SetManualOut :exec
insert into platform_item_availability (connection_id, external_id, name, manual_out, manual_by, manual_at)
values (@connection_id, @external_id, @name, true, @user_id::bigint, now())
on conflict (connection_id, external_id)
do update set manual_out = true, manual_by = excluded.manual_by, manual_at = excluded.manual_at,
              name = excluded.name, next_at = now();

-- name: ClearManualOut :execrows
-- También solo en la sucursal de la sesión; no exige que el platillo siga publicado.
update platform_item_availability a set manual_out = false, manual_by = null, manual_at = null, next_at = now()
  from platform_connections c
 where a.connection_id = @connection_id and a.external_id = @external_id and a.manual_out
   and c.id = a.connection_id and c.branch_id = current_branch_id();

-- name: ListStoresToSync :many
-- Las tiendas a cargo del POS, más las que ya no lo están y tienen algo por reactivar. El almacén es el
-- de venta de la sucursal de LA TIENDA, no de la sesión: aquí no hay sesión.
select c.id, c.external_store_id, c.label, p.name as platform_name,
       (c.is_active and c.menu_manager = 'pos')::boolean as managed,
       w.id as warehouse_id
  from platform_connections c
  join delivery_platforms p on p.id = c.delivery_platform_id
  join warehouses w on w.branch_id = c.branch_id and w.is_sales
 where (c.is_active and c.menu_manager = 'pos')
    or exists (select 1 from platform_item_availability a where a.connection_id = c.id)
 order by c.id;

-- name: ListPublishedLinks :many
-- Las parejas confirmadas de una tienda, con el nombre de lo que tienen del lado del POS.
select l.external_id, l.product_id, l.modifier_option_id, coalesce(p.name, o.name)::text as name
  from platform_item_links l
  left join products p on p.id = l.product_id
  left join modifier_options o on o.id = l.modifier_option_id
 where l.connection_id = $1 and l.confirmed_at is not null;

-- name: ListReportedOut :many
-- «Se acabó» abiertos a nombre de una persona.
select ingredient_id, product_id from notifications
 where warehouse_id = @warehouse_id::bigint and status = 'open' and kind = 'stock_out' and opened_by is not null
   and (ingredient_id is not null or product_id is not null);

-- name: WarehouseStockLevels :many
select item_type, ingredient_id, product_id, on_hand from stock_levels where warehouse_id = @warehouse_id::bigint;

-- name: SearchPublishedDishes :many
-- Platillos publicados de las tiendas a cargo del POS en la sucursal de la sesión, según su última
-- lectura. Los de un producto con existencia propia no salen: ése ya se reporta como artículo.
select c.id as connection_id, c.label, i.external_id, i.name, coalesce(a.manual_out or a.sent_out or a.already_out, false)::boolean as is_out
  from platform_connections c
  join lateral (select r.id from platform_menu_reads r
                 where r.connection_id = c.id and r.status = 'ok' order by r.started_at desc limit 1) lr on true
  join platform_menu_items i on i.read_id = lr.id and i.kind = 'platillo'
  left join platform_item_availability a on a.connection_id = c.id and a.external_id = i.external_id
 where c.is_active and c.menu_manager = 'pos' and c.branch_id = current_branch_id()
   and not exists (select 1 from platform_item_links l join products p on p.id = l.product_id
                    where l.connection_id = c.id and l.external_id = i.external_id
                      and l.confirmed_at is not null and p.track_stock)
   and not exists (select 1 from unnest(sqlc.arg(keys)::text[]) k
                    where not exists (select 1 from unnest(string_to_array(catalog_name_key(i.name), ' ')) w
                                       where w like k || '%'))
 order by i.name, c.id
 limit 40;

-- name: ListManualOut :many
select c.id as connection_id, c.label, a.external_id, a.name
  from platform_item_availability a
  join platform_connections c on c.id = a.connection_id
 where a.manual_out and c.is_active and c.menu_manager = 'pos' and c.branch_id = current_branch_id()
 order by a.name, c.id;

-- name: PublishedDishName :one
-- El nombre del platillo si de verdad se puede agotar desde esta sucursal; sin fila, no.
select i.name
  from platform_connections c
  join lateral (select r.id from platform_menu_reads r
                 where r.connection_id = c.id and r.status = 'ok' order by r.started_at desc limit 1) lr on true
  join platform_menu_items i on i.read_id = lr.id and i.kind = 'platillo'
 where c.id = @connection_id and i.external_id = @external_id
   and c.is_active and c.menu_manager = 'pos' and c.branch_id = current_branch_id();
