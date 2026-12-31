-- Pricing (autoritativo en el servidor)

-- name: GetPricedProducts :many
-- sold_at_counter: sin fila «oculto» para Mostrador (spec 092). allow_oversell decide si la venta de
-- mostrador revisa existencia.
select p.id, p.name, p.price, p.current_cost, p.is_active, p.needs_prep, p.allow_oversell,
       (not exists (select 1 from product_channels pc join channels ch on ch.id = pc.channel_id
                     where pc.product_id = p.id and ch.code = 'pos' and pc.visibility = 'oculto'))::bool as sold_at_counter
from products p where p.id = any($1::bigint[]);

-- name: GetPricedOptions :many
-- max_per_line viaja porque el servidor lo valida: es el tope de veces que una opción puede ir en
-- la misma línea, y desde que la pantalla deja pedir dos salsas del mismo sabor deja de ser un
-- valor que nadie ejercía.
select mo.id, mo.group_id, mo.name, mo.price_delta, mo.current_cost, mo.max_per_line, mg.name as group_title
from modifier_options mo
join modifier_groups mg on mg.id = mo.group_id
where mo.id = any($1::bigint[]);

-- name: GetProductModifierGroups :many
-- Los grupos de extras que admite cada producto: una opción de otro grupo no es extra suyo, aunque
-- exista en el menú (domain.BuildOrder la rechaza).
select product_id, group_id from product_modifier_groups where product_id = any($1::bigint[]);

-- Creación

-- name: GetOrderIDByClientUUID :one
select id from orders where client_uuid = $1;

-- name: CreateOrder :one
-- status y completed_at los decide quien llama: un pedido que se cobra y se entrega en el mismo
-- acto —el refresco de mostrador— nace entregado y nunca pasa por el tablero. El resto nace abierto.
--
-- El trío del folio de plataforma viaja COMPLETO desde el servicio, no se deriva aquí: el esquema
-- tiene un check todo-o-nada, y armar dos de los tres en SQL dejaría el tercero decidiéndose en un
-- lugar distinto del que valida.
--
-- El descuento entra AQUÍ y no en un update posterior: un pedido que nace sin su descuento y lo
-- recibe un instante después existe, aunque sea por milisegundos, con un total que nadie cobró —y
-- es el total que vería una lectura concurrente del tablero.
--
-- Su rastro va con `case`: la columna exige autor solo cuando hay monto (check
-- `orders_descuento_con_rastro`), y un pedido sin descuento no tiene a quién responsabilizar.
insert into orders (client_uuid, business_date, daily_number, service_type, delivery_platform_id,
                    customer_name, notes, register_session_id, opened_by, subtotal, total, delivery_fee,
                    folio_name, status, completed_at,
                    platform_order_ref, platform_ref_set_by, platform_ref_set_at,
                    discount_total, discount_set_by, discount_set_at, branch_id,
                    platform_portal_total, discount_absorbed_by, reference, without_register)
values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,@folio_name,
        @status, case when @status::order_status = 'entregada' then now() end,
        sqlc.narg('platform_order_ref'), sqlc.narg('platform_ref_set_by'), sqlc.narg('platform_ref_set_at'),
        @discount_total, case when @discount_total::numeric > 0 then @discount_set_by::bigint end,
        case when @discount_total::numeric > 0 then now() end,
        -- Nulo = la de la caja del turno, o la única de la empresa (trigger de 0076). Solo la manda
        -- el pedido de plataforma, cuya sucursal es la de su tienda.
        sqlc.narg('branch_id'),
        -- Spec 100: lo que dijo el portal y quién pagó la promoción, desde la cuenta.
        sqlc.narg('platform_portal_total'), sqlc.narg('discount_absorbed_by'),
        -- Spec 104: la referencia la arma `domain.NewOrderReference`. Si el sufijo choca con otra
        -- referencia de la empresa no se inserta nada (sin fila de vuelta) y el servicio reintenta con
        -- otro; el árbitro es SOLO ese único, así que un reenvío con el mismo `client_uuid` sigue
        -- tronando como siempre y no se confunde con un choque de referencia.
        @reference,
        -- Spec 110: tomado mientras el negocio cobra sin abrir caja; no entra a ningún corte.
        @without_register::boolean)
on conflict on constraint orders_reference_key do nothing
returning *;

-- name: OrderBranchCode :one
-- El código de la sucursal con la que va a nacer el pedido, para armar su referencia ANTES del
-- insert. Misma regla que el trigger `fill_order_branch_id` (0076): la sucursal explícita (pedido de
-- plataforma, la de su tienda), si no la de la caja del turno, si no la única de la empresa. Sin
-- filtro de empresa: RLS lo pone, y una sucursal o turno ajenos no devuelven fila.
select b.code::text
from branches b
where b.id = coalesce(
  sqlc.narg('branch_id')::bigint,
  (select r.branch_id from register_sessions s join cash_registers r on r.id = s.register_id
    where s.id = sqlc.narg('session_id')::bigint),
  current_branch_id());

-- name: LockSessionFolioNames :exec
-- Serializa la elección del nombre del pedido dentro de un turno (spec 104). Antes la serializaba el
-- candado de fila de `folio_counters`, que la versión nueva ya no escribe. Candado de transacción y
-- no `for update` sobre el turno: crear un pedido ya toma esa fila `for share`, y subirla a `update`
-- en dos transacciones a la vez es un deadlock. Se toma SIEMPRE después del `for share`.
select pg_advisory_xact_lock(hashtextextended('folio:' || sqlc.arg(session_id)::bigint, 0));

-- name: FindOrderByPlatformRef :one
-- ¿Qué pedido tiene ya ese folio? Es lo que convierte un "conflicto" genérico en un mensaje que
-- nombra el pedido, para que el operador no busque a ciegas entre las ventas del día con el
-- repartidor enfrente.
--
-- Sin filtro de empresa: RLS lo agrega, y el índice único que respalda esto va por
-- (company_id, delivery_platform_id, platform_order_ref).
select o.id, o.daily_number, o.reference, o.folio_name, o.business_date, dp.name as platform
from orders o
left join delivery_platforms dp on dp.id = o.delivery_platform_id
where o.delivery_platform_id = $1 and o.platform_order_ref = $2;

-- name: SetPlatformRef :one
-- Escribir o corregir el folio de un pedido que ya existe, incluido uno cobrado o de un arqueo
-- cerrado. Toca EXACTAMENTE cuatro columnas y ninguna de dinero: es lo que hace que ninguna cifra
-- de venta, corte ni arqueo se mueva.
--
-- No hay camino para BORRARLO: el folio es el único dato irrecuperable de esta feature, y corregir
-- un dedazo es sobrescribir, no vaciar.
update orders
   set platform_order_ref  = @platform_order_ref,
       platform_ref_set_by = @platform_ref_set_by,
       platform_ref_set_at = now(),
       updated_at          = now()
 where id = @id and delivery_platform_id is not null
returning id, platform_order_ref, delivery_platform_id;

-- name: CreateOrderLine :one
insert into order_lines (order_id, product_id, product_name, quantity, unit_price,
                         modifiers_total, unit_cost, line_total, notes, delivered_qty, allergy)
values ($1,$2,$3,$4,$5,$6,$7,$8,$9,
        case when sqlc.arg(nace_entregada)::boolean then $4::numeric else 0::numeric end,
        sqlc.narg('allergy'))
returning id;

-- name: CreateOrderLineModifier :exec
insert into order_line_modifiers (order_line_id, modifier_option_id, group_title, option_name,
                                  quantity, price_delta, unit_cost)
values ($1,$2,$3,$4,$5,$6,$7);

-- name: CreateOrderPayment :exec
insert into order_payments (order_id, payment_method_id, amount, tip_amount, register_session_id, received_by, reference, client_uuid)
values ($1,$2,$3,$4,$5,$6,$7,$8);

-- name: GetOrderPaymentByClientUUID :one
-- ¿Este cobro exacto ya entró, y sobre qué pedido? Es la red que el cobro dividido necesita: dos
-- mitades iguales son indistinguibles entre sí, así que sin la llave del cliente el reenvío de la
-- primera pasa todas las validaciones y deja el pedido saldado con una sola mitad cobrada.
--
-- Devuelve la CARGA del pago, no un booleano. Un no-op solo es inocuo si la llamada es idéntica:
-- si el pago entró y su respuesta se perdió, el operador puede cambiar el método —"la terminal no
-- jaló, me paga en efectivo"— y volver a tocar. Dando eso por reintento, la pantalla canta cobrado,
-- el operador mete los billetes al cajón, y el corte cierra esperando la tarjeta que nunca llegó y
-- sin esperar el efectivo que sí está. Descuadre en los dos métodos a la vez.
--
-- Sin filtro de empresa: RLS lo agrega, y el índice único que respalda esto va por
-- (company_id, client_uuid).
select id, order_id, payment_method_id, amount, tip_amount
from order_payments where client_uuid = $1;

-- Board / detalle

