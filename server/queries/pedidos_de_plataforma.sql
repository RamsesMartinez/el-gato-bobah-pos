-- Recibir los pedidos de las plataformas (spec 021).
--
-- Casi todo va bajo RLS y ninguna consulta filtra por company_id: la política tenant_isolation ya
-- lo hace. LA EXCEPCIÓN es ResolverTiendaDeAviso, que corre SIN empresa fijada a propósito — está
-- marcada y explicada abajo, y es la única de todo el repositorio que puede hacerlo.

-- ---------------------------------------------------------------------------------------------
-- Las llaves con las que se verifica la firma
-- ---------------------------------------------------------------------------------------------

-- name: UpsertWebhookKey :exec
-- Capturar o reemplazar la llave primaria. `rotated_at` se limpia: poner una primaria nueva cierra
-- cualquier rotación a medias que hubiera quedado abierta.
insert into platform_webhook_keys (delivery_platform_id, key_primary_encrypted)
values ($1, $2)
on conflict (company_id, delivery_platform_id) do update
   set key_primary_encrypted = excluded.key_primary_encrypted, key_secondary_encrypted = null, rotated_at = null;

-- name: RotateWebhookKey :execrows
-- Empieza una rotación: la llave que estaba pasa a secundaria y entra la nueva como primaria.
-- Durante la rotación las DOS validan, que es el punto: cambiarla sin dejar de recibir pedidos.
update platform_webhook_keys
   set key_secondary_encrypted = key_primary_encrypted, key_primary_encrypted = $2, rotated_at = now()
 where delivery_platform_id = $1;

-- name: FinishWebhookKeyRotation :execrows
-- Cierra la rotación tirando la llave vieja. Una secundaria que nadie retira se queda válida para
-- siempre y nadie se entera: `rotated_at` existe para poder delatarla.
update platform_webhook_keys
   set key_secondary_encrypted = null, rotated_at = null
 where delivery_platform_id = $1;

-- name: GetWebhookKeyState :one
-- Para la pantalla. Devuelve SI HAY llave, no la llave: un secreto que se puede volver a leer desde
-- la interfaz es un secreto que se filtra por una captura de pantalla.
select (key_primary_encrypted is not null)::boolean as configurada,
       (key_secondary_encrypted is not null)::boolean as rotando,
       rotated_at
  from platform_webhook_keys
 where delivery_platform_id = $1;

-- name: GetWebhookKeyPrimary :one
-- La vigente, cifrada, para compararla EN CLARO con la que se quiere poner. La base ya no puede
-- hacer esa comparación: dos cifrados del mismo valor salen distintos.
select company_id, key_primary_encrypted
  from platform_webhook_keys
 where delivery_platform_id = $1;

-- ---------------------------------------------------------------------------------------------
-- Resolver de qué empresa es un aviso
-- ---------------------------------------------------------------------------------------------

-- name: CandidatasDelAviso :many
--
-- LA ÚNICA CONSULTA DEL REPOSITORIO QUE CORRE SIN EMPRESA FIJADA, y tiene que ser así: quien llama
-- al webhook es la plataforma, no una persona. No hay sesión, no hay JWT y por lo tanto no hay
-- `app.company_id` — la empresa ES EL RESULTADO de esta consulta, no su entrada.
--
-- Va contra la VISTA `candidatas_del_aviso` y no contra las tablas, y esa es toda la diferencia:
-- la vista pertenece a un rol propio que sí ve todas las filas, así que la excepción vive en el
-- catálogo de Postgres —se lee en `\d`— y no en un comentario que defiende un `store.Q`.
--
-- NO DEVUELVE NINGUNA LLAVE, a propósito. Un `select` sin filtro sobre esta vista revela, como
-- mucho, qué id de tienda es de qué empresa. Con las llaves adentro revelaría las llaves de firma
-- de TODAS las empresas, y cualquiera que la alcanzara podría firmar avisos a nombre de quien
-- quisiera. La llave de cada candidata se lee después, ya con el tenant fijado.
--
-- DEVUELVE VARIAS FILAS A PROPÓSITO: dos empresas pueden registrar el mismo id de tienda —pasa en
-- el ambiente de pruebas, donde las plataformas reparten tiendas de demostración compartidas—.
-- Quién se lo queda lo decide el servicio, no esta consulta.
select connection_id, company_id, is_active
  from candidatas_del_aviso
 where external_store_id = $1 and lower(platform_name) = lower(sqlc.arg(platform_name)::text)
 order by connection_id;

