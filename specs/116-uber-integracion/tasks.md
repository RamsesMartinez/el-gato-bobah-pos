---
description: "Tareas de la spec 116: conectar, consultar, cambiar y desconectar la tienda de Uber Eats"
---

# Tasks: Conectar, consultar, cambiar y desconectar la tienda de Uber Eats desde el POS

**Input**: `specs/116-uber-integracion/` (plan.md, spec.md, research.md, data-model.md, contracts/)

**Tests**: TDD obligatorio (constitución IV): cada tarea de código va precedida de su test, que se
ve fallar por la razón correcta.

**Organization**: por historia; la fundación (dominio, transporte de Uber, consultas) va primero.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [ ] T001 Confirmar que la 116 no lleva migración (plan.md «Summary») y que `make sqlc` corre en el worktree: `cd server && make -C .. sqlc` sin cambios.

---

## Phase 2: Foundational (bloquea a todas las historias)

- [ ] T002 [P] Test table-driven en `server/internal/domain/platform_integration_test.go`: `PKCEChallenge` contra el vector del RFC 7636 (`dBjftJeZ4CVP-mJ92K1qUdqvMWkfj0hU7Y2jdxBfd2s` → `E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM`); `NewOAuthToken` da 43 caracteres base64url y dos llamadas no coinciden; `DisconnectConfirmed` acepta mayúsculas y espacios sobrantes y rechaza vacío y otro nombre; `ValidMerchantStoreID` rechaza vacío, `/`, `.` y `..`.
- [ ] T003 [P] Implementar en `server/internal/domain/platform_integration.go`: `NewOAuthToken`, `PKCEChallenge`, `DisconnectConfirmed`, `ValidMerchantStoreID`, tipos `MerchantStore` y `PlatformIntegration`, sentinels `ErrConnectAttemptInvalid`, `ErrPlatformAuthorizationDenied`, `ErrPlatformStoreHasPendingOrders` (con conteo), `ErrPlatformStoreNotConnected`, `ErrPlatformStoreTaken`, `ErrPlatformStoreStillConnected`.
- [ ] T004 [P] Acciones de bitácora `platform_store.connected|integration_changed|disconnected` en `server/internal/domain/audit.go` (+ grupo en su tabla y caso en `audit_test.go`).
- [ ] T005 Test de la lista blanca en `server/internal/uber/sin_escrituras_test.go` y `solo_lectura_test.go`: `POST|PATCH|DELETE /v1/eats/stores/{id}/pos_data` pasan; siguen bloqueados `PUT …/pos_data`, `GET`-sí, `DELETE /v1/eats/stores/abc`, `PATCH …/pos_data/x`, `…/../pos_data`, `…/./pos_data`, `a%2Fb`, `POS_DATA`, `POST /v1/eats/stores/abc/pos_data` con prefijo `/x`, y `PATCH`/`DELETE` sobre las rutas de pedido y tienda ya existentes. La forma exacta se vigila como cadena (`posDataRoute`).
- [ ] T006 Implementar en `server/internal/uber/solo_lectura.go` la lista blanca por método y ruta: `posDataRoute = ^/v1/eats/stores/[^/]+/pos_data$` para POST, PATCH y DELETE, con el rechazo de `.` y `..`; las escrituras previas siguen solo con POST.
- [ ] T007 Consultas en `server/queries/menus_plataforma.sql`: `UpsertPlatformConnection` (on conflict on constraint `platform_connections_tienda` → reactiva y actualiza label, `reactivated = xmax <> 0`, devuelve `branch_id`), `SetPlatformConnectionActive`, `CountPendingIncomingOrdersOfConnection`, `StoreActiveInOtherCompany` (vista `candidatas_del_aviso`), `ConnectionBranchName(id)`, `CurrentBranchName`; `make sqlc`.

---

## Phase 3: User Story 1 — Conectar una tienda (P1) 🎯 MVP

**Goal**: conectar una tienda de Uber desde el POS por OAuth y darla de alta o reactivarla.

**Independent Test**: con Uber simulado, conectar y ver la tienda en «Tus tiendas» con su renglón de bitácora.

