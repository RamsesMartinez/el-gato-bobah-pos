-- El aviso de «listo» y el seguimiento del repartidor (spec 109). Las corre el proceso de fondo con
-- la conexión de UNA empresa (AcquireTenant): sin filtro de empresa, RLS lo agrega.
--
-- «El pedido entrante de un pedido» es la fila `aceptado` más reciente: `order_id` no es único en
-- platform_incoming_orders. El tablero (orders.sql) usa el mismo criterio.

-- name: RequestDuePlatformReady :execrows
-- Pide el aviso de los pedidos que ya no tienen nada que cocinar. Es un BARRIDO y no un paso de cada
-- entrega: así lo cubre cualquier camino que cierre el pedido, también la API anterior durante una
-- subida. `ready_state is null` dentro del update hace que dos procesos (o dos pasadas) lo pidan
-- una sola vez. La ventana (`since`) evita que al subir salga un aviso por cada pedido histórico.
update platform_incoming_orders i
   set ready_state = 'pending', ready_requested_at = @now::timestamptz, ready_next_at = @now::timestamptz
 where i.ready_state is null
   and i.state = 'aceptado'
   and i.id = (select i2.id from platform_incoming_orders i2
                where i2.order_id = i.order_id and i2.state = 'aceptado'
                order by i2.id desc limit 1)
   and exists (select 1 from orders o
                where o.id = i.order_id
                  and o.status::text = any(@statuses::text[])
                  and coalesce(o.completed_at, o.ready_at) >= @since::timestamptz);

-- name: ClaimDuePlatformReady :many
-- Reclama los avisos que tocan. `for update skip locked` en la subconsulta Y la condición repetida
-- afuera: sin la segunda, un proceso que esperó el candado de la fila la reclamaría otra vez sin
-- volver a mirar si ya no tocaba. Suma el intento y corre `ready_next_at` como candado (`lease_until`):
-- el valor que devuelve es el cerco con el que se escribe el desenlace.
-- `= any(array(...))` y no `in (select ...)`: con `in`, el planificador puede volver a ejecutar la
-- subconsulta por cada fila y, como `skip locked` salta lo que este mismo comando ya tomó, reclamar
-- TODOS los pendientes en vez del lote. Atendidos en serie, el candado de los últimos vencería antes
-- de mandarlos. El lote (5) por la llamada de 10 s cabe en el candado de 60 s.
-- Un pedido del POS cancelado no se reclama (y no tapa la fila: CloseCancelledPlatformReady lo cierra).
update platform_incoming_orders i
   set ready_attempts = i.ready_attempts + 1, ready_next_at = @lease_until::timestamptz
  from platform_connections c, delivery_platforms dp
 where i.id = any(array(select p.id from platform_incoming_orders p
                 where p.ready_state = 'pending' and p.ready_next_at <= @now::timestamptz
                   and not exists (select 1 from orders o where o.id = p.order_id and o.status = 'cancelada')
                 order by p.ready_next_at
                 limit 5
                 for update skip locked))
   and i.ready_state = 'pending' and i.ready_next_at <= @now::timestamptz
   and c.id = i.connection_id
   and dp.id = c.delivery_platform_id
   and not exists (select 1 from orders o where o.id = i.order_id and o.status = 'cancelada')
returning i.id, i.external_order_id, coalesce(i.display_id, '')::text as display_id,
          c.external_store_id, dp.name::text as platform_name, i.ready_attempts,
          i.ready_requested_at, i.ready_next_at;

-- name: FinishPlatformReady :execrows
-- Escribe el desenlace de un reclamo. El cerco (`claimed_next`) hace que una llamada lenta que
-- perdió el candado no pise lo que otro proceso ya escribió (un `sent` pisado por un `failed`
-- mandaría un correo falso). Cero filas = otro proceso ya lo resolvió.
update platform_incoming_orders
   set ready_state = @ready_state::platform_ready_state,
       ready_sent_at = case when @ready_state::platform_ready_state = 'sent' then @now::timestamptz end,
       ready_next_at = sqlc.narg(next_at)::timestamptz
 where id = @id and ready_state = 'pending' and ready_next_at = @claimed_next::timestamptz;

