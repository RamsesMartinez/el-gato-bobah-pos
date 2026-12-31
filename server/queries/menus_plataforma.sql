-- Menús de plataforma (spec 020). Todo bajo RLS: ninguna consulta filtra por company_id porque la
-- política tenant_isolation ya lo hace, igual que el resto del repo.

-- name: ListPlatformConnections :many
-- Las tiendas conectadas de la empresa, con el nombre de su plataforma. Una empresa puede tener
-- VARIAS de la misma plataforma: una por sucursal.
select c.id, c.delivery_platform_id, p.name as platform_name,
       c.external_store_id, c.label, c.is_active, c.created_at, b.name as branch_name, c.menu_manager
from platform_connections c
join delivery_platforms p on p.id = c.delivery_platform_id
join branches b on b.id = c.branch_id and b.company_id = c.company_id
-- Por alta: «la dada de alta primero» es la que pone el precio cuando dos tiendas tienen el mismo
-- producto (spec 107), y los chips de la pantalla siguen ese mismo orden.
order by p.name, c.id;

-- name: GetPlatformConnection :one
select c.id, c.delivery_platform_id, p.name as platform_name,
       c.external_store_id, c.label, c.is_active, c.branch_id, c.menu_manager
from platform_connections c
join delivery_platforms p on p.id = c.delivery_platform_id
where c.id = $1;

-- name: CreatePlatformConnection :one
insert into platform_connections (delivery_platform_id, external_store_id, label)
values ($1, $2, $3)
returning id;

-- name: DeletePlatformConnection :execrows
-- :execrows para distinguir "se borró" de "no existía": el handler responde 404 en el segundo caso
-- en vez de fingir que hizo algo.
delete from platform_connections where id = $1;

-- name: UpsertPlatformConnection :one
-- Conectar una tienda desde la plataforma (spec 116). UNA sola sentencia y no buscar-y-luego-insertar:
-- con un doble toque, las dos peticiones no veían la fila y la segunda reventaba la llave única.
-- Reconectar una desconectada la reactiva con su sucursal, sus parejas y sus precios, y le pone el
-- nombre que tiene hoy en la plataforma. `xmax <> 0` es la forma de Postgres de decir «fue update».
insert into platform_connections (delivery_platform_id, external_store_id, label)
values ($1, $2, $3)
on conflict on constraint platform_connections_tienda
do update set is_active = true, label = excluded.label,
  -- Una tienda que se reconecta vuelve con su menú a cargo de la plataforma; la que ya estaba activa no cambia.
  menu_manager = case when platform_connections.is_active then platform_connections.menu_manager else 'platform' end
returning id, branch_id, (xmax <> 0)::boolean as reactivated;

-- name: SetPlatformConnectionActive :execrows
update platform_connections set is_active = $2 where id = $1;

-- name: CountPendingIncomingOrdersOfConnection :one
-- Pedidos por aceptar de una tienda: con alguno, no se desconecta (spec 116). Desconectada, ese
-- pedido ya no se podría aceptar ni rechazar desde aquí y el cliente se queda esperando.
-- Vencido no cuenta (domain.IsPending): Uber cancela solo el que nadie aceptó y no avisa, así que la
-- fila se queda `pendiente` para siempre. La hora la pone el servicio, como en ListPendingIncomingOrders.
select count(*) from platform_incoming_orders
 where connection_id = @connection_id and state = 'pendiente'
   and (decide_before is null or decide_before > @now::timestamptz);

-- name: StoreActiveInOtherCompany :one
-- ¿Otra empresa tiene activa esta tienda? Va contra la VISTA `candidatas_del_aviso`, que no pasa
-- por RLS (es de `gatobobah_webhook`): bajo RLS, la conexión de otra empresa no se ve y no habría
-- cómo saberlo. Solo devuelve sí o no: nada de la otra empresa sale de aquí.
select exists (
  select 1 from candidatas_del_aviso
   where platform_name = @platform_name and external_store_id = @external_store_id
     and is_active and company_id <> @company_id
)::boolean;

-- name: ConnectionBranchName :one
-- La sucursal de una tienda que ya existe en el POS, para decir a cuál se liga al reconectarla.
select b.name
  from platform_connections c
  join delivery_platforms p on p.id = c.delivery_platform_id
  join branches b on b.id = c.branch_id
 where p.name = @platform_name and c.external_store_id = @external_store_id;

