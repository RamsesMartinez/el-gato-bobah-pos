-- +goose Up
-- EL MENÚ DE UBER EATS DESDE EL POS (spec 123).
--
-- Cada tienda dice quién maneja su menú: la plataforma (por omisión, como hasta hoy) o el POS. Con el
-- POS a cargo se guardan los cambios por subir, cada subida con el menú que había antes —subir
-- reemplaza el menú publicado completo y allá no se deshace— y qué artículos agotó el POS.
--
-- Aditiva: la API anterior no nombra la columna y sus inserts toman el valor por omisión.
set local lock_timeout = '3s';

alter table platform_connections
  add column menu_manager text not null default 'platform'
    constraint platform_connections_menu_manager check (menu_manager in ('platform', 'pos'));

-- LOS CAMBIOS POR SUBIR: uno por artículo publicado o por producto que entra. Se borran al subirlos.
create table platform_menu_changes (
  id            bigint generated always as identity primary key,
  company_id    bigint not null default nullif(current_setting('app.company_id', true), '')::bigint
                references companies(id) on delete cascade,
  connection_id bigint not null,
  action        text not null,
  external_id   text,
  product_id    bigint,
  price         numeric(10,2),
  created_by    bigint not null,
  created_at    timestamptz not null default now(),
  constraint platform_menu_changes_shape check (case action
    when 'price'  then external_id is not null and product_id is null and price is not null and price >= 0
    when 'add'    then external_id is null and product_id is not null and price is not null and price > 0
    when 'remove' then external_id is not null and product_id is null and price is null
    else false end),
  constraint platform_menu_changes_id_len check (char_length(external_id) between 1 and 200),
  constraint platform_menu_changes_connection_of_company
    foreign key (company_id, connection_id) references platform_connections (company_id, id) on delete cascade,
  constraint platform_menu_changes_product_of_company
    foreign key (company_id, product_id) references products (company_id, id) on delete cascade,
  constraint platform_menu_changes_author_of_company
    foreign key (company_id, created_by) references users (company_id, id)
);
create unique index platform_menu_changes_one_per_item on platform_menu_changes (connection_id, external_id)
  where external_id is not null;
create unique index platform_menu_changes_one_per_product on platform_menu_changes (connection_id, product_id)
  where product_id is not null;
create index platform_menu_changes_by_store on platform_menu_changes (company_id, connection_id);

-- LAS SUBIDAS. `previous_menu` se confirma ANTES de enviar: si no se pudo guardar, no se envía. No se
-- podan y no se van con la tienda (no action): son lo único que permite volver atrás.
--
-- `changes` es lo que se reclamó: al cerrar solo se borra lo que siga igual, y una edición hecha
-- mientras se subía no se pierde.
create table platform_menu_uploads (
  id            bigint generated always as identity primary key,
  company_id    bigint not null default nullif(current_setting('app.company_id', true), '')::bigint
                references companies(id) on delete cascade,
  connection_id bigint not null,
  status        text not null default 'in_progress'
                constraint platform_menu_uploads_status
                check (status in ('in_progress', 'uploaded', 'rejected', 'unconfirmed')),
  previous_menu jsonb not null,
  sent_menu     jsonb not null,
  changes       jsonb not null default '[]',
  change_count  integer not null check (change_count >= 0),
  restored_from bigint,
  created_by    bigint not null,
  created_at    timestamptz not null default now(),
  finished_at   timestamptz,
  constraint platform_menu_uploads_finished check ((status = 'in_progress') = (finished_at is null)),
  constraint platform_menu_uploads_store_key unique (company_id, connection_id, id),
  constraint platform_menu_uploads_connection_of_company
    foreign key (company_id, connection_id) references platform_connections (company_id, id),
  constraint platform_menu_uploads_restored_from_same_store
    foreign key (company_id, connection_id, restored_from)
    references platform_menu_uploads (company_id, connection_id, id),
  constraint platform_menu_uploads_author_of_company
    foreign key (company_id, created_by) references users (company_id, id)
);
-- Una a la vez por tienda, y la sin confirmar también ocupa el lugar: antes de otra hay que comprobarla.
create unique index platform_menu_uploads_one_open on platform_menu_uploads (connection_id)
  where status in ('in_progress', 'unconfirmed');
create index platform_menu_uploads_recent on platform_menu_uploads (company_id, connection_id, created_at desc);

-- LO QUE EL POS AGOTÓ en cada tienda. No referencia el menú leído, por lo mismo que las parejas: podar
-- lecturas no debe olvidar qué hay que reactivar.
create table platform_item_availability (
  connection_id bigint not null,
  external_id   text not null check (char_length(external_id) between 1 and 200),
  company_id    bigint not null default nullif(current_setting('app.company_id', true), '')::bigint
                references companies(id) on delete cascade,
  name          text not null check (char_length(name) <= 300),
  -- Alguien lo agotó a mano desde «Se acabó».
  manual_out    boolean not null default false,
  manual_by     bigint,
  manual_at     timestamptz,
  -- El POS lo agotó. Se marca antes de llamar: con attempts > 0 no se sabe si llegó y se repite.
  sent_out      boolean not null default false,
  -- Ya estaba agotado allá y no fue el POS: ni se agota ni se reactiva.
  already_out   boolean not null default false,
  attempts      integer not null default 0 check (attempts >= 0),
  next_at       timestamptz not null default now(),
  alerted_at    timestamptz,
  primary key (connection_id, external_id),
  constraint platform_item_availability_manual
    check (manual_out = (manual_by is not null) and manual_out = (manual_at is not null)),
  constraint platform_item_availability_one_owner check (not (sent_out and already_out)),
  constraint platform_item_availability_connection_of_company
    foreign key (company_id, connection_id) references platform_connections (company_id, id) on delete cascade,
  constraint platform_item_availability_author_of_company
    foreign key (company_id, manual_by) references users (company_id, id)
);

-- +goose StatementBegin
do $$
declare
  t text;
begin
  foreach t in array array['platform_menu_changes', 'platform_menu_uploads', 'platform_item_availability'] loop
    execute format('alter table %I enable row level security', t);
    execute format('create policy tenant_isolation on %I
      using      (company_id = nullif(current_setting(''app.company_id'', true), '''')::bigint)
      with check (company_id = nullif(current_setting(''app.company_id'', true), '''')::bigint)', t);
  end loop;
end;
$$;
-- +goose StatementEnd

grant select, insert, update, delete on platform_menu_changes, platform_item_availability to gatobobah_app;
-- Sin delete: un respaldo no se borra desde la API.
grant select, insert, update on platform_menu_uploads to gatobobah_app;

-- +goose Down
-- Se niega con subidas, tiendas a cargo del POS o artículos que el POS dejó agotados: se perderían los
-- respaldos y nadie sabría qué reactivar.
-- +goose StatementBegin
do $$
begin
  if exists (select 1 from platform_menu_uploads)
     or exists (select 1 from platform_connections where menu_manager = 'pos')
     or exists (select 1 from platform_item_availability where sent_out) then
    raise exception 'hay menús guardados, tiendas a cargo del POS o platillos agotados por el POS';
  end if;
end;
$$;
-- +goose StatementEnd
drop table platform_item_availability;
drop table platform_menu_uploads;
drop table platform_menu_changes;
alter table platform_connections drop column menu_manager;