-- name: ListActiveOrders :many
select o.id, o.daily_number, o.reference, o.folio_name, o.status, o.service_type, o.delivery_platform_id,
       o.customer_name, o.total, o.currency, o.refund_amount, o.written_off_amount,
       o.opened_at, o.ready_at, o.notes,
       coalesce(pi.display_id, '')::text as platform_display_id,
       pi.delivery_state, pi.courier_name, pi.courier_vehicle, pi.pickup_eta, pi.platform_cancelled_at,
       pi.scheduled_from, pi.scheduled_to,
       coalesce(pi.state = 'aceptado', false)::boolean as accepted_by_api,
       coalesce((select dp.name from delivery_platforms dp where dp.id = o.delivery_platform_id), '')::text as platform_name,
       coalesce((select sum(amount) from order_payments p where p.order_id = o.id and p.bounced_at is null), 0)::numeric(10,2) as paid,
       (select count(*) from order_lines l
         where l.order_id = o.id and l.cancelled_at is null)::int as lineas_vivas,
       (select count(*) from order_lines l
         where l.order_id = o.id and l.cancelled_at is null and l.delivered_qty >= l.quantity)::int as lineas_entregadas
from orders o
-- El pedido entrante del pedido (spec 109): el más reciente (`order_id` no es único; antes era un
-- `limit 1` sin orden). Sin filtrar el estado: un entrante `cancelado` con pedido sigue dando su
-- número. El seguimiento solo existe en los `aceptado`. `limit 1`: no multiplica filas.
left join lateral (select i.display_id, i.delivery_state, i.courier_name, i.courier_vehicle, i.pickup_eta,
                          i.platform_cancelled_at, i.state,
                          i.scheduled_from, i.scheduled_to
                     from platform_incoming_orders i
                    where i.order_id = o.id
                    order by i.id desc limit 1) pi on true
where o.status in ('abierta','lista')
order by o.opened_at;

-- name: GetOrder :one
select * from orders where id = $1;

-- name: ListOrderLines :many
select id, product_id, product_name, quantity, unit_price, modifiers_total, line_total, notes,
       delivered_qty, cancelled_at, allergy
from order_lines where order_id = $1 order by id;

-- name: ListOrderLineModifiers :many
select olm.order_line_id, olm.group_title, olm.option_name, olm.quantity, olm.price_delta
from order_line_modifiers olm
join order_lines ol on ol.id = olm.order_line_id
where ol.order_id = $1
order by olm.id;

-- name: ListOrderPayments :many
select id, payment_method_id, amount, tip_amount, created_at from order_payments where order_id = $1 and bounced_at is null;

-- name: RecentModifierPicks :many
-- Histórico de opciones elegidas por producto/grupo, para defaults contextuales.
-- Excluye canceladas y limita la ventana (el decaimiento por recencia hace irrelevante lo viejo).
select ol.product_id, mo.group_id, olm.modifier_option_id::bigint as option_id, ol.created_at
from order_line_modifiers olm
join order_lines ol on ol.id = olm.order_line_id
join modifier_options mo on mo.id = olm.modifier_option_id
join orders o on o.id = ol.order_id
where o.status <> 'cancelada'
  and ol.created_at >= now() - interval '90 days';

-- name: SetOrderStatus :exec
update orders set status = $2,
  ready_at = case when $2 = 'lista'::order_status then now() else ready_at end,
  completed_at = case when $2 = 'entregada'::order_status then now() else completed_at end
where id = $1;

-- name: ListDeliveredToday :many
-- Órdenes entregadas del día (para la sección de reembolsos del tablero). Acotada a la
-- fecha de negocio para no arrastrar todo el histórico.
select o.id, o.daily_number, o.reference, o.folio_name, o.status, o.service_type, o.delivery_platform_id,
       o.customer_name, o.total, o.currency, o.refund_amount, o.written_off_amount,
       o.opened_at, o.ready_at,
       coalesce(pi.display_id, '')::text as platform_display_id,
       pi.delivery_state, pi.courier_name, pi.courier_vehicle, pi.pickup_eta, pi.platform_cancelled_at,
       coalesce((select dp.name from delivery_platforms dp where dp.id = o.delivery_platform_id), '')::text as platform_name,
       coalesce((select sum(amount) from order_payments p where p.order_id = o.id and p.bounced_at is null), 0)::numeric(10,2) as paid,
       (select count(*) from order_lines l
         where l.order_id = o.id and l.cancelled_at is null)::int as lineas_vivas,
       (select count(*) from order_lines l
         where l.order_id = o.id and l.cancelled_at is null and l.delivered_qty >= l.quantity)::int as lineas_entregadas
from orders o
-- El pedido entrante del pedido (spec 109): el más reciente (`order_id` no es único; antes era un
-- `limit 1` sin orden). Sin filtrar el estado: un entrante `cancelado` con pedido sigue dando su
-- número. El seguimiento solo existe en los `aceptado`. `limit 1`: no multiplica filas.
left join lateral (select i.display_id, i.delivery_state, i.courier_name, i.courier_vehicle, i.pickup_eta,
                          i.platform_cancelled_at
                     from platform_incoming_orders i
                    where i.order_id = o.id
                    order by i.id desc limit 1) pi on true
-- Desde un INSTANTE, y mirando cuándo se COMPLETÓ.
--
-- Filtraba `business_date = <hoy según el reloj del servidor>`, que corre en UTC: en México la
-- medianoche UTC cae a las 18:00 locales, así que la lista se vaciaba a media hora pico con los
-- pedidos del día todavía frescos. Ahora el instante lo decide el negocio.
--
-- Y por `completed_at`, no por `opened_at`: lo que decide si un entregado pertenece a la ventana
-- visible es cuándo se completó. Un pedido levantado a las 23:50 y entregado a las 00:05 quedaba
-- fuera justo cuando se vuelve accionable — recién entregado y candidato a reembolso. El `order by`
-- de esta misma consulta ya usaba `completed_at`: el filtro miraba una columna y el orden otra.
where o.status = 'entregada' and o.completed_at >= $1
order by o.completed_at desc nulls last, o.id desc;

-- name: RefundOrder :exec
-- Devolución de una orden entregada: la marca 'reembolsada' (pérdida). Sin restock.
update orders set status = 'reembolsada', refunded_at = now(),
  refunded_by = $2, refund_reason = $3, refund_amount = $4
where id = $1;

-- name: CancelOrder :exec
update orders set status = 'cancelada', cancelled_at = now(), cancelled_by = $2, cancel_reason = $3
where id = $1;

-- name: RestockCancelledOrder :exec
-- Repone el stock de una orden cancelada que no consta de qué renglón salió: los movimientos sin
-- renglón, anteriores a 0060. Lo NETO, venta menos lo ya repuesto.
--
-- Los movimientos CON renglón ya no pasan por aquí (spec 031, D11): cancelar el pedido completo
-- repone renglón por renglón con la MISMA regla que quitar uno (domain.ReponeInventario), así que lo
-- que se prepara y ya salió a cocina no vuelve. Antes esta consulta revertía todo renglón vivo, y un
-- frappé ya preparado devolvía su leche y su té al almacén si se cancelaba el pedido, pero no si se
-- quitaba el renglón: el mismo hecho, dos inventarios.
--
-- Repone al almacén del que salió (spec 094, FR-011), no al de venta de hoy: si cambió cuál es, lo
-- vendido antes volvería a otro lugar y el primero quedaría descontado para siempre.
insert into stock_movements (item_type, ingredient_id, product_id, movement_type, quantity, order_id, order_line_id, user_id, reason,
                             modifier_option_id, component_of_product_id, warehouse_id)
--
-- La merma esperada vuelve como merma_esperada (spec 096): como cancelación, el reporte contra ventas
-- leería venta negativa y la merma real un consumo negativo. Por eso se agrupa también por su clase.
select sm.item_type, sm.ingredient_id, sm.product_id,
       (case when sm.movement_type = 'merma_esperada' then 'merma_esperada' else 'cancelacion' end)::stock_movement_type,
       -sum(sm.quantity), sm.order_id, null,
       sqlc.arg(actor_id), 'cancelación de orden', sm.modifier_option_id, sm.component_of_product_id, sm.warehouse_id
from stock_movements sm
where sm.order_id = sqlc.arg(oid) and sm.movement_type in ('venta', 'cancelacion', 'merma_esperada')
  and sm.order_line_id is null
group by sm.item_type, sm.ingredient_id, sm.product_id, sm.order_id,
         sm.modifier_option_id, sm.component_of_product_id, sm.warehouse_id,
         (sm.movement_type = 'merma_esperada')
having sum(sm.quantity) <> 0;

