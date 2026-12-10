---
description: "Tareas: tomar pedidos con la caja cerrada"
---

# Tasks: Tomar pedidos con la caja cerrada

**Input**: `specs/108-vender-sin-caja/` (plan.md, spec.md, research.md, data-model.md, contracts/api.md, quickstart.md)

**Tests**: obligatorios (constitución IV: TDD). Cada test se escribe y se ve fallar ANTES de su código.

Integración: `server/internal/integration/vender_sin_caja_test.go` (build tag `integration`), con
`make test-integration` contra el Postgres de pruebas del worktree.

## Phase 1: Setup

- [ ] T001 Restaurar el respaldo más reciente en la base del worktree (`make db-restaurar dump=…`) y medir en local, de solo lectura, cuántos pedidos tienen turno nulo por origen y rango de fechas (hallazgo 7 de la revisión). Solo el conteo se anota en el plan, ningún dato del negocio.

## Phase 2: Foundational (bloquea las tres historias)

- [ ] T002 [P] Test de la migración: `server/internal/integration/migration_0142_test.go` verifica que existe `orders_shiftless_by_branch` parcial (`register_session_id is null`) sobre `(company_id, branch_id, opened_at)` y que el Down la quita
- [ ] T003 Migración `server/migrations/0142_orders_shiftless_index.sql` (`-- +goose NO TRANSACTION`, `create index concurrently if not exists`, Down con `drop index concurrently if exists`)
- [ ] T004 [P] Test table-driven de `domain.OrderShiftLive` en `server/internal/domain/order_shift_test.go` (turno abierto; turno cerrado; sin turno y abierta/lista → vivo; sin turno y entregada/cancelada/reembolsada → no)
- [ ] T005 Implementar `OrderShiftLive` en `server/internal/domain/order_shift.go`
- [ ] T006 Consultas nuevas en `server/queries/`: `LockPrimaryRegisterForShare` (cash_sessions.sql, mismo predicado que `GetOpenPrimarySession`); `LockShiftlessFolioNames` (advisory con empresa y sucursal) y `FolioNamesUsedWithoutShift` y `RenameOrderFolio` (orders.sql); `ListOrphanCounterOrders` y `ClaimCounterOrder` (pedidos_de_plataforma.sql), con el `where` del periodo escrito igual en las consultas que lo comparten; correr `make sqlc`

## Phase 3: User Story 1 — Tomar un pedido con la caja cerrada (P1)

**Goal**: crear y enviar pedidos sin turno. **Independent test**: con la caja cerrada se crea un pedido con nombre, inventario y comanda; se ve en Pedidos.

### Tests (fallan primero)

- [ ] T007 [US1] Integración en `vender_sin_caja_test.go`: crear sin caja deja el pedido con turno nulo, nombre, movimientos de inventario y costo; enviar una cuenta sin caja también; cancelar el pedido entero y entregarlo sin turno funcionan (FR-008). Ajustar `venta_requiere_caja_test.go` (TestVentaSinCajaAbiertaSeRechaza pasa a probar que el COBRO se rechaza y el pedido existe) y `drafts_send_test.go` (TestSendWithoutOpenRegister → envía)
- [ ] T008 [US1] Integración: dos pedidos sin caja no repiten nombre; reenvío con el mismo `client_uuid` sin caja y después con caja devuelve el mismo pedido
- [ ] T009 [US1] Integración bajo `appRoleStore` con `inTheThreeCases`: `FolioNamesUsedWithoutShift`, `ListOrphanCounterOrders` y `LockPrimaryRegisterForShare` no ven pedidos ni cajas de otra empresa
- [ ] T010 [P] [US1] Unitarios de `canGiveLines`/`canReceiveLines` en `server/internal/app/move_lines_test.go` (entre dos sin turno sí; sin turno ↔ turno abierto no) y de quitar renglón/opciones sin turno

### Implementación

- [ ] T011 [US1] `server/internal/app/orders.go`: `saleSessionInTx` (turno `for share`; sin turno, caja `for share` + relectura; reintento y `ErrConflict` sin fila), `createInTx` sin parámetro de turno, `Create` sin el pre-chequeo; `resolverFolio(*int64)` y `usedFolioNames`; `NombresDisponibles` con el conjunto sin turno
- [ ] T012 [US1] `server/internal/app/drafts.go`: `sendAccount` sin pre-chequeo; `bindDraftName` con `usedFolioNames`
- [ ] T013 [US1] `OrderShiftLive` en `move_lines.go` (`canGiveLines`, `canReceiveLines`, `newOrderLike` con turno nulo), `devolucion.go` (quitar renglón), `line_modifiers.go`, `orders.go` (`CanSplit`, `chargeOrderFrom`)
- [ ] T014 [P] [US1] Front, maqueta A de «Franja de caja cerrada»: extraer `web/src/components/FranjaDeAviso.tsx` de `AvisoDeTurnoViejo`; `web/src/shared/AvisoDeCajaCerrada.tsx` con su test (con y sin `cash.operate`, alto 44 px); en `POSPage.tsx` quitar el bloqueo, raíz en columna sin desborde; en `OrdersBoardPage.tsx` la franja arriba del área que se desplaza, solo en «En curso»
- [ ] T015 [US1] Front: quitar el caso `NO_OPEN_REGISTER` de `web/src/features/pos/useEnviarCuenta.ts` y actualizar los tests de `POSPage.test.tsx` que esperaban la pantalla bloqueada

