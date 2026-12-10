-- +goose Up
-- PRECIO DE PLATAFORMA POR TIENDA (spec 107).
--
-- Hasta aquí el precio copiado de la plataforma era uno por (producto, plataforma), y con dos tiendas
-- de la misma plataforma —dos marcas virtuales en Uber Eats, cada una con sus precios— la copia se
-- detenía: una tienda pisaría a la otra. Cada lectura que no copió es un precio que nunca quedó
-- registrado (principio VIII), por eso el precio pasa a ser por tienda.
--
-- TABLAS NUEVAS Y NO UNA LLAVE NUEVA en `product_platform_prices`: durante la subida la API anterior
-- corre junto a la nueva y escribe esa tabla con `on conflict (product_id, platform_id)`. Cambiarle la
-- llave la rompería. La tabla vieja se queda como precio capturado A MANO (Rappi, o respaldo de una
-- conectada); sus filas `source = 'platform'` las ignora la versión nueva y se borran en una subida
-- posterior, cuando ya ninguna versión en producción las lea.
--
-- La PK no lleva company_id y es correcto, como en 0037: las dos columnas son ids identity globales,
-- así que dos empresas nunca comparten una tienda ni un producto. Las FK sí son compuestas: los
-- chequeos de integridad saltan RLS y una FK simple aceptaría la tienda de otra empresa.

create table platform_store_product_prices (
  connection_id bigint not null,
  product_id    bigint not null,
  price         numeric(10,2) not null check (price > 0),
  -- Cuándo se copió de la lectura del menú. Sin autor humano: lo pone la plataforma; quién pidió la
  -- lectura queda en la bitácora (`price.synced`).
  synced_at     timestamptz not null,
  updated_at    timestamptz not null default now(),
  company_id    bigint not null default nullif(current_setting('app.company_id', true), '')::bigint
                references companies(id) on delete cascade,
  primary key (connection_id, product_id),
  -- Cascade desde la tienda y el producto: son copias de lo publicado y la próxima lectura las rehace.
  constraint platform_store_product_prices_connection_of_company
    foreign key (connection_id, company_id) references platform_connections (id, company_id) on delete cascade,
  constraint platform_store_product_prices_product_of_company
    foreign key (product_id, company_id) references products (id, company_id) on delete cascade
);
-- Para el cascade al borrar un producto; la PK ya empieza por la tienda.
create index platform_store_product_prices_product on platform_store_product_prices (product_id);

create table platform_store_option_prices (
  connection_id      bigint not null,
  modifier_option_id bigint not null,
  -- >= 0: un extra sin costo es normal (mismo criterio que 0037).
  price_delta        numeric(10,2) not null check (price_delta >= 0),
  synced_at          timestamptz not null,
  updated_at         timestamptz not null default now(),
  company_id         bigint not null default nullif(current_setting('app.company_id', true), '')::bigint
                     references companies(id) on delete cascade,
  primary key (connection_id, modifier_option_id),
  constraint platform_store_option_prices_connection_of_company
    foreign key (connection_id, company_id) references platform_connections (id, company_id) on delete cascade,
  constraint platform_store_option_prices_option_of_company
    foreign key (modifier_option_id, company_id) references modifier_options (id, company_id) on delete cascade
);
create index platform_store_option_prices_option on platform_store_option_prices (modifier_option_id);

create trigger trg_platform_store_product_prices_updated before update on platform_store_product_prices
  for each row execute function set_updated_at();
create trigger trg_platform_store_option_prices_updated before update on platform_store_option_prices
  for each row execute function set_updated_at();

alter table platform_store_product_prices enable row level security;
create policy tenant_isolation on platform_store_product_prices
  using      (company_id = nullif(current_setting('app.company_id', true), '')::bigint)
  with check (company_id = nullif(current_setting('app.company_id', true), '')::bigint);
alter table platform_store_option_prices enable row level security;
create policy tenant_isolation on platform_store_option_prices
  using      (company_id = nullif(current_setting('app.company_id', true), '')::bigint)
  with check (company_id = nullif(current_setting('app.company_id', true), '')::bigint);

grant select, insert, update, delete on platform_store_product_prices, platform_store_option_prices to gatobobah_app;

-- El menú del POS lee estas tablas y si la tienda sigue activa: cualquier cambio sube la versión del
-- catálogo, o las tabletas seguirían cobrando con el precio viejo (mismo trigger que la 0093).
-- +goose StatementBegin
do $$
declare
  t text;
