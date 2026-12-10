---

description: "Tareas de la feature 106 — avisos de plataformas auditados"
---

# Tasks: Avisos de plataformas auditados

**Input**: `specs/106-webhooks-auditados/` (plan.md, spec.md, research.md, data-model.md, contracts/)

**Tests**: TDD obligatorio (constitución IV). Cada tarea de test va ANTES de su implementación y se ve
fallar por la razón correcta.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Verificar que 0139 sigue libre en `origin/develop` (`git fetch && git ls-tree origin/develop server/migrations/`); si no, usar el siguiente número en todas las tareas y documentos (data-model.md §Número de migración)

## Phase 2: Foundational (bloquea a todas las historias)

- [X] T002 [P] Tests table-driven de dominio en server/internal/domain/webhook_delivery_test.go: `ClassifyEnvironment` (own `sandbox`/`production`; recibido `""`, `"  "`, `"sandbox"`, `"Sandbox"`, `" sandbox\t"`, `"production"`, `"ѕandbox"` cirílico, valor desconocido) con la tabla de FR-003; `CleanText` (`\x00`, `\xff`, U+202E, U+200B, saltos de línea → reemplazados; recorte por runas a n); constantes `WebhookOutcome`/`WebhookReason` válidas; `WebhookReason.Authenticated()` (unauthenticated/invalid/too_large/platform_disabled → false)
- [X] T003 Implementar server/internal/domain/webhook_delivery.go: `EnvDecision` (`EnvMatch`/`EnvUnknown`/`EnvRejected`), `ClassifyEnvironment(own, received string)`, `WebhookOutcome`, `WebhookReason`, `CleanText(s string, max int)`, límites (`MaxAuthenticatedBody = 64<<10`, `MaxUnauthenticatedBody = 8<<10`) — hasta que T002 pase
- [X] T004 Test de migración en server/internal/integration/migracion_avisos_test.go sobre la base restaurada de un respaldo real con ≥ 2 empresas (`restoredStore`, `migrarArriba`, `migrarAbajoHasta`; los GRANT bajo `restoredAppRoleStore`): la tabla existe con sus checks (un renglón inválido por cada check falla con 23514: reason sin outcome de error, body > body_bytes, status 99, branch sin company, body_omitted con body), un renglón por cada constante de `WebhookOutcome`×`WebhookReason` válida entra (data-model L2), y el Down la quita
- [X] T005 Escribir server/migrations/0139_platform_webhook_deliveries.sql según data-model.md (sin default en company_id, `set local lock_timeout = '3s'`, RLS: `tenant_isolation for select to gatobobah_app`, `tenant_insert for insert to gatobobah_app`, `platform_read for select to gatobobah_platform using (true)`; GRANT app select+insert, platform select; 4 índices; Down con comentario de que pierde la auditoría) — hasta que T004 pase
- [X] T006 Tests de aislamiento en server/internal/integration/avisos_aislamiento_test.go: bajo `appRoleStore` con `inTheThreeCases` sembrando renglones de la empresa A, de B y SIN empresa → ninguna sesión ajena ve los de A ni los sin empresa; INSERTAR en las tres formas (sin empresa en cualquier conexión → entra; con la empresa de la sesión → entra; con otra empresa → 42501); `update`/`delete` → 42501. Bajo `platformRoleStore`, con `app.company_id` heredado, se ven todas las empresas y los sin empresa; `insert/update/delete` → 42501. La política de plataforma tiene `roles = {gatobobah_platform}` (consulta a `pg_policies`)
- [X] T007 Test en server/internal/integration/consola_sin_permisos_test.go: recorrido de `information_schema.role_table_grants` (y privilegios de columna) para `gatobobah_platform` que exige EXACTAMENTE `{companies, platform_operators, usage_daily, usage_touches_daily, platform_webhook_deliveries}` y solo `SELECT`
- [X] T008 Consultas sqlc en server/queries/platform_webhook_deliveries.sql: `InsertWebhookDelivery :exec` (sin returning), `ListWebhookDeliveries`/`CountWebhookDeliveries` (mismo `where` con `sqlc.narg`, columnas sin `body`, orden `received_at desc, id desc`, `limit/offset`), `GetWebhookDelivery`, `ListWebhookDeliveryBranches`; `GetConnectionBranch` (branch_id, nombre) para el tenant; `make sqlc`
- [X] T009 Clasificar la tabla en el respaldo anónimo: agregarla a la línea `truncate platform_webhook_events, …` (sin CASCADE) y a `FUGAS` en scripts/respaldo-anonimo.sh; correr `TestEveryColumnIsCoveredByTheAnonymousBackup`

