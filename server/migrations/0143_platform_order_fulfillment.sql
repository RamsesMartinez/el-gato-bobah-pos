-- +goose Up
-- EL AVISO DE «LISTO» Y EL SEGUIMIENTO DEL REPARTIDOR (spec 109).
--
-- El POS confirmaba a la plataforma que aceptaba un pedido y después no le decía nada: en la app
-- del cliente el pedido seguía «Preparando» con la comida ya entregada. Aquí se guarda, en la fila
-- del pedido entrante, el buzón de salida de ese aviso y el último estado conocido de la entrega.
--
-- SOLO AGREGA (principio IV): columnas nulables o con default constante. La API anterior, que corre
-- junto a la nueva durante la subida, nombra sus columnas en cada insert y no lee ninguna de éstas.
-- Las filas que ya existen quedan con todo en nulo: nadie les pide un «listo» por haber subido.
--
-- Tabla chica (decenas de pedidos por día): los checks la recorren bajo candado en milisegundos y el
-- índice va sin `concurrently`. El candado se acota para no esperar detrás de un aviso de plataforma.
set local lock_timeout = '3s';

-- `cancelled`: el pedido del POS se canceló después de pedido el aviso; ya no hay a quién avisar.
create type platform_ready_state as enum ('pending', 'sent', 'failed', 'unsupported', 'cancelled');
-- Los estados son del POS, no de Uber: la pantalla no cambia cuando se conecte otra plataforma.
create type platform_delivery_state as enum
  ('unassigned', 'to_pickup', 'at_pickup', 'to_dropoff', 'delivered', 'failed');

alter table platform_incoming_orders
  add column ready_state        platform_ready_state,
  add column ready_requested_at timestamptz,
  add column ready_sent_at      timestamptz,
  -- Se cuenta al RECLAMAR, no al desenlace: un proceso que muere a media llamada no reintenta sin tope.
  add column ready_attempts     smallint not null default 0,
  -- Próximo intento, y también el candado del reclamo y el cerco del desenlace.
  add column ready_next_at      timestamptz,
  add column delivery_state     platform_delivery_state,
  -- Cuándo cambió el estado por última vez. Con `ready_sent_at` deja medir cuánto espera una bolsa
  -- lista en el mostrador; es un hecho que no se reconstruye después (principio VIII).
  add column delivery_state_at  timestamptz,
  -- Dato personal: no sale en logs. El respaldo anónimo trunca esta tabla entera.
  add column courier_name       text,
  add column courier_vehicle    text,
  add column pickup_eta         timestamptz,
  -- Cuándo la consulta vio el pedido cancelado o rechazado en la plataforma estando aceptado aquí
  -- (medido en la tienda de prueba el 2026-12-10, sin aviso de por medio). Es constancia: el pedido
  -- del POS, su cobro y el inventario no se tocan por una lectura.
  add column platform_cancelled_at timestamptz,
  add column tracked_at         timestamptz,
  add column tracking_ended_at  timestamptz,

  add constraint platform_incoming_orders_ready_coherente
    check ((ready_state is null) = (ready_requested_at is null)),
  add constraint platform_incoming_orders_ready_enviado
    check (ready_state is null or (ready_state = 'sent') = (ready_sent_at is not null)),
  -- Un pendiente sin próximo intento nunca se reclama: quedaría atascado sin que nadie se entere.
  add constraint platform_incoming_orders_ready_pendiente_con_turno
    check (ready_state is distinct from 'pending' or ready_next_at is not null),
  add constraint platform_incoming_orders_ready_intentos
    check (ready_attempts >= 0),
  -- El intérprete recorta y vuelve nulo el vacío antes de guardar: esto es la segunda barrera.
  add constraint platform_incoming_orders_repartidor_acotado
    check (courier_name is null or char_length(courier_name) between 1 and 100),
  add constraint platform_incoming_orders_vehiculo_acotado
    check (courier_vehicle is null or char_length(courier_vehicle) between 1 and 200);

-- El proceso de fondo busca los avisos pendientes de una empresa: empieza por company_id porque RLS
-- agrega ese predicado a toda consulta. Los pendientes son un puñado; el índice no crece con el
-- histórico. El seguimiento no lleva índice propio: `tracked_at` cambia cada minuto y un índice
-- sobre él volvería no-HOT cada update; lo sirve el de (company_id, order_id) de la 0140.
create index platform_incoming_orders_ready_pending
  on platform_incoming_orders (company_id, ready_next_at)
  where ready_state = 'pending';

-- +goose Down
-- Pierde los avisos y el seguimiento guardados; el Up los vuelve a aceptar, así que no se niega.
drop index platform_incoming_orders_ready_pending;
alter table platform_incoming_orders
  drop column ready_state,
  drop column ready_requested_at,
  drop column ready_sent_at,
  drop column ready_attempts,
  drop column ready_next_at,
  drop column delivery_state,
  drop column delivery_state_at,
  drop column courier_name,
  drop column courier_vehicle,
  drop column pickup_eta,
  drop column platform_cancelled_at,
  drop column tracked_at,
  drop column tracking_ended_at;
drop type platform_delivery_state;
drop type platform_ready_state;
