# Tasks: Cobrar sin abrir caja, como ajuste del negocio

**Input**: [plan.md](plan.md), [spec.md](spec.md), [data-model.md](data-model.md), [contracts/api.md](contracts/api.md)

**Tests**: obligatorios (constitución IV): cada tarea de código va después de su test.

## Phase 1: Setup

- [X] T001 Medir en la base local restaurada cuántos pedidos, pagos y devoluciones con turno nulo hay por empresa (solo conteos, sin datos en el repo) para confirmar que la marca nace en false sin efecto, y anotarlo en specs/110-cobrar-sin-arqueo/plan.md

## Phase 2: Foundational

- [X] T002 Test unitario de `EffectiveCountsCash`, `CanEnableChargeWithoutRegister` y `PaymentVoidableWithoutShift` en server/internal/domain/charge_without_register_test.go
- [X] T003 Reglas puras y sentinels `ErrRegisterOpenForSetting`, `ErrChargesWithoutRegister` en server/internal/domain/charge_without_register.go
- [X] T004 Test de la migración (ajuste apagado en toda empresa, turno nulo en devoluciones de pago, Down guardado) en server/internal/integration/migration_0144_test.go y renglón 144 en `guardedDownCleanup` de server/internal/integration/harness_restaurado_test.go
- [X] T005 Migración server/migrations/0144_charge_without_register.sql (ajuste, `drop not null`, marcas `without_register` en orders y order_refunds)
- [X] T006 Consultas del ajuste (`GetChargeWithoutRegister`, `LockChargeWithoutRegister`, `LockChargeWithoutRegisterForUpdate`, `SetChargeWithoutRegister`) en server/queries/cash_adjustments.sql, columna en `GetBusinessSettings` (server/queries/settings.sql), `make sqlc`, y ajustar los tipos nulables del turno de devoluciones de pago en server/internal/app/cash_deps.go y server/internal/app/charge_correction.go (pasa el turno nulo tal cual)
- [X] T007 Acción de bitácora `settings.charge_without_register` en server/internal/domain/audit.go, su lista en server/internal/domain/audit_test.go y su texto en web/src/shared/audit/labels.ts (+ labels.test.ts)

## Phase 3: User Story 1 - Encender el ajuste (P1)

**Goal**: quien configura la caja enciende «Cobrar sin abrir caja»; con caja abierta se niega.
**Independent Test**: encender con cajas cerradas queda guardado; con una abierta, 409 que la nombra.

- [X] T008 [US1] Integración: encender/apagar, rechazo con caja abierta, abrir con el ajuste encendido (409), apertura y encendido a la vez nunca conviven, y aislamiento de las consultas nuevas con `inTheThreeCases` en server/internal/integration/cobrar_sin_caja_test.go
- [X] T009 [US1] Test del handler: `enabled` ausente 400 y sin `cash.configure` 403 en server/internal/httpapi/handlers_cash_test.go (o el archivo de pruebas del router que ya cubre permisos)
- [X] T010 [US1] `CashReportService.SetChargeWithoutRegister` en server/internal/app/cash_tolerance.go
- [X] T011 [US1] `OpenSession` rechaza con el ajuste (antes del conteo y con candado dentro de la tx) en server/internal/app/cash_shift.go
- [X] T012 [US1] Handler y ruta `PUT /settings/charge-without-register` (permiso `cash.configure`) y códigos `CASH_SESSION_OPEN` / `CHARGES_WITHOUT_REGISTER` en server/internal/httpapi/handlers_cash.go, router.go y respond.go
- [X] T013 [P] [US1] Vitest del interruptor: visible solo con `cash.configure`, confirmación solo al encender (con el renglón del mismo día), 409 con nombre de caja e «Ir a la caja» solo con `cash.operate`, en web/src/features/admin/CobrarSinAbrirCaja.test.tsx
- [X] T014 [US1] Componente `CobrarSinAbrirCaja` (maqueta A de «Ajustes › Caja») en web/src/features/admin/CobrarSinAbrirCaja.tsx; pintarlo en la sección Caja de web/src/features/admin/BusinessSettingsPage.tsx (resumen de la sección y frase «No aplica…» en «Contar sin ver lo esperado») y en Caja › Administrar (web/src/features/caja/CashPage.tsx); API en web/src/api/pos.ts y textos de los códigos en web/src/api/mensajes.ts

## Phase 4: User Story 2 - Cobrar sin caja (P1)

**Goal**: con el ajuste, se cobra sin turno en todas sus formas, sin franja ni aviso.
**Independent Test**: cobrar en efectivo, con tarjeta y por partes sin turno; devolver y devolver un pago el mismo día.