## Phase 4: User Story 2 — No se cobra sin caja, con camino para abrirla (P1)

**Goal**: el cobro sigue exigiendo caja y el aviso es accionable. **Independent test**: cobrar con la caja cerrada no registra pago y muestra el diálogo, con botón solo con permiso.

- [ ] T016 [US2] Integración: cobrar un pedido sin turno con la caja cerrada → `ErrNoOpenRegister`, cero pagos
- [ ] T017 [P] [US2] Test de `AvisoCobrarSinCaja` (maqueta A del «Aviso al cobrar sin caja»): con permiso «Ahora no» + «Abrir caja»; sin permiso «Entendido» y el texto; botones de 44 px; agregarlo a `dialogosCaben.test.tsx`
- [ ] T018 [US2] `web/src/shared/AvisoCobrarSinCaja.tsx` y la puerta única `intentarCobrar` en `POSPage.tsx` (`cobrarLaCuenta` después del envío y `chargeAccount`), con `refetch` de `['cash','status']`; montado cerrado y abierto en el render siguiente desde «Pedidos por cobrar» (test)
- [ ] T019 [US2] La misma regla en el `cobrar` de `OrdersBoardPage.tsx`
- [ ] T020 [P] [US2] `web/src/shared/CobrarSheet.tsx` `loQueLee`: `NO_OPEN_REGISTER` → «La caja está cerrada» / «Ábrela para cobrar» (test)

## Phase 5: User Story 3 — Lo tomado sin caja entra al turno que se abre (P1)

**Goal**: reclamo al abrir y red en el cobro. **Independent test**: tomar sin caja, abrir, cobrar y cerrar; el pedido sale una vez en el corte.

### Tests (fallan primero)

- [ ] T021 [US3] Integración `TestUnPedidoTomadoSinCajaSeCuentaEnUnSoloCorte`: sale en las ventas del turno que lo reclama y en ningún otro; el mensaje nombra «el pedido tomado sin caja»
- [ ] T022 [US3] Integración: pedido de ayer reclamado hoy (conserva `business_date`); otra sucursal no lo reclama; dos huérfanos con el mismo nombre (insertado como la API anterior) → apertura OK con nombres distintos; inventario igual antes y después de reclamar; un pedido de plataforma por API de otro día sigue sin reclamarse
- [ ] T023 [US3] Integración: cobrar un huérfano de hace 3 días (fuera del periodo) con caja abierta lo reclama al turno del pago; un huérfano de plataforma por API no se reclama al cobrar
- [ ] T024 [US3] Integración de la carrera: con la apertura retenida en una transacción (caja `for update`), crear un pedido espera y termina en el turno abierto; con el pedido retenido, la apertura espera y lo reclama
- [ ] T025 [US3] Integración: cerrar la caja con un reclamado sin cobrar lo ve como pendiente del turno; un pedido creado después del cierre no bloquea nada

### Implementación

- [ ] T026 [US3] `server/internal/app/pedidos_de_plataforma.go` + `cash_shift.go`: `ReclaimOrphanOrders` (plataforma con su regla, luego los de mostrador, dedupe de nombres en memoria con `SiguienteFolioLibre` y `RenameOrderFolio`)
- [ ] T027 [US3] `server/internal/app/orders.go` cobro: `ClaimCounterOrder` con el turno ya tomado, antes del pago

## Phase 6: Polish

- [ ] T028 [P] `docs/mecanica/caja-y-cobro.md`: sección «Pedidos sin turno (spec 108)» con lo que no se ve (periodo del reclamo, red del cobro, nombres, fecha, candados, rollback)
- [ ] T029 `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`
- [ ] T030 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree con datos restaurados (quickstart.md); capturas solo en `test-results/`; pedidos de prueba entregados y cobrados
- [ ] T031 `/revision-de-codigo` y corrección de lo que encuentre, con su test

## Dependencies

- Phase 2 bloquea todo. US1 → US3 (reclamar necesita pedidos sin turno). US2 depende solo de Phase 2 y del front de US1 (T014).
- T026/T027 después de T011.

## Parallel examples

- T002, T004 y T006 en paralelo; T010, T014 y T017 en paralelo con la implementación del backend.

## Implementation Strategy

Las tres historias son P1 y salen juntas: tomar sin caja (US1) sin el reclamo (US3) dejaría pedidos
fuera de todo corte. Orden: Foundational → US1 backend → US3 → US2/front → Polish.