-- name: GetDeliveryPlatformIDByName :one
select id from delivery_platforms where name = $1;

-- name: CurrentBranchName :one
-- La sucursal a la que se liga una tienda nueva: la misma que resuelve el alta (0076).
select name from branches where id = current_branch_id();

-- name: CountLinksOfConnection :one
-- Cuántas parejas se pierden al dar de baja la tienda. La pantalla lo dice ANTES de confirmar:
-- son decisiones manuales de una sesión completa y no se reconstruyen.
select count(*) from platform_item_links where connection_id = $1;

-- ---------------------------------------------------------------------------------------------
-- Lecturas
-- ---------------------------------------------------------------------------------------------

-- name: StartMenuRead :one
-- Falla con 23505 si ya hay una en curso para esa tienda: lo impide el índice único parcial de la
-- 0071, no el chequeo previo del servicio, que es dos statements y se puede colar entre ambos.
insert into platform_menu_reads (connection_id) values ($1) returning id, started_at;

-- name: FailStaleRunningReads :execrows
-- Cierra las lecturas que quedaron en curso porque el proceso se cayó a media descarga.
--
-- SIN ESTO NO HAY SALIDA: `HasRunningMenuRead` sigue viéndolas, cada intento futuro responde «ya
-- hay una lectura en curso», y la pantalla dice «se está leyendo» para siempre — solo se arregla
-- tocando la base a mano. Corre al arrancar y con la poda.
update platform_menu_reads
   set status = 'fallida', finished_at = now(), failure_kind = 'tiempo_agotado'
 where status = 'en_curso' and started_at < $1;

-- name: FinishMenuReadOK :exec
update platform_menu_reads
   set status = 'ok', finished_at = now(), item_count = $2
 where id = $1;

-- name: FailMenuRead :exec
-- `failure_kind` es una clase cerrada, nunca el mensaje de la plataforma: ahí cabe un secreto.
-- Solo la que sigue en curso: el apagado toma la lista de vivas y después las cierra, y una que
-- terminó bien entre las dos cosas no puede quedar como «falló» (spec 041).
update platform_menu_reads
   set status = 'fallida', finished_at = now(), failure_kind = $2
 where id = $1 and status = 'en_curso';

-- name: GetLastMenuRead :one
-- La última lectura de la conexión, EN CUALQUIER ESTADO. Es lo que permite distinguir los tres
-- casos que una pantalla mal hecha muestra igual: nunca leída (sin fila), fallida, y sin
-- diferencias. Devolver solo las 'ok' escondería una lectura rota detrás de una vieja buena.
select id, started_at, finished_at, status, item_count, failure_kind
from platform_menu_reads
where connection_id = $1
order by started_at desc
limit 1;

-- name: GetLastOKMenuRead :one
-- La última que sí sirvió, que es contra la que se compara y se empareja.
select id, started_at, finished_at, item_count
from platform_menu_reads
where connection_id = $1 and status = 'ok'
order by started_at desc
limit 1;

-- name: ListMenuReads :many
select id, started_at, finished_at, status, item_count, failure_kind
from platform_menu_reads
where connection_id = $1
order by started_at desc
limit $2;

-- name: HasRunningMenuRead :one
-- Dos lecturas simultáneas de la misma tienda gastan dos tokens para escribir la misma foto, y
-- Uber invalida el más viejo a partir del 101 en una hora.
select exists (
  select 1 from platform_menu_reads where connection_id = $1 and status = 'en_curso'
);

-- name: PruneMenuReads :execrows
-- Poda por retención. **Conserva SIEMPRE la más reciente de cada conexión**, sin importar su edad:
-- sin esa excepción, una tienda que nadie vuelve a leer se queda sin ninguna fila y la pantalla la
-- muestra igual que una que nunca se leyó — dos estados que FR-003 exige distinguir.
delete from platform_menu_reads r
where r.started_at < $1
  and r.id <> (
    select r2.id from platform_menu_reads r2
    where r2.connection_id = r.connection_id
    order by r2.started_at desc limit 1
  );