-- name: RecalcOrderTotals :exec
-- Recalcula el total del pedido desde SUS renglones, después de agregarle más.
--
-- Se suma en la base y no en Go a propósito: los renglones ya guardados son la verdad, y volver a
-- calcularlos desde el comando obligaría a traerlos, re-precisarlos con la lista de precios de HOY
-- —que puede haber cambiado— y reescribirlos. Un pedido de ayer cambiaría de precio por agregarle
-- un café.
--
-- El envío no se toca: se decidió al crear el pedido y agregar renglones no lo cambia.
--
-- El DESCUENTO tampoco se recalcula, y esa es la razón de guardarlo en pesos y no como porcentaje:
-- es lo que una persona decidió descontar, no una fórmula viva. Si se recalculara, agregarle un
-- café a la cuenta cambiaría el descuento sin que nadie lo pidiera, y el ticket que el cliente ya
-- tiene en la mano dejaría de cuadrar.
--
-- `greatest(..., 0)` es el piso: cancelar renglones puede dejar el subtotal por debajo de un
-- descuento ya capturado, y un total negativo sería devolver dinero que nadie autorizó. Lo que se
-- recorta es el TOTAL; el descuento registrado se queda, porque es un hecho.
update orders o
set subtotal = coalesce((select sum(ol.line_total) from order_lines ol
                          where ol.order_id = o.id and ol.cancelled_at is null), 0),
    total    = greatest(coalesce((select sum(ol.line_total) from order_lines ol
                          where ol.order_id = o.id and ol.cancelled_at is null), 0)
                        - o.discount_total, 0) + o.delivery_fee,
    updated_at = now()
where o.id = $1;

-- name: GetOrderParaDescuento :one
-- El pedido al que se le va a cambiar el descuento, BLOQUEADO.
--
-- El `for update` no es ceremonia: sin él, el tope "descuento ≤ subtotal" se valida contra un
-- subtotal que otra estación ya movió al agregar renglones, o se pisa un total que un cobro
-- paralelo acaba de dar por saldado. Es el mismo motivo por el que existe `GetOrderForUpdate`.
--
-- Trae lo pagado porque de eso depende si el cambio se permite: un pedido ya cobrado por completo
-- no admite mover su total, que es contra lo que se registraron esos pagos.
select o.id, o.status, o.subtotal, o.discount_total, o.delivery_fee, o.total,
       coalesce((select sum(p.amount) from order_payments p where p.order_id = o.id and p.bounced_at is null), 0)::numeric(10,2) as paid
from orders o
where o.id = $1
for update;

-- name: SetOrderDiscount :exec
-- Escribe el descuento y recalcula el total en la MISMA sentencia.
--
-- Juntos a propósito: son la misma decisión, y partirlos deja una ventana en la que el descuento ya
-- está guardado y el total todavía no lo refleja — que es exactamente lo que leería el tablero.
--
-- Quitar el descuento (monto 0) limpia el rastro: el check `orders_descuento_con_rastro` exige que
-- un descuento positivo tenga autor y que un cero no lo tenga, así que olvidar esta limpieza falla
-- ruidoso en Postgres en vez de dejar un autor colgado de un descuento que ya no existe.
update orders o
set discount_total = @descuento,
    -- Un descuento puesto así es de mostrador (spec 100): si el pedido traía una promoción con quién
    -- la absorbe, deja de serlo.
    discount_absorbed_by = null,
    discount_set_by = case when @descuento::numeric > 0 then @quien::bigint end,
    discount_set_at = case when @descuento::numeric > 0 then now() end,
    total = greatest(o.subtotal - @descuento::numeric, 0) + o.delivery_fee,
    updated_at = now()
where o.id = $1;

-- name: GetOrderForUpdate :one
-- El pedido al que se le va a agregar, bloqueado dentro de la transacción: dos meseros agregando a
-- la misma cuenta al mismo tiempo recalcularían el total sobre el estado viejo y uno de los dos
-- agregados desaparecería del importe.
select id, status, service_type, delivery_platform_id, total, written_off_amount, branch_id
from orders where id = $1
for update;

-- name: ListLinesForDelivery :many
-- Lo mínimo para razonar sobre la entrega de un pedido: ni precio ni producto, porque entregar no
-- mueve dinero. `for update` porque de esto cuelga el cierre automático del pedido, y dos personas
-- marcando renglones a la vez podrían dejarlo abierto con todo entregado.
select id, quantity, delivered_qty, cancelled_at
from order_lines
where order_id = $1
order by id
for update;

-- name: DeliverOrderLine :execrows
-- Suma a lo ya entregado de un renglón. El tope contra `quantity` lo repite aquí la base aunque el
-- dominio ya lo validó: entre validar y escribir cabe otra transacción entregando lo mismo, y el
-- resultado sería un renglón con más entregado de lo que se pidió.
update order_lines
   set delivered_qty = delivered_qty + sqlc.arg(cantidad)::numeric
 where id = sqlc.arg(line_id)
   and order_id = sqlc.arg(order_id)
   and cancelled_at is null
   and delivered_qty + sqlc.arg(cantidad)::numeric <= quantity;

-- name: DeliverAllOrderLines :exec
-- "Entregar todo": el camino de un tap, que es el caso común. Lo cancelado se queda como está.
update order_lines
   set delivered_qty = quantity
 where order_id = $1 and cancelled_at is null;

-- name: CountLinesPendingDelivery :one
-- Cuántos productos vivos le faltan al pedido. Alimenta la guardia del cierre de caja y el resumen
-- del tablero sin traerse los renglones.
select count(*) from order_lines
where order_id = $1 and cancelled_at is null and delivered_qty < quantity;

-- name: FolioNamesUsedInSession :many
-- Los nombres ya repartidos EN ESTE TURNO, para no repetir uno cuando la pantalla propone el suyo.
--
-- Se lee después de `LockSessionFolioNames`, en la misma transacción: dos ventas del mismo turno no
-- pueden estar aquí a la vez.
--
-- Un turno muy largo puede repartir más pedidos que nombres tiene la lista. No es un problema
-- nuevo ni rompe nada: `DisponiblesDeLaBolsa` ya devuelve los repetidos antes que dejar un pedido
-- sin con qué cantarse, igual que hacía un día con más de cien ventas.
select folio_name from orders
where register_session_id = $1 and folio_name is not null;

-- name: ListLinesOfActiveOrders :many
-- Los renglones de TODOS los pedidos del tablero, en una consulta.
--
-- El tablero los muestra desplegados —lo que falta por entregar es lo que el operador vino a leer,
-- no algo que deba destapar con un tap—, y pedirlos pedido por pedido serían N peticiones en cada
-- refresco de una pantalla que se refresca sola cada diez segundos.
select l.id, l.order_id, l.product_name, l.quantity, l.delivered_qty, l.notes,
       (l.enviado_a_cocina_at is not null)::boolean as enviado_a_cocina, l.allergy
from order_lines l
join orders o on o.id = l.order_id
where o.status in ('abierta','lista') and l.cancelled_at is null
order by l.order_id, l.id;

-- name: ListModifiersOfActiveOrders :many
-- Los modificadores de esos renglones. En una cocina "Alitas" y "Alitas BBQ" son platillos
-- distintos, así que sin esto el tablero no alcanza a reemplazar la libreta.
select olm.order_line_id, olm.option_name, olm.quantity
from order_line_modifiers olm
join order_lines l on l.id = olm.order_line_id
join orders o on o.id = l.order_id
where o.status in ('abierta','lista') and l.cancelled_at is null
order by olm.order_line_id, olm.id;

-- name: SumOrderPayments :one
-- Solo pagos vivos: un pago rebotado (spec 102) no es dinero del pedido. Toda suma POR PEDIDO lleva
-- `bounced_at is null`; las de un día o un turno no, porque el pago sigue contado donde ocurrió.
-- Lo ya cobrado de un pedido, y la propina ya registrada. Se lee dentro de la tx del cobro y con el
-- pedido bloqueado, que es lo que impide que dos cajeros cobrando a la vez registren cada uno el
-- total completo.
--
-- La propina viaja en la misma pasada porque su tope es ACUMULADO: se topa cada cobro por separado
-- y tres pagos de $250 de propina sobre una cuenta de $250 pasan los tres, con el cajón esperando
-- $750 que nadie dejó.
select coalesce(sum(amount), 0)::numeric(10,2) as pagado,
       coalesce(sum(tip_amount), 0)::numeric(10,2) as propina
from order_payments where order_id = $1 and bounced_at is null;

-- name: ListLiveOrders :many
-- Los pedidos de la fila de cuentas del POS (spec 030): los que siguen en cocina, de cualquier fecha,
-- y los entregados que todavía deben dinero desde `since`.
--
-- Es la UNIÓN de dos conjuntos, y confundirlos ya costó una vez: el pedido ya cobrado que sigue en
-- cocina es al que el cliente le pide algo más, y el ENTREGADO sin cobrar es el pendiente caro — el
-- cliente ya se fue. Cancelada y reembolsada quedan fuera: su dinero ya se decidió.
--
-- Lo pagado se calcula UNA vez, con un lateral, y se reusa en el select y en el where.
--
-- ponytail: `since` es la ventana de la deuda. La fila, que cada tableta pide cada 30 s, la acota a
-- 90 días (techo medido en accounts_live_perf_test: ~6 ms con 30 mil pedidos); la hoja «+N» y el
-- cierre de caja la piden desde el principio de los tiempos, y ese modo crece lineal con el
-- histórico (~21 ms con 30 mil). Camino de subida: `orders.owes` mantenida por trigger sobre
-- order_payments y orders.total, con índice parcial; se rellena desde order_payments al mismo costo
-- que hoy. Partirla en UNION ALL de las dos ramas se midió y fue más lenta (~22 ms): la rama de
-- cocina no puede acotar por fecha y Postgres la lee por el índice de empresa de todos modos.
select o.id, o.daily_number, o.reference, o.folio_name, o.status, o.service_type, o.delivery_platform_id,
       o.customer_name, o.total, o.opened_at, o.updated_at, o.business_date, o.written_off_amount,
       pagos.paid::numeric(10,2) as paid,
       (select count(*) from order_lines l where l.order_id = o.id and l.cancelled_at is null)::int as renglones