- [ ] T008 [P] [US1] Tests con `httptest` en `server/internal/uber/integration_test.go`: `AuthorizeURL` exacta (host de auth, `response_type=code`, `scope=eats.pos_provisioning`, `redirect_uri`, `state`, `code_challenge`, `S256`); `ExchangeCode` manda `grant_type=authorization_code`, `code`, `redirect_uri`, `code_verifier`, `client_id`, `client_secret` al host de auth y `invalid_grant` → `ErrGrantRejected`; `MerchantStores` sigue `next_key` (y se detiene en 10 páginas) con el token de la persona, lee nombre y dirección; `ActivateIntegration` hace `POST /v1/eats/stores/{id}/pos_data` con el token de la persona y el cuerpo de research.md R5; 401/403/404/5xx mapeados; el cuerpo de error no aparece en el error.
- [ ] T009 [US1] Implementar `server/internal/uber/integration.go` (`AuthorizeURL`, `ExchangeCode`, `MerchantStores`, `ActivateIntegration`, helper `posDataCall`), agregar el archivo a la lista de `sin_escrituras_test.go`.
- [ ] T010 [P] [US1] Tests del servicio en `server/internal/app/uber_integration_test.go` (Uber falso): `Start` guarda el state ligado a empresa y usuario; `Return` rechaza state desconocido, vencido, ya usado, de otro usuario o de otra empresa SIN llamar a Uber; `error` de Uber → `ErrPlatformAuthorizationDenied`; el token de la persona no aparece en el resultado; `attempt` vence a los 10 min; `Activate` exige el attempt del mismo usuario y una tienda de su lista; Uber falla → nada queda.
- [ ] T011 [US1] Implementar `server/internal/app/uber_integration.go`: interfaz `IntegrationManager` (+ `IntegrationManagerFor` en `PlatformCredentialsService` por aserción), `UberIntegrationService` con `Start`, `Return`, `Activate` (tx: tomada en otra empresa → `ErrPlatformStoreTaken`; upsert; bitácora; activar en Uber con `integrator_store_id = egb-<id>`), memoria con TTL y simulación (`Simulate`).
- [ ] T012 [US1] Adaptador en `server/cmd/api/main.go`: `uberClient` implementa `app.IntegrationManager` con traducción de errores (`integrationError`); servicio armado con `APP_BASE_URL` y `Simulate()` con `PLATFORM_ORDERS_SIMULATED`.
- [ ] T013 [US1] Test primero de que las rutas nuevas exigen `platforms.credentials` y de que `return` lleva el límite por usuario y por IP; luego handlers en `server/internal/httpapi/handlers_platform_integration.go` y rutas en `router.go` (`/admin/platform-menus/uber/connect/start|return|activate`, `platforms.credentials`; `return` limitado por usuario e IP); códigos nuevos en `respond.go`; limitador nuevo en `handlers.go`.
- [ ] T014 [US1] Integración en `server/internal/integration/platform_integration_test.go` bajo `appRoleStore` con `inTheThreeCases` (otra empresa, conexión reciclada, sin empresa) para cada consulta nueva: activar crea la conexión con su sucursal y bitácora; reconectar una inactiva la reactiva con su sucursal y parejas; doble activación no truena; tienda activa en otra empresa → `ErrPlatformStoreTaken`; Uber falla → sin conexión ni bitácora; permisos (sin `platforms.credentials` → 403).
- [ ] T015 [P] [US1] Cliente HTTP `web/src/api/integracionUber.ts` y su test de rutas.
- [ ] T016 [US1] Pantalla de regreso `web/src/features/plataformas/RegresoDeUberPage.tsx` (Maquetas fila «Regreso de Uber», opción B) + ruta `/plataformas/uber/regreso` en `web/src/app/routes.ts` y el router; test `RegresoDeUberPage.test.tsx`: manda solo `code`, `state` y `error`; lista con «Conectar» o «Ya conectada»; confirmación con sucursal; errores en palabras de quien opera; un segundo montaje con el mismo state muestra «ya se procesó».
- [ ] T017 [US1] Test primero (verlo fallar), luego: Botón «Conectar una tienda desde Uber Eats» en `web/src/features/plataformas/ConexionPage.tsx` (Maquetas fila «Conexión de Uber Eats», opción B): solo Uber, con `platforms.credentials` y acceso a la app; redirige a la URL que da el servidor; test.

---

## Phase 4: User Story 2 — Ver la configuración (P1)

**Independent Test**: abrir la hoja «En Uber Eats» de una tienda simulada y ver sus valores.

