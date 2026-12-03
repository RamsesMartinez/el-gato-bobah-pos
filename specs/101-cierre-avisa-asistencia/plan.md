# Implementation Plan: El cierre de caja avisa (o bloquea) si quien abrió no marcó su salida

**Branch**: `101-cierre-avisa-asistencia` | **Date**: 2026-12-02 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/101-cierre-avisa-asistencia/spec.md`

## Summary

Un ajuste por empresa, `business_settings.close_opener_clock_out_mode` (`warn` | `block`, por
omisión `warn`), decide qué hace el cierre de caja cuando quien abrió sigue con su entrada abierta.
La regla sigue siendo una sola, en `domain.CashCloseGate`, que ahora recibe el modo: en `warn` la
puerta queda `Ready` con `Warn`, el cierre pasa sin motivo ni permiso, no toca la entrada y escribe
el evento `cash.closed_with_opener_clocked_in` (sujeto = quien abrió) en la transacción del cierre.
En `block` todo queda como en la spec 046. El ajuste se cambia en Caja › Administrar, junto a la
tolerancia de diferencia, con `cash.configure`, y el cambio va a la bitácora.

## Technical Context

**Language/Version**: Go 1.27.4 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query

**Storage**: PostgreSQL — una columna nueva en `business_settings` (migración 0132)

**Testing**: `go test` (dominio, table-driven), integración `//go:build integration` contra Postgres real bajo `appRoleStore` con `inTheThreeCases`, test de migración contra base restaurada (`restoredStore`, dos empresas), vitest, Playwright e2e contra el `make start` del worktree

**Target Platform**: API Linux en VM; front en el equipo de mostrador 1280×854 táctil

**Project Type**: web-service + web app (monorepo `server/` + `web/`)

**Performance Goals**: el cierre agrega una lectura de una fila (`business_settings`) dentro de la transacción que ya existe

**Constraints**: la migración convive con la API anterior corriendo (aditiva con default, `lock_timeout 3s`); textos en español, identificadores en inglés

**Scale/Scope**: 2 empresas en producción; 1 columna, 2 queries, 1 endpoint nuevo, 2 eventos de bitácora, 2 componentes de pantalla

## Constitution Check

| Principio | Cómo se cumple |
| --- | --- |
| I. Layering | Regla en `domain` (`CashCloseGate`, `CashCloseAttendance`, `ExplainCashGate`, `ParseCashCloseMode`); `app` lee el modo con el mismo `q` y escribe la bitácora; `httpapi` solo decodifica y responde; SQL en `queries/` + sqlc. |
| II. Errores | Valor inválido → `domain.ErrValidation` envuelto; mapeo solo en `httpapi.Error`. |
| III. Dinero | No toca dinero. |
| IV. Test-first | Tests de dominio por modo antes del código; integración bajo `appRoleStore` con `inTheThreeCases` para leer y cambiar el ajuste; test de la 0132 contra base restaurada con dos empresas; los tests de la 046 fijan `block` y siguen verificando lo mismo. |
| IV. Migración tolera la versión anterior | Columna nueva `not null default 'warn'` con `check`: la API anterior no la lee y sus inserts de `business_settings` la llenan solos. Nada se quita ni se renombra. |
| V. Seguridad | Cambiar el ajuste exige `cash.configure` en el router; un valor desconocido o ausente es 400, nunca un default. Leer el ajuste: `cash.operate` o `cash.configure` (como la tolerancia). En `warn` el motivo que mande un cliente no autoriza nada, así que no se exige el permiso del cierre autorizado: no hay nada que evadir (lo que se salta es justo lo que el dueño decidió no exigir). |
| VI. YAGNI | Dos valores, una columna, sin tabla de ajustes nueva. |
| VII. Idioma | `close_opener_clock_out_mode`, `CashCloseMode`, `cash.closed_with_opener_clocked_in`, `settings.cash_close_opener_mode` en inglés; textos en español. |
| VIII. Puertas | «¿Se puede agregar después al mismo costo?» Sí: es configuración, no un hecho. En `warn` el hecho (se cerró con la entrada abierta de X) sí se registra, en la bitácora, así que no se pierde. No cierra ninguna puerta de la tabla. |
| Respaldo anónimo | La columna es `text` → va en `noPersonalData` (es un enum de configuración, sin datos de una persona). |
| Roles | Solo permisos (`cash.configure`, `cash.operate`); nada pregunta por nombre de rol. El grupo `/cash-sessions` no se toca (su exención firmada de la 046 sigue). |