-- name: ClaimDueTracking :many
-- Reclama los pedidos cuyo seguimiento toca consultar: aceptados, con su pedido del POS vivo,
-- seguimiento sin terminar, recibidos hace menos de `placed_since` y no consultados desde
-- `tracked_before`. Mismo patrón de reclamo que el aviso; corre `tracked_at` para que otro proceso
-- no lo consulte en el mismo minuto.
update platform_incoming_orders i
   set tracked_at = @now::timestamptz
  from platform_connections c, delivery_platforms dp
 where i.id = any(array(select p.id from platform_incoming_orders p
                  join orders o on o.id = p.order_id
                 where p.state = 'aceptado' and p.tracking_ended_at is null
                   and p.placed_at >= @placed_since::timestamptz
                   and (p.tracked_at is null or p.tracked_at <= @tracked_before::timestamptz)
                   and o.status not in ('cancelada', 'reembolsada')
                   and p.id = (select i2.id from platform_incoming_orders i2
                                where i2.order_id = p.order_id and i2.state = 'aceptado'
                                order by i2.id desc limit 1)
                 order by p.id
                 limit 20
                 for update of p skip locked))
   and (i.tracked_at is null or i.tracked_at <= @tracked_before::timestamptz)
   and c.id = i.connection_id
   and dp.id = c.delivery_platform_id
returning i.id, i.external_order_id, coalesce(i.display_id, '')::text as display_id,
          c.external_store_id, dp.name::text as platform_name;

-- name: SaveTracking :exec
-- `delivery_state_at` se mueve solo si el estado cambió: en el SET, `delivery_state` es el valor
-- anterior.
update platform_incoming_orders
   set delivery_state_at = case
         when delivery_state is distinct from sqlc.narg(delivery_state)::platform_delivery_state
         then @now::timestamptz else delivery_state_at end,
       delivery_state = sqlc.narg(delivery_state)::platform_delivery_state,
       courier_name = sqlc.narg(courier_name)::text,
       courier_vehicle = sqlc.narg(courier_vehicle)::text,
       pickup_eta = sqlc.narg(pickup_eta)::timestamptz,
       tracking_ended_at = case when @ended::bool then @now::timestamptz end
 where id = @id and tracking_ended_at is null;

-- name: EndTracking :exec
-- La plataforma no da seguimiento (o ya no hay qué seguir): se deja de consultar.
update platform_incoming_orders set tracking_ended_at = @now::timestamptz where id = @id;

-- name: MarkPlatformCancelled :execrows
-- Constancia de que la plataforma tiene cancelado un pedido aceptado aquí (FR-014). Solo la primera
-- vez: el `is null` dentro del update es lo que hace que el correo salga una sola vez.
update platform_incoming_orders set platform_cancelled_at = @now::timestamptz
 where id = @id and platform_cancelled_at is null;

-- name: CloseCancelledPlatformReady :execrows
-- Cierra los avisos pendientes cuyo pedido del POS se canceló: ya no hay a quién avisar, y dejarlos
-- `pending` los dejaría primeros en la fila para siempre.
update platform_incoming_orders i
   set ready_state = 'cancelled', ready_next_at = null
 where i.ready_state = 'pending'
   and exists (select 1 from orders o where o.id = i.order_id and o.status = 'cancelada');

-- name: ApplyDeliveryNotice :execrows
-- El aviso `delivery.state_changed` (spec 111). Guarda el estado solo si cambió y si el aviso no es
-- más viejo que lo guardado: la plataforma no garantiza el orden, y un aviso atrasado no regresa la
-- tarjeta a «Sin repartidor». Va en el `where` y no en Go para que la consulta del seguimiento,
-- que escribe la misma fila, no se cuele entre leer y escribir. La consulta sigue de respaldo y no
-- se apaga aquí: un aviso perdido no deja la tarjeta congelada.
update platform_incoming_orders
   set delivery_state = @delivery_state::platform_delivery_state,
       delivery_state_at = @event_at::timestamptz
 where connection_id = @connection_id and external_order_id = @external_order_id
   and state = 'aceptado'
   and delivery_state is distinct from @delivery_state::platform_delivery_state
   and (delivery_state_at is null or delivery_state_at <= @event_at::timestamptz);
