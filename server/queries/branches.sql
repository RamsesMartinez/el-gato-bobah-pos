-- name: ListBranchCodes :many
-- Las sucursales con su código, para Ajustes del negocio (spec 104). Sin filtro de empresa: RLS.
select id, name, code::text as code, is_headquarters, is_active
from branches
order by branch_number;

-- name: SetBranchCode :one
-- Cambia el código de una sucursal. Lo pasa a mayúsculas el trigger y lo valida su check (0136); un
-- código que ya tiene otra sucursal de la empresa truena con 23505. Cambiarlo no toca ninguna
-- referencia ya hecha: la referencia vive en el pedido.
update branches set code = @code::text where id = @id
returning id, code::text as code;
