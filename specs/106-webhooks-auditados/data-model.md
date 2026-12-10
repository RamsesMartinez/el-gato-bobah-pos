# Data Model: Avisos de plataformas auditados

## platform_webhook_deliveries (migración 0139)

Un renglón por petición que llegó a `POST /api/v1/webhooks/{plataforma}` de una plataforma conocida y
pasó el límite por IP.

| Columna | Tipo | Nulo | Nota |
|---|---|---|---|
| `id` | bigint identity | no | PK |
| `received_at` | timestamptz | no | default `now()` |
| `platform` | text | no | `char_length between 1 and 32`; el valor lo valida `domain` (nombres de `delivery_platforms`): un check cerrado obligaría a otra migración por plataforma |
| `event_type` | text | sí | del sobre, si se pudo leer (acotado a 64) |
| `external_store_id` | text | sí | tienda de la plataforma según el sobre (acotado a 128); sin autenticar en los rechazados |
| `company_id` | bigint | sí | FK `companies(id) on delete cascade`; solo si la firma identificó a la empresa. **Sin default** `current_setting(...)`: en una conexión reciclada atribuiría un rechazado a otra empresa |
| `branch_id` | bigint | sí | copia; sin FK |
| `branch_name` | text | sí | copia del nombre de la sucursal en ese momento |
| `connection_id` | bigint | sí | copia; sin FK |
| `outcome` | text | no | check `in ('accepted', 'duplicate', 'rejected', 'failed')` |
| `reason` | text | sí | check `in ('unauthenticated', 'wrong_environment', 'invalid', 'too_large', 'platform_disabled', 'processing')`; obligatoria si `outcome in ('rejected','failed')`, nula si no |
| `failure_kind` | text | sí | clase del fallo (`domain.ClaseDeFallo`), nunca el mensaje |
| `status_code` | smallint | no | código HTTP respondido |
| `environment_header` | text | sí | `X-Environment` recortado a 128 |
| `environment_unknown` | boolean | no | se procesó con un ambiente desconocido (default false) |
| `content_type` | text | sí | recortado a 256 |
| `user_agent` | text | sí | recortado a 256 |
| `has_signature` | boolean | no | venía firma (nunca la firma) |
| `body_bytes` | integer | no | bytes leídos (≤ 64 KB) |
| `body_truncated` | boolean | no | lo guardado es menos que lo recibido (excedía 64 KB, o se recortó a 8 KB) |
| `body_omitted` | boolean | no | no se guardó el cuerpo por el cupo anti-abuso |
| `body` | bytea | sí | hasta 64 KB si el aviso se autenticó; hasta 8 KB si se rechazó por firma o tienda (lo que cualquiera fabrica) |

**Checks**: `(outcome in ('rejected','failed')) = (reason is not null)`; `body_bytes between 0 and 65536`;
`octet_length(body) <= 65536`; `company_id is not null or (branch_id is null and connection_id is null)`;
`not (body_omitted and body is not null)`; `body is null or octet_length(body) <= body_bytes`;
`status_code between 100 and 599`.

**Índices**: `(received_at desc, id desc)` para la lista global; `(company_id, received_at desc, id desc)` para
el filtro por empresa (y por la regla de RLS: empieza por `company_id`); parcial `(received_at desc, id desc)
where outcome in ('rejected','failed')` para la vista de problemas; parcial `(received_at) where company_id
is null` para el filtro «sin empresa» y para una poda futura. Se verifican con `explain` sobre ~500 mil
renglones sembrados en el test de la migración.

**RLS**: `enable row level security`.
- `tenant_isolation` (`for select to gatobobah_app`): `company_id = nullif(current_setting('app.company_id', true), '')::bigint`.
- `tenant_insert` (`for insert to gatobobah_app`): `with check (company_id is null or company_id = nullif(…)::bigint)`.
- `platform_read` (select para `gatobobah_platform`): `using (true)`.

**Inserción**: `:exec`, **sin `returning`** (un `returning` exige que la fila nueva pase también la
política de select, y una fila sin empresa no la pasa: la inserción de los rechazados fallaría). Con
empresa resuelta, por la conexión del tenant (`AcquireTenant`). La migración lleva `set local
lock_timeout = '3s'`.

**Lectura**: la lista selecciona columnas explícitas **sin `body`**; solo el detalle lo trae.

**GRANT**: `gatobobah_app`: `select, insert`; `gatobobah_platform`: `select`. Nadie más; sin `update`
ni `delete` para ningún rol de servicio.

**Respaldo anónimo**: la tabla se trunca en `scripts/respaldo-anonimo.sh` junto con
`platform_webhook_events`, y entra a la verificación `FUGAS`. Sus columnas de texto/binario quedan
cubiertas por ese truncado en `respaldo_anonimo_test.go`.

**Número de migración**: 0139 está tomado también por la rama de la 107; antes del PR se hace `git fetch`
y, si la 107 llegó primero a develop, esta renumera (archivo, test y citas en docs) de un tirón.

**Down**: `drop table platform_webhook_deliveries` (pierde la auditoría; no se niega: nada depende de
ella). Renglón en `guardedDownCleanup` no aplica.

## Tipos de dominio

- `EnvDecision`: `EnvMatch`, `EnvUnknown`, `EnvRejected`.
- `WebhookOutcome` y `WebhookReason`: constantes con los valores de los checks.
- `WebhookDeliveryFilter{Platform, CompanyID, NoCompany, BranchID, Outcome, From, To, Page}` con
  `Validate()` → `ErrValidation` ante plataforma, resultado o fechas inválidas, `to < from`, rango > 366
  días, sucursal sin empresa.
- `WebhookAlert(d) ServerAlert` y `TruncateHeader(s, n) string`.
