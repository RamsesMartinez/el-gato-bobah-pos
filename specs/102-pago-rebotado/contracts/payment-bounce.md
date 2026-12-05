# Contrato: rebote de un pago

## `POST /api/v1/orders/{id}/payments/{paymentId}/bounce/preview`
## `POST /api/v1/orders/{id}/payments/{paymentId}/bounce`

Permiso `orders.correct_charges` en las dos; tope por usuario.

Cuerpo:

```json
{ "reason": "el banco devolvió la transferencia", "expectedVersion": "…" }
```

`expectedVersion` es obligatoria al aplicar (la de la vista previa).

Respuesta 200 (las dos):

```json
{
  "orderId": 1, "businessDate": "2026-12-05",
  "payment": { "id": 9, "method": "Transferencia", "amount": "100.00", "tip": "0.00",
               "paidBusinessDate": "2026-11-28", "sessionClosed": true },
  "writeOff": { "amount": "100.00", "businessDate": "2026-12-05" },
  "total": "100.00", "paidAfter": "0.00",
  "expectedVersion": "…"
}
```

Errores: 404 pedido o pago; 409 `ErrBouncePlatform`, `ErrWriteOffNotDelivered`, `ErrPaymentAlreadyBounced`,
`ErrBounceTouchesDrawer`, `ErrBounceAlreadyWrittenOff`, `ErrPaymentHasRefunds`, `ErrOrderChanged`;
400 motivo vacío o de más de 200; 403 sin permiso.

## Herramienta MCP `order_payment_bounce`

Args: `order_id`, `payment_id`, `reason`, `expected_version` (al aplicar), más `dry_run`
(por omisión `true`) e `idempotency_key` de `writeCommon`. La vista previa llama a `/preview`;
aplicar, a la ruta. Estado posterior: `order_get`.

## Cambios a respuestas existentes

- `GET /orders/{id}` → cada pago trae `bounced` (bool) y `bouncedAt`, `bounceReason` si rebotó.
- Ventas, resumen → `byMethod[].bounced`, `byMethod[].tipBounced`; lista → `paid` sin rebotados.
