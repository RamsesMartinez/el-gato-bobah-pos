---
description: "Tareas de la spec 103: correos profesionales, reenvío de reportes y filtro por mes"
---

# Tasks: Correos profesionales, reenvío de reportes y filtro por mes

**Input**: `specs/103-correos-y-filtro-por-mes/` — plan.md, spec.md, research.md, data-model.md,
contracts/report-resend.md, quickstart.md

**Tests**: obligatorios (constitución IV, TDD): cada tarea de prueba va ANTES de su implementación
y se ve fallar por la razón correcta. Datos inventados en todo golden y fixture.

**Formato**: `- [ ] T### [P?] [US?] descripción con ruta`. Historias: US1 correos (P1), US2
reenvío (P2), US3 filtro por mes (P2).

## Phase 1: Setup

- [X] T001 Confirmar el siguiente número libre de migración contra `git ls-tree origin/develop server/migrations/` (hoy 0134) y el permiso libre (hoy 43); anotarlo si cambia en specs/103-correos-y-filtro-por-mes/data-model.md
- [X] T002 [P] Copiar como referencia de trabajo (sin versionar) el HTML de la opción B elegida desde /tmp/claude-1000/s/421056251375/scratchpad/correos-v2/opcion-b-*.html y aviso-error*.html; nada de eso entra al repo

## Phase 2: Foundational (bloquea US1 y US2)

**Mensaje como tipo y envío multiparte**

- [X] T003 Test que falla: `TestOutlookConditionalsSurviveTheTemplate` en server/internal/mailtpl/mailtpl_test.go — el golden de stock debe contener `<!--[if mso` (hoy 0 comentarios: research R10)
- [X] T004 Proteger los comentarios condicionales en server/internal/mailtpl/mailtpl.go: reemplazarlos por marcadores antes de `template.Parse` y restaurarlos tras `Execute`; regenerar server/internal/mailtpl/testdata/stock.golden.html
- [X] T005 Tests que fallan en server/internal/mailer/mailer_test.go: el mensaje es `multipart/alternative` (texto antes que HTML) dentro de `multipart/related` cuando hay logo, con `Content-ID: <logo>`; `Subject` en RFC 2047 (`mime.QEncoding`) con «ñ»; `Date` y `Message-ID` presentes; líneas ≤ 76 en base64
- [X] T006 Definir `mailtpl.Message` (asunto, HTML, texto, imágenes en línea; campos sin exportar, solo los `Render…` lo construyen) y `mailtpl.Brand` (nombre + logo opcional) en server/internal/mailtpl/mailtpl.go
- [X] T007 Cambiar `mailer.Send(to string, m mailtpl.Message)` y `buildMessage` multiparte en server/internal/mailer/mailer.go; ajustar `app.SendMail`/`MailSender` en server/internal/app/daily_summary.go y server/internal/app/notification_mailer.go, el `Send` de server/internal/alerts/notifier.go y el cableado en server/cmd/api/main.go
- [X] T008 Test que falla y función: logo para correo — PNG/JPEG aplanado sobre blanco y con ancho calculado para 48 px de alto; WebP, ausente o error → sin logo. Tabla de casos en server/internal/mailtpl/brand_test.go, función en server/internal/mailtpl/brand.go (stdlib `image/png`, `image/jpeg`)
- [X] T009 Cargador de marca en server/internal/app/mail_brand.go: nombre (`BusinessNameForEmail`) y logo (`GetTicketLogo`); sin empresa en la sesión o ante cualquier error degrada a solo nombre. Test de integración en server/internal/integration/mail_brand_test.go bajo `appRoleStore` con `inTheThreeCases` (otra empresa, conexión reciclada, sin empresa → solo nombre), con logo y sin logo

**Permiso nuevo (lo usa US2; va aquí porque el catálogo lo exigen los tests de dominio)**