-- name: LlaveDeFirmaDeLaConexion :one
-- La llave con la que se verifica un aviso de ESTA empresa. Corre con el tenant ya fijado, o sea
-- bajo RLS: es lo que mantiene el secreto dentro del aislamiento.
--
-- Trae la empresa y la plataforma de la FILA porque son la AAD con la que se cifró: un cifrado
-- copiado a la fila de otra empresa no descifra.
select k.company_id, k.delivery_platform_id, k.key_primary_encrypted, k.key_secondary_encrypted
  from platform_connections c
  join platform_webhook_keys k
    on k.delivery_platform_id = c.delivery_platform_id
 where c.id = $1;

-- ---------------------------------------------------------------------------------------------
-- Los avisos que llegaron
-- ---------------------------------------------------------------------------------------------

-- name: InsertWebhookEvent :one
-- Se escribe ANTES de llamar a la plataforma por el detalle, en su propia transacción: si el
-- proceso se muere a media llamada, el aviso ya está en disco y el reintento lo encuentra.
insert into platform_webhook_events (event_id, event_type, connection_id, raw_body)
values ($1, $2, $3, $4)
-- El arbitrio va por (company_id, event_id) porque el único es por empresa: la fila de OTRA
-- empresa es invisible bajo RLS, y arbitrar por `event_id` solo hacía que el insert no devolviera
-- nada, el servicio lo leyera como «ya procesado» y el pedido se perdiera con un 200.
on conflict (company_id, event_id) do nothing
returning id;

-- name: MarkWebhookEventDone :exec
update platform_webhook_events
   set processed_at = now(), outcome = $2, failure_kind = $3
 where id = $1;

-- name: GetWebhookEventByExternalID :one
select id, event_id, event_type, connection_id, processed_at, outcome, failure_kind
  from platform_webhook_events
 where event_id = $1;

-- ---------------------------------------------------------------------------------------------
-- Los pedidos que esperan decisión
-- ---------------------------------------------------------------------------------------------

-- name: InsertIncomingOrder :one
insert into platform_incoming_orders (
  connection_id, external_order_id, display_id, placed_at, decide_before,
  service_type, customer_name, total, raw_detail, special_instructions,
  scheduled_from, scheduled_to
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, sqlc.narg('special_instructions'),
  sqlc.narg('scheduled_from'), sqlc.narg('scheduled_to'))
on conflict (company_id, connection_id, external_order_id) do nothing
returning id;

-- name: InsertIncomingOrderLine :one
insert into platform_incoming_order_lines (
  incoming_order_id, parent_line_id, external_item_id, external_name,
  quantity, unit_price, product_id, modifier_option_id, special_instructions, allergy
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, sqlc.narg('allergy'))
returning id;

-- name: ListPendingIncomingOrders :many
-- Lo que pinta el aviso de la tableta. Ordenado por urgencia: el más cerca de expirar primero, que
-- es el único orden que le sirve a quien tiene que decidir.
select o.id, o.connection_id, p.name as platform_name, o.external_order_id, o.display_id,
       o.placed_at, o.decide_before, o.service_type, o.customer_name, o.total,
       -- El sonido propio de su plataforma (spec 112); nulo = el base de la empresa.
       p.incoming_sound, o.special_instructions, o.scheduled_from, o.scheduled_to
  from platform_incoming_orders o
  join platform_connections c on c.id = o.connection_id
  join delivery_platforms p on p.id = c.delivery_platform_id
 where o.state = 'pendiente'
   -- Vencido ya no se decide (domain.IsPending): la plataforma lo canceló sola. Sin este filtro, si
   -- su aviso de cancelación no llega, la alerta continua sonaría para siempre por un pedido muerto.
   -- La hora la pone el servicio y no `now()`: es la misma con la que decide al aceptar, y se prueba.
   and (o.decide_before is null or o.decide_before > @now::timestamptz)
 -- El desempate fija el orden: dos tabletas tienen que pintar la misma lista.
 order by o.decide_before nulls last, o.placed_at, o.id;