## Phase 3: User Story 1 — Un aviso auténtico no se pierde por el ambiente (P1) 🎯 MVP

**Goal**: firma antes que ambiente; regla de FR-003.
**Independent Test**: un aviso firmado con ambiente distinto de `sandbox` en un sistema de pruebas entra; en producción, `sandbox` se rechaza sin dejar pedido.

- [X] T010 [US1] Test de regresión en server/internal/integration/pedidos_de_plataforma_test.go: `TestSignedNoticeWithUnexpectedEnvironmentIsNotLost` — servicio `sandbox`, aviso firmado con `X-Environment` = `production` y = `Sandbox-v2` → se procesa y deja pedido. Verlo FALLAR en el código actual con `ErrAmbienteEquivocado`. Reemplaza a `TestUnAvisoDeProduccionNoEntraAlAmbienteDePruebas` (que afirmaba el defecto)
- [X] T011 [US1] Tests en el mismo archivo: servicio `production` + `sandbox` firmado → `ErrAmbienteEquivocado` y cero renglones en `platform_webhook_events` y `platform_incoming_orders` (L7); servicio `production` + valor desconocido firmado → se procesa y el resultado marca `EnvironmentUnknown`; firma inválida con cualquier `X-Environment` → `ErrFirmaInvalida`
- [X] T012 [US1] En server/internal/app/pedidos_de_plataforma.go: mover la decisión de ambiente DESPUÉS de `resolverTienda` y antes de `AcquireTenant`/`recordWebhookEvent`, usando `domain.ClassifyEnvironment`; `AvisoRecibido` gana `Conexion`, `EventType`, `StoreID`, `EnvironmentUnknown`, `KnownStore` y se devuelve parcial también con error — hasta que T010/T011 pasen
- [X] T013 [US1] Test en TestLaPuertaPublicaDelWebhook (server/internal/integration/pedidos_de_plataforma_test.go): con `UBER_EATS_ENV` vacío la puerta de Uber responde 404; un aviso con firma inválida responde el mismo cuerpo byte por byte para `X-Environment` ausente, `sandbox`, `production` y basura. Ajustar los `config.Config{}` de las pruebas existentes a `UberEatsEnv: "sandbox"`
- [X] T014 [US1] En server/internal/httpapi/handlers_webhook_plataforma.go: 404 para Uber con `!h.cfg.UberEatsEnabled()` — hasta que T013 pase

## Phase 4: User Story 2 — Todo aviso queda guardado (P1)

**Goal**: un renglón por aviso con topes en lo no autenticado.
**Independent Test**: aceptado, firma inválida, otro ambiente, demasiado grande y fallido quedan guardados con su resultado y razón.

