-- +goose Up
-- LA INSTRUCCIÓN ESPECIAL DE UN PLATILLO («sin popote») llegaba en el detalle de la plataforma y
-- no se guardaba: cocina no la veía ni en «Por aceptar» ni en la comanda.
--
-- Columna nueva y nullable: la API anterior, que corre junto a la nueva durante la subida, inserta
-- sin ella y sigue funcionando (principio IV). Es un hecho que no se puede recuperar después de
-- aceptado el pedido (principio VIII), por eso se guarda en el renglón y no solo en `raw_detail`.
alter table platform_incoming_order_lines
  add column special_instructions text,
  add constraint platform_incoming_order_lines_instruccion_acotada
    check (special_instructions is null or char_length(special_instructions) between 1 and 1000);

-- +goose Down
alter table platform_incoming_order_lines
  drop constraint platform_incoming_order_lines_instruccion_acotada,
  drop column special_instructions;
