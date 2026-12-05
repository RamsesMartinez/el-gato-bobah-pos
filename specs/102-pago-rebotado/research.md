# Research: Pago rebotado

## R1. Dónde vive el rebote: marca en el pago, no salida a la bitácora de devueltos

- **Decision**: el pago se queda en `order_payments` con cuatro columnas nuevas (`bounced_at`, `bounced_by`, `bounced_reason`, `bounced_business_date`).
- **Rationale**: decisión 3 del dueño — la venta y su turno no se reescriben. Todo lo que suma pagos por día o por turno (corte, esperado por método, propinas del turno, terminales, Ventas del día, resumen diario) sigue igual sin tocarlo. Ventas cuenta cada cobro el día en que se cobró (spec 031): un mes cerrado no cambia porque algo pase después.
- **Alternatives considered**:
  - *Sacarlo a `order_payment_voids` como `VoidPayment`*: todo lo que se calcula por pedido queda bien solo, pero el día de la venta pierde el cobro y el corte cerrado deja de cuadrar con su foto (habría que tocar ~10 consultas para volver a sumarlo). Reescribe el pasado.
  - *Asentarlo como devolución (`order_refunds`)*: resta el día correcto, pero la cuenta como dinero que salió hacia el cliente, aparece en «Devoluciones» y en la lista de devoluciones del turno de hoy, y el flujo de devolución mueve estado e inventario.
  - *Pago negativo*: rompe los `check` de monto, la cobertura por pieza y los números de pago.

## R2. Rebote y pérdida en una sola operación

- **Decision**: una herramienta y una transacción: marca el pago y da por perdido lo que queda.
- **Rationale**: decisión 2 del dueño. Separados, entre una y otra el pedido entregado debe y bloquea el cierre de cualquier caja (`NoOwingOrders`).
- **Alternatives**: dos herramientas (`order_payment_bounce` + `order_write_off`) — más superficie y el estado intermedio peligroso.

## R3. Cuánto se da por perdido

- **Decision**: `Owed(total, pagadoVivo − pagoRebotado, 0)`, que con el pedido saldado es el monto del pago (sin propina). Se escribe con `WriteOffOrder` y la fecha de negocio de hoy. `ErrWriteOffWithoutPayments` no aplica: la regla es otra función (`PaymentBounce`), no `WriteOffRemainder`.
- **Pedido ya dado por perdido**: se rechaza (R5c).

## R4. Clasificación de cada peso (constitución III)

| Concepto | Día de la venta | Día del rebote |
|---|---|---|
| Cobrado por método | +monto | −monto |
| Propinas por método | +propina | −propina |
| Perdido | — | +lo dado por perdido |
| Por cobrar | — | 0 |

En un periodo que cubre los dos días: cobrado neto 0, perdido = monto. Test: `TestUnPagoRebotadoSeCuentaUnaSolaVez`.

## R5. Lo que se calcula por pedido: una sola noción de «pagado vivo»

- **Decision** (revisión del `db-architect`, hallazgo 2): toda consulta que calcula lo que un pedido **debe** o lo que **pagó** suma solo pagos con `bounced_at is null`. Los reportes por **día** y por **turno** siguen en bruto (el pago sigue contado donde ocurrió).
  - Por pedido (excluyen rebotados): `SumOrderPayments`, `SumOrderPaymentsByMethod`, `OwingDeliveredOrders`, `UncollectedInSession`, `ListLiveOrders`, `GetOrdersForAccounts`, `ListActiveOrders`, `ListDeliveredToday`, el `paid` de los listados de pedidos de `orders.sql`, `ListSales`/`ListSalesSinFolio` (`paid`), `SalesPending`/`SalesPendingSinFolio`.
  - Por día o turno (en bruto): corte, esperado por método, terminales, `SalesTotalsByMethod`/`SalesByMethod` (más su rama de rebotes), propinas por empleado/día, resumen diario.
- **Rationale**: con la suma en bruto, el pedido «saldado» esconde deuda real en cuanto otro pago suyo se anula (100 − 60 perdido − 60 en bruto = −20, cuando se deben 40), y el tablero diría «pagado» donde Ventas dice «cobrado $0». Un solo predicado lo cierra por construcción.
- **Consecuencia**: con el pago rebotado fuera, un pedido con pérdida puede quedar sin pagos vivos, y `CanCancelDelivered` lo dejaría cancelar (repondría inventario y borraría la pérdida). Por eso recibe lo perdido y rechaza (`ErrCancelWrittenOff`).
- `VoidPayment` rechaza un pago rebotado (`ErrPaymentBounced`).

## R5b. Propina de un pago rebotado

- **Decision** (hallazgo 1): `TipPaymentsForSession` e `InheritedTipSources` dejan de ofrecer como «por entregar» la propina de un pago rebotado. Lo ya entregado (`tip_payout_sources`) se conserva y no bloquea el rebote: la entrega ocurrió, y la vista previa y el evento dicen `tipPaidOut` para que finanzas lo vea.
- **Alternative**: rechazar el rebote si ya se entregó la propina — dejaría a finanzas sin camino para el caso principal.

## R5c. Un rebote con pérdida por pedido

- Lo perdido vive en `orders.written_off_*` (una vez por pedido, una fecha). Un segundo rebote en el mismo pedido, o un rebote en un pedido que ya dio por perdido lo que faltaba, se rechaza con un mensaje que lo dice. Camino de subida al mismo costo: una tabla de pérdidas por pedido rellenada desde `written_off_*`; no se cierra ninguna puerta.

## R6. Permiso

- **Decision**: `orders.correct_charges` (spec 100). Misma familia: corregir dinero de un pedido ya cobrado con su turno cerrado; hoy solo el sugerido de administración. Sin migración de permisos.

## R7. Plataforma, efectivo, tarjeta

- Pedido de plataforma: no aplica (`ErrBouncePlatform`), lo paga la plataforma.
- Método con `affects_cash_drawer`: se rechaza (`ErrBounceTouchesDrawer`), incluido el «efectivo» de una plataforma.
- Tarjeta (contracargo) sí se acepta: no toca el cajón y el pago no sale de su turno, así que el arqueo por terminal no cambia.

## R8. Versión e idempotencia

- `expected_version`: la de `chargeVersion` (pedido + pagos vivos), reusada de la spec 100.
- `idempotency_key`: la maneja la capa genérica de herramientas de escritura del MCP (como `order_charge_correct`).
- Dos rebotes del mismo pago: `update … where bounced_at is null` afecta 0 filas → `ErrPaymentAlreadyBounced` (409).

## R9. Índice y migración

- Índice parcial `order_payments_company_bounce_day (company_id, bounced_business_date) where bounced_at is not null`: la rama de rebotes de Ventas no recorre todos los pagos de la empresa. Pesa casi nada.
- `add constraint` simple (columnas recién agregadas, todas nulas) con `set local lock_timeout = '3s'`: si un cobro tiene la tabla, la migración falla rápido en vez de formar fila detrás.
- `bounced_by references users(id) on delete restrict` (hecho de auditoría), con su test como el de `written_off_by`.
- Rollback de imagen tras usar rebotes: la API anterior cuenta el peso dos veces en Ventas (cobrado en bruto y perdido); son reportes, no datos. Va en el runbook de la mecánica.
