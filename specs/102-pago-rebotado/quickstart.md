# Quickstart: Pago rebotado

Prerrequisitos: `make start` del worktree arriba; `make test-integration` con el Postgres de pruebas.

1. **Dominio**: `cd server && go test ./internal/domain -run PaymentBounce` — tabla de rechazos y monto perdido.
2. **Integración**: `make test-integration` (incluye `TestUnPagoRebotadoSeCuentaUnaSolaVez`, el aislamiento en los tres casos y la migración 0133 sobre base restaurada con dos empresas).
3. **A mano contra la API local** (un pedido de mostrador entregado, cobrado por transferencia, con su turno cerrado):
   - `POST /api/v1/orders/{id}/payments/{pid}/bounce/preview` con `{"reason":"prueba"}` → `writeOff.amount` = monto del pago, `businessDate` = hoy; nada cambia.
   - `POST …/bounce` con `expectedVersion` → 200. Repetir → 409.
   - Ventas del día de la venta: igual que antes. Ventas de hoy: el método baja el monto, «Perdido» sube.
   - Corte del turno: igual que antes.
   - Bitácora del pedido: `payment.bounced` y `stock.written_off`.
4. **MCP**: `order_payment_bounce` con `dry_run` por omisión devuelve la vista previa; con `dry_run: false`, `idempotency_key` y `expected_version` aplica; repetir con la misma llave devuelve lo mismo.
5. **Pantalla**: el detalle de la venta dice «rebotado» en el pago; la tarjeta del método en Ventas de hoy dice «ya restados $X rebotados».