Gate: pasa. Sin violaciones que justificar.

## Diseño

### Regla (domain)

- `CashCloseMode` (`warn`, `block`) y `ParseCashCloseMode(*string) (CashCloseMode, error)`: ausente o desconocido → `ErrValidation`.
- `CashCloseInput.Mode`. **Todo lo que no sea `warn` se trata como `block`** (el valor cero incluido): si algún día un camino olvida pasar el modo, falla del lado estricto, que es el de hoy, y no abre el cierre en silencio. La base garantiza uno de los dos valores; la query hace `coalesce(…, 'warn')` para la empresa sin fila.
- `CashGate.Warn`: la regla aplica, quien abrió tiene entrada abierta y el modo es `warn`. Entonces `Ready = true`, `CanAuthorize = false`, `Stale` se sigue calculando (lo usa el texto).
- `CashCloseDecision.Warned`: el cierre pasó con aviso. `Reason` lleva el motivo que haya mandado el cliente (recortado, máx. 200 runas; vacío si no mandó). En `warn` no se revisa el permiso del cierre autorizado ni se valida el largo mínimo: no se autoriza nada.
- `ExplainCashGate`: con `Warn` devuelve `Reason` (la misma frase de hoy) y pasos de aviso: «Puedes cerrar la caja.» más uno según el caso (activa → «X marca su salida con su PIN cuando termine su turno»; quien cierra es quien abrió → «Marca tu salida con tu PIN cuando termines tu turno»; dada de baja → «X ya no está en el personal activo: su entrada se corrige en Asistencia»; >16 h → «Su entrada es de hace más de 16 horas: al checar quedará «sin salida», o se corrige en Asistencia»). Sin autorizadores. En `block`, los textos de hoy, intactos.
- `CashAttendanceAgentStep(stage, ready, canAuthorize, warn)`: con `warn`, «Se puede cerrar con cash_session_close sin authorized_close_reason. Por esta conexión no se marca la salida: la persona la marca con su PIN en la caja.»

### Datos

**Cambio de comportamiento declarado (decisión del dueño del 2-dic, punto 1):** el default `warn` deja a las empresas existentes en «avisar» al subir; hoy las dos bloquean. Es a propósito: el dueño lo decidió «para todas las empresas, existentes y nuevas», y el turno que siga abierto esperando la salida se puede cerrar sin motivo. El test de la 0132 fija que las dos empresas del respaldo quedan en `warn`, y que toda empresa del respaldo tiene su fila de `business_settings` (si alguna no la tuviera, `Set` respondería 404 y no podría elegir «bloquear»).

Migración `0132_cash_close_opener_clock_out_mode.sql`: `set local lock_timeout = '3s'`; `alter table business_settings add column close_opener_clock_out_mode text not null default 'warn' constraint business_settings_close_opener_clock_out_mode_valid check (close_opener_clock_out_mode in ('warn','block'))`. Down: `drop column` (pierde configuración, no hechos). Detalle en [data-model.md](data-model.md).

Queries (`queries/cash_adjustments.sql`, junto a la tolerancia):
- `GetCashCloseOpenerMode :one` → `coalesce((select close_opener_clock_out_mode from business_settings), 'warn')::text`.
- `SetCashCloseOpenerMode :execrows` → `update business_settings set close_opener_clock_out_mode = @mode, updated_at = now(), updated_by = @updated_by`.