- [X] T010 Test de migración que falla: server/internal/integration/migration_0134_test.go — tras subir, admin y gerente sugeridos tienen `reports.resend` en dos empresas; un rol propio no; el Down se niega con un override (granted o no) y sin overrides borra todo; agregar su renglón en `guardedDownCleanup` de server/internal/integration/harness_restaurado_test.go
- [X] T011 Migración server/migrations/0134_reports_resend_permission.sql (permiso 43 `reports.resend` área `sales`; `system_role_permissions` 1 y 2; Down con guarda)
- [X] T012 `domain.PermReportsResend` en server/internal/domain/permission.go: `AllPermissions`, `PermissionsFor(RoleGerente)`, `PermissionDeniedMessage` («Tu usuario no puede reenviar reportes por correo»), `permissionMeta` ({"sales", "Reenviar reportes por correo"}); `TestThePermissionCatalogMatchesTheDomain` en verde

**Checkpoint**: `go build ./... && go test ./internal/mailtpl/... ./internal/mailer/... ./internal/domain/...` en verde.

## Phase 3: User Story 1 — Correos que se leen de un vistazo (P1) — MVP

**Objetivo**: los seis correos sobre la base B (plan, «Pantallas y maquetas» 1; fila «Plantilla de
correo» de Maquetas). **Prueba independiente**: quickstart A.

### Tests primero

- [X] T013 [US1] `TestEveryTemplateUsesTheBase` y `TestEveryMJMLHasACompiledTemplate` en server/internal/mailtpl/mailtpl_test.go: cada `templates/*.html.tmpl` trae la marca `data-egb-base` (o `data-egb-dev-base` para el error) y tiene golden `.golden.html` y `.golden.txt`; cada `emails/*.mjml` sin `_` tiene su plantilla compilada
- [X] T014 [P] [US1] Golden tests que fallan, con datos inventados y los bordes de la spec, en server/internal/mailtpl/mailtpl_test.go: cierre (con logo, sin logo, cajón faltan/sobran/cuadró sin signo y la misma frase en preheader y texto, cero salidas → frase, concepto larguísimo, $1,234,567.89, año en el titular, `<script>` en un concepto sale escapado); avisos (agotado y por acabarse; con y sin sugerencia de compra); mañana; lista de compra; contraseña (nombre con `<b>` escapado, empresa en el asunto); aviso de error (traza, sin marca de empresa). Cada uno < 102 KB

### Implementación

- [X] T015 [US1] Base MJML de negocio según la opción B en emails/_head.mjml (`lang="es-MX"`, `data-egb-base`, color-scheme, `[data-ogsc]`/`[data-ogsb]`, preheader), emails/_brand.mjml (logo `cid:logo` con width/height + nombre en su renglón; sin logo solo nombre), emails/_hero.mjml (caja de dos cifras como `mj-section` + 2 `mj-column`), emails/_button.mjml (`mj-button`, sin VML), emails/_foot.mjml; base del error emails/_dev_head.mjml (`data-egb-dev-base`); actualizar emails/README.md («solo HTML» → HTML + texto) y borrar piezas que queden sin uso (_top, _cards)
- [X] T016 [US1] Correos MJML: emails/daily_close.mjml, emails/stock.mjml (avisos, mañana y lista de compra), emails/password_reset.mjml, emails/server_alert.mjml; compilar con `cd web && bun run compilar-correos`
- [X] T017 [P] [US1] Texto plano: server/internal/mailtpl/templates/base.txt.tmpl y uno por correo (daily_close, stock, password_reset, server_alert) `.txt.tmpl`
- [X] T018 [US1] `RenderDailyClose`, `RenderStock` (ampliado), `RenderPasswordReset`, `RenderServerAlert` en server/internal/mailtpl/mailtpl.go; dejar el formato de dinero en un solo helper para HTML y texto
- [X] T019 [US1] Resumen del cierre con `RenderDailyClose` en server/internal/app/daily_summary.go (borra `summaryHTML`); liga «Ver el día en la caja» a `/caja/historico?desde=D&hasta=D`; ajustar server/internal/app/daily_summary_test.go y server/internal/integration/daily_summary_test.go
- [X] T020 [US1] Avisos, mañana y lista de compra con la marca de la empresa (no `/logo192.png`) y botón a `/almacen?tab=compra` en server/internal/app/notification_mailer.go; ajustar sus tests
- [X] T021 [US1] Contraseña con `RenderPasswordReset` y asunto «Recupera tu contraseña · {empresa}» en server/internal/app/reset.go (borra `resetEmailHTML`); test que falla primero: el nombre con HTML sale escapado
- [X] T022 [US1] `domain.AlertEmail` deja de armar HTML y devuelve asunto + filas + traza en server/internal/domain/server_alert.go; `RenderServerAlert` en server/internal/alerts/notifier.go; ajustar server/internal/domain/server_alert_test.go y server/internal/alerts/notifier_test.go
- [X] T023 [US1] Prueba en el buzón del worktree (mailpit :8204): disparar los seis correos y revisar HTML, texto y vista móvil; anotar en texto lo observado (sin capturas en el repo)