-- ---------------------------------------------------------------------------------------------
-- La foto
-- ---------------------------------------------------------------------------------------------

-- name: InsertMenuItem :exec
insert into platform_menu_items (read_id, external_id, kind, name, price_cents, available)
values ($1, $2, $3, $4, $5, $6);

-- name: ListMenuItemsOfRead :many
select external_id, kind, name, price_cents, available
from platform_menu_items
where read_id = $1 and kind = $2
order by name;

-- name: MenuItemExistsInRead :one
-- Sustituye a la FK que `platform_item_links` deliberadamente NO tiene. Sin esta validación se
-- puede guardar una pareja contra un id que no existe arriba: el PUT responde 200 y la pantalla
-- sigue diciendo «sin pareja», sin que nadie vea un error.
select exists (
  select 1 from platform_menu_items where read_id = $1 and external_id = $2 and kind = $3
);

-- ---------------------------------------------------------------------------------------------
-- Emparejamiento
-- ---------------------------------------------------------------------------------------------

-- name: ListItemLinks :many
-- `confirmed_at` viaja hasta la pantalla y no es adorno: sin él, «deshacer el último» tiene que
-- adivinar cuál fue, y la lista llega ordenada por NOMBRE. Adivinar ahí no falla ruidoso — deshace
-- otra pareja.
select external_id, kind, product_id, modifier_option_id, local_kind, confirmed_at, confirmed_by,
       is_capture_price, created_at
from platform_item_links
where connection_id = $1;

-- name: GetItemLink :one
-- Con qué está emparejado hoy ese item. Se consulta ANTES de escribir: el upsert pisa en silencio
-- una pareja confirmada, y eso es trabajo manual que no se reconstruye.
select external_id, kind, product_id, modifier_option_id, local_kind, confirmed_at, is_capture_price
from platform_item_links
where connection_id = $1 and external_id = $2;

-- name: UpsertItemLink :exec
-- Producto u opción según `local_kind` (0077): el `check` de la tabla exige exactamente uno.
insert into platform_item_links (connection_id, external_id, kind, product_id, modifier_option_id,
                                 local_kind, confirmed_at, confirmed_by, is_capture_price)
values (@connection_id, @external_id, @kind, sqlc.narg('product_id'), sqlc.narg('modifier_option_id'),
        @local_kind, now(), sqlc.narg('confirmed_by'), @is_capture_price)
on conflict (connection_id, external_id)
do update set product_id         = excluded.product_id,
              modifier_option_id = excluded.modifier_option_id,
              kind               = excluded.kind,
              local_kind         = excluded.local_kind,
              confirmed_at       = excluded.confirmed_at,
              confirmed_by       = excluded.confirmed_by,
              is_capture_price   = excluded.is_capture_price;

-- name: ListLinksOfTarget :many
-- Las parejas de la tienda que van al mismo producto u opción del POS: deciden si hace falta elegir
-- el precio de captura y a quién pasa cuando se quita la que lo daba.
select external_id, is_capture_price, created_at
from platform_item_links
where connection_id = @connection_id
  and (product_id = sqlc.narg('product_id') or modifier_option_id = sqlc.narg('modifier_option_id'));

-- name: ClearCapturePrice :exec
update platform_item_links set is_capture_price = false
where connection_id = @connection_id
  and (product_id = sqlc.narg('product_id') or modifier_option_id = sqlc.narg('modifier_option_id'));

-- name: SetCapturePrice :exec
update platform_item_links set is_capture_price = true
where connection_id = $1 and external_id = $2;

-- name: ConfirmItemLinkProposal :execrows
-- Confirma una propuesta del lote. `do nothing` si ya existe: dos personas confirmando a la vez
-- dejan la misma fila. :execrows para saber si ESTA escribió, y no reportar como confirmado lo que
-- ya estaba (quizá apuntando a otro producto).
insert into platform_item_links (connection_id, external_id, kind, product_id, modifier_option_id,
                                 local_kind, confirmed_at, confirmed_by, is_capture_price)
values (@connection_id, @external_id, @kind, sqlc.narg('product_id'), sqlc.narg('modifier_option_id'),
        @local_kind, now(), sqlc.narg('confirmed_by'), @is_capture_price)
