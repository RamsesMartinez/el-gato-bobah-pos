-- El registro de avisos de plataformas (spec 106).

-- name: InsertWebhookDelivery :exec
-- SIN `returning`, a propósito: con él Postgres exige que la fila nueva pase también la política de
-- select, y un aviso sin empresa no la pasa. La inserción del rechazado fallaría siempre.
insert into platform_webhook_deliveries (
  platform, event_type, external_store_id, company_id, branch_id, branch_name, connection_id,
  outcome, reason, failure_kind, status_code, environment_header, environment_unknown,
  content_type, user_agent, has_signature, body_bytes, body_truncated, body_omitted, body
) values (
  @platform, sqlc.narg('event_type'), sqlc.narg('external_store_id'), sqlc.narg('company_id'),
  sqlc.narg('branch_id'), sqlc.narg('branch_name'), sqlc.narg('connection_id'),
  @outcome, sqlc.narg('reason'), sqlc.narg('failure_kind'), @status_code,
  sqlc.narg('environment_header'), @environment_unknown, sqlc.narg('content_type'),
  sqlc.narg('user_agent'), @has_signature, @body_bytes, @body_truncated, @body_omitted, sqlc.narg('body')
);

-- name: GetConnectionBranch :one
-- La sucursal de una conexión, leída con la empresa del aviso fijada: es la copia que guarda el
-- registro, porque la consola no puede leer `branches`.
select b.id, b.name
from platform_connections c
join branches b on b.id = c.branch_id and b.company_id = c.company_id
where c.id = @connection_id;

-- name: ListWebhookDeliveries :many
-- SIN `body`: una página de 50 avisos de hasta 64 KB cada uno es la lista más pesada de la consola.
-- El `where` es el MISMO de CountWebhookDeliveries; se editan juntos.
select d.id, d.received_at, d.platform, d.event_type, d.external_store_id, d.company_id,
       co.name as company_name, d.branch_id, d.branch_name, d.outcome, d.reason, d.status_code,
       d.environment_header, d.environment_unknown, d.body_bytes
from platform_webhook_deliveries d
left join companies co on co.id = d.company_id
where (sqlc.narg('platform')::text is null or d.platform = sqlc.narg('platform'))
  and (sqlc.narg('company_id')::bigint is null or d.company_id = sqlc.narg('company_id'))
  and (sqlc.narg('no_company')::boolean is not true or d.company_id is null)
  and (sqlc.narg('branch_id')::bigint is null or d.branch_id = sqlc.narg('branch_id'))
  and (sqlc.narg('outcome')::text is null or d.outcome = sqlc.narg('outcome'))
  and d.received_at >= @from_ts and d.received_at < @to_ts
order by d.received_at desc, d.id desc
limit @lim offset @off;

-- name: CountWebhookDeliveries :one
select count(*)
from platform_webhook_deliveries d
where (sqlc.narg('platform')::text is null or d.platform = sqlc.narg('platform'))
  and (sqlc.narg('company_id')::bigint is null or d.company_id = sqlc.narg('company_id'))
  and (sqlc.narg('no_company')::boolean is not true or d.company_id is null)
  and (sqlc.narg('branch_id')::bigint is null or d.branch_id = sqlc.narg('branch_id'))
  and (sqlc.narg('outcome')::text is null or d.outcome = sqlc.narg('outcome'))
  and d.received_at >= @from_ts and d.received_at < @to_ts;

-- name: GetWebhookDelivery :one
select d.id, d.received_at, d.platform, d.event_type, d.external_store_id, d.company_id,
       co.name as company_name, d.branch_id, d.branch_name, d.connection_id, d.outcome, d.reason,
       d.failure_kind, d.status_code, d.environment_header, d.environment_unknown, d.content_type,
       d.user_agent, d.has_signature, d.body_bytes, d.body_truncated, d.body_omitted, d.body
from platform_webhook_deliveries d
left join companies co on co.id = d.company_id
where d.id = @id;

-- name: ListWebhookDeliveryBranches :many
-- Las sucursales que aparecen en el registro de una empresa: de dónde sale el filtro de sucursal sin
-- darle a la consola permiso sobre `branches`. Con el nombre más reciente de cada una.
select distinct on (d.branch_id) d.branch_id::bigint as id, d.branch_name::text as name
from platform_webhook_deliveries d
where d.company_id = @company_id and d.branch_id is not null and d.branch_name is not null
order by d.branch_id, d.received_at desc;
