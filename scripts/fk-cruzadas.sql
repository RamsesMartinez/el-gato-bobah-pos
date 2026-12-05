-- Cuenta, por FK de una sola columna entre tablas de empresa, las filas que apuntan a una fila de
-- OTRA empresa (#344). Se corre antes del VALIDATE de las FK compuestas: con una sola fila cruzada,
-- el VALIDATE tumba la subida. Solo lee; como owner, porque RLS escondería justo esas filas.
-- Devuelve renglones solo para las FK con cruces, agrupados por slug de la empresa de la fila. Sin
-- renglones = cero cruces. No muestra ids ni datos del negocio, solo cuentas.
-- El CTE va materializado: sin eso Postgres puede evaluar la consulta dinámica antes que el filtro
-- de company_id, sobre una tabla que no la tiene.
with fk as materialized (
  select c.conrelid::regclass::text as tabla, a.attname::text as columna, c.confrelid::regclass::text as apunta_a
    from pg_constraint c
    join pg_attribute a on a.attrelid = c.conrelid and a.attnum = c.conkey[1]
   where c.contype = 'f' and c.connamespace = 'public'::regnamespace
     and array_length(c.conkey, 1) = 1 and a.attname <> 'company_id'
     and exists (select 1 from pg_attribute where attrelid = c.conrelid and attname = 'company_id' and not attisdropped)
     and exists (select 1 from pg_attribute where attrelid = c.confrelid and attname = 'company_id' and not attisdropped)
), cuenta as materialized (
  select fk.*, (xpath('/row/x/text()', query_to_xml(format(
           'select string_agg(slug || ''='' || n, '', '' order by slug) as x
              from (select co.slug, count(*) as n
                      from %s ch join companies co on co.id = ch.company_id
                     where ch.%I is not null
                       and not exists (select 1 from %s p where p.id = ch.%I and p.company_id = ch.company_id)
                     group by co.slug) s',
           tabla, columna, apunta_a, columna), false, true, '')))[1]::text as cruzadas
    from fk
)
select tabla, columna, apunta_a, cruzadas from cuenta where cruzadas is not null
union all
select '(revisadas)', count(*)::text, '', '' from fk
 order by 1, 2;
