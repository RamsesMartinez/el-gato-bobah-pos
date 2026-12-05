-- +goose Up
-- REFERENCIA DEL PEDIDO (spec 104): código de sucursal (6) + fecha de negocio AAMMDD + 6 al azar.
-- Sustituye al «#N» por turno, que le decía al cliente cuántos pedidos iban.
--
-- Corre con el negocio operando y con la API anterior atendiendo contra esta misma base (0041,
-- constitución IV): todo aquí agrega o relaja. El índice único va aparte, en la 0137, construido con
-- `concurrently` para no bloquear las escrituras de `orders` mientras recorre la tabla.
--
-- `lock_timeout`: `add column` y `drop constraint` piden ACCESS EXCLUSIVE un instante; detrás de una
-- transacción larga, la fila de espera bloquearía todas las lecturas de `orders`. Mejor fallar la
-- subida y reintentar que congelar el mostrador.
set local lock_timeout = '3s';

-- Nula para siempre en los pedidos anteriores: su ticket dijo su número, y una referencia que nunca
-- estuvo en papel sería inventada (el mismo criterio de la 0046 con el nombre). También queda nula
-- en lo que la API anterior cree durante el traslape.
alter table orders add column reference text;

-- `not valid`: no recorre la tabla (todas nulas), pero ya revisa cada fila nueva.
alter table orders add constraint orders_reference_shape
  check (reference is null or reference ~ '^[A-Z0-9]{6}[0-9]{6}[23456789ABCDEFGHJKMNPQRSTUVWXYZ]{6}$') not valid;

-- La versión nueva guarda `daily_number = 0` en todo pedido nuevo: el número por turno ya no se
-- muestra, y seguir contándolo dejaría el conteo visible por la API. Con todos en 0 el único por
-- (empresa, turno, número) choca desde el segundo pedido. Quitarlo solo RELAJA: la API anterior sigue
-- numerando con `folio_counters`, que no se toca, y no depende de esta restricción.
--
-- `daily_number` se queda `not null`: la API anterior la escanea como entero, y un nulo le tumbaría las
-- lecturas del tablero durante el traslape. `folio_counters` y `order_counters` se borran en una
-- subida posterior; mientras existan, volver al número por turno es reversible.
alter table orders drop constraint orders_folio_turno_key;

-- ---------------------------------------------------------------------------------------------
-- CÓDIGO DE SUCURSAL: de 3 a 6, editable, derivado del nombre.
-- ---------------------------------------------------------------------------------------------

-- Una sola regla para derivar el código, en SQL porque la usan esta migración y `CreateCompany`.
-- Sin acentos (Ñ→N, Á→A): borrarlos con el regex dejaría «CAFETERÍA» en «CAFETERA». Si choca con otra
-- sucursal de la empresa, el final se cambia por 2, 3…
-- +goose StatementBegin
create function branch_code_from_name(p_company bigint, p_name text, p_self bigint) returns text
language plpgsql as $$
declare
  base text;
  candidate text;
  n int := 1;
begin
  base := left(upper(regexp_replace(
    translate(coalesce(p_name, ''), 'áéíóúüñàèìòùÁÉÍÓÚÜÑÀÈÌÒÙ', 'aeiouunaeiouAEIOUUNAEIOU'),
    '[^a-zA-Z0-9]', '', 'g')), 6);
  if base = '' then
    base := 'SUC';
  elsif length(base) < 3 then
    base := rpad(base, 3, '0');
  end if;
  candidate := base;
  -- Por prefijo completado a 6 y no por código: «CEN» y «CEN000» chocarían en la referencia.
  while exists (select 1 from branches
                 where company_id = p_company and rpad(code::text, 6, '0') = rpad(candidate, 6, '0')
                   and id is distinct from p_self) loop
    n := n + 1;
    candidate := left(base, 6 - length(n::text)) || n;
  end loop;
  return candidate;
end;
$$;
-- +goose StatementEnd

-- El código YA NO es inmutable: la 0076 lo congelaba porque iba a imprimirse en tickets, pero lo que
-- se imprime ahora es la referencia, guardada en el pedido. Cambiar el código ya no reescribe nada
-- impreso. Se pasa a mayúsculas también aquí: la columna es `citext` y su check acepta minúsculas, y
-- un código en minúsculas metería minúsculas en la referencia, que su check rechaza: se caería la
-- venta de esa sucursal por un cambio en Ajustes.
-- +goose StatementBegin
create or replace function branches_before_update() returns trigger
language plpgsql as $$
begin
  new.code := upper(new.code);
  if new.company_id is distinct from old.company_id or new.branch_number is distinct from old.branch_number then
    raise exception 'una sucursal no cambia de empresa ni de número' using errcode = '23514';
  end if;
  if old.is_headquarters and not new.is_headquarters then
    raise exception 'la matriz no deja de serlo' using errcode = '23514';
  end if;
  if old.is_active and not new.is_active and not exists (
    select 1 from branches where company_id = old.company_id and is_active and id <> old.id
  ) then
    raise exception 'no se puede desactivar la última sucursal activa' using errcode = '23514';
  end if;
  return new;