- [X] T015 [P] [US2] Tests unitarios del presupuesto anti-abuso en server/internal/app/webhook_budget_test.go: reloj inyectado; anónimos: el 31º cuerpo del minuto sale omitido, el 61º renglón no se escribe y se cuenta, 20 MB/día de cuerpos y 5,000 renglones/día; tienda conectada: 20 renglones/min por tienda independientes del cupo anónimo (100 basura y luego uno de tienda conectada → se escribe); el conteo descartado se reporta y se reinicia por minuto
- [X] T016 [US2] Implementar server/internal/app/webhook_budget.go (contadores en memoria con mutex, `// ponytail:` por proceso) — hasta que T015 pase
- [X] T017 [US2] Tests de integración en server/internal/integration/avisos_registro_test.go a través del router: aceptado (con empresa, sucursal y nombre de sucursal, conexión, tienda, cuerpo completo, `has_signature`, encabezados limpios), repetido, firma inválida (sin empresa, cuerpo ≤ 8 KB, sin la firma en ningún lado: buscar el valor de la firma en toda la fila), otro ambiente (con empresa), demasiado grande (413, `body_truncated`), cuerpo no JSON (`invalid`), fallido (5xx, `failure_kind`), DiDi apagado (`platform_disabled`, sin cuerpo), DiDi aceptado (cuerpo completo); `external_store_id` con `\u0000` sí deja renglón; un fallo del insert (tabla renombrada en la prueba) no cambia la respuesta; con la salida de `slog` capturada, ni el cuerpo (nombre del cliente de DiDi), ni la firma, ni el valor de la llave aparecen en el log en ningún caso
- [X] T018 [US2] Implementar server/internal/app/webhook_audit.go: `WebhookDelivery`, `WebhookAuditService.Record(ctx, d)` (limpia textos con `CleanText`, aplica el presupuesto, resuelve sucursal con `GetConnectionBranch` bajo `AcquireTenant` si hay empresa, inserta por el tenant o sin él; error → `slog.Error("webhook_audit_failed")` con SQLSTATE, nunca `Detail`; línea `webhook_audit_dropped` por minuto)
- [X] T019 [US2] En server/internal/app/pedidos_de_didi.go: `DiDiWebhookResult` parcial también con error (empresa, conexión, tipo, tienda, `KnownStore`); en `resolverTienda` exponer si hubo candidata activa
- [X] T020 [US2] En server/internal/httpapi/handlers_webhook_plataforma.go: armar `app.WebhookDelivery` con la lista permitida de encabezados (X-Environment, Content-Type, User-Agent, si traía firma), bytes leídos y si excedió; responder, `Flush`, y después `Record` con `context.WithoutCancel(r.Context())` + 2 s; cablear `WebhookAudit` en `httpapi.Deps` y en server/cmd/api/main.go — hasta que T017 pase
- [X] T021 [US2] Test: la respuesta no espera a la auditoría (un `Record` que tarda 1 s no retrasa el primer byte de la respuesta) en server/internal/httpapi/webhook_audit_timing_test.go

## Phase 5: User Story 3 — Auditar desde la consola (P2)

**Goal**: lista filtrable y detalle en la consola de plataforma.
**Independent Test**: con avisos de dos empresas y sin empresa, filtrar por cada criterio y abrir un detalle; un token del POS no entra.

- [X] T022 [P] [US3] Tests de dominio de `WebhookDeliveryFilter.Validate` en server/internal/domain/webhook_delivery_test.go: plataforma `uber-eats`/`didi`/otra, `company` numérico o `none`, `branch` sin empresa, outcome desconocido, fechas mal escritas, `to < from`, rango > 366 días, página < 1 → `ErrValidation`; ausentes → últimos 7 días
- [X] T023 [US3] Implementar `WebhookDeliveryFilter` en server/internal/domain/webhook_delivery.go — hasta que T022 pase
- [X] T024 [US3] Tests de integración en server/internal/integration/consola_avisos_test.go bajo `platformRoleStore` vía router: lista con filtros (total = filtro, `items` siempre `[]` en JSON crudo, sin `body` en la lista), `company=none`, sucursales de una empresa, detalle con cuerpo UTF-8 con reemplazo y `bodyIsJson`, 404, parámetro inválido → 400, sin token → 401, token del POS → 401
- [X] T025 [US3] Implementar `PlatformService.WebhookDeliveries/WebhookDelivery/WebhookBranches` en server/internal/app/plataforma.go y handlers en server/internal/httpapi/handlers_platform_webhooks.go; rutas bajo `RequireOperador` en server/internal/httpapi/router.go — hasta que T024 pase
- [X] T026 [P] [US3] Tests de la consola en web/src/consola/Avisos.test.tsx (Maquetas: «Lista de avisos» A y «Detalle de un aviso» A): pinta renglones; cada filtro abre su hoja y aplica; Sucursal deshabilitado sin empresa; tocar la hora abre el detalle y «← Avisos» vuelve con filtros y página intactos; el cuerpo `<img src=x onerror=…>` se pinta como texto (no crea `img`); «Ver crudo» oculto si no es JSON; `items` ausente no tumba la pantalla; 401 regresa a Entrar
- [X] T027 [P] [US3] Test que lee web/src/consola/consola.css y exige `min-height: 44px` y `width: auto` en cada clase tocable `.avisos-*` (web/src/consola/consola-css.test.ts)
- [X] T028 [US3] Shell de la consola en web/src/consola/Consola.tsx: barra con «Empresas · Avisos» (`aria-current`) y «Salir»; Empresas sin su botón de salir; Avisos fuera de `.consola` (Maquetas: «Lista de avisos» A)
- [X] T029 [US3] Implementar web/src/consola/Avisos.tsx (lista + hoja + detalle, Maquetas «Lista de avisos» A y «Detalle de un aviso» A, con los ajustes de tablet-ui-reviewer del plan), cliente en web/src/consola/api.ts, etiquetas en un solo mapa, CSS bajo `.avisos` en web/src/consola/consola.css — hasta que T026/T027 pasen; `bun run typecheck:consola` y `bun run build:consola`

