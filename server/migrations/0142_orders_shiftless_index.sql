-- +goose NO TRANSACTION
-- +goose Up
-- Los pedidos tomados con la caja cerrada (spec 108) nacen sin turno, y se buscan por sucursal desde
-- el último cierre de su caja: al crear cada uno (para no repetir su nombre, bajo candado) y al abrir
-- caja (para reclamarlos). Sin índice, las dos consultas barren todo el historial de la sucursal.
--
-- Parcial sobre el turno nulo: son pocos (los de esta noche y los viejos de antes de la 0007), así que
-- pesa casi nada y no se toca en cada venta con turno. Empieza por company_id como todo índice de
-- `orders` (RLS agrega ese predicado). Concurrente y sin transacción, como la 0138: `orders` es la
-- tabla de cada venta y se construye con el mostrador vendiendo.
create index concurrently if not exists orders_shiftless_by_branch
  on orders (company_id, branch_id, opened_at)
  where register_session_id is null;

-- +goose Down
drop index concurrently if exists orders_shiftless_by_branch;
