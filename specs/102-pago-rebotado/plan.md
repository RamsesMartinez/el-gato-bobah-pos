# Implementation Plan: Pago rebotado

**Branch**: `102-pago-rebotado` | **Date**: 2026-12-05 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/102-pago-rebotado/spec.md`

## Summary

Un pago que no toca el cajón se marca **rebotado** sin salir de `order_payments`: sigue contado en su
día y en su turno (no se reescribe el pasado ni el arqueo). En la misma transacción se da por perdido
lo que el pedido queda debiendo sin él, con la fecha de negocio de hoy, usando las columnas de
«cancelar lo que falta» (0085). El día del rebote, Ventas resta lo rebotado del cobrado de su
método. Herramienta MCP `order_payment_bounce` sobre dos rutas nuevas (vista previa y aplicar) con el
permiso existente `orders.correct_charges`. Migración 0133: cuatro columnas nulas en
`order_payments`, su `check` y un índice parcial. Lo que un pedido pagó y debe se calcula con los
pagos no rebotados en todas las consultas por pedido (revisión del `db-architect`).

## Technical Context

**Language/Version**: Go 1.27.4 (server) · TypeScript + React 19 (web).

**Primary Dependencies**: chi, pgx + sqlc, goose, shopspring/decimal, go-sdk de MCP (existente) · Chakra UI v3, TanStack Query.

**Storage**: PostgreSQL. Columnas nuevas en `order_payments` (`bounced_at`, `bounced_by`, `bounced_reason`, `bounced_business_date`). Se escriben `order_payments`, `orders` (columnas `written_off_*`) y `audit_events`.

**Testing**: table-driven en `domain`; integración bajo `appRoleStore` con `inTheThreeCases`; test de migración contra base restaurada con dos empresas; vitest en `web/`.

**Target Platform**: API Linux (VM e2-micro) + POS web en el equipo de mostrador (1280×854).

**Project Type**: web-service + web app (monorepo `server/` + `web/`).

**Performance Goals**: operación ocasional (pocas al mes); sin meta propia.

**Constraints**: subida con el negocio operando; la API anterior convive con la 0133.

**Scale/Scope**: una herramienta MCP, dos rutas, una migración aditiva, ~18 consultas tocadas (una línea cada una), dos textos en pantallas existentes.

## Dónde aterriza cada pieza (principio I)

| Pieza | Capa |
|---|---|
| Regla del rebote: qué se acepta y cuánto se da por perdido (`domain.PaymentBounce`) | `domain/fiado.go` |
| Orquestación, candados, versión, bitácora (`OrdersService.BouncePayment` / `PreviewPaymentBounce`) | `app/payment_bounce.go` |
| Marcar el pago, leerlo, sumar rebotes en Ventas | `queries/orders.sql`, `queries/sales.sql`, `queries/reports.sql` + `make sqlc` |
| Rutas y mapeo de error | `httpapi/handlers_payment_bounce.go`, `router.go` |
| Herramienta MCP | `httpapi/mcp_tools_102.go` + catálogo en `domain/apitoken.go` |
| Esquema | `migrations/0133_order_payment_bounce.sql` |
| Textos «rebotado» | `web/src/features/sales/SaleDetailDialog.tsx`, `SalesSummaryTiles.tsx`, `web/src/api/sales.ts`, `shared/audit/labels.ts` |

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Tabla de arriba. La regla vive en `domain.PaymentBounce`; el handler solo decodifica. |
| II. Errores | Sentinels nuevos en `domain` envueltos en `ErrConflict`/`ErrValidation`; mapeo solo en `httpapi.Error`. |
| III. Dinero | El pago rebotado cuenta como cobro en su día y resta en el día del rebote; lo perdido es concepto aparte. Test `TestUnPagoRebotadoSeCuentaUnaSolaVez` (integración) sobre un periodo que cubre los dos días: cobrado + perdido = total del pedido. La lista de Ventas (`paid`) y el resumen usan el mismo predicado (`bounced_at is null` para lo cobrado del pedido). |
| IV. TDD / integración | Tabla de casos de `PaymentBounce` primero; integración bajo `appRoleStore` con `inTheThreeCases` para las consultas nuevas; test de la 0133 contra base restaurada con dos empresas; la 0133 solo agrega columnas nulas (la API anterior las ignora). Su Down se niega si hay rebotes → renglón en `guardedDownCleanup`. |
| V. Seguridad | `RequirePermission(orders.correct_charges)` en las dos rutas (también la vista previa); tope por usuario (`splitWrites`); `logging.SecurityEvent("order_payment_bounced")` sin PII; motivo validado 1–200. |
| VI. YAGNI | Una herramienta, no dos: rebote y pérdida van en una transacción porque, separados, el pedido quedaría debiendo y bloquearía el cierre de caja. Sin deshacer. Sin permiso nuevo. Sin pantalla nueva. |
| VII. Comentarios / idioma | Identificadores en inglés (`bounced_at`, `PaymentBounce`, `payment.bounced`), textos en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Deshacer un rebote, sí (las columnas guardan todo). Ninguna puerta de la tabla se cierra. El hecho irrecuperable sería el día del rebote: se guarda (`bounced_business_date`). |
| Producto | Sin pantalla nueva; textos para quien opera («rebotado»). |

Sin violaciones; Complexity Tracking vacío.

## Pantallas y maquetas

Sin pantallas nuevas ni disposición cambiada. Dos textos en lugares que ya existen, con el mismo
componente y estilo que su vecino:

- Detalle de la venta, lista «Pagos»: el renglón del pago rebotado dice «· rebotado» tras el método.
- Resumen de Ventas, tarjeta del medio de pago: un renglón gris «ya restados $X rebotados», igual al
  de «ya restados $X devueltos».

Por eso `/maquetas` no publica opciones; el `tablet-ui-reviewer` revisa los dos textos en
`/revision-de-codigo`.

## Reportes: qué cambia y qué no

| Reporte | Cambia | Cómo |
|---|---|---|
| Ventas del día de la venta | No | El pago sigue en `order_payments` con su `business_date` |
| Ventas del día del rebote: cobrado por método y Total | Sí | Resta `amount` (y `tip_amount` de propinas) por `bounced_business_date` |
| Ventas: «Perdido» | Sí, el día del rebote | `orders.written_off_business_date` = hoy (consulta existente) |
| Ventas: «Por cobrar» | No | El pedido no debe nada al terminar |
| Ventas: lista, columna «cobrado» del pedido | Sí | Excluye pagos rebotados (mismo predicado que el detalle) |
| Reportes › cobros por método (`SalesByMethod`) | Sí, el día del rebote | Igual que Ventas |
| Corte, arqueo, pagos del turno, terminales | No | El pago sigue en su turno; el rebote no tiene turno |
| Propinas por empleado/día (reparto) | Sí | Excluyen la propina rebotada: no se reparte lo que no llegó (revisión de código) |
| Ventas: tile «Propinas» (por día del pedido) | No | Es del día de la venta, que no se reescribe; la propina por método sí resta el día del rebote |
| Propinas por entregar del turno (`TipPaymentsForSession`, `InheritedTipSources`) | Sí | La propina rebotada deja de ofrecerse |
| Lo pagado y lo que debe un pedido (tablero, cuentas, cierre, Ventas «cobrado» y «por cobrar») | Sí, donde lo había | Una sola noción: pagos con `bounced_at is null` (research R5) |
| Resumen diario por correo | No | Foto al cerrar |
| Cierre de caja (pedidos que deben) | No | El pedido no debe |

## Project Structure

### Documentation (this feature)

```text
specs/102-pago-rebotado/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/payment-bounce.md
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0133_order_payment_bounce.sql
├── queries/orders.sql            # GetOrderPaymentForBounce, BounceOrderPayment, ListOrderPaymentsForView (+bounced); «pagado vivo» en toda suma por pedido (R5)
├── queries/cash_sessions.sql     # OwingDeliveredOrders, UncollectedInSession: pagado vivo
├── queries/tips.sql              # propina rebotada fuera de «por entregar»
├── queries/sales.sql             # ListSales(+SinFolio).paid, SalesTotalsByMethod(+SinFolio) rama de rebotes
├── queries/reports.sql           # SalesByMethod rama de rebotes
├── internal/domain/fiado.go      # PaymentBounce, sentinels; CanCancelDelivered recibe lo perdido
├── internal/domain/audit.go      # payment.bounced
├── internal/domain/apitoken.go   # catálogo de la herramienta
├── internal/app/payment_bounce.go
├── internal/app/devolucion.go    # VoidPayment rechaza rebotado; cancelar con perdido rechaza
├── internal/httpapi/handlers_payment_bounce.go, mcp_tools_102.go, router.go
└── internal/integration/payment_bounce_test.go, migracion_0133_test.go, harness_restaurado_test.go (guardedDownCleanup)
scripts/respaldo-anonimo.sh       # bounced_reason
web/src/
├── api/sales.ts, types/pos.ts    # bounced, bouncedAmount
├── features/sales/SaleDetailDialog.tsx, SalesSummaryTiles.tsx
└── shared/audit/labels.ts
docs/mecanica/caja-y-cobro.md
```

**Structure Decision**: monorepo existente; ningún paquete nuevo.

## Complexity Tracking

Sin violaciones que justificar.
