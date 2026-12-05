-- +goose Up
-- ---------------------------------------------------------------------------------------------
-- Reenviar reportes por correo (spec 103): el resumen del cierre, el de la mañana y los avisos de
-- inventario de un día se pueden volver a mandar desde la pantalla donde se ven, a los destinatarios
-- configurados o a un correo escrito ahí. Mandar datos del negocio a un correo cualquiera es una
-- capacidad distinta de verlos: permiso propio, no `reports.view`.
--
-- Llega por herencia a admin y gerente. A ningún rol propio: el reenvío no existía, nadie pierde algo
-- que ya hacía (a diferencia de la 0119).
--
-- Solo agrega filas: la API anterior, durante el traslape, ignora un permiso que no conoce.
-- ---------------------------------------------------------------------------------------------
insert into permissions (id, code, area) values (43, 'reports.resend', 'sales');
insert into system_role_permissions (system_role_id, permission_id) values (1, 43), (2, 43);

-- +goose Down
-- Se niega con CUALQUIER ajuste de empresa sobre el permiso, dado o quitado: el Up no repone ajustes
-- de roles propios, así que bajar y volver a subir le quitaría a esa empresa algo que decidió.
-- +goose StatementBegin
do $$
begin
  if exists (select 1 from role_permission_overrides where permission_id = 43) then
    raise exception 'una empresa ya decidió sobre reports.resend en uno de sus roles: bajar borraría esa decisión';
  end if;
end $$;
-- +goose StatementEnd
delete from system_role_permissions where permission_id = 43;
delete from permissions where id = 43;
