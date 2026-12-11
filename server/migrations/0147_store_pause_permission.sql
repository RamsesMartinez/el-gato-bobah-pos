-- +goose Up
-- ---------------------------------------------------------------------------------------------
-- Pausar y reabrir una tienda de plataforma desde el POS (spec 115). Es una acción de operación —la
-- cocina no da abasto en hora pico—, distinta de configurar plataformas: permiso propio.
--
-- Llega por herencia a admin, gerente y cajero. A ningún rol propio: pausar desde el POS no existía,
-- nadie pierde algo que ya hacía.
--
-- Solo agrega filas: la API anterior, durante el traslape, ignora un permiso que no conoce.
-- ---------------------------------------------------------------------------------------------
insert into permissions (id, code, area) values (44, 'platforms.store_pause', 'platforms');
insert into system_role_permissions (system_role_id, permission_id) values (1, 44), (2, 44), (3, 44);

-- +goose Down
-- Se niega con CUALQUIER ajuste de empresa sobre el permiso, dado o quitado: el Up no repone ajustes
-- de roles propios, así que bajar y volver a subir le quitaría a esa empresa algo que decidió.
-- +goose StatementBegin
do $$
begin
  if exists (select 1 from role_permission_overrides where permission_id = 44) then
    raise exception 'una empresa ya decidió sobre platforms.store_pause en uno de sus roles: bajar borraría esa decisión';
  end if;
end $$;
-- +goose StatementEnd
delete from system_role_permissions where permission_id = 44;
delete from permissions where id = 44;