### Servicio (app)

- `cashDeps.closeAttendance`: lee el modo con el **mismo `q`** antes de `CashCloseAttendance`. Si `decision.Warned`, escribe `cash.closed_with_opener_clocked_in` (actor = quien cierra, sujeto = quien abrió, `entity = register_session`, rama, `after = {entryId, openSince, stale, openerClockOutMode: "warn", reason?}; la llave no es `mode` porque en la bitácora esa ya nombra qué resta un producto`), sin `MarkAttendanceMissingOut`. Si `Authorized`, el camino de hoy.
- `BackofficeService.CashAttendanceState`: lee el modo en la misma transacción y lo pasa a `CashCloseGate`; la vista agrega `mode` y `warning`. Los autorizadores solo se buscan si `!Ready && !CanAuthorize` (en `warn` nunca).
- `CashReportService.CashCloseOpenerMode` / `SetCashCloseOpenerMode(actor, *string)`: valida con `ParseCashCloseMode`, actualiza en transacción y audita `settings.cash_close_opener_mode` con `{openerClockOutMode}` antes y después (0 filas → `ErrNotFound`, como la tolerancia).

### Concurrencia (bordes)

- **Dos tabletas cerrando**: el cierre ya toma el turno `for update` (`cash_sessions.sql`); la segunda espera y ve el turno cerrado → 409 de siempre. El evento va dentro de la transacción: uno solo.
- **Checado mientras se cierra**: `LockUserAttendanceForCash` (`for share`) sigue igual; la salida que confirma antes evita el aviso; la que confirma después queda con su hora real.
- **Ajuste cambiado a media transacción del cierre**: el modo se lee sin candado (READ COMMITTED). Un cambio que confirma entre esa lectura y el commit del cierre no lo afecta: el cierre se decide con el modo leído, y el evento guarda `openerClockOutMode` como foto de con qué se decidió. Un `for share` sobre `business_settings` serializaría el cierre con todo lo que la actualiza; no compra nada.
- **Rollback**: en orden inverso a la subida, primero la API anterior y después el Down; con el Down primero, la API nueva respondería 500 en cada cierre y en el GET de asistencia (el cierre falla del lado seguro: aborta). Lo dice el comentario de la migración.
- **Ajuste cambiado con el turno abierto**: se lee al cerrar; si la hoja pintó `warn` y ya es `block`, el cierre responde el 409 de hoy y la hoja se refresca con el porqué.

### HTTP

- `GET /settings/cash-close` agrega `openerClockOutMode`.
- `PUT /settings/cash-close/opener-clock-out` `{mode}` con `RequirePermission(cash.configure)`.
- `GET /cash-sessions/attendance` agrega `mode` y `warning`. Contratos en [contracts/http.md](contracts/http.md).
- MCP `cash_session_attendance` hereda `mode` y `warning` de la vista y `with_this_connection` por modo; `cash_session_close` no cambia de esquema.

### Web