from orders o
left join lateral (
  select coalesce(sum(p.amount), 0) as paid from order_payments p where p.order_id = o.id and p.bounced_at is null
) pagos on true
where o.status not in ('cancelada', 'reembolsada')
  -- Redundante a propósito, y no se puede quitar. El OR de abajo referencia `pagos.paid`, que sale
  -- del lateral, así que Postgres no lo puede empujar al scan de `orders`: sin este predicado
  -- calculaba los pagos de CADA pedido histórico antes de descartarlo (medido: 175 ms y 90 mil
  -- buffers con 30 mil pedidos). Los dos `since` se mueven juntos.
  and (o.status in ('abierta', 'lista') or o.business_date >= @since::date)
  and (
    -- SIN filtro de fecha en los que siguen en curso: un pedido abierto se ve hasta que alguien lo
    -- cierre. Un pedido que nadie ve es un pedido que nadie cierra.
    o.status in ('abierta', 'lista')
    -- El centavo de tolerancia es el MISMO de `domain.PedidoSaldado`, y tiene que moverse con él.
    -- Lo dado por perdido («cancelar lo que falta», 2026-10-09) deja de deberse.
    or (o.total - o.written_off_amount - pagos.paid > 0.01 and o.business_date >= @since::date)
  )
order by o.opened_at;

-- name: GetOrdersForAccounts :many
-- Los pedidos que la fila tiene que mostrar aunque ya no estén vivos: los cerrados que conservan una
-- «Nuevo» viva (research R-9). Sin esto lo capturado quedaría en una cuenta que nadie ve.
select o.id, o.daily_number, o.reference, o.folio_name, o.status, o.service_type, o.delivery_platform_id,
       o.customer_name, o.total, o.opened_at, o.updated_at, o.business_date, o.written_off_amount,
       coalesce((select sum(p.amount) from order_payments p where p.order_id = o.id and p.bounced_at is null), 0)::numeric(10,2) as paid,
       (select count(*) from order_lines l where l.order_id = o.id and l.cancelled_at is null)::int as renglones
from orders o
where o.id = any(@ids::bigint[])
order by o.opened_at;

-- name: MarcarTodoElPedidoEnviadoACocina :exec
-- Marca como salidos en comanda TODOS los renglones vivos de un pedido.
--
-- Lo usa el CONFIRMAR: ahí sale la comanda del pedido completo, así que ningún renglón queda
-- pendiente. Sin esto, el primer agregado sacaría una comanda con el pedido entero y cocina
-- prepararía dos veces lo que ya tenía en la plancha.
update order_lines set enviado_a_cocina_at = now()
where order_id = $1 and enviado_a_cocina_at is null and cancelled_at is null;

-- name: MarcarRenglonesEnviadosACocina :exec
-- Marca como salidos en comanda los renglones dados de un pedido.
--
-- Acotado por `order_id` además de por los ids: los ids vienen del servicio, pero un filtro que solo
-- mira la lista deja la puerta abierta a marcar renglones de otro pedido si algún día esa lista se
-- arma desde otro lado. Es el mismo predicado que ya usa el resto del archivo.
update order_lines set enviado_a_cocina_at = now()
where order_id = @order_id and id = any(@ids::bigint[]);

-- name: PedidoNecesitaPreparacion :one
-- Si a este pedido le queda algo que cocina tenga que preparar.
--
-- Lo usa el cobro para cerrar en el acto el pedido que no pasa por cocina y quedó saldado —una
-- embotellada en el mostrador—, que antes nacía entregado porque crear y cobrar eran una sola
-- llamada. Al separarlos, ese pedido se quedaba abierto para siempre en la barra y el operador
-- tenía que entregarlo a mano: un toque por cada refresco, en la venta más frecuente del día.
--
-- LEFT JOIN Y `coalesce(..., true)`: un renglón sin producto del catálogo —un platillo de plataforma
-- que todavía no se empareja— SÍ hay que prepararlo. Con el join interno, un pedido cuyo único
-- renglón fuera así se habría considerado «sin nada que preparar» y se cerraría solo: la cocina
-- nunca lo vería y el cliente esperaría comida que nadie hizo.
select exists (
  select 1 from order_lines l
  left join products p on p.id = l.product_id
  where l.order_id = $1 and l.cancelled_at is null and coalesce(p.needs_prep, true)
)::boolean;

-- name: SumOrderPaymentsByMethod :many
-- Cuánto entró por CADA medio de pago en un pedido, en el orden en que entró, y cuánto ya salió
-- por él.
--
-- Es lo que decide de dónde sale cada peso al devolver: el dinero sale por donde entró. Devolver en
-- efectivo lo que entró por tarjeta saca del cajón dinero que nunca estuvo ahí, y el arqueo cierra
-- con un faltante inventado.
--
-- Lo DEVUELTO por medio viaja junto (spec 031, D1): con lo cobrado en bruto, una segunda devolución
-- volvía a sacar del primer medio lo que ya había salido por él. Pagos y devoluciones se agregan por
-- separado antes de unirse: son dos 1:N del pedido, y unirlos multiplicaría las sumas.
--
-- `is_active` viaja pero NO filtra: por un método desactivado ya no debe ENTRAR dinero, pero el que
-- entró tiene que poder salir por donde entró, o queda atrapado.
--
-- QUIÉN SALE DEL CAJÓN ES `affects_cash_drawer`, NO `kind = 'efectivo'` (spec 015, FR-018).
-- «Didi efectivo» es de tipo plataforma y su dinero entra al cajón cuando lo reparte gente del
-- local: son billetes en el mismo montón. Decidirlo por el tipo devolvía $135 de billetes sin
-- registrar la salida, y el corte cerraba con un faltante de $135 que nadie podía explicar.
with pagos as (
  select op.payment_method_id, sum(op.amount) as cobrado, sum(op.tip_amount) as propina,
         min(op.created_at) as primero
    from order_payments op
   where op.order_id = sqlc.arg(order_id)
     -- Un pago rebotado (spec 102) no es dinero que se pueda devolver: nunca llegó.
     and op.bounced_at is null
   group by op.payment_method_id
), devueltos as (
  select r.payment_method_id, sum(r.amount) as devuelto, sum(r.tip_amount) as propina_devuelta
    from order_refunds r
   where r.order_id = sqlc.arg(order_id)
   group by r.payment_method_id
)
select pm.id as method_id, pm.name, pm.affects_cash_drawer as toca_el_cajon, pm.is_active,
       coalesce(p.cobrado, 0)::numeric(10,2) as cobrado,
       coalesce(d.devuelto, 0)::numeric(10,2) as refunded,
       coalesce(p.propina, 0)::numeric(10,2) as tip,
       coalesce(d.propina_devuelta, 0)::numeric(10,2) as tip_refunded
from pagos p
join payment_methods pm on pm.id = p.payment_method_id
left join devueltos d on d.payment_method_id = p.payment_method_id
order by p.primero;

-- name: GetOrderLineForRefund :one
-- El renglón contra el que se devuelve, solo si es de ESE pedido y sigue vivo (spec 031, D4). La
-- llave foránea de order_refunds solo exige que el renglón exista; sin el `order_id` en el where se
-- podía devolver contra el platillo de otro pedido.
select ol.line_total
from order_lines ol
where ol.id = sqlc.arg(line_id) and ol.order_id = sqlc.arg(order_id) and ol.cancelled_at is null;

-- name: SumOrderRefunds :one
-- Lo ya devuelto de un pedido, y de UNO de sus renglones.
--
-- Las dos cifras en una pasada porque el tope de un renglón es lo cobrado de ESE renglón: sin esa
-- cota, devolver tres veces un platillo de $60 en un pedido de $500 pasa sin que nada lo frene.
select coalesce(sum(amount), 0)::numeric(10,2) as devuelto_total,
       coalesce(sum(amount) filter (where order_line_id = sqlc.narg('line_id')), 0)::numeric(10,2) as devuelto_del_renglon
from order_refunds where order_id = sqlc.arg('order_id');

-- name: InsertOrderRefund :one
-- Con su turno y su día (spec 031): una devolución cuenta en el turno y el día en que ocurrió, no en
-- los del pedido. El turno va nulo solo si no había uno abierto y el dinero no salió del cajón; ésa
-- la reclama el turno que se abra después.
insert into order_refunds (order_id, order_line_id, payment_method_id, amount, tip_amount, reason, refunded_by,
                           cash_movement_id, register_session_id, business_date, card_refund_folio, card_refund_captured_by,
                           without_register)
values (sqlc.arg(order_id), sqlc.narg(order_line_id), sqlc.arg(payment_method_id), sqlc.arg(amount), sqlc.arg(tip_amount),
        sqlc.arg(reason), sqlc.arg(refunded_by), sqlc.narg(cash_movement_id), sqlc.narg(register_session_id),
        sqlc.arg(business_date), sqlc.narg(card_refund_folio), sqlc.narg(card_refund_captured_by),
        -- Spec 110: hecha sin abrir caja; ningún turno la reclama.
        sqlc.arg(without_register))