- [ ] T018 [P] [US2] Tests en `server/internal/uber/integration_test.go`: `IntegrationConfig` hace `GET …/pos_data` con el token de la app y lee `integration_enabled` (o `pos_integration_enabled`), `webhooks_config.delivery_status_webhooks.is_enabled`, `require_manual_acceptance`, `is_order_manager`; 404 → `ErrStoreNotConnected`.
- [ ] T019 [US2] Implementar `IntegrationConfig` en `server/internal/uber/integration.go`.
- [ ] T020 [US2] `UberIntegrationService.Integration` (conexión activa de Uber bajo RLS; otra empresa → 404) + handler `GET /connections/{id}/integration` (`platforms.configure`) + test de integración con `inTheThreeCases`.
- [ ] T021 [US2] Test primero (verlo fallar), luego: Hoja `web/src/features/plataformas/IntegracionDeTienda.tsx` y botón «En Uber Eats» en el renglón (Maquetas «Conexión de Uber Eats», B): estado, hora de consulta, avisos en texto, error con «Reintentar» arriba, `DrawerBody` con scroll; test.

---

## Phase 5: User Story 3 — Encender y apagar (P2)

- [ ] T022 [P] [US3] Test en `server/internal/uber/integration_test.go`: `UpdateIntegration` lee y manda `PATCH` con `integration_enabled` y el `webhooks_config` completo, conservando claves desconocidas y `webhooks_version`, cambiando solo `delivery_status_webhooks.is_enabled`; sin cambio en uno de los dos, ese valor se manda como estaba.
- [ ] T023 [US3] Implementar `UpdateIntegration`.
- [ ] T024 [US3] `UberIntegrationService.Update` (bitácora con antes y después en la tx de la llamada; Uber falla → sin bitácora) + handler `PATCH` (`platforms.credentials`, validación: al menos un campo) + tests de servicio e integración.
- [ ] T025 [US3] Test primero (verlo fallar), luego: Interruptores en la hoja: apagar pedidos con `ConfirmSheet`; en vuelo, deshabilitados; si falla, vuelven y sale el error; sin permiso, deshabilitados con su línea; test.

---

## Phase 6: User Story 4 — Desconectar (P2)

- [ ] T026 [P] [US4] Test en `server/internal/uber/integration_test.go`: `RemoveIntegration` hace `DELETE …/pos_data` con el token de la app; 404 → `ErrStoreNotConnected`.
- [ ] T027 [US4] Implementar `RemoveIntegration`.
- [ ] T028 [US4] `UberIntegrationService.Disconnect`: confirmación por nombre; tx { desactivar; contar pendientes; > 0 → rollback y 409 con conteo }; `DELETE` en Uber; falla (no 404) → reactivar; confirma o 404 → bitácora. Tests primero, de servicio e integración bajo `appRoleStore` con `inTheThreeCases` (con un pedido pendiente; Uber falla → sigue activa y sin bitácora; conexión de otra empresa → 404).
- [ ] T029 [US4] Test de integración primero, luego: quitar una tienda de Uber activa → `ErrPlatformStoreStillConnected` en el servicio de borrar conexión (`server/internal/app/` donde vive `DeletePlatformConnection`) .
- [ ] T030 [US4] Test primero (verlo fallar), luego: Desconectar en la hoja (ConfirmSheet apilada que monta cerrada, nombre escrito, se vacía al cancelar), renglón sin «Quitar» para Uber activa y con insignia «Desconectada» para inactiva; tests (incluido que la hoja de confirmación sí se abre sobre la de configuración).

---

## Phase 7: Polish

- [ ] T031 [P] Etiquetas de las 3 acciones en `web/src/shared/audit/labels.ts` (+ test).
- [ ] T032 [P] Sección «Conectar la tienda de Uber (spec 116)» en `docs/mecanica/plataformas.md`: flujo, URLs a registrar, memoria de 10 min, desconectar, lo no verificado.
- [ ] T033 `/revision-de-codigo` (con `security-auditor`) y corregir lo que encuentre con su test.
- [ ] T034 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree con datos restaurados y Uber simulado (quickstart.md); capturas solo en `test-results/`.
- [ ] T035 Gates: `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`; `make ci-local` antes de empujar.

## Dependencies

- Phase 2 antes de todo. US1 antes de US2 (la hoja vive en el renglón que US1 deja listo); US3 y US4 dependen de US2 (la hoja). T033–T035 al final.

## Parallel

- T002/T004/T005 en paralelo; T008/T010/T015 en paralelo dentro de US1; los tests de `uber` de cada historia en paralelo a la pantalla de la anterior.

## Implementation Strategy

MVP = US1 + US2 (conectar y ver). Después US3 y US4. Todo en esta misma rama hasta develop.