end;
$$;
-- +goose StatementEnd

-- Todas las sucursales reciben su código del nombre (decisión del dueño): hoy el código no se muestra
-- en ningún lado y el de la matriz salía del slug, de hasta 10. Primero un temporal único por fila
-- (cabe en la forma vieja de 1 a 10) para que el orden del relleno no choque con un código viejo de
-- otra sucursal; luego el derivado, la matriz primero para que se quede con el código limpio.
update branches set code = 'T' || id;

-- +goose StatementBegin
do $$
declare r record;
begin
  for r in select id, company_id, name from branches order by company_id, is_headquarters desc, id loop
    update branches set code = branch_code_from_name(r.company_id, r.name, r.id) where id = r.id;
  end loop;
end;
$$;
-- +goose StatementEnd

-- Se adelanta a esta subida a propósito (plan, Complexity Tracking): con un código de 7 la
-- referencia no se puede armar y crear un pedido truena. El único efecto en la API anterior sería dar
-- de alta una empresa con un slug largo, y eso lo cierra `headquarters_code` de abajo.
alter table branches drop constraint branches_code_shape;
alter table branches add constraint branches_code_shape check (code ~ '^[A-Z0-9]{3,6}$');

-- La usa el `CreateCompany` de la API anterior durante el traslape: tiene que dar de 3 a 6.
-- +goose StatementBegin
create or replace function headquarters_code(p_slug text) returns text
language sql immutable as $$
  select case when b = '' then 'MATRIZ' else rpad(b, 3, '0') end
  from (select left(upper(regexp_replace(coalesce(p_slug, ''), '[^a-zA-Z0-9]', '', 'g')), 6) as b) x
$$;
-- +goose StatementEnd

-- +goose Down
set local lock_timeout = '3s';

-- REVERTIR TIENE QUE DEJAR A LA API ANTERIOR NUMERANDO SIN CHOCAR. Los pedidos que la versión nueva
-- guardó con 0 reciben número de su turno, encima del máximo que ya tenía, en el orden en que se
-- crearon; y el contador se resiembra con ese máximo, porque la versión nueva no lo escribía y la
-- anterior repartiría números ya usados. Sin `updated_at` nuevo: renumerar no es una edición.
alter table orders disable trigger trg_orders_updated;
with tope as (
  select company_id, register_session_id, max(daily_number) as m
  from orders where register_session_id is not null
  group by company_id, register_session_id
), nuevos as (
  select o.id, t.m + row_number() over (partition by o.company_id, o.register_session_id order by o.id) as n
  from orders o
  join tope t on t.company_id = o.company_id and t.register_session_id = o.register_session_id
  where o.daily_number = 0
)
update orders o set daily_number = nuevos.n from nuevos where nuevos.id = o.id;
alter table orders enable trigger trg_orders_updated;

insert into folio_counters (company_id, register_session_id, last_number)
select company_id, register_session_id, max(daily_number)
from orders where register_session_id is not null
group by company_id, register_session_id
on conflict on constraint folio_counters_pkey
  do update set last_number = greatest(folio_counters.last_number, excluded.last_number);

alter table orders add constraint orders_folio_turno_key
  unique (company_id, register_session_id, daily_number);

-- Los códigos derivados se quedan: la forma vieja (1 a 10) los acepta, y el código anterior de cada
-- sucursal no se guardó en ningún lado.
alter table branches drop constraint branches_code_shape;
alter table branches add constraint branches_code_shape check (code ~ '^[A-Z0-9]{1,10}$');

-- +goose StatementBegin
create or replace function headquarters_code(p_slug text) returns text
language sql immutable as $$
  select coalesce(nullif(left(upper(regexp_replace(p_slug, '[^a-zA-Z0-9]', '', 'g')), 10), ''), 'MATRIZ')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
create or replace function branches_before_update() returns trigger
language plpgsql as $$
begin
  if new.code is distinct from old.code then
    raise exception 'el código de una sucursal no cambia: ya está impreso en tickets' using errcode = '23514';
  end if;
  if new.company_id is distinct from old.company_id or new.branch_number is distinct from old.branch_number then
    raise exception 'una sucursal no cambia de empresa ni de número' using errcode = '23514';
  end if;
  if old.is_headquarters and not new.is_headquarters then
    raise exception 'la matriz no deja de serlo' using errcode = '23514';
  end if;
  if old.is_active and not new.is_active and not exists (
    select 1 from branches where company_id = old.company_id and is_active and id <> old.id
  ) then
    raise exception 'no se puede desactivar la última sucursal activa' using errcode = '23514';
  end if;
  return new;
end;
$$;
-- +goose StatementEnd

drop function if exists branch_code_from_name(bigint, text, bigint);

alter table orders drop constraint if exists orders_reference_shape;
alter table orders drop column if exists reference;