## Phase 6: User Story 4 — Correo por rechazo auténtico (P2)

**Goal**: correo agrupado para `wrong_environment` y `EnvUnknown`.
**Independent Test**: rechazo por ambiente → un correo sin cuerpo; cien firmas inválidas → cero correos.

- [X] T030 [P] [US4] Tests en server/internal/domain/webhook_delivery_test.go y server/internal/domain/server_alert_test.go: `WebhookAlert` arma `Title`, `Kind` solo con valores de lista cerrada, mensaje con plataforma, razón, empresa y tienda y el ambiente saneado; `ShouldAlert` → true solo para `wrong_environment` y `EnvUnknown`; `AlertEmail` usa `Title` en lugar de «Error 500»
- [X] T031 [US4] Implementar `ServerAlert.Title`, `AlertEmail`, `WebhookAlert`, `ShouldAlert` en server/internal/domain/ — hasta que T030 pase
- [X] T032 [US4] Test de handler (server/internal/httpapi/webhook_alert_test.go, con un `alerts.Notifier` falso o un `Send` que cuenta): N firmas inválidas → cero correos; un aviso de otro ambiente → un correo sin cuerpo ni datos del cliente
- [X] T033 [US4] Reportar desde server/internal/httpapi/handlers_webhook_plataforma.go con `h.alerts.Report(domain.WebhookAlert(d))` cuando `ShouldAlert` — hasta que T032 pase

## Phase 7: Polish & Cross-Cutting

- [X] T034 [P] Test y cambio de `rateKeyIP` para agrupar IPv6 por /64 en server/internal/httpapi/ratelimit.go y ratelimit_test.go
- [X] T035 [P] docs/security-owasp.md: corregir «solo companies y platform_operators»; sección de la 106 (la consola lee el cuerpo completo de todos los avisos, incluidos datos de clientes de DiDi, como acceso permitido al staff — decisión del dueño 2026-12-09; qué rol lee qué; el POS no lee lo ajeno ni lo sin empresa; nada al journal ni al correo; topes; la firma no se guarda; qué correos salen; la regla de ambiente no es un control de autenticación; los respaldos llevan el doble de cuerpos) con los nombres de los tests. Misma frase desactualizada en AGENTS.md
- [X] T036 [P] docs/mecanica/plataformas.md: el registro de avisos, la regla de ambiente y el pendiente de observar el valor real de sandbox antes de producción
- [X] T037 `/revision-de-codigo` y corregir lo que encuentre con su test
- [X] T038 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree (consola en dev), con avisos sembrados por curl
- [ ] T039 `make ci-local` verde; PR a develop; CI verde; merge con develop al día

## Dependencies

- Phase 2 bloquea todo. US1 (T010–T014) y US2 (T015–T021) comparten `handlers_webhook_plataforma.go` y `pedidos_de_plataforma.go`: US1 primero.
- US3 depende de la tabla (T005) y de datos (US2 para la prueba manual, no para los tests).
- US4 depende de US2 (el handler arma la entrega).

## Parallel

- T002 ∥ T004; T015 ∥ T017; T022 ∥ T026 ∥ T027; T034 ∥ T035 ∥ T036.

## Implementation Strategy

MVP = Phase 2 + US1 (el defecto que perdió el pedido). Luego US2, US3, US4 y pulido, en un solo PR.
