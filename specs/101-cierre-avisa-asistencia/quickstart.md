# Quickstart: validar el cierre con aviso

Prerrequisitos: `make start` del worktree arriba, base restaurada (`make db-restaurar`), asistencia del negocio encendida.

1. `cd server && go test ./internal/domain/ -run 'CashClose|ExplainCashGate|CashCloseMode'` — reglas por modo.
2. `make test-integration` (o `go test -tags integration ./internal/integration/ -run 'CashCloseMode|Migration0132|CashAttendance|EveryColumn'`) — cierre con aviso, bloqueo intacto, aislamiento en tres casos, migración con dos empresas.
3. `cd web && bun run vitest run src/features/caja src/shared/audit src/features/admin/ScheduleEditor` — pantalla.
4. A mano a 1280×854 contra `http://localhost:3003`: persona A con «Lleva asistencia» marca entrada y abre caja; persona B cierra. Esperado: aviso naranja que no bloquea, cierre sin motivo, entrada de A sigue abierta en Asistencia, evento «cerrada con la entrada de quien abrió abierta» en la bitácora.
5. Caja › Administrar → «Bloquear». Repetir: el cierre pide la salida o el cierre autorizado, como antes; la bitácora tiene el cambio de ajuste.
6. `bun run e2e` con las variables del worktree: `caja-y-asistencia.spec.ts`.
