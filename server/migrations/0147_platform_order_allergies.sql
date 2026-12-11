-- +goose Up
-- LAS ALERGIAS Y LAS INSTRUCCIONES DE LA ORDEN COMPLETA (spec 114). Uber las manda en el detalle del
-- pedido y el POS no las guardaba: cocina preparaba como si no existieran.
--
-- Columnas nuevas y nullable: la API anterior, que corre junto a la nueva durante la subida, inserta
-- sin ellas y sigue funcionando (principio IV). Es un hecho que no se recupera después de aceptado
-- el pedido (principio VIII): por eso se copia al renglón del pedido del POS.
--
-- El texto ya viene escrito para cocina (domain.LeerPedidoDePlataforma). El tope de
-- `order_lines.allergy` es mayor porque junta la del platillo con la de sus opciones; el dominio
-- rechaza el pedido antes de llegar aquí si no cabe, para que este `check` no tumbe un aceptar.
alter table platform_incoming_order_lines
  add column allergy text,
  add constraint platform_incoming_order_lines_alergia_acotada
    check (allergy is null or char_length(allergy) between 1 and 1000);

alter table platform_incoming_orders
  add column special_instructions text,
  add constraint platform_incoming_orders_instrucciones_acotadas
    check (special_instructions is null or char_length(special_instructions) between 1 and 1000);

alter table order_lines
  add column allergy text,
  add constraint order_lines_alergia_acotada
    check (allergy is null or char_length(allergy) between 1 and 4000);

-- +goose Down
-- Pierde de verdad las alergias copiadas a order_lines: nada reinterpreta raw_detail hacia ahí.
-- Pérdida aceptada (data-model.md), como la de la 0072.
alter table order_lines
  drop constraint order_lines_alergia_acotada,
  drop column allergy;
alter table platform_incoming_orders
  drop constraint platform_incoming_orders_instrucciones_acotadas,
  drop column special_instructions;
alter table platform_incoming_order_lines
  drop constraint platform_incoming_order_lines_alergia_acotada,
  drop column allergy;