**Checkpoint**: US1 completa y demostrable sola.

## Phase 4: User Story 2 — Reenviar un reporte de otro día (P2)

**Objetivo**: `POST /reports/resend` y la hoja «Reenviar por correo» (fila «Reenviar por correo»
de Maquetas, opción A). **Prueba independiente**: quickstart B.

### Tests primero

- [X] T024 [P] [US2] Tests table-driven que fallan en server/internal/domain/report_resend_test.go: `ValidateResend` (reporte desconocido, día malformado/futuro/más de 366 días atrás, destino `configured`, correo válido normalizado, correo con espacios/mayúsculas, correo inválido, lista vacía), `ResendLockKey` (empresa:reporte:día:destino), `AuditReportResent` en `AllAuditActions`
- [X] T025 [P] [US2] Tests de integración que fallan en server/internal/integration/report_resend_test.go bajo `appRoleStore` con `inTheThreeCases` para `NotificationsOpenAt`, `NotificationsOpenedBetween`, `MorningSentAt` y el reenvío del cierre; casos: día sin cierre → 422, sin avisos → 422, mañana de un día pasado arma los avisos abiertos a esa hora con lo que se vio y sin sugerencia de compra, el reenvío no toca `daily_summary_sends` ni `notifications.email_state`, el evento `report.resent` queda con `requestedTo` y `branch_id`
- [X] T026 [P] [US2] Tests del handler en server/internal/httpapi/handlers_report_resend_test.go: 403 sin permiso, 400 por cada campo, 409 al segundo toque en 30 s, 429 al pasar 10 por usuario/hora, 503 con correo apagado, 502 si todos rebotan, 200 con `sentTo`
- [X] T027 [P] [US2] Test de cobertura de la bitácora: `report.resent` en server/internal/domain/audit_test.go y en server/internal/integration/audit_coverage_test.go

### Implementación

