-- +goose Up
-- EL AVISO DE ENTREGA SIN TIENDA SE RESUELVE POR SU PEDIDO (spec 111).
--
-- Uber manda `delivery.state_changed` con `meta.store_id` nulo y solo el id del pedido. Hasta aquí
-- el webhook sabía resolver la empresa por la tienda (`candidatas_del_aviso`, 0073); esta vista hace
-- lo mismo por el pedido: (pedido de allá) → (conexión, empresa). Con el mismo corte que la 0073:
--
--   - La vista es de `gatobobah_webhook` (sin login, sin bypass de RLS) y no trae ninguna llave ni
--     nada del pedido salvo su id de allá. Lo más que revela un `select` sin filtro es qué pedido de
--     la plataforma es de qué empresa. La llave se sigue leyendo después, con el tenant fijado.
--   - El rol recibe `select` SOLO sobre las tres columnas que la vista usa, no sobre la tabla: el
--     nombre del cliente, el total y el detalle crudo siguen fuera de su alcance aunque alguien
--     cambie la vista.
--
-- El índice va por `external_order_id` y NO empieza por `company_id`, a diferencia de la regla de
-- AGENTS.md: esta búsqueda corre como el dueño de la vista, cuya política no agrega el predicado de
-- empresa (la empresa es el resultado, no la entrada). Sin él, cada aviso recorre la tabla entera.
-- Sin `concurrently`: la tabla es chica (decenas de filas por día), como en la 0143.
--
-- SOLO AGREGA (principio IV): la API anterior no conoce la vista ni el índice.
set local lock_timeout = '3s';

grant select (connection_id, company_id, external_order_id) on platform_incoming_orders to gatobobah_webhook;

create policy webhook_resolves_order on platform_incoming_orders
  for select to gatobobah_webhook using (true);

create view order_notice_candidates as
  select c.connection_id, c.company_id, c.is_active, c.platform_name, i.external_order_id
    from platform_incoming_orders i
    join candidatas_del_aviso c
      on c.connection_id = i.connection_id and c.company_id = i.company_id;

alter view order_notice_candidates owner to gatobobah_webhook;
revoke all on order_notice_candidates from public;
grant select on order_notice_candidates to gatobobah_app;

create index platform_incoming_orders_external_order on platform_incoming_orders (external_order_id);

-- +goose Down
set local lock_timeout = '3s';

drop index if exists platform_incoming_orders_external_order;
-- La vista, su política y su grant, en orden inverso: una vista con dueño ajeno que sobreviva a un
-- rollback es un asa que salta RLS sin quien responda por ella.
drop view if exists order_notice_candidates;
drop policy if exists webhook_resolves_order on platform_incoming_orders;
revoke select (connection_id, company_id, external_order_id) on platform_incoming_orders from gatobobah_webhook;
