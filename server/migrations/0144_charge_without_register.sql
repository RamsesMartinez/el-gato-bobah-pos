-- +goose Up
-- COBRAR SIN ABRIR CAJA (spec 110): un ajuste de la empresa para negocios que no cuentan su cajón.
--
-- Encendido, el cobro sin turno inserta el pago con `register_session_id` nulo (esa columna ya es
-- nullable desde 0007) y su `business_date`; Ventas y Reportes ya suman por día. La regla de la 0099
-- (la caja principal lleva arqueo) NO se toca: el ajuste manda sobre ella al leer, y apagarlo devuelve
-- cada caja a su configuración sin escribir nada.
--
-- SOLO AGREGA (principio IV). La columna nace en false en toda empresa: durante la subida nadie la
-- tiene encendida, y la API anterior no la lee. El `drop not null` de las devoluciones de pago deja
-- devolver un pago mal cobrado sin turno; la API anterior solo usa esa columna en `where` e `insert`,
-- nunca la lee, así que un nulo no le rompe ningún scan.
--
-- LA MARCA `without_register` en pedidos y devoluciones. Desde la 0007 un turno nulo significa «espera
-- al turno que se abra» (plataforma con la caja cerrada, spec 031; mostrador, spec 108; devoluciones
-- sin cajón, D7). Con este ajuste también significa «no entra a ningún corte, nunca». Sin la marca, el
-- día que el negocio apaga el ajuste y abre caja, la apertura reclamaría semanas de pedidos y
-- devoluciones hechas sin caja: la devolución restaría de un esperado al que nunca entró su cobro.
-- Es un hecho del momento (snapshot): después no se puede reconstruir en qué modo se tomó cada uno.
-- Columnas con default constante: solo metadatos, sin reescribir tablas grandes.
--
-- ROLLBACK: el Down se niega en cuanto hay un pago devuelto sin turno o un pedido o devolución con la
-- marca (perdería ese hecho, y lo marcado se volvería reclamable).
set local lock_timeout = '3s';

alter table business_settings add column charge_without_register boolean not null default false;
alter table order_payment_voids alter column register_session_id drop not null;
alter table orders add column without_register boolean not null default false;
alter table order_refunds add column without_register boolean not null default false;

-- +goose Down
set local lock_timeout = '3s';
-- +goose StatementBegin
do $$
begin
  if exists (select 1 from order_payment_voids where register_session_id is null) then
    raise exception 'hay pagos devueltos sin turno (spec 110): bajar la 0144 los dejaría sin dónde vivir';
  end if;
  if exists (select 1 from orders where without_register) or exists (select 1 from order_refunds where without_register) then
    raise exception 'hay pedidos o devoluciones hechos sin abrir caja (spec 110): sin la marca, la siguiente apertura los reclamaría';
  end if;
end $$;
-- +goose StatementEnd
alter table order_refunds drop column without_register;
alter table orders drop column without_register;
alter table order_payment_voids alter column register_session_id set not null;
alter table business_settings drop column charge_without_register;
