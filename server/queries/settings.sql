-- name: GetBusinessSettings :one
-- Una fila por empresa (la PK pasó a company_id en 0023); RLS ya la restringe al tenant actual,
-- así que basta con leer su única fila. (Antes: where id = true, con la columna id que 0023 quitó
-- → 42703 en runtime; sqlc no valida columnas del WHERE, por eso no lo atrapaba make sqlc.)
--
-- NO selecciona logo_bytes a propósito: esta query corre en el camino del cobro (el POS la pide
-- para el costo de envío) y no tiene por qué mover 256 KB de imagen en cada pedido. El binario
-- se pide aparte con GetTicketLogo.
select delivery_fee,
       business_name,
       address,
       phone,
       header_note,
       footer_note,
       auto_print_on_close,
       timezone,
       print_free_modifiers,
       print_kitchen_ticket,
       corte_de_vista,
       blind_cash_count,
       pin_only_unlock,
       lock_after_seconds,
       session_hours,
       folio_scheme,
       costing_method,
       stock_item_label,
       waste_approval_threshold,
       expected_waste_pct,
       expected_waste_deducts,
       charge_without_register,
       (logo_bytes is not null)::boolean as has_logo,
       logo_updated_at,
       updated_at,
       updated_by
from business_settings
limit 1;

-- name: UpdateDeliveryFee :one
-- Sin WHERE: RLS acota el UPDATE a la fila de la empresa actual (hay exactamente una).
update business_settings
set delivery_fee = $1, updated_at = now(), updated_by = $2
returning delivery_fee, updated_at, updated_by;

-- name: UpdateBusinessInfo :exec
-- La identidad del ticket y el interruptor de impresión automática. Los strings vacíos se guardan
-- como NULL para que "sin dato" tenga una sola representación en la base.
-- Los ::text no son decorativos: sin ellos sqlc no infiere el tipo del argumento de nullif y
-- genera interface{}, que tira al piso el chequeo de tipos entre Go y la query.
update business_settings
set business_name       = sqlc.arg(business_name),
    address             = nullif(sqlc.arg(address)::text, ''),
    phone               = nullif(sqlc.arg(phone)::text, ''),
    header_note         = nullif(sqlc.arg(header_note)::text, ''),
    footer_note         = nullif(sqlc.arg(footer_note)::text, ''),
    auto_print_on_close = sqlc.arg(auto_print_on_close),
    -- La zona decide la FECHA de negocio: de qué día es una venta, un corte o un gasto. Se valida
    -- como nombre IANA real en la frontera (domain.ValidTimezone) antes de llegar aquí.
    timezone            = sqlc.arg(timezone),
    print_free_modifiers = sqlc.arg(print_free_modifiers),
    print_kitchen_ticket = sqlc.arg(print_kitchen_ticket),
    corte_de_vista = sqlc.arg(corte_de_vista),
    -- ARQUEO CIEGO: si quien cuenta el cajón ve lo que el sistema espera. Encendido, la diferencia
    -- aparece DESPUÉS de confirmar el cierre. Es un control contra que alguien acomode lo que
    -- declara para que cuadre, y por eso es política del negocio y no preferencia de quien opera.
    --
    -- Encenderlo ENMIENDA FR-005 de la spec 003 ("la diferencia se ve antes de confirmar"), que
    -- sigue siendo el comportamiento por default. Las dos reglas protegen cosas distintas: aquella
    -- al operador honesto de su propio error de suma, esta al negocio de quien no lo es.
    blind_cash_count = sqlc.arg(blind_cash_count),
    pin_only_unlock = sqlc.arg(pin_only_unlock),
    lock_after_seconds = sqlc.arg(lock_after_seconds),
    session_hours = sqlc.arg(session_hours),
    -- Con qué se nombran los pedidos. Cambiarlo NO renombra nada ya vendido: el nombre se guarda en
    -- orders.folio_name al crear el pedido. La bolsa del esquema viejo se queda como estaba, así que
    -- volver a él continúa la vuelta que iba a medias en vez de empezar de cero.
    folio_scheme = sqlc.arg(folio_scheme),
    updated_at          = now(),
    updated_by          = sqlc.arg(updated_by);

-- name: GetTicketLogo :one
-- La única query que trae el binario. Se sirve por su propio endpoint, con su propio caché.
select logo_bytes, logo_mime, logo_updated_at
from business_settings
limit 1;

-- name: SetTicketLogo :exec
update business_settings
set logo_bytes = $1, logo_mime = $2, logo_updated_at = now(), updated_at = now(), updated_by = $3;

-- name: ClearTicketLogo :exec
-- Los tres a NULL juntos: el check business_settings_logo_pair no admite bytes sin mime.
update business_settings
set logo_bytes = null, logo_mime = null, logo_updated_at = null, updated_at = now(), updated_by = $1;

-- name: SeedBusinessSettings :exec
-- Fila de ajustes para una empresa recién creada. Sin ella el negocio nace sin zona horaria y sus
-- fechas se calcularían en UTC, que es el bug que arregló 0038.
--
-- company_id NO se lista: lo pone el DEFAULT desde el GUC del tenant, igual que el resto del repo.
-- Y no se puede listar aunque se quisiera — 0023 agregó esa columna con SQL dinámico, que sqlc no
-- parsea, así que para sqlc la columna no existe. Corre dentro de WithTenant o entra NULL.
--
-- `on conflict do nothing` sin destino: sirve para cualquier restricción y no depende de conocer
-- el nombre de la PK, que también cambió en 0023.
insert into business_settings (business_name, delivery_fee)
values ($1, 0)
on conflict do nothing;

-- name: UpdateInventorySettings :one
-- Cómo se costea un insumo al comprarlo y cómo se le dice a lo que se guarda en el almacén (spec
-- 038). Devuelve el método anterior para la bitácora.
update business_settings b
   set costing_method = sqlc.arg(costing_method), stock_item_label = sqlc.arg(stock_item_label),
       updated_at = now(), updated_by = sqlc.arg(updated_by)
  from (select costing_method from business_settings limit 1) old
returning old.costing_method as previous_method;

-- name: SetExpectedWasteDeducts :one
-- «La merma esperada también descuenta del almacén» (spec 096, subida 2). Devuelve el valor anterior
-- para la bitácora. Sin where: una fila por empresa y RLS la acota (ver SetGeneralExpectedWaste).
update business_settings bs set expected_waste_deducts = sqlc.arg(deducts), updated_at = now(), updated_by = sqlc.arg(updated_by)
  from (select expected_waste_deducts from business_settings limit 1) old
returning old.expected_waste_deducts as previous;