- [X] T028 [US2] Consultas en server/queries/notifications.sql (`NotificationsOpenAt`, `NotificationsOpenedBetween`, `MorningSentAt` con `status in ('sent','empty') and sent_at is not null`; `coalesce` en todo texto) y `make sqlc`
- [X] T029 [US2] Dominio en server/internal/domain/report_resend.go (`ReportKind`, `ValidateResend`, `ResendLockKey`, `ErrNothingToResend`, `ErrResendTooSoon`) y `AuditReportResent` en server/internal/domain/audit.go; mapeo 422/409 en server/internal/httpapi/respond.go
- [X] T030 [US2] Servicio en server/internal/app/report_resend.go: lee en tx con la empresa de la sesión, audita en la misma tx antes de mandar, arma con los `Render…` de US1, resuelve destinatarios configurados (resumen o avisos por tipo), manda fuera de la tx y cuenta entregados
- [X] T031 [US2] Handler fino en server/internal/httpapi/handlers_report_resend.go; ruta `POST /reports/resend` con `RequirePermission(PermReportsResend)` en server/internal/httpapi/router.go; limitadores `reportResendUser` (10/h), `reportResendCompany` (30/h) y `reportResendLock` (1/30 s) en server/internal/httpapi/handlers.go
- [X] T032 [P] [US2] Cliente `reportsApi.resend` en web/src/api/reportes.ts y etiqueta «Reenvió un reporte por correo» en web/src/shared/audit/labels.ts (con su test de etiquetas)
- [X] T033 [US2] Test que falla y componente `ReenviarPorCorreo` en web/src/shared/ReenviarPorCorreo.test.tsx y web/src/shared/ReenviarPorCorreo.tsx: hoja inferior; reporte (solo en avisos), día (Hoy, Ayer, Otro día con `DatePickerButton` que muestra la fecha y marca solo su chip), destino (los de siempre con su lista / otro correo), «Mandar» 48 px `brand`; estados mal escrito, mandando, enviado, ya se mandó; botón deshabilitado mientras viaja
- [X] T034 [US2] Botón «Reenviar resumen del {día}» en el renglón del título del detalle del corte en web/src/features/caja/reporte.tsx, solo con `reports.resend`; test en web/src/features/caja/CashPage.test.tsx
- [X] T035 [US2] Botón «Reenviar por correo» en el encabezado de `PanelDeAvisos` en web/src/features/notificaciones/Campana.tsx, solo con `reports.resend`; test en web/src/features/notificaciones/Campana.test.tsx
- [X] T036 [US2] Defecto del panel: test que falla y arreglo — `PanelDeAvisos` usa `RAIL_WIDTH` o el ancho expandido leyendo el estado `wide` de `AppShell`, no `ml="76px"` (web/src/features/notificaciones/Campana.tsx, web/src/app/MenuRail.tsx)

**Checkpoint**: US2 demostrable con un día pasado contra mailpit.

## Phase 5: User Story 3 — Ver el mes sin elegir días (P2)

**Objetivo**: chip «Mes» con ‹ › y hoja de meses en `RangoDeFechas` (fila «Selector de mes» de
Maquetas, opción B) y arranque en el mes en curso en las 8 pantallas. **Prueba independiente**:
quickstart C.

### Tests primero

- [X] T037 [P] [US3] Tests que fallan en web/src/domain/rangoDeFechas.test.ts: `inicioDeMes`, `rangoDelMes` (28/29/30/31 días, febrero bisiesto 2028, mes en curso topado en hoy, cambio de año dic→ene), `mesBloqueado` (futuros), `mesAnterior`/`mesSiguiente`, `textoDelPeriodo` («1 al 5 dic 2026», «1 al 28 feb 2025», un día, años distintos)
- [X] T038 [P] [US3] Tests que fallan en web/src/components/SelectorDeMes.test.tsx y web/src/components/RangoDeFechas.test.tsx: ‹ › saltan un mes, › apagada en el mes en curso, la hoja muestra 12 meses con futuros apagados, ‹ › de año, un toque aplica y cierra, controles ≥ 44 px, sin `<select>`; `preset='rango'` con `desde === hasta` (liga del correo) se acepta
- [X] T039 [P] [US3] Tests de Gastos con fechas: domain/handler en server/internal/httpapi/handlers_backoffice_test.go (from/to malformado → 400, invertido → 400, futuro → 400, más de 366 días → 400) y server/internal/integration/expenses_range_test.go (lista y conteo con el mismo predicado; aislamiento `inTheThreeCases`)

### Implementación

