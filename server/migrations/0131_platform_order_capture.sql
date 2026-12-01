-- +goose Up

-- PEDIDOS DE PLATAFORMA A MANO (spec 100). Solo agrega:
--   * `platform_portal_total`: el total que dijo el portal de la plataforma al capturar. Es el hecho
--     que permite ver después que el POS cobró distinto de lo que dijo la plataforma sin volver al
--     portal; si no se guarda al cobrar, no se recupera (principio VIII).
--   * `discount_absorbed_by`: quién pagó el descuento, la tienda o la plataforma. Nulo = descuento de
--     mostrador, o «no se registró» en un pedido de plataforma anterior a esta migración: nadie lo lee
--     como «la tienda». Deja abierta la puerta «Promociones de plataforma» sin cruzarla.
--   * El permiso 42 `orders.correct_charges` (corregir lo cobrado en un pedido de plataforma), por
--     herencia solo al sugerido de administración.
--
-- LA API ANTERIOR SIGUE ESCRIBIENDO durante la subida sin conocer estas columnas. Por eso los checks
-- solo dicen qué valores caben, nunca reglas cruzadas con columnas que ella sí escribe: su
-- `SetOrderDiscount` a cero sobre un pedido con absorbente, o su `UpdateDraftHeader` (que reescribe
-- la cabecera entera) quitándole la plataforma a una cuenta marcada, chocarían con un check que
-- exigiera «con descuento» o «con plataforma» en la cuenta. Esas reglas viven en `domain`, y la API
-- nueva limpia las columnas en el mismo update. En `orders` sí cabe exigir plataforma: ninguna
-- consulta cambia `delivery_platform_id` después de crear el pedido.

set local lock_timeout = '3s';

-- Un solo `alter` por tabla: el ACCESS EXCLUSIVE se pide una vez. Si no se consigue en 3 s (una
-- transacción larga de la API vieja), la migración falla, la API nueva no arranca y la vieja sigue.
-- `not valid` + `validate` NO acorta ese candado: goose corre todo en una transacción y el escaneo del
-- `validate` ocurre con el candado tomado. Con ~600 pedidos dura milisegundos; en una tabla grande
-- habría que partir la migración.
alter table orders
  add column platform_portal_total numeric(10,2),
  add column discount_absorbed_by text,
  add constraint orders_platform_portal_total_shape
    check (platform_portal_total is null or (platform_portal_total >= 0 and delivery_platform_id is not null)) not valid,
  add constraint orders_discount_absorbed_by_value
    check (discount_absorbed_by is null or (discount_absorbed_by in ('store', 'platform') and delivery_platform_id is not null)) not valid;

alter table order_drafts
  add column platform_portal_total numeric(10,2),
  add column discount_absorbed_by text,
  add constraint order_drafts_platform_portal_total_value
    check (platform_portal_total is null or platform_portal_total >= 0) not valid,
  add constraint order_drafts_discount_absorbed_by_value
    check (discount_absorbed_by is null or discount_absorbed_by in ('store', 'platform')) not valid;

alter table orders validate constraint orders_platform_portal_total_shape;
alter table orders validate constraint orders_discount_absorbed_by_value;
alter table order_drafts validate constraint order_drafts_platform_portal_total_value;
alter table order_drafts validate constraint order_drafts_discount_absorbed_by_value;

-- Solo agrega filas: la API anterior ignora un permiso que no conoce. A los roles propios no se les
-- da: hasta hoy nadie podía corregir lo cobrado, así que nadie lo pierde.
insert into permissions (id, code, area) values (42, 'orders.correct_charges', 'orders');
insert into system_role_permissions (system_role_id, permission_id) values (1, 42);

-- +goose Down
-- Se niega si hay totales del portal o absorbentes guardados (bajar los tiraría, y son hechos del
-- momento del cobro que no se reconstruyen), o si una empresa le quitó el permiso a un rol.
-- +goose StatementBegin
do $$
begin
  if exists (select 1 from orders where platform_portal_total is not null or discount_absorbed_by is not null)
     or exists (select 1 from order_drafts where platform_portal_total is not null or discount_absorbed_by is not null) then
    raise exception 'hay totales del portal o absorbentes de descuento guardados: bajar los borraría';
  end if;
  if exists (select 1 from role_permission_overrides where permission_id = 42 and not granted) then
    raise exception 'una empresa le quitó orders.correct_charges a un rol: bajar borraría esa decisión';
  end if;
end $$;
-- +goose StatementEnd
delete from role_permission_overrides where permission_id = 42;
delete from system_role_permissions where permission_id = 42;
delete from permissions where id = 42;
alter table order_drafts drop column discount_absorbed_by, drop column platform_portal_total;
alter table orders drop column discount_absorbed_by, drop column platform_portal_total;
