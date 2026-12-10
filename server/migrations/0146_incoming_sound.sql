-- +goose Up
-- SONIDO DEL AVISO DE PEDIDO ENTRANTE (spec 112): cada empresa elige el sonido base, cada cuánto se
-- repite y el volumen; cada plataforma de la empresa, su sonido propio o ninguno (= el base).
--
-- El id del sonido NO lleva check: el catálogo vive en el código (domain.IncomingSounds y el front) y
-- un check obligaría a una migración por cada sonido nuevo. Un id que el front no conozca suena como
-- el timbre, nunca en silencio. Intervalo y volumen sí: son rangos fijos, y sin cero a propósito.
--
-- SOLO AGREGA (principio IV): columnas con default constante o nulables, sin reescribir tablas. La
-- API anterior no las lee ni las escribe, y sus `insert` siguen funcionando. Los defaults son el aviso
-- de hoy (timbre, 2 s, máximo): ninguna empresa nota cambio hasta que configure.
--
-- ROLLBACK: quita las columnas; se pierde solo la elección de sonido, que vuelve al timbre.
set local lock_timeout = '3s';

alter table business_settings
  add column incoming_sound text not null default 'chime',
  add column incoming_sound_every_s smallint not null default 2
    constraint business_settings_incoming_sound_every_s_range check (incoming_sound_every_s between 2 and 15),
  add column incoming_sound_volume smallint not null default 100
    constraint business_settings_incoming_sound_volume_range check (incoming_sound_volume between 25 and 100);
alter table delivery_platforms add column incoming_sound text;

-- +goose Down
set local lock_timeout = '3s';
alter table delivery_platforms drop column incoming_sound;
alter table business_settings
  drop column incoming_sound_volume,
  drop column incoming_sound_every_s,
  drop column incoming_sound;