-- name: ListLinesOfIncomingOrders :many
-- Los renglones de varios pedidos de un golpe. Uno por pedido sería N+1 sobre la consulta que la
-- tableta repite cada pocos segundos.
select id, incoming_order_id, parent_line_id, external_item_id, external_name,
       quantity, unit_price, product_id, modifier_option_id, special_instructions, allergy
  from platform_incoming_order_lines
 where incoming_order_id = any(sqlc.arg(ids)::bigint[])
 order by incoming_order_id, parent_line_id nulls first, id;

-- name: GetIncomingOrder :one
select o.id, o.connection_id, p.name as platform_name, o.external_order_id, o.display_id,
       o.placed_at, o.decide_before, o.state, o.service_type, o.customer_name, o.total,
       o.order_id, o.decided_by, o.settled_at, o.deny_reason, c.external_store_id, o.raw_detail,
       o.special_instructions
  from platform_incoming_orders o
  join platform_connections c on c.id = o.connection_id
  join delivery_platforms p on p.id = c.delivery_platform_id
 where o.id = $1;

-- name: GetIncomingOrderByExternalID :one
select id, connection_id, state, order_id, decided_by, coalesce(display_id, external_order_id)::text as display_id
  from platform_incoming_orders
 where connection_id = $1 and external_order_id = $2;

-- name: GetAcceptedIncomingByOrder :one
-- El pedido entrante aceptado que dio origen a un pedido del POS (spec 114): de él sale a qué
-- plataforma y a qué tienda avisar si el POS lo cancela. `order_id` no es único; vale el aceptado
-- más reciente.
select o.id, p.name as platform_name, o.external_order_id, c.external_store_id
  from platform_incoming_orders o
  join platform_connections c on c.id = o.connection_id
  join delivery_platforms p on p.id = c.delivery_platform_id
 where o.order_id = $1 and o.state = 'aceptado'
 order by o.settled_at desc, o.id desc
 limit 1;

-- name: AcceptIncomingOrder :execrows
-- `where state = 'pendiente'` DENTRO del update, no en un select previo: dos tabletas pueden tocar
-- Aceptar al mismo tiempo, y quien no gane tiene que enterarse. Con :execrows, cero filas significa
-- «ya estaba decidido» y el handler responde 409 en vez de fingir que hizo algo.
update platform_incoming_orders
   set state = 'aceptado', settled_at = now(), decided_by = $2, order_id = $3
 where id = $1 and state = 'pendiente';

-- name: CancelIncomingOrder :execrows
-- La plataforma avisó que canceló. `where state = 'pendiente'` DENTRO del update: si una tableta lo
-- aceptó un instante antes, el aviso llega tarde y no debe pisar un `aceptado` (además el check
-- `quien_decidio` reventaría y el webhook respondería 500). Cero filas = nada que cambiar.
update platform_incoming_orders
   set state = 'cancelado', settled_at = now()
 where connection_id = $1 and external_order_id = $2 and state = 'pendiente';

-- name: DenyIncomingOrder :execrows
update platform_incoming_orders
   set state = 'rechazado', settled_at = now(), decided_by = $2, deny_reason = $3
 where id = $1 and state = 'pendiente';

