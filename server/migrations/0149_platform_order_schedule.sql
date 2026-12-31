-- +goose Up
-- LA HORA DE UN PEDIDO PROGRAMADO: el rango en que Uber le prometió la entrega al cliente. Sin ella,
-- uno para las 5:15 que llega a las 4:34 se ve como uno normal y cocina lo prepara antes de tiempo.
--
-- Se guarda porque después no se recupera: Uber deja de mandarla cuando el pedido se completa
-- (principio VIII). Nullable: la API anterior sigue insertando sin ella durante la subida.
alter table platform_incoming_orders
  add column scheduled_from timestamptz,
  add column scheduled_to timestamptz,
  add constraint platform_incoming_orders_schedule_complete
    check ((scheduled_from is null) = (scheduled_to is null) and scheduled_to >= scheduled_from);

-- +goose Down
alter table platform_incoming_orders
  drop constraint platform_incoming_orders_schedule_complete,
  drop column scheduled_to,
  drop column scheduled_from;
