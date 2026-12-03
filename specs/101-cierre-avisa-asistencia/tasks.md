---

description: "Tareas de la feature 101: el cierre de caja avisa (o bloquea) si quien abrió no marcó su salida"
---

# Tasks: El cierre de caja avisa (o bloquea) si quien abrió no marcó su salida

**Input**: [plan.md](plan.md), [spec.md](spec.md), [data-model.md](data-model.md), [contracts/http.md](contracts/http.md), [research.md](research.md), [quickstart.md](quickstart.md)

**Tests**: obligatorios (constitución IV, TDD). Cada test se escribe antes de su código y se ve fallar por la razón correcta.

## Phase 1: Setup

- [X] T001 Confirmar que 0132 sigue libre en `origin/develop` (`git fetch && git ls-tree origin/develop server/migrations/ | tail`) y en las ramas remotas abiertas; si no, renumerar en plan.md, data-model.md y aquí.

## Phase 2: Foundational (regla de dominio y columna; bloquea las tres historias)

### Tests primero

- [X] T002 [P] Test table-driven `TestParseCashCloseMode` en `server/internal/domain/cash_attendance_test.go`: `warn`, `block` válidos; nil, `""`, `WARN`, `avisar` → `ErrValidation`.
- [X] T003 [P] Test table-driven `TestCashCloseGateByMode` en `server/internal/domain/cash_attendance_test.go`: para `warn`, `block` y el modo cero (se comporta como `block`) × {asistencia apagada, no lleva asistencia, sin entrada abierta, entrada de hoy, entrada >16 h, quien abrió = quien cierra, persona dada de baja} → `Applies/Ready/Warn/Stale/CanAuthorize` esperados; en `warn` con entrada abierta `Ready=true, Warn=true, CanAuthorize=false`.
- [X] T004 [P] Test `TestCashCloseAttendanceInWarnMode` en `server/internal/domain/cash_attendance_test.go`: en `warn` con entrada abierta → `Warned=true`, sin error, sin permiso; con `AuthorizedReason` → `Warned=true`, `Authorized=false`, `Reason` recortado y truncado a 200 runas; sin entrada abierta → `Warned=false`; en `block` los casos de la 046 sin cambio (sin motivo → `CashOpenerClockedIn`, sin permiso → 403, propio con entrada de hoy → `ErrCashClockOutWithPIN`).
- [X] T005 [P] Test de la migración `TestMigration0132OnARealBackup` en `server/internal/integration/migration_0132_test.go` (patrón de `migration_0114_test.go`): baja a 131, sube a 132; con ≥2 empresas, cada empresa tiene fila de `business_settings` y todas quedan en `warn` (decisión del dueño, cambio de comportamiento declarado en plan.md); `update … = 'otro'` viola la restricción; el Down quita la columna.

### Implementación

- [X] T006 `CashCloseMode`, `CashCloseWarn`, `CashCloseBlock`, `ParseCashCloseMode`; `CashCloseInput.Mode`; `CashGate.Warn`; `CashCloseDecision.Warned`; `CashCloseGate` y `CashCloseAttendance` por modo, en `server/internal/domain/cash_attendance.go` (todo lo que no sea `warn` = `block`, con su comentario del porqué).
- [X] T007 Migración `server/migrations/0132_cash_close_opener_clock_out_mode.sql` según data-model.md, con `lock_timeout 3s`, comentario de tolerancia a la API anterior, del cambio de comportamiento decidido y del orden de rollback (API anterior primero, después el Down).
- [X] T008 Queries `GetCashCloseOpenerMode` (`coalesce(…, 'warn')::text`) y `SetCashCloseOpenerMode :execrows` en `server/queries/cash_adjustments.sql`; `make sqlc`.
- [X] T009 Clasificar `business_settings.close_opener_clock_out_mode` en `noPersonalData` de `server/internal/integration/respaldo_anonimo_test.go` («configuración»).
- [X] T010 Acciones de bitácora `AuditCashClosedWithOpenerClockedIn = "cash.closed_with_opener_clocked_in"` y `AuditSettingsCashCloseOpenerMode = "settings.cash_close_opener_mode"`, grupo caja, en `server/internal/domain/audit.go` (y su test de catálogo si existe).

**Checkpoint**: `cd server && go test ./internal/domain/ && go build ./...` en verde; la 0132 pasa su test.

## Phase 3: User Story 1 — Cerrar aunque quien abrió no haya marcado su salida (P1) MVP

**Independent test**: persona A con «Lleva asistencia» abre; persona B sin permiso de cierre autorizado cierra en `warn`: el cierre pasa, la entrada de A sigue abierta, un evento de aviso con sujeto A.

### Tests primero

