-- Sonido del aviso de pedido entrante (spec 112). RLS acota todo a la empresa de la sesión; sin where
-- en business_settings porque hay exactamente una fila por empresa (ver settings.sql).

-- name: GetIncomingSoundSettings :one
select incoming_sound, incoming_sound_every_s, incoming_sound_volume
  from business_settings
 limit 1;

-- name: ListIncomingSoundPlatforms :many
-- Solo las plataformas que pueden traer pedidos por aceptar: activas y con al menos una tienda
-- conectada. «Propio» y una plataforma sin tienda no se ofrecen.
select p.id, p.name::text as name, p.incoming_sound
  from delivery_platforms p
 where p.is_active
   and exists (select 1 from platform_connections c where c.delivery_platform_id = p.id)
 order by p.name;

-- name: SetIncomingSoundSettings :execrows
update business_settings
   set incoming_sound = sqlc.arg(sound), incoming_sound_every_s = sqlc.arg(every_s),
       incoming_sound_volume = sqlc.arg(volume), updated_at = now(), updated_by = sqlc.arg(updated_by);

-- name: SetPlatformIncomingSound :execrows
-- 0 filas = la plataforma no es de esta empresa (RLS la oculta) o no existe.
update delivery_platforms set incoming_sound = sqlc.narg(sound) where id = sqlc.arg(id);
