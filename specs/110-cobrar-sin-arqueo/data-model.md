# Data Model: Cobrar sin abrir caja

## business_settings (una fila por empresa)

| Columna | Tipo | Nota |
|---|---|---|
| `charge_without_register` | `boolean not null default false` | Nueva (0144). Encendido: se cobra sin turno y ninguna caja abre turno. |

## order_payment_voids

| Columna | Cambio |
|---|---|
| `register_session_id` | `drop not null` (0144): un pago sin turno devuelto el mismo día. |

## Sin cambios de esquema

- `order_payments.register_session_id` ya es nullable (0007); el cobro sin turno lo deja nulo.
- `order_refunds.register_session_id` ya es nullable (0080).
- `cash_registers.counts_cash` y `cash_registers_primary_counts` (0099) no se tocan.

## Reglas

- `EffectiveCountsCash(counts, chargeWithoutRegister)` = `counts && !chargeWithoutRegister`.
- `CanEnableChargeWithoutRegister(cajasAbiertas)` = ninguna caja con turno abierto.
- `PaymentVoidableWithoutShift(chargeWithoutRegister, díaDelPago, hoy)` = ajuste encendido y mismo día.
- Ajuste encendido ⇒ ningún turno abierto en la empresa (invariante, SC-004).
