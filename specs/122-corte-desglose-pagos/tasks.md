# Tasks: Desglose por forma de pago en el correo del cierre

**Input**: [spec.md](spec.md), [plan.md](plan.md). Tests primero (constitución IV): el rojo se ve antes de escribir el código.

## Phase 1: Tests que fallan (US1 y US2)

- [x] T001 [US1] Escribir `TestElDesgloseDelCierreSumaElCobrado` en `server/internal/integration/daily_summary_breakdown_test.go`: efectivo, tarjeta con terminal, pago dividido (efectivo y tarjeta), cobro con propina; afirma que los renglones del desglose suman `Sales` y que el mensaje falla nombrando la forma de pago duplicada o faltante; incluir un cobro devuelto/cancelado fuera del desglose. Verlo FALLAR (sin la sección) por la razón correcta.
- [x] T002 [P] [US2] En el mismo archivo, caso de propina y fondo: la propina no entra a ningún renglón y la nota dice que no suma.
- [x] T003 [P] [US1] Caso de día sin cobros: la sección dice «Sin cobros.». Y la consulta bajo `appRoleStore` con `inTheThreeCases` (otra empresa, conexión reciclada, sin empresa).
- [x] T004 [P] [US1] Unitario `server/internal/mailtpl/mailtpl_test.go`: `RenderDailyClose` con `ByMethod` (con renglones y vacío); actualizar goldens `server/internal/mailtpl/testdata/report_daily_close*.golden.*`.

## Phase 2: Implementación (US1, US2)

- [x] T005 [US1] `DaySummaryByMethod :many` en `server/queries/daily_summary.sql` con el mismo `where` que `DaySummaryMoney.pagos`; `make sqlc`.
- [x] T006 [US1] `DailyClose.ByMethod []MethodTotal` y la sección «Cobrado por forma de pago» (nota de propinas/fondo; vacío «Sin cobros.») en `server/internal/mailtpl/emails.go`.
- [x] T007 [US1] Llenar `ByMethod` en `dailyCloseMessage` de `server/internal/app/daily_summary.go` (etiqueta «Tarjeta · terminal» con la terminal guardada en el cobro); cubre el envío y el reenvío.

## Phase 3: Cierre

- [x] T008 `cd server && go build ./... && go test ./...` y `make test-integration`; `/revision-de-codigo`.
- [x] T009 Prueba local con base restaurada y mailpit: la suma cuadra con un corte real (sin montos en el repo).
- [x] T010 `make ci-local`, PR a `develop`, merge con develop al día y CI en verde; `make cerrar-worktree datos=1`.