- [X] T015 [US2] Integración: cobro sin turno (efectivo, tarjeta con terminal, por partes), el pedido queda marcado, devolución en efectivo sin salida de caja (y con el ajuste apagado sigue el rechazo), devolver un pago sin turno hoy sí y de ayer no, gasto en efectivo fuera de corte sin preguntar y marcarlo para el arqueo da 400, nombres únicos en el día, entregados a medianoche, en server/internal/integration/cobrar_sin_caja_test.go
- [X] T016 [US2] `chargeRegisterInTx` y marca del pedido en `Charge`, `takenWithoutRegister` al crear (mostrador y plataforma) y al pasar productos, nombres por día (`usedFolioNames`) y entregados a medianoche en server/internal/app/orders.go, server/internal/app/pedidos_de_plataforma.go, server/internal/app/move_lines.go, server/internal/app/drafts.go y server/queries/orders.sql
- [X] T017 [US2] Devolución sin turno y devolver un pago sin turno el mismo día en server/internal/app/devolucion.go (consulta `GetOrderPaymentForVoid` con `business_date`, `InsertOrderRefund` con la marca)
- [X] T018 [US2] Cajas como «sin arqueo» al leer: `paymentRegisterState`, `SetPaymentInCount` (server/internal/app/expenses.go) y `CashRegisters` (server/internal/app/backoffice.go); `EstadoDeCaja` con `chargeWithoutRegister` (server/internal/app/cash_shift.go)
- [X] T019 [P] [US2] Vitest: con `chargeWithoutRegister` no hay franja y «Cobrar» abre la hoja directo, en web/src/shared/cajaCerrada.test.tsx
- [X] T020 [US2] `AvisoDeCajaCerrada` y `useCobrarConCaja` leen `chargeWithoutRegister` en web/src/shared/cajaCerrada.tsx; tipo de `cashStatus` en web/src/api/pos.ts

## Phase 5: User Story 3 - Ventas una vez (P1)

**Goal**: cada cobro sin turno sale una vez en Ventas y en ningún corte.
**Independent Test**: `TestUnCobroSinCajaSeCuentaUnaSolaVez`.

- [X] T021 [US3] Integración `TestUnCobroSinCajaSeCuentaUnaSolaVez` (Ventas por método del día, propinas por persona y por día, ningún corte) en server/internal/integration/cobrar_sin_caja_test.go

## Phase 6: User Story 4 - Apagar y volver a los cortes (P2)

**Goal**: apagar no mete al turno nada de lo hecho sin caja.
**Independent Test**: `TestApagarElAjusteNoMeteAlTurnoLoYaCobrado` y su hermano de devoluciones.

- [X] T022 [US4] Integración: apagar y abrir; lo cobrado o tomado sin caja (y sus pagos y devoluciones) no entra al turno ni agota nombres; lo tomado sin turno antes del ajuste y sin cobrar sí entra (108); un pedido a medio cobrar sin caja terminado con caja deja su segundo pago en el corte y la venta fuera, en server/internal/integration/cobrar_sin_caja_test.go
- [X] T023 [US4] Filtros de la marca en `ListOrphanCounterOrders`, `ClaimCounterOrder`, `ListOrphanPlatformOrders` (server/queries/pedidos_de_plataforma.sql), `FolioNamesUsedWithoutShift` (server/queries/orders.sql) y `ClaimOrphanRefunds` (server/queries/cash_sessions.sql)

## Phase 7: Pantalla de Caja con el ajuste (FR-016)

- [X] T024 [P] Vitest: con el ajuste la pestaña «Cajas» dice que el negocio cobra sin abrir caja, «Cambiar el ajuste» solo con `cash.configure`, y sin el campo (servidor viejo) sigue «No hay cajas configuradas», en web/src/features/caja/CashPage.test.tsx
- [X] T025 Aviso de la pestaña «Cajas» (maqueta A de «Caja con el ajuste encendido») en web/src/features/caja/turno.tsx

## Phase 8: Polish

- [X] T026 Documentar en docs/mecanica/caja-y-cobro.md (sección «Cobrar sin abrir caja», y cerrar la «Feature siguiente» de la 108) y en docs/mecanica/gastos.md (gastos con el ajuste)
- [X] T027 Medir con el front real a 1024×600 (Playwright, capturas en test-results/) la sección Caja de Ajustes con el aviso de caja abierta y la pestaña Cajas con el ajuste
- [X] T028 `/revision-de-codigo` y corregir lo que encuentre con su test
- [X] T029 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree con base restaurada; cobrar y entregar todo pedido de prueba
- [ ] T030 `make ci-local` verde, PR a develop, CI verde y merge con develop al día

## Dependencies

- Phase 2 bloquea todo. US1 (T010–T012) antes de US2 (el ajuste debe poder encenderse para probar el cobro).
- US3 y US4 dependen de US2. Phase 7 depende de T020 (tipo de `cashStatus`).
- Front (T013–T014, T019–T020, T024–T025) en paralelo con el backend una vez fijado el contrato.

## Parallel Example

```text
T013 (vitest del interruptor) ‖ T019 (vitest de cajaCerrada) ‖ T024 (vitest de Caja)
```

## Implementation Strategy

MVP: Phase 2 + US1 + US2 (encender y cobrar). Después US3/US4 (las garantías de dinero), la pantalla de
Caja y el pulido. Todo en una sola subida: la marca y el filtro van juntos o lo cobrado sin caja se
reclamaría al apagar.

## Prueba con usuario nuevo (T029, 2026-12-10)

A 1024×600 con táctil contra el `make start` del worktree y la base restaurada: encontró el ajuste en
Ajustes del negocio › Caja (primero buscó en «Venta en mostrador»), entendió la hoja de confirmación y
la pantalla de Caja, cobró en efectivo y con tarjeta en 5 toques cada uno sin que nada pidiera abrir
caja, y vio los dos cobros en Ventas una vez. Los dos pedidos quedaron entregados y cobrados. Lo que
señaló y no es de esta feature (menú lateral recortado a 600 px, nombres de las cuentas, Ventas abre
en el mes) queda fuera.