returning id;

-- name: RecalcOrderRefundAmount :exec
-- `orders.refund_amount` pasa a ser la SUMA del libro, no un número que se escribe aparte.
--
-- Se conserva la columna porque `RefundsByDay` ya la lee, y dos verdades sobre el mismo dinero es
-- exactamente lo que el principio III prohíbe. Recalcularla desde el libro es lo que las mantiene
-- siendo una sola.
update orders o
set refund_amount = coalesce((select sum(r.amount) from order_refunds r where r.order_id = o.id), 0)
where o.id = $1;

-- name: GetOrderLineForCancel :one
-- El renglón y el estado de su pedido, para decidir si se puede cancelar y si repone inventario.
--
-- `for update of ol`: dos cajeros cancelando el mismo renglón a la vez lo cancelarían dos veces y
-- repondrían el insumo dos veces. El pedido lo bloquea antes CancelarRenglon (GetOrderForUpdate):
-- cancelar el último pendiente lo cierra, y eso se decide con el pedido y sus renglones quietos.
--
-- `needs_prep` porque lo que no se prepara vuelve al almacén aunque haya «salido a cocina».
select ol.id, ol.order_id, ol.quantity, ol.delivered_qty, ol.cancelled_at, ol.enviado_a_cocina_at,
       o.status as order_status, p.needs_prep
from order_lines ol
join orders o on o.id = ol.order_id
join products p on p.id = ol.product_id
where ol.id = $1 and ol.order_id = $2
for update of ol;

-- name: CancelOrderLine :exec
-- Marca el renglón, no lo borra: el histórico de qué se pidió y se canceló es lo que deja explicar
-- una merma más adelante. `RecalcOrderTotals` ya excluye los cancelados del total del pedido.
update order_lines set cancelled_at = now(), cancelled_by = $2, cancel_reason = $3
where id = $1 and cancelled_at is null;

-- name: RestockCancelledLine :exec
-- Repone el insumo de UN renglón: el NETO de lo que de verdad salió por él menos lo que ya volvió.
--
-- Revierte lo registrado y no un recálculo con la receta de HOY: una receta que cambió entre la
-- venta y la cancelación repondría una cantidad distinta de la que se descontó.
--
-- Neto y no la venta (spec 100, FR-027): cambiar las opciones de un renglón ya guardado repone lo de
-- la opción que sale, y si después se cancela el renglón, invertir toda su venta devolvería esa parte
-- dos veces. Se suma venta, cancelación y merma esperada por insumo, opción, componente y almacén,
-- igual que cancelar el pedido completo.
--
-- Un renglón anterior a la migración 0060 no tiene movimientos ligados y no repone nada. Es la
-- decisión: de un movimiento viejo no consta a qué renglón pertenecía, y adivinarlo inventaría
-- existencias.
--
-- Al almacén del movimiento que revierte (spec 094, FR-011). La merma esperada que descontó la venta
-- (spec 096) vuelve con ella, y como merma_esperada: sin esto, quitar el renglón dejaba el almacén
-- descontado de más para siempre.
insert into stock_movements (item_type, ingredient_id, product_id, movement_type, quantity, order_id, order_line_id, user_id, reason,
                             modifier_option_id, component_of_product_id, warehouse_id)
select sm.item_type, sm.ingredient_id, sm.product_id,
       (case when sm.movement_type = 'merma_esperada' then 'merma_esperada' else 'cancelacion' end)::stock_movement_type,
       -sum(sm.quantity), sm.order_id, sm.order_line_id,
       sqlc.arg(actor_id), 'cancelación de renglón', sm.modifier_option_id, sm.component_of_product_id, sm.warehouse_id
from stock_movements sm
where sm.order_line_id = sqlc.arg(line_id) and sm.movement_type in ('venta', 'cancelacion', 'merma_esperada')
group by sm.item_type, sm.ingredient_id, sm.product_id, sm.order_id, sm.order_line_id,
         sm.modifier_option_id, sm.component_of_product_id, sm.warehouse_id,
         (sm.movement_type = 'merma_esperada')
having sum(sm.quantity) <> 0;

-- name: RegistrarLoteDeRenglones :one
-- Marca que este lote de renglones ya se aplicó. Devuelve la fila SOLO si la insertó.
--
-- `on conflict do nothing` + `returning`: cero filas significa "esta llave ya estaba", que es la
-- señal de reintento. Se hace con un insert y no con un select previo porque el insert es atómico —
-- un select y luego un insert dejan la ventana entre los dos, y esa ventana es exactamente el doble
-- tap que esto viene a cerrar.
--
-- company_id lo auto-sella el default (GUC del tenant).
insert into order_line_batches (client_uuid, order_id)
values ($1, $2)
on conflict do nothing
returning order_id;

-- name: GetLoteDeRenglones :one
-- A qué pedido se aplicó un lote. Se consulta cuando el insert de arriba no devolvió nada, para
-- distinguir el reenvío legítimo —misma llave, mismo pedido— del reintento mal dirigido.
select order_id from order_line_batches where client_uuid = $1;

-- name: ListLinesToSplit :many
-- Lo que hace falta para quitar o partir los renglones vivos de un pedido: precio y costo para
-- copiar el renglón al partirlo, y si el producto se prepara para decidir si se repone.
--
-- Sin `for update`: quien llama ya bloqueó el pedido (GetOrderForUpdate) y sus renglones
-- (ListLinesForDelivery), en ese orden, igual que CancelarRenglon.
select ol.id, ol.product_id, ol.quantity, ol.delivered_qty, ol.unit_price, ol.modifiers_total,
       ol.line_total, ol.enviado_a_cocina_at, p.needs_prep
from order_lines ol
join products p on p.id = ol.product_id
where ol.order_id = $1 and ol.cancelled_at is null
order by ol.id;

-- name: SplitOffOrderLine :one
-- Parte un renglón: crea uno nuevo con `quantity` piezas que copia precio, modificadores por
-- unidad, costo, nota y estado de cocina del original. `order_id` puede ser otro pedido (pasar
-- productos). `parent_line_id` no se copia: nadie lo escribe y partir no arrastra hijos.
insert into order_lines (order_id, product_id, product_name, quantity, unit_price, modifiers_total,
                         unit_cost, line_total, notes, delivered_qty, enviado_a_cocina_at, allergy)
select sqlc.arg(order_id), ol.product_id, ol.product_name, sqlc.arg(quantity), ol.unit_price, ol.modifiers_total,
       ol.unit_cost, sqlc.arg(line_total), ol.notes, sqlc.arg(delivered_qty), ol.enviado_a_cocina_at, ol.allergy
from order_lines ol
where ol.id = sqlc.arg(line_id)
returning id;

-- name: CopyOrderLineModifiers :exec
-- Los modificadores del renglón partido. Son por unidad, así que se copian tal cual.
insert into order_line_modifiers (order_line_id, modifier_option_id, group_title, option_name,
                                  quantity, price_delta, unit_cost)
select sqlc.arg(new_line_id), m.modifier_option_id, m.group_title, m.option_name, m.quantity, m.price_delta, m.unit_cost
from order_line_modifiers m
where m.order_line_id = sqlc.arg(line_id);

-- name: ListLineComponents :many
-- Lo que lleva el paquete de UN renglón, para repartirlo al partir el renglón. La cantidad es la
-- del renglón entero, no por pieza.
select id, product_id, quantity from order_line_components where order_line_id = $1 order by id;

-- name: SetLineComponentQty :exec
-- Lo que se queda con el renglón original después de partirlo.
update order_line_components set quantity = sqlc.arg(quantity) where id = sqlc.arg(id);

-- name: ShrinkOrderLine :exec
-- Lo que se queda en el renglón original después de partirlo.
update order_lines
   set quantity = sqlc.arg(quantity), delivered_qty = sqlc.arg(delivered_qty), line_total = sqlc.arg(line_total)
 where id = sqlc.arg(id);

-- name: ListLineSaleMovements :many
-- Los movimientos de venta de UN renglón, para partirlos en pares al partir el renglón. Incluye los
-- pares de particiones anteriores: cada uno se parte en proporción y la suma sigue cuadrando. El
-- extra o el paquete de origen viaja con el par: sin él, la perla extra quedaría contada como el
-- producto mismo y el reporte por extra y por paquete dejaría de cuadrar.
select item_type, ingredient_id, product_id, quantity, unit_cost, order_id,
       modifier_option_id, component_of_product_id, warehouse_id, movement_type
from stock_movements
-- La merma esperada (spec 096) se parte con su renglón y conserva su tipo. La reposición de una
-- opción quitada (spec 100) también: sin ella, la pieza nueva se llevaba el consumo de una opción que
-- ya había vuelto al almacén, y al cancelarla volvía dos veces.
where order_line_id = $1 and movement_type in ('venta', 'cancelacion', 'merma_esperada')
order by id;