- `ModoDelCierre` (nuevo, `web/src/features/caja/`, maqueta A): tarjeta en Caja › Administrar debajo de «Tolerancia de diferencia», título «Al cerrar, si quien abrió no marcó su salida», una línea con lo que hace la opción elegida («Se puede cerrar y queda en la bitácora. Su entrada sigue abierta para que marque su salida.» / «No se cierra hasta que marque su salida, o hasta que alguien con permiso cierre sin ella y escriba el motivo.») y `Segmented` («Avisar» / «Bloquear»). Guarda al tocar (un paso, SC-005), con toast; sin `cash.configure` no se monta (como la tolerancia).
- `AvisoDelCierre` (maqueta A): con `gate.ready && gate.warning`, la franja naranja de hoy en el mismo lugar. Título: el `reason` del servidor («X abrió esta caja y no ha marcado su salida.» / «Abriste esta caja y no has marcado tu salida.»). Debajo, «Sigue con la entrada abierta {desde}» con el cálculo de `desde` que ya existe (con fecha si es de otro día) y los `nextSteps` del servidor, que ya distinguen activa / dada de baja / más de 16 h / quien cierra es quien abrió: la franja no escribe su propia frase (revisión de tableta: una frase fija prometía «marca su salida» a quien ya no puede). Botón «Marcar salida de X» (o «Marcar mi salida» si `isSelf`), secundario (`outline`: en la prueba con usuario nuevo, sólido competía con «Siguiente»), 52 px, solo si puede marcarla con PIN (activa y entrada de menos de 16 h). Sin «Para cerrar la caja, primero hay que resolverlo», sin autorizadores, sin «Cerrar sin la salida». Al marcar la salida, la franja verde de hoy. En el paso «Pendientes», con aviso y sin otros pendientes, el texto de abajo dice «Puedes seguir con el cajón.» en vez de «Nada pendiente: sigue con el cajón.».
- `ModoDelCierre`: guarda al tocar (a diferencia de la tolerancia, que es un número que se teclea: aquí no hay nada que confirmar, y otro toque lo deshace). Mientras guarda, el `Segmented` queda `disabled`; si el PUT falla, vuelve al valor del servidor y avisa con el error.
- `asistenciaDelCierre`: sin cambio de lógica (`ready` ya da «lista»); test que lo fija para `warning`.
- `labels.ts` de bitácora: los dos eventos nuevos.
- `ScheduleEditor` (ayuda de «Lleva asistencia»): el texto deja de afirmar que la caja que abra una cuenta de servicio espera su salida; lo dice solo para la empresa en «bloquear».

### Tests que cambian sin cambiar lo que verifican

Los tests de integración y e2e de la 046 suponen el bloqueo; con `warn` por omisión, cada uno fija `block` en su arreglo (helper `setCloseMode(t, st, "block")`). Su aserción no cambia (SC-003).

## Pantallas y maquetas

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Caja › Administrar: ajuste «Al cerrar, si quien abrió no marcó su salida» | [maquetas](https://claude.ai/artifact/2QGRcaNLR2gFvtM6S9TQ9X) | A | Control común de dos opciones (`Segmented` Avisar / Bloquear) y una línea con lo que hace la elegida; tarjeta de 162 px medida a 1280×854. |
| Caja abierta › Cerrar › Pendientes: aviso en «avisar» | [maquetas](https://claude.ai/artifact/84EeD47oTP1Uyp8vjkhMpz) | A | Mismo lugar y fondo naranja de hoy, con «Puedes cerrar la caja» y «Marcar salida de X»; 166 px (hoy 195 px); el paso «Pendientes» queda «Listo». |

## Project Structure

### Documentation (this feature)

```text
specs/101-cierre-avisa-asistencia/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/http.md
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0132_cash_close_opener_clock_out_mode.sql
├── queries/cash_adjustments.sql
└── internal/
    ├── domain/cash_attendance.go, cash_attendance_help.go, audit.go (+ _test.go)
    ├── app/cash_deps.go, cash_attendance.go, cash_tolerance.go
    ├── httpapi/handlers_cash.go, router.go, mcp_tools_073.go
    └── integration/migration_0132_test.go, cash_attendance_test.go, cash_close_mode_test.go,
        respaldo_anonimo_test.go
web/
├── src/features/caja/ModoDelCierre.tsx (+ test), AsistenciaDeCaja.tsx (+ test), CashPage.tsx,
│   cierreDeCaja.ts (+ test)
├── src/features/admin/ScheduleEditor.tsx (+ test)
├── src/shared/audit/labels.ts (+ test)
├── src/api/backoffice.ts
└── e2e/caja-y-asistencia.spec.ts
docs/mecanica/caja-y-cobro.md
```

**Structure Decision**: monorepo existente; nada nuevo de estructura.

## Complexity Tracking

Sin violaciones.