- [X] T040 [US3] Reglas en web/src/domain/rangoDeFechas.ts (funciones de T037)
- [X] T041 [US3] `SelectorDeMes` (hoja 4×3 con el patrón de `ExpiryPickerButton`) en web/src/components/SelectorDeMes.tsx y ‹ chip › en web/src/components/RangoDeFechas.tsx; chip «Todos» opcional por prop
- [X] T042 [US3] Ventas: arranque en mes, mes viaja como `preset=rango&from&to`, avisos de caja cuando el periodo incluye hoy, texto con `textoDelPeriodo`, en web/src/features/sales/SalesPage.tsx; ajustar web/src/features/sales/SalesPage.test.tsx y web/src/features/sales/rangoDeFechas.test.tsx
- [X] T043 [P] [US3] Reportes: arranque en mes, conserva «30 días», texto con `textoDelPeriodo`, en web/src/features/backoffice/ReportsPage.tsx; ajustar ReportsPage.test.tsx
- [X] T044 [P] [US3] Bitácora: arranque en mes en web/src/features/backoffice/AuditLogTab.tsx; test
- [X] T045 [P] [US3] Asistencia: arranque en mes y motivo visible del «Semana» apagado en web/src/features/attendance/ReportTab.tsx; ajustar ReportTab.test.tsx
- [X] T046 [P] [US3] Merma: `RangoDeFechas`, «hoy» del negocio, arranque en mes en web/src/features/backoffice/WasteTab.tsx; ajustar WasteTab.test.tsx y web/e2e/se-echo-a-perder.spec.ts si depende de «Esta semana»
- [X] T047 [P] [US3] Salud del inventario: deja su hoja de periodo y usa `RangoDeFechas` con «30 días», «hoy» de `useHoraDelNegocio`, arranque en mes en web/src/features/backoffice/InventoryHealthTab.tsx; ajustar InventoryHealthTab.test.tsx
- [X] T048 [US3] Caja › Histórico: `RangoDeFechas` con «Todos», arranque en mes, paginación abajo junto a «N cortes», lee `?desde&hasta` (liga del correo) en web/src/features/caja/reporte.tsx; ajustar web/src/features/caja/CashPage.test.tsx
- [X] T049 [US3] Gastos backend: predicado `from/to` en `ListExpenses` y `CountExpenses` (server/queries/expenses.sql, `make sqlc`), validación con la regla de ventas en server/internal/domain, parámetros en server/internal/httpapi/handlers_backoffice.go y server/internal/app/expenses.go
- [X] T050 [US3] Gastos front: fila con `RangoDeFechas` (+ «Todos»), arranque en mes, «Pendientes»/«Con pendientes de llegar» ponen «Todos», controles de esa cabecera a 44 px y `brand`, en web/src/features/backoffice/ExpensesPage.tsx y web/src/api/backoffice.ts; test

**Checkpoint**: las 8 pantallas abren en el mes en curso; vitest en verde.

## Phase 6: Polish

- [X] T051 [P] docs/mecanica/correos.md nuevo (base MJML, `Message`, comentarios condicionales, logo CID, texto plano, reenvío y lo que regenera, límites) y su renglón en la tabla de AGENTS.md §2; nota del filtro por mes en docs/mecanica/caja-y-cobro.md (Histórico) y docs/mecanica/gastos.md
- [X] T052 [P] Actualizar docs/matriz-de-pantallas.md con el arranque en mes y lo que no cubre
- [X] T053 Prueba con usuario nuevo a 1280×854 y 2K contra el `make start` del worktree (selector de mes en 3 pantallas, reenvío desde corte y campana); lo observado en texto
- [X] T054 `bun run e2e` contra el worktree y ajustar specs e2e que asumían el arranque viejo (web/e2e/pantallas.spec.ts, web/e2e/se-echo-a-perder.spec.ts)
- [X] T055 `make ci-local` en verde
- [X] T056 Correr el quickstart completo

## Dependencies

- La liga del correo del cierre (T019) abre el día en el Histórico solo cuando T048 lee `?desde&hasta`: US1 se entrega con US3 en el mismo PR.
- Phase 2 bloquea US1 y US2 (tipo `Message`, mailer, marca, permiso). US3 no depende de Phase 2.
- US2 usa los `Render…` de US1 (T018).
- Dentro de cada historia: tests → dominio → consultas → servicio → handler → front.

## Parallel examples

- US3 completa puede correr en paralelo a US1 desde el principio.
- T043–T047 son pantallas distintas: en paralelo después de T040–T041.
- T024–T027 en paralelo.

## Implementation strategy

MVP = Phase 2 + US1 (correos). Luego US2 (reenvío) y US3 (mes), que se pueden entregar juntos en el
mismo PR. Todo va en un solo PR a develop al final.