-- ---------------------------------------------------------------------------------------------
-- DIVIDIR LA CUENTA (spec 027)
--
-- Ninguna filtra por empresa: RLS lo agrega, y toda tabla nueva lleva la empresa en sus FKs.
-- ---------------------------------------------------------------------------------------------

-- name: ListLinesForSelection :many
-- Los renglones vivos de un pedido con lo que decide el monto de una selección: el precio de una
-- pieza con sus modificadores, cuántas lleva y cuántas ya cubren pagos vivos. Un pago devuelto ya
-- no está en order_payments y su cobertura se fue con él en cascada, así que no cuenta.
select ol.id, ol.quantity, ol.unit_price, ol.modifiers_total, ol.delivered_qty,
       coalesce((select sum(pl.qty) from order_payment_lines pl where pl.order_line_id = ol.id), 0)::numeric(8,2) as covered_qty
from order_lines ol
where ol.order_id = $1 and ol.cancelled_at is null
order by ol.id;

-- name: CountOrderPaymentsForNumber :one
-- Cuántos pagos ha tenido el pedido, vivos y devueltos, contando los viejos sin número. El número
-- del siguiente es éste más uno: así uno nuevo nunca repite el de un pago viejo ni el de uno devuelto.
select ((select count(*) from order_payments p where p.order_id = $1)
      + (select count(*) from order_payment_voids v where v.order_id = $1))::int as n;

-- name: ListChargedSplitParts :many
-- Las partes ya cobradas de una serie «entre N personas» de este pedido.
select split_part::int as part from order_payments
where order_id = $1 and split_of = $2 and split_part is not null;

-- name: CreateOrderPaymentNumbered :one
-- `business_date`: el día del COBRO por el reloj de la app, no el del pedido (spec 031). Un pedido
-- de ayer cobrado hoy es dinero de hoy.
insert into order_payments (order_id, payment_method_id, amount, tip_amount, register_session_id, received_by,
                            reference, client_uuid, payment_number, split_part, split_of, business_date)
values (sqlc.arg(order_id), sqlc.arg(payment_method_id), sqlc.arg(amount), sqlc.arg(tip_amount),
        sqlc.narg(register_session_id), sqlc.narg(received_by), sqlc.narg(reference), sqlc.narg(client_uuid),
        sqlc.arg(payment_number), sqlc.narg(split_part), sqlc.narg(split_of), sqlc.arg(business_date))
returning id;

-- name: CreateOrderPaymentLine :exec
insert into order_payment_lines (order_payment_id, order_line_id, qty, amount) values ($1, $2, $3, $4);

-- name: GetOrderPaymentShapeByClientUUID :one
-- Lo que decide si un reenvío con la misma llave es el mismo cobro: la parte y lo que cubrió.
-- `covered` va como texto ordenado («renglón:piezas,…») para compararlo de un golpe.
select p.id, p.order_id, p.payment_method_id, p.amount, p.tip_amount, p.split_part, p.split_of, p.payment_number,
       coalesce((select string_agg(pl.order_line_id || ':' || pl.qty, ',' order by pl.order_line_id)
                   from order_payment_lines pl where pl.order_payment_id = p.id), '')::text as covered
from order_payments p
where p.client_uuid = $1;

-- name: GetPaymentVoidByClientUUID :one
-- ¿Esta llave es de un pago que ya se devolvió? Sin esto, reenviarla volvería a cobrar el pago que
-- se acaba de devolver, como si nada.
select order_id from order_payment_voids where client_uuid = $1;

-- name: ListOrderPaymentsForView :many
-- Los pagos de un pedido como los pinta la hoja de cobro; el rebotado (spec 102) viene marcado.
select p.id, p.payment_number, p.payment_method_id, pm.name as method_name, pm.kind::text as method_kind, p.amount, p.tip_amount,
       coalesce(p.reference, '')::text as reference, p.created_at, coalesce(u.name, '')::text as received_by,
       p.split_part, p.split_of, p.card_terminal_id, p.card_terminal_name, p.bounced_at,
       coalesce(p.bounced_reason, '')::text as bounced_reason
from order_payments p
join payment_methods pm on pm.id = p.payment_method_id
left join users u on u.id = p.received_by
where p.order_id = $1
order by p.created_at, p.id;

-- name: ListOrderPaymentCoverage :many
-- Qué cubrió cada pago vivo de un pedido.
select pl.order_payment_id, pl.order_line_id, pl.qty, pl.amount
from order_payment_lines pl
join order_payments p on p.id = pl.order_payment_id
where p.order_id = $1
order by pl.order_payment_id, pl.order_line_id;

-- name: ListOrderPaymentVoids :many
-- Los pagos devueltos de un pedido, para pintarlos tachados con el número que tenían.
select v.original_payment_id, v.payment_number, v.payment_method_id, pm.name as method_name, v.amount, v.tip_amount,
       coalesce(v.reference, '')::text as reference, v.paid_at, coalesce(u.name, '')::text as received_by,
       v.split_part, v.split_of, v.voided_at, v.reason
from order_payment_voids v
join payment_methods pm on pm.id = v.payment_method_id
left join users u on u.id = v.received_by
where v.order_id = $1
order by v.payment_number;

-- name: ListPaidQtyForOrders :many
-- Cuántas piezas de cada renglón cubren pagos vivos, para varios pedidos a la vez (el tablero). Un
-- renglón sin pagos no aparece: quien lee pone el cero.
select pl.order_line_id, sum(pl.qty)::numeric(8,2) as paid_qty
from order_payment_lines pl
join order_lines ol on ol.id = pl.order_line_id
where ol.order_id = any(sqlc.arg(order_ids)::bigint[])
group by pl.order_line_id;

-- name: GetOrderPaymentForVoid :one
-- El pago a devolver con el estado de su turno. Se lee DESPUÉS de bloquear el pedido.
select p.id, p.order_id, p.payment_method_id, p.amount, p.tip_amount, p.reference, p.register_session_id,
       p.received_by, p.created_at, p.client_uuid, p.split_part, p.split_of, p.payment_number, p.bounced_at,
       p.business_date, coalesce(rs.status::text, '')::text as session_status,
       coalesce((select jsonb_agg(jsonb_build_object('lineId', pl.order_line_id, 'qty', pl.qty, 'amount', pl.amount)
                                  order by pl.order_line_id)
                   from order_payment_lines pl where pl.order_payment_id = p.id), '[]'::jsonb)::jsonb as covered
from order_payments p
left join register_sessions rs on rs.id = p.register_session_id
where p.id = $1;

-- name: GetOrderPaymentForBounce :one
-- El pago que rebota (spec 102), con lo que decide el rebote. Se lee DESPUÉS de bloquear el pedido; el
-- turno se lee aquí sin candado: el rebote no toca su arqueo, solo lo informa.
select p.id, p.order_id, p.payment_method_id, pm.name as method_name, pm.affects_cash_drawer, p.amount, p.tip_amount,
       p.bounced_at, p.business_date, coalesce(rs.status::text, '')::text as session_status,
       coalesce((select sum(s.amount) from tip_payout_sources s where s.order_payment_id = p.id), 0)::numeric(10,2) as tip_paid_out
from order_payments p
join payment_methods pm on pm.id = p.payment_method_id
left join register_sessions rs on rs.id = p.register_session_id
where p.id = $1;

-- name: BounceOrderPayment :execrows
-- `bounced_at is null` hace que dos rebotes del mismo pago no se escriban dos veces.
update order_payments
   set bounced_at = now(), bounced_by = sqlc.arg(actor), bounced_reason = sqlc.arg(reason),
       bounced_business_date = sqlc.arg(business_date)
 where id = sqlc.arg(id) and bounced_at is null;

-- name: CreateOrderPaymentVoid :exec
insert into order_payment_voids (order_id, original_payment_id, payment_number, payment_method_id, amount, tip_amount,
                                 reference, register_session_id, received_by, paid_at, client_uuid, split_part, split_of,
                                 covered, voided_by, reason)
values (sqlc.arg(order_id), sqlc.arg(original_payment_id), sqlc.arg(payment_number), sqlc.arg(payment_method_id),
        sqlc.arg(amount), sqlc.arg(tip_amount), sqlc.narg(reference), sqlc.arg(register_session_id),
        sqlc.narg(received_by), sqlc.arg(paid_at), sqlc.narg(client_uuid), sqlc.narg(split_part), sqlc.narg(split_of),
        sqlc.arg(covered), sqlc.arg(voided_by), sqlc.arg(reason));

-- name: DeleteOrderPayment :exec
-- Saca el pago devuelto de order_payments: su cobertura cae en cascada y la copia ya está en la
-- bitácora. Es lo que deja correctas sin tocarlas todas las consultas que suman pagos.
delete from order_payments where id = $1;

-- name: CreateLineMoveBatch :one
-- Marca el lote de «Pasar». Cero filas significa que esta llave ya estaba: es un reintento.
insert into order_line_move_batches (client_uuid, from_order_id, to_order_id, moved_by)
values ($1, $2, $3, $4)
on conflict do nothing
returning client_uuid;

-- name: GetLineMoveBatch :one
select from_order_id, to_order_id from order_line_move_batches where client_uuid = $1;