-- name: ListOrphanPlatformOrders :many
-- Los pedidos de plataforma que se aceptaron SIN turno abierto y que le tocan al turno que se abre.
--
-- Solo los del MISMO día de operación: un pedido de hace tres días aparecería como ingreso de hoy.
--
-- Se listan para reclamarlos uno por uno con su pago (ReclamarPedidosDePlataformaHuerfanos).
select o.id
  from orders o
 where o.register_session_id is null
   and o.delivery_platform_id is not null
   and o.business_date = $1
   -- Spec 110: lo aceptado mientras el negocio cobraba sin abrir caja no entra a ningún corte.
   and not o.without_register
   -- Solo los de la sucursal del turno (0076): el turno de una sucursal no se queda con los
   -- pedidos que llegaron a la tienda de otra.
   and o.branch_id = (select r.branch_id from register_sessions rs
                        join cash_registers r on r.id = rs.register_id
                       where rs.id = sqlc.arg('session_id'))
 order by o.opened_at;

-- name: ClaimPlatformOrder :exec
-- Le da turno a UN pedido huérfano. Va dentro de la transacción que abre el turno. Sin número
-- (spec 104): la referencia nació al aceptarlo.
update orders
   set register_session_id = $2
 where id = $1 and register_session_id is null;

-- name: ClaimPlatformOrderPayments :exec
-- Los pagos del pedido huérfano entran al MISMO turno que el pedido (spec 031, D5). Reclamar solo el
-- pedido dejaba su venta en el corte y su dinero en ninguno: el esperado filtra los pagos por su
-- propio turno.
update order_payments
   set register_session_id = $2
 where order_id = $1 and register_session_id is null;

-- name: GetPlatformPaymentMethod :one
-- El método de pago de una plataforma, en línea o en efectivo.
--
-- Existe uno por plataforma y por forma de cobro («Uber Eats en línea», «Uber Eats efectivo»)
-- desde antes de esta feature, porque la captura manual ya los usaba. Aquí solo se elige el que
-- corresponde: un pedido que el cliente pagó en la app NO es lo mismo que uno contra entrega, y
-- meterlos en el mismo cajón hace que el corte pida efectivo que nadie recibió.
select id from payment_methods
 where delivery_platform_id = $1
   and is_active
   and (name ilike '%efectivo%') = sqlc.arg(en_efectivo)::boolean
 limit 1;

-- name: CreatePlatformOrderPayment :exec
-- El pago de un pedido de plataforma. `register_session_id` puede ir NULL: la cocina no espera a
-- que alguien abra caja, y el pedido se enlaza al turno que se abra después.
--
-- `business_date`: el día de negocio del cobro, por el reloj de la app (spec 031).
insert into order_payments (order_id, payment_method_id, amount, register_session_id, received_by,
                            reference, client_uuid, business_date)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SeedPlatformPaymentMethods :exec
-- Los dos métodos de cobro de una plataforma, al CONECTAR la tienda.
--
-- `SeedBasePaymentMethods` los deja fuera a propósito y con razón: «vender por Uber exige que ese
-- negocio haya hecho su propia vinculación con la plataforma, y darle formas de cobro que no tiene
-- contratadas es peor que no darle ninguna». Conectar la tienda ES esa vinculación — es el momento
-- exacto que ese comentario nombra.
--
-- Sin esto, aceptar el primer pedido falla con «falta el método de pago», y el operador no tiene
-- desde dónde arreglarlo: los métodos de plataforma no se crean desde ninguna pantalla.
--
-- Dos y no uno: un pedido pagado en la aplicación NO es lo mismo que uno contra entrega, y meterlos
-- en el mismo cajón hace que el corte pida efectivo que nadie recibió. `is_cash` y
-- `affects_cash_drawer` solo en el de efectivo, que es lo que el check de la 0067 exige.
insert into payment_methods (company_id, name, kind, delivery_platform_id, is_cash,
                             affects_cash_drawer, is_active, sort_key, auto_declare)
values
  ($1, sqlc.arg(nombre_en_linea)::text,  'plataforma', $2, false, false, true, 400, false),
  ($1, sqlc.arg(nombre_efectivo)::text, 'plataforma', $2, true,  true,  true, 410, false)
