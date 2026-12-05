-- name: ListBranchCodes :many
-- Las sucursales con su código, para Ajustes del negocio (spec 104). Sin filtro de empresa: RLS.
select id, name, code::text as code, is_headquarters, is_active
from branches
order by branch_number;

-- name: BranchCodePrefixTaken :one
-- ¿Otra sucursal de la empresa ya da el mismo prefijo de referencia? «CEN» y «CEN000» son códigos
-- distintos para el único, pero completados a 6 se leen igual en la referencia (spec 104).
select exists (
  select 1 from branches o
  where o.id <> sqlc.arg(id)::bigint and rpad(o.code::text, 6, '0') = rpad(upper(sqlc.arg(code)::text), 6, '0')
    -- La empresa de la sucursal y no solo la de RLS: un owner (pruebas, scripts) vería todas.
    and o.company_id = (select b.company_id from branches b where b.id = sqlc.arg(id)::bigint)
);

-- name: SetBranchCode :one
-- Cambia el código de una sucursal. Lo pasa a mayúsculas el trigger y lo valida su check (0136); un
-- código que ya tiene otra sucursal de la empresa truena con 23505. Cambiarlo no toca ninguna
-- referencia ya hecha: la referencia vive en el pedido.
update branches set code = @code::text where id = @id
returning id, name, code::text as code, is_headquarters, is_active;
