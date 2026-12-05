-- +goose NO TRANSACTION
-- +goose Up
-- La unicidad de la referencia, por empresa. Va en su propia migración y sin transacción porque
-- `create index concurrently` no corre dentro de una: un `create unique index` normal bloquearía las
-- escrituras de `orders` mientras recorre la tabla, con el mostrador vendiendo.
--
-- Es una RESTRICCIÓN con nombre y no un índice parcial: el insert la nombra en
-- `on conflict on constraint orders_reference_key do nothing` para reintentar con otro sufijo sin
-- silenciar ningún otro único (la idempotencia por `client_uuid`, el nombre por turno). sqlc no conoce
-- `orders.company_id` (0023, DDL dinámico) y no deja escribir la lista de columnas en el `on conflict`.
-- Los nulos no chocan entre sí, así que los pedidos anteriores conviven sin parcial.
create unique index concurrently if not exists orders_reference_key on orders (company_id, reference);

-- Adjuntar el índice ya construido es un cambio de catálogo de un instante. El timeout es de sesión
-- aquí (no hay transacción) y se devuelve al terminar: la conexión vuelve al pool.
set lock_timeout = '3s';
alter table orders add constraint orders_reference_key unique using index orders_reference_key;
reset lock_timeout;

-- +goose Down
alter table orders drop constraint if exists orders_reference_key;
drop index concurrently if exists orders_reference_key;
