-- +goose Up

-- EL REGISTRO DE AVISOS DE PLATAFORMAS (spec 106): un renglón por petición que llegó a la puerta
-- pública de Uber o de DiDi, aceptada o rechazada.
--
-- Existe porque el 2026-12-09 se perdió un pedido de prueba: el aviso se rechazó con 400, Uber no
-- reintenta un 4xx, y no quedó NADA de lo que llegó. Lo aceptado ya se guardaba en
-- `platform_webhook_events`; lo rechazado no tenía dónde.
--
-- Solo agrega una tabla nueva: la versión anterior de la API no la conoce y sigue funcionando.
set local lock_timeout = '3s';

create table platform_webhook_deliveries (
  id                  bigint generated always as identity primary key,
  received_at         timestamptz not null default now(),
  -- Texto validado en domain y no FK a delivery_platforms: ese id es por empresa, y un rechazado no
  -- tiene empresa. Sin check cerrado: una plataforma nueva no debe costar una migración.
  platform            text not null check (char_length(platform) between 1 and 32),
  event_type          text,
  -- La tienda que dice el sobre. En un rechazado NO está autenticada: es lo que alguien escribió.
  external_store_id   text,
  -- SIN DEFAULT a propósito, a diferencia de las demás tablas de empresa: `default
  -- current_setting('app.company_id')` le pondría a un rechazado la empresa que traiga pegada una
  -- conexión reciclada. La empresa solo la pone quien autenticó el aviso.
  company_id          bigint references companies(id) on delete cascade,
  -- Copias de lo resuelto en ese momento, sin FK: la auditoría no debe cambiar ni desaparecer porque
  -- alguien renombró una sucursal o quitó una conexión. Y la consola no puede leer `branches`, por
  -- eso el nombre va aquí.
  branch_id           bigint,
  branch_name         text,
  connection_id       bigint,
  outcome             text not null check (outcome in ('accepted', 'duplicate', 'rejected', 'failed')),
  reason              text check (reason in ('unauthenticated', 'wrong_environment', 'invalid',
                                             'too_large', 'platform_disabled', 'processing')),
  -- La clase del fallo, nunca el mensaje: el error de una API ajena puede traer datos del cliente
  -- o un secreto (mismo criterio que platform_webhook_events.failure_kind).
  failure_kind        text,
  status_code         smallint not null check (status_code between 100 and 599),
  environment_header  text,
  environment_unknown boolean not null default false,
  content_type        text,
  user_agent          text,
  -- Si venía firma. LA FIRMA NUNCA: con ella cualquiera que lea la consola repetiría el aviso.
  has_signature       boolean not null,
  body_bytes          integer not null check (body_bytes between 0 and 65536),
  body_truncated      boolean not null,
  body_omitted        boolean not null,
  -- bytea y no text: una puerta pública recibe bytes arbitrarios, y un \0 o UTF-8 inválido en text
  -- haría fallar justo el insert del aviso raro que se quiere ver.
  body                bytea check (octet_length(body) <= 65536),

  check ((outcome in ('rejected', 'failed')) = (reason is not null)),
  check (company_id is not null or (branch_id is null and connection_id is null)),
  check (not (body_omitted and body is not null)),
  check (body is null or octet_length(body) <= body_bytes)
);

create index platform_webhook_deliveries_received on platform_webhook_deliveries (received_at desc, id desc);
create index platform_webhook_deliveries_company on platform_webhook_deliveries (company_id, received_at desc, id desc);
create index platform_webhook_deliveries_problems on platform_webhook_deliveries (received_at desc, id desc)
  where outcome in ('rejected', 'failed');
create index platform_webhook_deliveries_no_company on platform_webhook_deliveries (received_at desc, id desc)
  where company_id is null;

alter table platform_webhook_deliveries enable row level security;

-- La política de empresa de siempre, para leer: el rol del negocio ve lo de su empresa y nada sin
-- empresa (`null = x` no es verdadero). TestEveryCompanyTableIsIsolated la exige.
create policy tenant_isolation on platform_webhook_deliveries
  for select to gatobobah_app
  using (company_id = nullif(current_setting('app.company_id', true), '')::bigint);

-- Insertar: lo de la empresa de la sesión, o sin empresa (el rechazado que no se pudo atribuir).
-- La inserción va SIN `returning`: con él, Postgres exige que la fila nueva pase también la
-- política de select, y una sin empresa no la pasa.
create policy tenant_insert on platform_webhook_deliveries
  for insert to gatobobah_app
  with check (company_id is null
              or company_id = nullif(current_setting('app.company_id', true), '')::bigint);

-- LA CONSOLA LO LEE TODO, cuerpo incluido, también los datos de clientes de DiDi: decisión del
-- dueño del 2026-12-09 (acceso permitido al staff; docs/security-owasp.md). Acotada a `select` y a
-- ese rol: las políticas se suman, y sin el `to` cada empresa del POS leería todo.
create policy platform_reads_every_delivery on platform_webhook_deliveries
  for select to gatobobah_platform using (true);

-- Sin update ni delete para ningún rol de servicio: nadie altera la auditoría.
grant select, insert on platform_webhook_deliveries to gatobobah_app;
grant select on platform_webhook_deliveries to gatobobah_platform;

-- +goose Down

-- Revertir PIERDE el registro de avisos y no se recupera. No toca nada del negocio: los avisos
-- aceptados siguen en platform_webhook_events.
drop table if exists platform_webhook_deliveries;