-- name: CreateLineMove :exec
insert into order_line_moves (client_uuid, order_line_id, split_from_line_id, qty) values ($1, $2, $3, $4);

-- name: MoveOrderLineToOrder :exec
update order_lines set order_id = sqlc.arg(to_order_id) where id = sqlc.arg(id);

-- name: MoveLineStockMovements :exec
-- Los movimientos de inventario viajan con su renglón, nunca filtrando por pedido: en el pedido
-- quedan los de los renglones que no se pasaron. El trigger de existencias es solo de insert, así
-- que cambiar el pedido no mueve existencias.
update stock_movements set order_id = sqlc.arg(to_order_id) where order_line_id = sqlc.arg(line_id);

-- name: MarkOrderMerged :execrows
-- El origen vacío al pasarle todo a otro pedido: cancelado, sin reponer (el consumo viajó con los
-- productos), y marcado para que ningún reporte lo cuente como cancelación. Se protege sola: solo un
-- pedido vivo y no juntado, para que un camino futuro que la llame sin sus guardas no cancele uno
-- cobrado o entregado.
update orders
   set status = 'cancelada', cancelled_at = now(), cancelled_by = sqlc.arg(actor_id),
       cancel_reason = 'Se juntó con otro pedido', merged_into_order_id = sqlc.arg(into_order_id)
 where id = sqlc.arg(id) and status in ('abierta', 'lista') and merged_into_order_id is null;

-- name: ListMovedLinesOfBatch :many
-- Qué renglones del origen y cuántas piezas pasó un lote, para reconocer un reenvío: la misma llave
-- con otra selección no es el mismo «Pasar».
select coalesce(split_from_line_id, order_line_id)::bigint as line_id, qty
from order_line_moves where client_uuid = $1;

-- name: GetOrderForCharge :one
-- El pedido a cobrar, BLOQUEADO, con lo que decide el monto de un cobro dividido y el estado de su
-- turno. El candado es el mismo de siempre: entre leer lo cobrado y escribir el pago cabe otro
-- cajero, y sin él los dos cubrirían la misma pieza.
select o.id, o.status, o.delivery_platform_id, o.subtotal, o.discount_total, o.delivery_fee, o.total,
       o.register_session_id, coalesce(rs.status::text, '')::text as session_status, o.written_off_amount
from orders o
left join register_sessions rs on rs.id = o.register_session_id
where o.id = $1
for update of o;

-- name: GetOrderForQuote :one
-- Lo mismo sin candado: la cotización solo lee. Es una cotización, no una reserva; /pay recalcula.
select o.id, o.status, o.delivery_platform_id, o.subtotal, o.discount_total, o.delivery_fee, o.total,
       o.register_session_id, coalesce(rs.status::text, '')::text as session_status
from orders o
left join register_sessions rs on rs.id = o.register_session_id
where o.id = $1;

-- name: GetPaymentVoidByOriginalID :one
-- ¿Este pago ya se devolvió? Distingue «ya se devolvió» de «no existe» al devolver dos veces.
select order_id from order_payment_voids where original_payment_id = $1;

-- name: GetOrderForMove :one
-- Un pedido de «Pasar», BLOQUEADO, con lo que decide si puede dar o recibir productos y lo que
-- hereda el pedido nuevo. Quien llama bloquea origen y destino en orden ascendente de id.
select o.id, o.status, o.delivery_platform_id, o.register_session_id,
       coalesce(rs.status::text, '')::text as session_status,
       o.business_date, o.service_type, o.opened_by, o.branch_id, o.discount_total, o.delivery_fee, o.total,
       o.without_register
from orders o
left join register_sessions rs on rs.id = o.register_session_id
where o.id = $1
for update of o;

-- name: ListRefundedLinesOfOrder :many
-- Los renglones con una devolución: no se pasan, la devolución guarda su propio pedido.
select distinct order_line_id::bigint as order_line_id from order_refunds
where order_id = $1 and order_line_id is not null;

-- name: CountUnattributedSales :one
-- Ventas de inventario del pedido sin renglón (anteriores a 0060): de ellas no consta de qué
-- renglón salieron, así que pasar un producto no sabría qué consumo llevarse.
select count(*)::int from stock_movements
where order_id = $1 and order_line_id is null and movement_type = 'venta';

-- name: LockSessionStatusForShare :one
-- El estado del turno de un pago, con candado compartido: un cierre de turno que corre a la vez
-- termina antes, y devolver ve que ya cerró. Sin él, devolver leía «abierto», el corte confirmaba
-- con ese pago en su esperado y luego la devolución lo borraba.
select status::text from register_sessions where id = $1 for share;

-- name: WriteOffOrder :execrows
-- «Cancelar lo que falta» (dueño, 2026-10-09): el resto de un entregado pagado a medias se da por
-- perdido con su motivo. `written_off_at is null` hace que dos toques no lo escriban dos veces.
update orders
   set written_off_amount = sqlc.arg(amount), written_off_reason = sqlc.arg(reason),
       written_off_by = sqlc.arg(actor), written_off_at = now(),
       written_off_business_date = sqlc.arg(business_date)
 where id = sqlc.arg(id) and written_off_at is null and status = 'entregada';

-- name: CardPaymentsOfOrder :many
-- Los cobros con tarjeta de un pedido y su terminal (spec 032, punto 10): la devolución dice en
-- cuál hacerla. Nombre nulo = cobro anterior a que se registrara la terminal.
select op.card_terminal_name
  from order_payments op
  join payment_methods pm on pm.id = op.payment_method_id
 where op.order_id = $1 and pm.kind = 'tarjeta'
 order by op.id;

-- CORREGIR LO COBRADO EN UN PEDIDO DE PLATAFORMA (spec 100).

-- name: LockOrderForChargeCorrection :one
-- El pedido a corregir, bloqueado: el mismo candado que toman cobrar y devolver, antes de leer pagos.
select o.id, o.status::text as status, o.delivery_platform_id, o.subtotal, o.discount_total, o.delivery_fee, o.total,
       o.refund_amount, o.discount_absorbed_by, o.business_date, o.updated_at, o.written_off_amount,
       coalesce((select rs.status::text from register_sessions rs where rs.id = o.register_session_id), '')::text as session_status
from orders o where o.id = $1
for update of o;

-- name: ListLinesForChargeCorrection :many
select id, quantity, unit_price, modifiers_total, line_total
from order_lines where order_id = $1 and cancelled_at is null
order by id;

-- name: ListPaymentsForChargeCorrection :many
-- Los pagos vivos con lo que decide si se pueden ajustar: de qué plataforma es el método, si toca el
-- cajón, si tiene terminal, si cubre renglones o es parte de una cuenta repartida, y su turno.
select p.id, p.payment_method_id, p.amount, p.tip_amount, p.register_session_id, p.payment_number,
       p.reference, p.received_by, p.created_at, p.client_uuid,
       pm.name::text as method_name, pm.delivery_platform_id as method_platform_id, pm.affects_cash_drawer,
       (p.card_terminal_id is not null)::boolean as has_terminal,
       (p.split_of is not null
         or exists (select 1 from order_payment_lines pl where pl.order_payment_id = p.id))::boolean as split
from order_payments p
join payment_methods pm on pm.id = p.payment_method_id
where p.order_id = $1
order by p.id;

-- name: LockSessionMethodTotal :one
-- La fila de la foto del corte de ese método, bloqueada. Es la que se mueve junto con el pago.
select expected, declared, affects_cash_drawer
from register_session_totals
where session_id = sqlc.arg(session_id) and payment_method_id = sqlc.arg(payment_method_id)
for update;

-- name: MoveSessionMethodTotal :execrows
-- Mueve lo esperado y lo declarado del método por la misma diferencia: la lista de pagos del turno y
-- su foto siguen diciendo lo mismo y la diferencia del método no cambia. Solo para un método que se
-- declaró igual a lo esperado y no toca el cajón (lo decide domain.ChargeCorrection con la foto).
update register_session_totals
set expected = expected + sqlc.arg(delta)::numeric,
    declared = declared + sqlc.arg(delta)::numeric
where session_id = sqlc.arg(session_id) and payment_method_id = sqlc.arg(payment_method_id)
  and declared = expected and not affects_cash_drawer;

-- name: UpdateOrderPaymentAmount :exec
update order_payments set amount = sqlc.arg(amount) where id = sqlc.arg(id);

-- name: UpdateOrderLinePrice :exec
update order_lines set unit_price = sqlc.arg(unit_price), line_total = sqlc.arg(line_total)
where id = sqlc.arg(id) and order_id = sqlc.arg(order_id);

-- name: SetOrderDiscountCorrected :exec
-- El descuento de una corrección de lo cobrado, con quién lo absorbe. El total se recalcula después
-- desde los renglones (RecalcOrderTotals), en la misma transacción.
update orders
-- Un descuento que no cambió conserva quién lo puso y cuándo: corregir solo un precio no reescribe
-- ese rastro (es el control del descuento, que no pide rol).
set discount_total = sqlc.arg(discount),
    discount_absorbed_by = sqlc.narg(absorbed_by),
    discount_set_by = case when sqlc.arg(discount)::numeric <= 0 then null
                           when sqlc.arg(discount)::numeric = discount_total then coalesce(discount_set_by, sqlc.arg(actor)::bigint)
                           else sqlc.arg(actor)::bigint end,
    discount_set_at = case when sqlc.arg(discount)::numeric <= 0 then null
                           when sqlc.arg(discount)::numeric = discount_total then coalesce(discount_set_at, now())
                           else now() end,
    updated_at = now()