on conflict (company_id, name) do nothing;

-- name: ReclaimWebhookEvent :one
-- Volver a procesar un aviso que se reintenta. Solo si falló, o si quedó sin cerrar hace más de un
-- minuto (el proceso murió a media llamada): uno sin cerrar más reciente lo está procesando otra
-- petición AHORA, y reprocesarlo mandaría dos confirmaciones a la plataforma.
--
-- Sin fila = otro lo tiene o ya quedó bien: se confirma como repetido. Hasta la spec 105 un aviso
-- fallido se confirmaba en el reintento sin reprocesarse, y el pedido se perdía con un 200.
--
-- Los tres campos juntos: el check `coherente` exige outcome y processed_at nulos a la vez.
update platform_webhook_events
   set outcome = null, processed_at = null, failure_kind = null
 where id = $1
   and (outcome = 'fallido'
        or (outcome is null and received_at < now() - interval '60 seconds'))
returning id;

-- name: InsertCancelledIncomingOrder :one
-- La cancelación llegó ANTES que el pedido (los avisos no traen orden garantizado). Se registra que
-- el pedido existió y que la plataforma lo canceló, para que su aviso de pedido tardío choque con
-- el único del folio y no se confirme ni entre a cocina.
--
-- `service_type` es not null y aquí no se conoce: va 'domicilio' fijo. Ninguna lectura debe tomar
-- el tipo de servicio de una fila cancelada sin detalle (`raw_detail` nulo).
insert into platform_incoming_orders (connection_id, external_order_id, service_type, state, settled_at)
values ($1, $2, 'domicilio', 'cancelado', now())
on conflict (company_id, connection_id, external_order_id) do nothing
returning id;

-- name: ListPlatformOrdersNotDelivered :many
-- Lo que entró de una plataforma y no se entregó, para «Pedidos › Cerrados»: rechazado, cancelado
-- antes de decidir, vencido sin decidir y cancelado después de aceptado. Sin esto, el pedido que la
-- plataforma canceló o dejó vencer desaparecía de la tableta sin rastro.
--
-- El VENCIDO no tiene estado propio: la plataforma no avisa cuando vence (medido con Uber el
-- 2026-12-10), así que se deriva del plazo con la hora del servicio (@now), la misma con la que
-- `domain.IsPending` decide si todavía se acepta. Guardarlo exigiría un proceso que lo marque.
--
-- La fila sin hora del pedido es la cancelación que llegó antes que su aviso (InsertCancelledIncomingOrder):
-- no tiene nada que mostrar.
select o.id, o.order_id, p.name as platform_name, o.external_order_id, o.display_id,
       o.customer_name, o.total, o.placed_at, o.deny_reason,
       (case
          when o.state in ('pendiente', 'expirado') then 'expired'
          when o.state = 'rechazado' then 'rejected'
          when o.state = 'cancelado' then 'cancelled'
          else 'cancelled_after_accept'
        end)::text as outcome,
       coalesce(ord.cancel_reason, '')::text as order_cancel_reason,
       coalesce(ord.cancelled_at, o.settled_at, o.decide_before, o.placed_at)::timestamptz as closed_at
  from platform_incoming_orders o
  join platform_connections c on c.id = o.connection_id
  join delivery_platforms p on p.id = c.delivery_platform_id
  left join orders ord on ord.id = o.order_id
 where o.placed_at is not null
   -- `expirado` existe en el enum y hoy nada lo escribe; si algo lo escribe, sigue saliendo aquí.
   and (o.state in ('rechazado', 'cancelado', 'expirado')
        or (o.state = 'pendiente' and o.decide_before <= @now::timestamptz)
        or (o.state = 'aceptado' and ord.status = 'cancelada'))
   and coalesce(ord.cancelled_at, o.settled_at, o.decide_before, o.placed_at) >= @since::timestamptz
 order by closed_at desc, o.id desc
 limit 200;

