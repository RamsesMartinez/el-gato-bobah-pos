-- +goose Up
-- Qué hace el cierre de caja si quien abrió no marcó su salida (spec 101; decisión del dueño del
-- 2026-12-02): 'warn' avisa y deja cerrar sin tocar su entrada; 'block' es la regla de la spec 046.
--
-- CAMBIO DE COMPORTAMIENTO, A PROPÓSITO: el default deja a las empresas existentes en 'warn' al
-- subir (hoy todas bloquean). El dueño lo decidió «para todas, existentes y nuevas»; quien quiera
-- la regla anterior la elige en Caja › Administrar.
--
-- Aditiva con default: la API anterior no la lee (sigue bloqueando durante el traslape) y sus
-- inserts de business_settings la llenan solos. Un `select` largo sobre la tabla haría esperar al
-- alter, y en la espera bloquearía las lecturas de casi toda petición: mejor fallar el despliegue
-- en 3 s que detener la caja.
--
-- Rollback en orden inverso a la subida: primero la API anterior, después este Down. Con el Down
-- primero, la API nueva no encuentra la columna y cada cierre y cada consulta de asistencia de la
-- caja responden 500 (el cierre aborta: falla del lado seguro, pero no cierra).
set local lock_timeout = '3s';
alter table business_settings add column close_opener_clock_out_mode text not null default 'warn'
  constraint business_settings_close_opener_clock_out_mode_valid
  check (close_opener_clock_out_mode in ('warn', 'block'));

-- +goose Down
-- Pierde el modo elegido: es configuración, no un hecho; los cierres con aviso quedan en la
-- bitácora. Al volver a subir, toda empresa queda en 'warn'.
alter table business_settings drop column close_opener_clock_out_mode;
