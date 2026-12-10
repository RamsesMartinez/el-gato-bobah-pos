-- La liquidación de un pedido de plataforma: lo que dice el documento de pago que llega días
-- después de la venta.
--
-- NINGUNA de estas consultas toca un total de venta, un corte ni un arqueo, y no es casualidad: la
-- comisión es dinero que el negocio vendió y no recibió, pero restarla de una venta reescribiría lo
-- que el POS cobró. Son cifras hermanas y separadas, y así se piden.
--
-- Sin filtro de company_id: RLS lo agrega para el rol de la app.

-- name: UpsertSettlement :one
-- Registrar o RE-registrar la liquidación desde un documento corregido.
--
-- `on conflict (order_id) do update` y no un borra-e-inserta: la PK garantiza "a lo más una por
-- pedido" y el upsert lo resuelve en una sola instrucción, sin la ventana en la que el pedido se
-- queda sin liquidación. `captured_at` se REESCRIBE a propósito: lo que vale es la última lectura
-- del documento vigente, no la primera.
insert into platform_settlements (
  order_id, reported_gross, commission_amount, commission_pct,
  discount_total, discount_platform, withholdings, net_amount,
  payout_reference, document_ref, captured_by
) values (
  @order_id, @reported_gross, @commission_amount, sqlc.narg('commission_pct'),
  @discount_total, @discount_platform, @withholdings, @net_amount,
  sqlc.narg('payout_reference'), sqlc.narg('document_ref'), @captured_by
)
on conflict (order_id) do update set
  reported_gross    = excluded.reported_gross,
  commission_amount = excluded.commission_amount,
  commission_pct    = excluded.commission_pct,
  discount_total    = excluded.discount_total,
  discount_platform = excluded.discount_platform,
  withholdings      = excluded.withholdings,
  net_amount        = excluded.net_amount,
  payout_reference  = excluded.payout_reference,
  document_ref      = excluded.document_ref,
  captured_by       = excluded.captured_by,
  captured_at       = now()
returning *;

-- name: GetSettlement :one
-- Sin fila = "todavía no llega el documento". Es distinto de una liquidación en ceros, que es "la
-- plataforma no cobró nada", y por eso el que llama traduce el ErrNoRows a un 404 en vez de
-- devolver ceros: los dos casos se ven igual si se colapsan.
select ps.*, u.name as captured_by_name
from platform_settlements ps
left join users u on u.id = ps.captured_by
where ps.order_id = $1;

-- EL MISMO PREDICADO en la lista, su conteo y el resumen (spec 107; constitución III): si
-- divergieran, «24 pedidos» arriba y 27 renglones abajo, y nadie sabría cuál miente. Se editan juntos:
--   pedido de plataforma · en el periodo · de la plataforma pedida (o todas) · de la tienda pedida
--   (o todas, incluidos los capturados a mano) · no juntado con otro · ni cancelado ni reembolsado.
-- La tienda de un pedido es la de su pedido entrante; `order_id` no es único ahí, así que se busca
-- con `exists` (filtro) y con `distinct on` (nombre), nunca con una subconsulta escalar sin límite,
-- que tumbaría la lista entera con dos filas.

-- name: PlatformSettlementSummary :one
-- Las cifras de un periodo, en una consulta.
--
-- El `left join` es 1:1 (la PK de la liquidación es el order_id), así que aquí NO aplica la regla de
-- no unir dos 1:N: no hay filas que multiplicar. Los pedidos sin liquidación entran igual y su
-- ausencia se cuenta, que es lo que hace que las tres cifras declaren conjuntos distintos.
--
-- Canceladas y reembolsadas quedan fuera de lo VENDIDO por la misma regla que el resumen de Ventas:
-- son ingreso que no ocurrió. Su liquidación, si existiera, tampoco cuenta — no se puede haber
-- cobrado comisión de una venta que no pasó.
select
  count(*)::int                                                        as pedidos,
  coalesce(sum(o.total), 0)::numeric(12,2)                             as vendido,
  count(ps.order_id)::int                                              as liquidados,
  coalesce(sum(ps.commission_amount), 0)::numeric(12,2)                as comision,
  coalesce(sum(ps.withholdings), 0)::numeric(12,2)                     as retenciones,
  coalesce(sum(ps.net_amount), 0)::numeric(12,2)                       as neto,
  count(*) filter (where ps.order_id is null)::int                     as sin_liquidar,
  count(*) filter (where o.platform_order_ref is null)::int            as sin_folio
from orders o
left join platform_settlements ps on ps.order_id = o.id
where o.delivery_platform_id is not null
  and o.business_date between @desde and @hasta
  and (sqlc.narg('platform_id')::smallint is null or o.delivery_platform_id = sqlc.narg('platform_id'))
  and (sqlc.narg('connection_id')::bigint is null or exists (
        select 1 from platform_incoming_orders i
         where i.order_id = o.id and i.connection_id = sqlc.narg('connection_id')))
  and o.merged_into_order_id is null
  and o.status not in ('cancelada', 'reembolsada');

-- name: ListPlatformSettlements :many
select o.id, o.reference, o.business_date, o.opened_at, o.status, o.total, o.platform_order_ref,
       -- 0 / '' = capturado a mano, sin tienda. Con coalesce porque sqlc tipa no nulas las columnas de
       -- un left join a una subconsulta, y un NULL reventaría el scan de la lista entera (AGENTS.md §1).
       coalesce(st.connection_id, 0)::bigint as connection_id, coalesce(st.label, '')::text as store_label,
       (ps.order_id is not null)::bool as settled,
       ps.commission_amount, ps.net_amount
from orders o
left join platform_settlements ps on ps.order_id = o.id
-- La tienda: el primer pedido entrante de cada pedido. `distinct on` y no un join directo porque
-- `order_id` no es único ahí (dos filas multiplicarían el renglón).
left join (
  select distinct on (i.order_id) i.order_id, i.connection_id, c.label
    from platform_incoming_orders i
    join platform_connections c on c.id = i.connection_id and c.company_id = i.company_id
   where i.order_id is not null
   order by i.order_id, i.id
) st on st.order_id = o.id
where o.delivery_platform_id is not null
  and o.business_date between @desde and @hasta
  and o.delivery_platform_id = @platform_id::smallint
  and (sqlc.narg('connection_id')::bigint is null or exists (
        select 1 from platform_incoming_orders i
         where i.order_id = o.id and i.connection_id = sqlc.narg('connection_id')))
  and o.merged_into_order_id is null
  and o.status not in ('cancelada', 'reembolsada')
order by o.opened_at desc, o.id desc
limit @lim offset @off;

-- name: CountPlatformSettlements :one
select count(*)::int
from orders o
where o.delivery_platform_id is not null
  and o.business_date between @desde and @hasta
  and o.delivery_platform_id = @platform_id::smallint
  and (sqlc.narg('connection_id')::bigint is null or exists (
        select 1 from platform_incoming_orders i
         where i.order_id = o.id and i.connection_id = sqlc.narg('connection_id')))
  and o.merged_into_order_id is null
  and o.status not in ('cancelada', 'reembolsada');
