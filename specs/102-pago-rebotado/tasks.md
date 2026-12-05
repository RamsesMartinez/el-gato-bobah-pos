# Tasks: Pago rebotado

**Input**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [data-model.md](data-model.md), [contracts/payment-bounce.md](contracts/payment-bounce.md)

**Tests**: obligatorios (constitución IV, TDD): cada test va antes de su código y se ve fallar.

## Phase 1: Setup

- [X] T001 Confirmar que `make start` del worktree responde `/readyz` y que `make test-integration` corre contra el Postgres de pruebas (`.env.worktree.local`).

## Phase 2: Foundational (esquema y regla)

- [X] T002 Test de migración `TestMigration0133OnARealBackup` en server/internal/integration/migracion_0133_test.go: sobre base restaurada con dos empresas, Up agrega las cuatro columnas nulas, el check rechaza un rebote incompleto o con motivo en blanco, `bounced_by` es `on delete restrict`, existe el índice parcial, y Down se niega con un rebote y baja limpio sin él.
- [X] T003 Migración server/migrations/0133_order_payment_bounce.sql (columnas, check, índice parcial, `lock_timeout`, Down con `raise exception` entre `StatementBegin/End`) y su renglón en `guardedDownCleanup` de server/internal/integration/harness_restaurado_test.go.
- [X] T004 [P] `bounced_reason` en scripts/respaldo-anonimo.sh (paso 5 y cuenta `FUGAS`).
- [X] T005 [P] Tests table-driven de `PaymentBounce` en server/internal/domain/fiado_test.go: plataforma, no entregado, ya rebotado, toca el cajón, ya dado por perdido, devoluciones sin cubrir, pago completo (pierde el monto), dos pagos y rebota uno (pierde solo ese), pagado de más (pierde 0); y `CanCancelDelivered` con lo perdido > 0 rechaza `ErrCancelWrittenOff`.
- [X] T006 `domain.PaymentBounce`, sentinels (`ErrBouncePlatform`, `ErrBounceTouchesDrawer`, `ErrPaymentAlreadyBounced`, `ErrBounceAlreadyWrittenOff`, `ErrPaymentBounced`, `ErrCancelWrittenOff`) en server/internal/domain/fiado.go; `CanCancelDelivered(total, paid, writtenOff)` y su llamador en server/internal/app/devolucion.go; `payment.bounced` en server/internal/domain/audit.go.

## Phase 3: User Story 1 - Registrar un pago rebotado (P1) 🎯 MVP

**Independent Test**: pedido entregado cobrado completo por transferencia en turno cerrado → rebote → pedido, bitácora, Ventas de los dos días y corte.