where id = sqlc.arg(id);

-- name: OrderPaymentsVersion :one
-- Resumen de los pagos vivos: cobrar o anular escribe order_payments sin tocar orders.updated_at, así
-- que la versión de una vista previa lo incluye (FR-014).
-- Un rebote (spec 102) cambia la versión: el pago deja de estar vivo.
select count(*)::bigint as n, coalesce(max(id), 0)::bigint as last_id, coalesce(sum(amount), 0)::numeric as total
from order_payments where order_id = $1 and bounced_at is null;

-- CAMBIAR LAS OPCIONES DE UN RENGLÓN YA GUARDADO (spec 100).

-- name: LockLineForModifiers :one
-- El renglón vivo con el producto y su pedido. Se lee DESPUÉS de bloquear el pedido.
select ol.id, ol.product_id, ol.quantity, ol.unit_price, ol.modifiers_total, ol.line_total, ol.unit_cost, ol.cancelled_at
from order_lines ol
where ol.id = sqlc.arg(line_id) and ol.order_id = sqlc.arg(order_id)
for update;

-- name: ListLineModifiersForEdit :many
select modifier_option_id, group_title, option_name, quantity, price_delta, unit_cost
from order_line_modifiers where order_line_id = $1 order by id;

-- name: ListProductGroupsForEdit :many
-- Los grupos que admite el producto, con sus límites EN ese producto.
-- Sin límite propio en el producto, el del grupo.
select pmg.group_id, coalesce(pmg.title, mg.name::text)::text as title,
       coalesce(pmg.min_select, mg.default_min_select)::smallint as min_select,
       coalesce(pmg.max_select, mg.default_max_select)::smallint as max_select
from product_modifier_groups pmg join modifier_groups mg on mg.id = pmg.group_id
-- Como el menú: un grupo apagado no se ofrece, y exigir su mínimo dejaría el renglón sin poder guardarse.
where pmg.product_id = $1 and mg.is_active;

-- name: ListGroupOptionsForEdit :many
select mo.id, mo.group_id, mo.name, mo.price_delta, mo.current_cost, mo.max_per_line, mo.is_active, mg.name as group_title
from modifier_options mo
join modifier_groups mg on mg.id = mo.group_id
where mo.group_id = any(sqlc.arg(group_ids)::bigint[]);

-- name: DeleteLineModifiers :exec
delete from order_line_modifiers where order_line_id = $1;

-- name: InsertLineModifier :exec
insert into order_line_modifiers (order_line_id, modifier_option_id, group_title, option_name, quantity, price_delta, unit_cost)
values (sqlc.arg(order_line_id), sqlc.arg(modifier_option_id), sqlc.arg(group_title), sqlc.arg(option_name),
        sqlc.arg(quantity), sqlc.arg(price_delta), sqlc.arg(unit_cost));

-- name: UpdateLineModifiersTotals :exec
update order_lines set modifiers_total = sqlc.arg(modifiers_total), line_total = sqlc.arg(line_total), unit_cost = sqlc.arg(unit_cost)
where id = sqlc.arg(id);

-- name: LineHasMovements :one
select exists (select 1 from stock_movements where order_line_id = sqlc.arg(line_id)::bigint)::boolean;

-- name: LineMovementWarehouse :one
-- El almacén del que salió el renglón: lo que entra con una opción nueva sale del mismo.
select warehouse_id from stock_movements where order_line_id = sqlc.arg(line_id)::bigint order by id limit 1;

-- name: RestockLineOptionsNet :exec
-- Repone el NETO de lo que salió por las opciones que se quitan de un renglón: venta menos lo que ya
-- volvió. Neto y no la venta, por lo mismo que RestockCancelledLine: quitar, agregar y quitar la
-- misma opción no repone dos veces.
insert into stock_movements (item_type, ingredient_id, product_id, movement_type, quantity, order_id, order_line_id, user_id, reason,
                             modifier_option_id, component_of_product_id, warehouse_id)
select sm.item_type, sm.ingredient_id, sm.product_id,
       (case when sm.movement_type = 'merma_esperada' then 'merma_esperada' else 'cancelacion' end)::stock_movement_type,
       -sum(sm.quantity), sm.order_id, sm.order_line_id,
       sqlc.arg(actor_id), 'opción corregida', sm.modifier_option_id, sm.component_of_product_id, sm.warehouse_id
from stock_movements sm
where sm.order_line_id = sqlc.arg(line_id) and sm.movement_type in ('venta', 'cancelacion', 'merma_esperada')
  and sm.modifier_option_id = any(sqlc.arg(option_ids)::bigint[])
group by sm.item_type, sm.ingredient_id, sm.product_id, sm.order_id, sm.order_line_id,
         sm.modifier_option_id, sm.component_of_product_id, sm.warehouse_id,
         (sm.movement_type = 'merma_esperada')
having sum(sm.quantity) <> 0;

-- name: LineOptionNetMovements :many
-- Lo que salió (neto) por cada opción de un renglón, con el nombre del insumo o producto: es lo que
-- la vista previa enseña que va a volver al almacén.
select sm.modifier_option_id, sm.item_type::text as item_type, sm.ingredient_id, sm.product_id,
       coalesce(i.name::text, p.name::text, '')::text as name, sum(sm.quantity)::numeric as net
from stock_movements sm
left join ingredients i on i.id = sm.ingredient_id
left join products p on p.id = sm.product_id
where sm.order_line_id = sqlc.arg(line_id)::bigint and sm.movement_type in ('venta', 'cancelacion') and sm.modifier_option_id is not null
group by sm.modifier_option_id, sm.item_type, sm.ingredient_id, sm.product_id, i.name, p.name
having sum(sm.quantity) <> 0;

-- name: LockShiftlessFolioNames :exec
-- Serializa la elección del nombre de los pedidos SIN turno de una sucursal (spec 108): el índice único
-- de nombres es por turno y no ve los nulos, así que este candado es la única unicidad entre ellos. La
-- llave lleva la empresa: los candados de transacción son de toda la base y no pasan por RLS.
select pg_advisory_xact_lock(hashtextextended(
  'folio:sin-turno:' || current_setting('app.company_id', true) || ':' || current_branch_id()::text, 0));

-- name: FolioNamesUsedWithoutShift :many
-- Los nombres de los pedidos SIN turno de la sucursal desde el último cierre de su caja principal (sin
-- cierre: las últimas 24 h). Es el periodo que la siguiente apertura reclama; incluye los de
-- plataforma, así que es un superconjunto de lo reclamado: de más solo descarta nombres.
--
-- EL PERIODO SE ESCRIBE IGUAL AQUÍ Y EN ListOrphanCounterOrders, y se editan juntos. Los 5 minutos
-- antes del cierre: `opened_at` es la hora en que EMPEZÓ la transacción del pedido, y uno que empezó
-- antes de que un cierre confirmara nace sin turno con una hora anterior al cierre. Solo mira pedidos
-- sin turno, así que el margen no arrastra nada del turno cerrado.
select o.folio_name::text from orders o
where o.register_session_id is null and o.folio_name is not null
  and o.branch_id = current_branch_id()
  -- Spec 110: los tomados sin abrir caja no se reclaman nunca; contarlos agotaría los nombres.
  and not o.without_register
  and o.opened_at > coalesce(
    (select max(rs.closed_at) from register_sessions rs join cash_registers r on r.id = rs.register_id
      where r.is_primary and r.branch_id = o.branch_id and rs.status = 'cerrada') - interval '5 minutes',
    now() - interval '24 hours');

-- name: RenameOrderFolio :exec
-- Cambia el nombre de un pedido sin turno que, al reclamarlo, chocaría con otro del turno (spec 108).
update orders set folio_name = @folio_name where id = @id;

-- name: FolioNamesUsedOnBusinessDay :many
-- Los nombres de los pedidos sin turno de la sucursal en el día de negocio (spec 110). Cuando la
-- empresa cobra sin abrir caja no hay cierres: el periodo de FolioNamesUsedWithoutShift crecería sin
-- fin y los nombres no se repetirían nunca. El día hace de turno.
select o.folio_name::text from orders o
where o.register_session_id is null and o.folio_name is not null
  and o.branch_id = current_branch_id()
  and o.business_date = @business_date
  -- Acota por hora para que el índice parcial de la 0142 (sucursal, hora) corte el barrido: con el
  -- ajuste encendido TODOS los pedidos son sin turno. Un día de negocio no dura más de 36 h.
  and o.opened_at > now() - interval '36 hours';

-- name: MarkOrderWithoutRegister :exec
-- Un cobro sin abrir caja (spec 110) deja el pedido fuera de todo corte: ninguna apertura ni cobro
-- posterior lo reclama, aunque se haya tomado antes de encender el ajuste.
update orders set without_register = true where id = @id and register_session_id is null;
