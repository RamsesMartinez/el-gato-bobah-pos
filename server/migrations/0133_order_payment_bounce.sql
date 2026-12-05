-- +goose Up
-- Pago rebotado (spec 102; decisión del dueño del 2026-12-03): un pago que no toca el cajón cuyo
-- dinero nunca llegó (el banco devolvió la transferencia) se MARCA, no se saca de order_payments.
-- Así su día y su turno no se reescriben: el corte, el arqueo y Ventas del día de la venta siguen
-- diciendo lo que se firmó. `bounced_business_date` es el día en que se supo, en la zona del
-- negocio: Ventas resta ahí lo rebotado y la pérdida cae ese día.
--
-- Aditiva y nula: la API anterior no lee las columnas y sus inserts no las mencionan. Si un cobro
-- tiene la tabla, mejor fallar el despliegue en 3 s que formar fila detrás del alter.
set local lock_timeout = '3s';
alter table order_payments
  add column bounced_at            timestamptz,
  add column bounced_by            bigint references users(id) on delete restrict,
  add column bounced_reason        text,
  add column bounced_business_date date,
  add constraint order_payments_bounce_complete check (
    (bounced_at is null and bounced_by is null and bounced_reason is null and bounced_business_date is null)
    or (bounced_at is not null and bounced_by is not null and bounced_business_date is not null
        and length(btrim(coalesce(bounced_reason, ''))) > 0)
  );

-- Ventas busca los rebotes por día; empieza por company_id porque RLS agrega ese predicado, y es
-- parcial porque casi ningún pago rebota.
create index order_payments_company_bounce_day on order_payments (company_id, bounced_business_date)
  where bounced_at is not null;

-- +goose Down
-- Se niega con rebotes: sin la marca, el pago volvería a contar como cobrado y también como perdido.
-- Rollback de la API antes que este Down (la nueva lee las columnas en cada suma por pedido).
-- +goose StatementBegin
do $$
begin
  if exists (select 1 from order_payments where bounced_at is not null) then
    raise exception 'hay pagos rebotados: bajar la 0133 los volvería a contar como cobrados';
  end if;
end $$;
-- +goose StatementEnd
drop index order_payments_company_bounce_day;
alter table order_payments
  drop constraint order_payments_bounce_complete,
  drop column bounced_business_date,
  drop column bounced_reason,
  drop column bounced_by,
  drop column bounced_at;