- [X] T007 [US1] Tests de integración en server/internal/integration/payment_bounce_test.go (bajo `appRoleStore`): `TestUnPagoRebotadoSeCuentaUnaSolaVez` (periodo de la venta al rebote: cobrado neto 0 por ese pedido, perdido = monto, falla nombrando el concepto duplicado); Ventas del día de la venta sin cambio; corte del turno (pagos, esperado, declarado, diferencia) sin cambio; sin movimientos de existencias; bitácora con `payment.bounced` y `stock.written_off`; segundo rebote 409; versión distinta 409 `ErrOrderChanged`; vista previa no escribe; cancelar después rechaza; anular el pago rebotado rechaza; efectivo rechaza; plataforma rechaza; pago de otro pedido 404; devolver dinero de un pedido con su único pago rebotado rechaza (no hay cobrado que devolver); el pedido no aparece en lo que debe ni bloquea el cierre.
- [X] T008 [US1] Aislamiento: `inTheThreeCases` para `GetOrderPaymentForBounce` y `BounceOrderPayment` (otra empresa, conexión reciclada, sin empresa) en server/internal/integration/payment_bounce_test.go.
- [X] T009 [US1] Consultas en server/queries/orders.sql: `GetOrderPaymentForBounce` (pago + método + `affects_cash_drawer` + turno + `bounced_at` + propina entregada), `BounceOrderPayment` (`:execrows`, `where bounced_at is null`); `ListOrderPaymentsForView` trae `bounced_at`, `bounced_reason`; luego `make sqlc`.
- [X] T010 [US1] «Pagado vivo» (`bounced_at is null`) en toda suma por pedido: server/queries/orders.sql (`SumOrderPayments`, `SumOrderPaymentsByMethod`, `paid` de los listados, `ListLiveOrders`, `GetOrdersForAccounts`), server/queries/cash_sessions.sql (`OwingDeliveredOrders`, `UncollectedInSession`), server/queries/sales.sql (`ListSales`/`ListSalesSinFolio` `paid`, `SalesPending`/`SalesPendingSinFolio`); test en payment_bounce_test.go: pedido de dos pagos, rebota uno, se anula el otro (turno abierto) → el pedido debe y bloquea el cierre.
- [X] T011 [US1] Rama de rebotes por `bounced_business_date` en server/queries/sales.sql (`SalesTotalsByMethod` y `…SinFolio`: columnas `bounced`, `tip_bounced`, restan de `total` y `propinas`) y server/queries/reports.sql (`SalesByMethod`); `MethodTotals` y el resumen en server/internal/app/sales.go; `make sqlc`.
- [X] T012 [US1] Propina rebotada fuera de «por entregar» en server/queries/tips.sql (`TipPaymentsForSession`, `InheritedTipSources`), con test en payment_bounce_test.go.
- [X] T013 [US1] Servicio server/internal/app/payment_bounce.go: `PreviewPaymentBounce` / `BouncePayment` (candado del pedido, `chargeVersion`, `PaymentBounce`, `BounceOrderPayment`, `WriteOffOrder` con fecha de hoy si el monto > 0, dos eventos de bitácora en la misma transacción); `VoidPayment` rechaza rebotado en server/internal/app/devolucion.go; `PaymentView` con `bounced` en server/internal/app/orders.go.
- [X] T014 [US1] Rutas `POST /orders/{id}/payments/{paymentId}/bounce[/preview]` con `RequirePermission(PermOrdersCorrectCharges)` y `rateLimitUser(splitWrites)` en server/internal/httpapi/handlers_payment_bounce.go y router.go; mapeo de sentinels; `logging.SecurityEvent("order_payment_bounced")`; test de handler 403 sin permiso.
- [X] T015 [US1] Herramienta MCP `order_payment_bounce` en server/internal/httpapi/mcp_tools_102.go (vista previa por omisión, `expected_version` al aplicar, `idempotency_key`) y su entrada en el catálogo de server/internal/domain/apitoken.go; test de la herramienta (vista previa, aplicar, reintento con la misma llave) junto a los de la spec 100.

## Phase 4: User Story 2 - Dos pagos, solo uno rebota (P2)

- [X] T016 [US2] Test de integración en payment_bounce_test.go: efectivo + transferencia, rebota la transferencia → perdido = su monto, efectivo sigue cobrado y en su turno; rebotar el efectivo rechaza.

## Phase 5: User Story 3 - Ver el rebote (P3)

Sin maqueta: textos en lugares existentes (plan, «Pantallas y maquetas»).

- [X] T017 [P] [US3] Tipos `bounced`/`bouncedAt` en web/src/types/pos.ts y `bounced`/`tipBounced` en web/src/api/sales.ts.
- [X] T018 [US3] Test vitest y texto «· rebotado» en la lista de pagos de web/src/features/sales/SaleDetailDialog.tsx; «ya restados $X rebotados» en la tarjeta del medio en web/src/features/sales/SalesSummaryTiles.tsx; `payment.bounced` → «Pago rebotado» en web/src/shared/audit/labels.ts.

## Phase 6: Polish

- [X] T019 Regla en docs/mecanica/caja-y-cobro.md (sección «Pago rebotado»: qué cambia y qué no, una pérdida por pedido, rollback de imagen).
- [X] T020 `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`.
- [X] T021 Quickstart contra la API local (specs/102-pago-rebotado/quickstart.md), dejando cobrados o sin pedidos de prueba abiertos.

## Dependencies

- T002→T003; T005→T006; T003,T006 → Phase 3. T009 antes de T013; T013 antes de T014→T015. T007/T008/T010/T012 se escriben antes de su código. US2 y US3 dependen de US1.

## Parallel

- T004, T005 en paralelo con T002/T003. T017 en paralelo con backend de US1.

## Implementation Strategy

MVP = Phase 1–3 (lo que finanzas necesita para la solicitud). US2 es un test sobre el mismo código; US3 son textos.
