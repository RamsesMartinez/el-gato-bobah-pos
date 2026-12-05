# Data Model: Pago rebotado

## `order_payments` (columnas nuevas, migración 0133)

| Columna | Tipo | Regla |
|---|---|---|
| `bounced_at` | `timestamptz` null | cuándo se registró el rebote |
| `bounced_by` | `bigint` null → `users(id) on delete restrict` | quién |
| `bounced_reason` | `text` null | motivo (1–200, sin espacios solos) |
| `bounced_business_date` | `date` null | fecha de negocio del día en que se registró |

`check order_payments_bounce_complete`: las cuatro nulas, o las cuatro con valor y motivo no vacío.
`add constraint` simple con `set local lock_timeout = '3s'`. Índice parcial `order_payments_company_bounce_day (company_id, bounced_business_date) where bounced_at is not null`.

RLS y GRANT: heredados de la tabla. `bounced_reason` se borra en `scripts/respaldo-anonimo.sh` (paso 5 y cuenta `FUGAS`).

## `orders` (sin cambios de esquema)

El rebote llena `written_off_amount/reason/by/at/business_date` (0085) con lo que quedó sin cubrir y
la fecha de hoy. Precondición: `written_off_at is null`.

## Bitácora

| Acción | Antes | Después |
|---|---|---|
| `payment.bounced` | `paymentId`, `methodId`, `method`, `amount`, `tip`, `paidBusinessDate` | `reason`, `businessDate`, `tipPaidOut` |
| `stock.written_off` | — | `amount`, `reason`, `bouncedPaymentId` |

## Regla (`domain.PaymentBounce`)

Entrada: estado, si es de plataforma, total, perdido actual, pagado vivo, pago (monto, toca cajón,
ya rebotado), lo cobrado y devuelto por su método. Orden de rechazo: plataforma → no entregado →
ya rebotado → toca el cajón → ya dado por perdido → devoluciones sin cubrir. Salida: monto a dar por
perdido (`Owed(total, pagado − monto, 0)`, puede ser 0 si el pedido estaba pagado de más).

## Down

Borra índice y check antes de las columnas. Se niega si existe un pago con `bounced_at` (perderlo dejaría el pago cobrado y perdido a la vez).
Renglón en `guardedDownCleanup`: en la copia de prueba, `update order_payments set bounced_* = null`.