-- name: ListOptionSnapshotsForPlatformLines :many
-- Lo que se copia en las opciones del renglón al aceptar: nombre y grupo del catálogo y su costo
-- vigente, como el mostrador.
select mo.id, mo.name::text as name, mg.name::text as group_title, mo.current_cost
  from modifier_options mo
  join modifier_groups mg on mg.id = mo.group_id
 where mo.id = any(sqlc.arg(ids)::bigint[]);

-- name: ListProductCostsForPlatformLines :many
-- El costo vigente de los platillos emparejados: el renglón de plataforma lo copia, como el mostrador.
select id, current_cost from products where id = any(sqlc.arg(ids)::bigint[]);

-- name: PlatformThatCollectedOrder :one
-- La plataforma que cobró el pedido y el número que el cliente ve en su app, si entró por la API;
-- sin fila si se capturó en el POS.
select p.name::text as platform_name, coalesce(i.display_id, '')::text as display_id,
       i.scheduled_from, i.scheduled_to
  from platform_incoming_orders i
  join platform_connections c on c.id = i.connection_id
  join delivery_platforms p on p.id = c.delivery_platform_id
 where i.order_id = sqlc.arg(order_id)::bigint
 order by i.id
 limit 1;

-- name: ListOrphanCounterOrders :many
-- Los pedidos de MOSTRADOR (no llegaron por la API de una plataforma) tomados sin turno en la sucursal
-- del turno que se abre, desde el último cierre de su caja principal (sin cierre: las últimas 24 h).
-- Spec 108. Sin filtro de día, a diferencia de ListOrphanPlatformOrders: un pedido de mostrador sin
-- turno nunca se cobró (cobrar exige caja), así que no trae dinero de otro día.
--
-- EL PERIODO SE ESCRIBE IGUAL AQUÍ Y EN FolioNamesUsedWithoutShift, y se editan juntos (allá el porqué
-- de los 5 minutos).
select o.id, o.folio_name
  from orders o
 where o.register_session_id is null
   and o.branch_id = (select r.branch_id from register_sessions rs
                        join cash_registers r on r.id = rs.register_id
                       where rs.id = sqlc.arg('session_id'))
   and not exists (select 1 from platform_incoming_orders pio where pio.order_id = o.id)
   -- Spec 110: lo tomado o cobrado mientras el negocio cobraba sin abrir caja no entra a ningún corte.
   and not o.without_register
   and o.opened_at > coalesce(
     (select max(rs.closed_at) from register_sessions rs join cash_registers r on r.id = rs.register_id
       where r.is_primary and r.branch_id = o.branch_id and rs.status = 'cerrada') - interval '5 minutes',
     now() - interval '24 hours')
 order by o.opened_at;

-- name: ClaimCounterOrder :execrows
-- Le da al pedido de mostrador sin turno el turno en el que se cobra (spec 108): la red de lo que la
-- apertura no alcanzó. Los de plataforma por API se quedan con su regla.
update orders o
   set register_session_id = sqlc.arg('session_id')
 where o.id = sqlc.arg('id') and o.register_session_id is null
   and not exists (select 1 from platform_incoming_orders pio where pio.order_id = o.id)
   -- Spec 110: un pedido con algo cobrado sin abrir caja se queda fuera de todo corte; lo que se cobre
   -- de él con caja entra al corte como dinero, sin traer la venta completa.
   and not o.without_register;

-- name: OrderNoticeCandidates :many
-- Lo mismo que CandidatasDelAviso, pero por el pedido: un `delivery.state_changed` de Uber llega sin
-- tienda y solo con el id del pedido (spec 111). Corre sin empresa fijada por la misma razón, contra
-- una vista con dueño propio que no trae ninguna llave. Varias filas solo si el mismo id de pedido
-- está en dos conexiones; quién se lo queda lo decide la firma, como con la tienda.
select connection_id, company_id, is_active
  from order_notice_candidates
 where external_order_id = $1 and lower(platform_name) = lower(sqlc.arg(platform_name)::text)
 order by connection_id;