on conflict (connection_id, external_id) do nothing;

-- name: ListItemExclusions :many
select external_id, kind, decided_at from platform_item_exclusions where connection_id = $1;

-- name: InsertItemExclusion :exec
insert into platform_item_exclusions (connection_id, external_id, kind, decided_by)
values ($1, $2, $3, $4)
on conflict (connection_id, external_id) do nothing;

-- name: DeleteItemExclusion :execrows
delete from platform_item_exclusions where connection_id = $1 and external_id = $2;

-- name: ListLocalExclusions :many
select product_id, modifier_option_id, decided_at from local_item_exclusions where connection_id = $1;

-- name: InsertLocalExclusion :exec
insert into local_item_exclusions (connection_id, product_id, modifier_option_id, decided_by)
values (@connection_id, sqlc.narg('product_id'), sqlc.narg('modifier_option_id'), @decided_by)
on conflict do nothing;

-- name: DeleteLocalExclusion :execrows
delete from local_item_exclusions
where connection_id = @connection_id
  and (product_id = sqlc.narg('product_id') or modifier_option_id = sqlc.narg('modifier_option_id'));

-- name: CountExclusionsOfConnection :one
-- Para el aviso antes de borrar la tienda: las decisiones también se pierden.
select (select count(*) from platform_item_exclusions e where e.connection_id = $1)
     + (select count(*) from local_item_exclusions l where l.connection_id = $1);

-- name: InsertPlatformPriceChange :exec
insert into platform_price_changes (read_id, external_id, name, product_id, modifier_option_id, old_price, new_price)
values (@read_id, @external_id, @name, sqlc.narg('product_id'), sqlc.narg('modifier_option_id'),
        sqlc.narg('old_price'), @new_price);

-- name: ListPlatformPriceChanges :many
select external_id, name, old_price, new_price from platform_price_changes where read_id = $1 order by name;

-- name: DeleteItemLink :execrows
delete from platform_item_links where connection_id = $1 and external_id = $2;

-- ---------------------------------------------------------------------------------------------
-- El lado del POS de la comparación
-- ---------------------------------------------------------------------------------------------

-- name: ListActiveProductsForCompare :many
-- Nombre y precio base de lo que el negocio vende hoy. El precio POR PLATAFORMA no sale de aquí:
-- se calcula con el markup y las excepciones, igual que en el menú del POS, para no duplicar esa
-- regla en dos lugares que se desincronizan.
-- La categoría viaja para distinguir dos productos con el mismo nombre al emparejar.
select p.id, p.name, p.price, c.name::text as category_name
from products p
join categories c on c.id = p.category_id
where p.is_active order by p.name;

-- name: ListActiveOptionsForCompare :many
-- `g.is_active` ADEMÁS de `o.is_active`, igual que la consulta que arma el menú del POS. Desactivar
-- el grupo entero es la forma normal de ocultar algo estacional sin tocar opción por opción; sin
-- este filtro, esas opciones se siguen reportando como vendidas y salen como diferencia contra un
-- menú que ya no las ofrece.
-- El grupo viaja para distinguir opciones repetidas: «Ranch Cremoso» existe en dos grupos, y sin
-- él el buscador muestra dos renglones idénticos y quien empareja elige al azar.
select o.id, o.name, o.price_delta, g.name::text as group_name
from modifier_options o
join modifier_groups g on g.id = o.group_id
where o.is_active and g.is_active
order by o.name;

-- name: GetPlatformUnpairedProduct :one
-- El producto genérico de la empresa DE LA SESIÓN (0077), creado si faltara. Filtra por la empresa
-- explícitamente y no deja el filtro a RLS: como owner (pruebas, scripts) RLS no aplica y un
-- `where system_kind = …` a secas devolvía el genérico de otra empresa, que la llave compuesta del
-- renglón rechaza con un pedido ya pagado esperando.
select ensure_platform_unpaired_product(nullif(current_setting('app.company_id', true), '')::bigint)::bigint;

-- name: EnsurePlatformUnpairedProduct :one
-- Al dar de alta una empresa: crea su categoría «Plataformas» y su producto genérico si faltan.
select ensure_platform_unpaired_product(@company_id::bigint)::bigint;