- [X] T011 [P] [US1] Test `TestExplainCashGateInWarnMode` en `server/internal/domain/cash_attendance_help_test.go`: `Warn` con otra persona activa, quien abrió = quien cierra, dada de baja, >16 h → `Reason` igual al de hoy, primer paso «Puedes cerrar la caja.», segundo según el caso (plan.md, «Regla»), `Authorizers` vacío; y `CashAttendanceAgentStep` con `warn` dice que se cierra sin `authorized_close_reason`.
- [X] T012 [US1] Tests de integración en `server/internal/integration/cash_close_mode_test.go` (con `warn` explícito): `TestWarnModeClosesWithoutTheOpenersClockOut` (cierre de B pasa sin motivo; entrada de A sin `clock_out_at` y con `status` abierto; un evento `cash.closed_with_opener_clocked_in` con actor B, sujeto A, `entryId`, `openSince`, `stale`, `mode`), `TestWarnModeKeepsTheReasonAnOldClientSent` (con `authorizedClose` → mismo evento con `reason`, sin `missing_out`, sin evento de cierre autorizado), `TestWarnModeWithoutAttendanceLeavesNoEvent` (asistencia apagada / no lleva / ya marcó salida → sin evento), `TestWarnModeWithAStaleEntryOrADeactivatedOpener`, `TestWarnModeOpenerClocksOutAfterwardsWithTheRealTime`, `TestTwoWarnedClosesAtOnceLeaveOneEvent` (dos cierres simultáneos: uno pasa, el otro error de turno cerrado, un solo evento), `TestAFailedWarnedCloseLeavesNoEvent` (el cierre falla después de la puerta → sin evento).
- [X] T013 [US1] Test `TestCashAttendanceStateInWarnMode` en `server/internal/integration/cash_close_mode_test.go`: el GET devuelve `mode=warn`, `warning=true`, `ready=true`, `canAuthorize=false`, `reason`/`nextSteps` no vacíos, `authorizers=[]`; y HTTP crudo (`nextSteps`/`authorizers` como `[]`, nunca `null`).
- [X] T014 [US1] Fijar `block` en el arreglo de cada test de la 046 que supone el bloqueo, sin cambiar su aserción (helper `setCloseMode(t, st, mode)` en `server/internal/integration/cash_attendance_test.go`; también `mcp_cash_attendance_test.go`).

### Implementación

- [X] T015 [US1] `ExplainCashGate` con rama `Warn` y `CashAttendanceAgentStep(stage, ready, canAuthorize, warn)` en `server/internal/domain/cash_attendance_help.go`.
- [X] T016 [US1] `cashDeps.closeAttendance` en `server/internal/app/cash_deps.go`: lee el modo con el mismo `q`, lo pasa a `CashCloseAttendance`; con `Warned` escribe el evento (sin `MarkAttendanceMissingOut`); con `Authorized`, el camino de hoy.
- [X] T017 [US1] `CashAttendanceState` en `server/internal/app/cash_attendance.go`: lee el modo en la misma transacción, lo pasa a `CashCloseGate`, agrega `Mode` y `Warning` a `CashAttendanceView`.
- [X] T018 [US1] MCP en `server/internal/httpapi/mcp_tools_073.go`: `cash_session_attendance` pasa `warning` a `CashAttendanceAgentStep`; `mode` y `warning` salen en la respuesta (test en `server/internal/integration/mcp_cash_attendance_test.go`: en `warn`, `with_this_connection` dice que se cierra sin motivo y `cash_session_close` sin `authorized_close_reason` cierra).
- [X] T019 [P] [US1] Tipos del front: `mode?` y `warning?` opcionales en `CashAttendanceGate` de `web/src/api/backoffice.ts` (la API anterior no los trae durante la subida).
- [X] T020 [US1] Test vitest primero en `web/src/features/caja/AsistenciaDeCaja.test.tsx` (maqueta A, fila «Caja abierta › Cerrar › Pendientes» de plan.md): con `ready && warning` se pinta la franja con `reason`, «Sigue con la entrada abierta …» (con fecha si es de otro día) y los `nextSteps`; botón «Marcar salida de X» solo si activa y no vencida; «Marcar mi salida» si `isSelf`; sin «Para cerrar la caja, primero hay que resolverlo», sin «Cerrar sin la salida». Luego implementarlo en `web/src/features/caja/AsistenciaDeCaja.tsx` reusando el cálculo de `desde`.
- [X] T021 [US1] Test y cambio en `web/src/features/caja/cierreDeCaja.ts` (+ `cierreDeCaja.test.ts`): `asistenciaDelCierre` con `warning` es «lista»; el texto «Puedes seguir con el cajón.» cuando hay aviso y nada pendiente (en el componente que pinta «Nada pendiente: sigue con el cajón.»).
- [X] T022 [P] [US1] Etiqueta del evento nuevo en `web/src/shared/audit/labels.ts` (+ `labels.test.ts`): «Caja cerrada con la entrada de quien la abrió abierta».