begin
  foreach t in array array['platform_store_product_prices', 'platform_store_option_prices', 'platform_connections'] loop
    execute format('create trigger %I after insert on %I referencing new table as new_rows
      for each statement execute function bump_catalog_version()', t || '_catalog_version_ins', t);
    execute format('create trigger %I after update on %I referencing old table as old_rows new table as new_rows
      for each statement execute function bump_catalog_version()', t || '_catalog_version_upd', t);
    execute format('create trigger %I after delete on %I referencing old table as old_rows
      for each statement execute function bump_catalog_version()', t || '_catalog_version_del', t);
  end loop;
end;
$$;
-- +goose StatementEnd

-- LA SUCURSAL DE PRECIOS. `branch_for_company` truena con dos sucursales sin selector, a propósito,
-- para que un pedido no caiga en la sucursal equivocada. Pero el menú del POS es de toda la empresa
-- y se arma en cada lectura: si tronara, ninguna tableta podría vender. Aquí: la elegida en la sesión,
-- o la única activa, o la matriz activa (como el respaldo de la 0120), o null — y con null ninguna
-- tienda cuenta y rige el precio capturado a mano o el margen.
-- +goose StatementBegin
create function pricing_branch_id(p_company bigint) returns bigint
language sql stable as $$
  select coalesce(
    (select b.id from branches b
      where b.id = nullif(current_setting('app.branch_id', true), '')::bigint
        and b.company_id = p_company and b.is_active),
    (select min(b.id) from branches b
      where b.company_id = p_company and b.is_active
     having count(*) = 1),
    (select b.id from branches b
      where b.company_id = p_company and b.is_active and b.is_headquarters
      order by b.id limit 1))
$$;
-- +goose StatementEnd

-- La lista de liquidaciones busca la tienda de cada pedido; `order_id` no es único en esa tabla.
-- Tabla chica (decenas de filas al día): sin `concurrently`.
create index platform_incoming_orders_order on platform_incoming_orders (company_id, order_id)
  where order_id is not null;

-- RELLENO. Corre como owner (sin RLS): la empresa sale de las columnas. Cada precio que la plataforma
-- puso pasa a la tienda que tiene ese producto emparejado para captura, SOLO si es una. Con dos, la
-- fila vieja no dice de cuál vino: copiarlo a las dos sería un hecho falso con «lo pone la
-- plataforma». La próxima lectura de cada tienda lo copia con su origen real.
insert into platform_store_product_prices (company_id, connection_id, product_id, price, synced_at)
select p.company_id, l.connection_id, p.product_id, p.price, coalesce(p.synced_at, p.updated_at)
  from product_platform_prices p
  join platform_item_links l on l.product_id = p.product_id and l.company_id = p.company_id
                            and l.is_capture_price and l.confirmed_at is not null
  join platform_connections c on c.id = l.connection_id and c.company_id = l.company_id
                             and c.delivery_platform_id = p.platform_id
 where p.source = 'platform'
   and (select count(distinct l2.connection_id)
          from platform_item_links l2
          join platform_connections c2 on c2.id = l2.connection_id and c2.company_id = l2.company_id
         where l2.product_id = p.product_id and l2.company_id = p.company_id
           and l2.is_capture_price and l2.confirmed_at is not null
           and c2.delivery_platform_id = p.platform_id) = 1
on conflict do nothing;

insert into platform_store_option_prices (company_id, connection_id, modifier_option_id, price_delta, synced_at)
select p.company_id, l.connection_id, p.option_id, p.price_delta, coalesce(p.synced_at, p.updated_at)
  from modifier_option_platform_prices p
  join platform_item_links l on l.modifier_option_id = p.option_id and l.company_id = p.company_id
                            and l.is_capture_price and l.confirmed_at is not null
  join platform_connections c on c.id = l.connection_id and c.company_id = l.company_id
                             and c.delivery_platform_id = p.platform_id
 where p.source = 'platform'
   and (select count(distinct l2.connection_id)
          from platform_item_links l2
          join platform_connections c2 on c2.id = l2.connection_id and c2.company_id = l2.company_id
         where l2.modifier_option_id = p.option_id and l2.company_id = p.company_id
           and l2.is_capture_price and l2.confirmed_at is not null
           and c2.delivery_platform_id = p.platform_id) = 1
on conflict do nothing;

-- +goose Down
-- Sin guarda: lo que se pierde son copias que la próxima lectura vuelve a escribir, y la tabla por
-- plataforma —la que lee la versión anterior— no se tocó.
drop trigger if exists platform_connections_catalog_version_ins on platform_connections;
drop trigger if exists platform_connections_catalog_version_upd on platform_connections;
drop trigger if exists platform_connections_catalog_version_del on platform_connections;
drop index if exists platform_incoming_orders_order;
drop function if exists pricing_branch_id(bigint);
drop table if exists platform_store_option_prices;
drop table if exists platform_store_product_prices;