**Checkpoint**: US1 cierra con aviso de punta a punta en local.

## Phase 4: User Story 2 — La empresa enciende la regla estricta (P2)

**Independent test**: con `cash.configure`, cambiar a «Bloquear» y que el cierre vuelva a exigir la salida o el cierre autorizado; bitácora con antes/después.

### Tests primero

- [X] T023 [US2] Integración en `server/internal/integration/cash_close_mode_test.go`: `TestCashCloseOpenerModeIsIsolated` con `inTheThreeCases` bajo `appRoleStore` (leer y cambiar el ajuste: otra empresa, conexión reciclada, sin empresa); `TestSetCashCloseOpenerModeAuditsBeforeAndAfter`; `TestBlockModeBehavesLikeBefore` (cambiar a `block` con el turno abierto → el cierre responde 409 y el cierre autorizado funciona como en la 046); HTTP: `PUT /settings/cash-close/opener-clock-out` sin `cash.configure` → 403, `mode` ausente o desconocido → 400 y nada cambia, válido → 200; `GET /settings/cash-close` trae `openerClockOutMode`.

### Implementación

- [X] T024 [US2] `CashCloseOpenerMode` y `SetCashCloseOpenerMode(ctx, actor, *string)` en `server/internal/app/cash_tolerance.go` (valida con `ParseCashCloseMode`, transacción, 0 filas → `ErrNotFound`, auditoría con antes/después).
- [X] T025 [US2] Handlers en `server/internal/httpapi/handlers_cash.go` (GET agrega `openerClockOutMode`; PUT nuevo) y ruta con `RequirePermission(cash.configure)` en `server/internal/httpapi/router.go`.
- [X] T026 [P] [US2] `cashCloseSettings` con `openerClockOutMode?` y `setCashCloseOpenerMode(mode)` en `web/src/api/backoffice.ts`.
- [X] T027 [US2] Test vitest primero en `web/src/features/caja/ModoDelCierre.test.tsx` y componente `web/src/features/caja/ModoDelCierre.tsx` (maqueta A, fila «Caja › Administrar» de plan.md): título, línea de qué hace la elegida, `Segmented` Avisar/Bloquear; guarda al tocar; `disabled` mientras guarda; si falla, vuelve al valor del servidor y avisa; montarlo en `web/src/features/caja/CashPage.tsx` debajo de la tolerancia solo con `cash.configure`.
- [X] T028 [P] [US2] Etiqueta de `settings.cash_close_opener_mode` en `web/src/shared/audit/labels.ts` (+ test).

## Phase 5: User Story 3 — El texto dice lo que pasa en cada modo (P3)

- [X] T029 [US3] Ayuda de «Lleva asistencia» en `web/src/features/admin/ScheduleEditor.tsx` (+ `ScheduleEditor.test.tsx`): deja de afirmar que la caja que abra una cuenta de servicio espera su salida; lo dice solo para la empresa en «Bloquear».
- [X] T030 [US3] Revisar con un test que en `block` los textos de `ExplainCashGate` y `explainCashAttendanceRejection` son exactamente los de hoy (tests de la 046 en verde sin tocar sus aserciones) y que en `warn` no aparece ningún autorizador ni «primero hay que resolverlo» (cubierto por T011, T013, T020; aquí solo se confirma con `go test` y `vitest`).

## Phase 6: Polish

- [X] T031 E2E en `web/e2e/caja-y-asistencia.spec.ts`: el arreglo fija `block` para los casos de hoy, y un caso nuevo en `warn` (A abre, B cierra sin motivo, A sigue con su entrada abierta); capturas solo a `test-results/`.
- [X] T032 Documentar la regla en `docs/mecanica/caja-y-cobro.md` («Caja y asistencia»): el modo, el default, el evento, que la entrada no se toca, el rollback, y corregir el renglón «el dueño decidió el 2026-12-02 no cambiar…».
- [X] T033 Gates: `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`.
- [X] T034 Prueba con usuario nuevo a 1280×854 (y 2K) contra el `make start` del worktree, siguiendo [quickstart.md](quickstart.md); cerrar lo que la prueba abra.

## Dependencies

- Phase 2 bloquea todo. US1 (Phase 3) es el MVP. US2 depende de T006–T010 y de T024 para la pantalla; puede ir en paralelo con US1 en el front. US3 depende de T015.
- Dentro de cada fase: tests → domain → app → httpapi → web.

## Parallel examples

- T002, T003, T004, T005 juntos (archivos distintos).
- T019 y T022 en paralelo con T015–T018.
- T026 y T028 en paralelo con T024–T025.

## Implementation strategy

MVP = Phase 2 + US1: con eso la empresa queda en «avisar» y el turno trabado se cierra. US2 devuelve la regla a quien la quiera; US3 y Polish antes de empujar.
