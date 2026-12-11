---
description: "Tareas de la spec 115: estado de la tienda de Uber Eats desde el POS"
---

# Tasks: Estado de la tienda de Uber Eats desde el POS

**Input**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [data-model.md](data-model.md), [contracts/](contracts/)

**Tests**: TDD obligatorio (constitución IV): cada tarea de código va precedida por su test, que se
ve fallar por la razón correcta antes de escribir el código.

**Pantallas**: las tareas de web implementan la fila «Control de la tienda de Uber» de la sección
«Maquetas» del plan (opción **C**: botón en el encabezado de Pedidos + franja al pausar + bloque en
Plataformas › Resumen).

## Phase 1: Setup

- [X] T001 Verificar que la 0147 y el permiso id 44 siguen libres contra `origin/develop` y la rama `origin/114-uber-pedidos-completos` (`git fetch`; `ls server/migrations`; `grep "insert into permissions"`), y anotar en research.md R10 si hubo que renumerar

## Phase 2: Foundational (bloquea todas las historias)

- [X] T002 [P] Test table-driven de `ParsePauseDuration`, `PauseUntil` (15m/30m/1h/2h, «resto del día» a las 14:00, a las 23:50 con piso de 15 min, valor desconocido → `ErrValidation`), `ValidPrepMinutes` (4, 5, 7, 180, 185), `StoreStatusFrom` (cada `offline_reason` de research R5, metadata de falla detectada → no reabrible, motivo desconocido → `unknown`, `ONLINE` → open sin motivo) en server/internal/domain/platform_store_status_test.go
- [X] T003 Implementar en server/internal/domain/platform_store_status.go los tipos `PlatformStoreStatus`, `StoreState`, `StoreClosedReason`, `PauseDuration` y las funciones de T002, más el sentinel `ErrPlatformStoreReopenBlocked`
- [X] T004 [P] Test: `PermPlatformsStorePause` está en `AllPermissions`, tiene etiqueta en el área `platforms` y mensaje de prohibido propio, en server/internal/domain/permission_test.go
- [X] T005 Agregar `PermPlatformsStorePause = "platforms.store_pause"` a `AllPermissions`, `permissionMeta` (área platforms, «Pausar y reabrir tiendas de plataforma») y su mensaje en server/internal/domain/permission.go, y la herencia 1, 2, 3 en el `want` del test que compara el catálogo con la base; espejo `'platforms.store_pause'` en web/src/app/permissions.ts
- [ ] T006 [P] Test de la 0147 sobre respaldo real con dos empresas (herencia a sugeridos 1, 2 y 3 y a ningún rol propio; un cajero de cada empresa lo tiene; Down se niega con un ajuste de empresa) en server/internal/integration/migration_0147_test.go, más su renglón `147: delete from role_permission_overrides where permission_id = 44` en `guardedDownCleanup` de server/internal/integration/harness_restaurado_test.go
- [X] T007 Escribir server/migrations/0147_store_pause_permission.sql (solo inserta: permiso 44 y herencia a 1, 2, 3; Down con guarda como la 0134)
- [X] T008 [P] Agregar las acciones `platform_store.paused`, `platform_store.reopened`, `platform_store.prep_time_changed` en server/internal/domain/audit.go y sus etiquetas en web/src/shared/audit/labels.ts (con su caso en labels.test.ts)

## Phase 3: User Story 1 — Ver si la tienda recibe pedidos (P1) — MVP

**Goal**: el POS muestra por tienda de Uber activa su estado, motivo, hora de regreso, tiempo de preparación y hora de consulta.

**Independent Test**: con Uber simulado en `httptest` respondiendo `OFFLINE / PAUSED_BY_RESTAURANT / is_offline_until`, `GET /platform-stores/status` devuelve `closed`, `paused_by_store`, `reopenable: true` y la hora.

- [ ] T009 [P] [US1] Test con `httptest` de `Client.StoreStatus` (GET exacto a `/v1/delivery/store/{id}/status` y `/v1/delivery/store/{id}`, cuerpos de ejemplo de la documentación, 401/403 → `ErrAuth`, 5xx/red → `ErrUnavailable`, id `.`/`..`/vacío rechazado sin red) en server/internal/uber/store_status_test.go
- [ ] T010 [US1] Implementar `Client.StoreStatus(ctx, storeID)` en server/internal/uber/store_status.go (timeout 10 s, cuerpos acotados, devuelve estado crudo + `default_value` de prep)
- [ ] T011 [P] [US1] Test del servicio `PlatformStoreStatusService.List`: solo conexiones activas de Uber, una tienda que falla no tumba la lista (va con `problem`), sin credenciales → `not_connected`, credenciales ilegibles → `needs_recapture`, simulado → abierta 15 min; arreglo vacío y no nil; caché de 15 s por conexión (segunda consulta no llama a Uber; `Forget` y las escrituras la borran; reloj inyectado), en server/internal/app/platform_store_status_test.go
- [ ] T012 [US1] Implementar `app.StoreStatusManager` (capacidad opcional por aserción, como `StoreAuthorizer`) y `PlatformStoreStatusService.List` con modo simulado en memoria, en server/internal/app/platform_store_status.go; `uberClient` lo implementa traduciendo errores a sentinels de `domain` en server/cmd/api/main.go (con aserción en compilación)
- [ ] T013 [P] [US1] Test de integración bajo `appRoleStore` con `inTheThreeCases`: la lista no devuelve tiendas de otra empresa, con conexión reciclada ni sin empresa; JSON crudo con `[]` y no `null`; mesero 200 (solo lectura), en server/internal/integration/platform_store_status_test.go
- [ ] T014 [US1] Handler `GET /platform-stores/status` (solo sesión) en server/internal/httpapi/handlers_platform_store_status.go y su ruta en server/internal/httpapi/router.go; cablear el servicio en server/cmd/api/main.go
- [ ] T015 [P] [US1] Test del hook y del botón: `useEstadoDeTiendas` (refresca cada 45 s y con el evento), botón «Uber Eats · Abierta/Pausada hasta HH:MM», sin permiso o sin tiendas no aparece, fallo dice «No se pudo consultar a Uber Eats», en web/src/shared/tienda-plataforma/BotonDeTienda.test.tsx
- [ ] T016 [US1] Cliente HTTP en web/src/api/tiendasDePlataforma.ts, hook `useEstadoDeTiendas` y `BotonDeTienda` + `HojaDeTienda` (solo lectura en esta historia) en web/src/shared/tienda-plataforma/; montar el botón en el encabezado de web/src/features/orders/OrdersBoardPage.tsx

## Phase 4: User Story 2 — Pausar y reabrir (P1)

**Goal**: con `platforms.store_pause`, pausar por una duración cerrada y reabrir; la franja avisa mientras está pausada.

**Independent Test**: `POST /platform-stores/{id}/pause {"duration":"30m"}` manda a Uber el cuerpo exacto con `is_offline_until` = ahora+30 min, deja bitácora y devuelve el estado releído.

- [ ] T017 [P] [US2] Test de la lista blanca en server/internal/uber/solo_lectura_test.go: pasan `POST /v1/delivery/store/abc/update-store-status` y `…/update-store-prep-time`; siguen bloqueados `POST /v1/delivery/store/abc`, `…/update-fulfillment-configuration`, `…/update-store-status/x`, `/x/v1/delivery/store/abc/update-store-status`, `/v1/delivery/store/../update-store-status`, `/v1/delivery/store/./update-store-status`, `/v1/delivery/store/a/b/update-store-status`, y `PUT`/`PATCH`/`DELETE` a esas mismas rutas
- [ ] T018 [US2] Agregar `storeStatusRoute` y `storePrepTimeRoute` (regex exactas, rechazando `.`/`..`) a `escrituraPermitida` y actualizar los comentarios del paquete en server/internal/uber/solo_lectura.go
- [ ] T019 [P] [US2] Test con `httptest` de `Client.SetStoreStatus` (cuerpo OFFLINE con `is_offline_until` RFC3339 en UTC y motivo fijo; ONLINE sin hora; 200 y 204 ok; 400 con «outage» → `ErrReopenBlocked`; 403 → `ErrMissingScopes`; 5xx → `ErrUnavailable`; el texto de Uber nunca en el error) en server/internal/uber/store_status_test.go
- [ ] T020 [US2] Implementar `Client.SetStoreStatus` en server/internal/uber/store_status.go y su traducción en `uberClient` (server/cmd/api/main.go)
- [ ] T021 [P] [US2] Test del servicio: `Pause` valida la duración antes de llamar a Uber, calcula la hora con la zona del negocio, deja bitácora `platform_store.paused` con quién y hasta cuándo, relee el estado; `Reopen` igual con `platform_store.reopened`; pausar una tienda ya pausada solo mueve la hora (no es error); conexión de otra empresa → `ErrNotFound`; fallo de Uber → sin bitácora, en server/internal/app/platform_store_status_test.go
- [ ] T022 [US2] Implementar `Pause` y `Reopen` en server/internal/app/platform_store_status.go
- [ ] T023 [P] [US2] Test de integración: cajero pausa (200 + renglón en bitácora con su usuario), mesero 403, conexión de otra empresa 404, duración inválida 400 sin llamar a Uber, en server/internal/integration/platform_store_status_test.go
- [ ] T024 [US2] Handlers `POST /platform-stores/{id}/pause` y `/reopen` (`RequirePermission` store_pause) que publican `platform.store.status_changed`, y mapeo de `ErrPlatformStoreReopenBlocked` (409 `STORE_REOPEN_BLOCKED`) en server/internal/httpapi/respond.go
- [ ] T025 [P] [US2] Test de la hoja y la franja: cinco duraciones con 44 px, «Reabrir ahora» solo si `reopenable`, cerrada por horario/Uber/soporte sin botón y con su texto, mensaje de cada fallo sin tecnicismos, franja solo con pausa (no fuera de horario), solo en «En curso», arriba de la de caja, con el `Button` outline de 44 px de la franja de caja y «Reabrir» a un toque; sin permiso, sin acciones y franja con «…pide que la reabran»; el fallo y «Reintentar» arriba de la hoja, en web/src/shared/tienda-plataforma/HojaDeTienda.test.tsx y FranjaDeTiendaPausada.test.tsx
- [ ] T026 [US2] Acciones en `HojaDeTienda` y `FranjaDeTiendaPausada` (usa `FranjaDeAviso`) en web/src/shared/tienda-plataforma/; montar la franja arriba de Pedidos en web/src/features/orders/OrdersBoardPage.tsx

## Phase 5: User Story 3 — Tiempo de preparación (P2)

**Goal**: con `platforms.configure`, ver y cambiar el tiempo de preparación (5–180 min).

**Independent Test**: `PUT /platform-stores/{id}/prep-time {"minutes":20}` manda `{"default_prep_time":1200}` y deja bitácora con 15 → 20.

- [ ] T027 [P] [US3] Test con `httptest` de `Client.SetPrepTime` (cuerpo exacto, techo 10,800, errores) en server/internal/uber/store_status_test.go
- [ ] T028 [US3] Implementar `Client.SetPrepTime` en server/internal/uber/store_status.go y su traducción en server/cmd/api/main.go
- [ ] T029 [P] [US3] Test del servicio `SetPrepTime` (valida 5–180 múltiplo de 5 antes de Uber; bitácora con antes y después) y de integración (admin 200, cajero 403) en server/internal/app/platform_store_status_test.go y server/internal/integration/platform_store_status_test.go
- [ ] T030 [US3] Implementar `SetPrepTime` en server/internal/app/platform_store_status.go y el handler `PUT /platform-stores/{id}/prep-time` (`RequirePermission` configure) en server/internal/httpapi/handlers_platform_store_status.go
- [ ] T031 [P] [US3] Test: el renglón «Tiempo de preparación» con `Picker` (no `<select>`) solo con `platforms.configure`; y el bloque en la tarjeta de Resumen, en web/src/shared/tienda-plataforma/HojaDeTienda.test.tsx y web/src/features/plataformas/ResumenPage.test.tsx
- [ ] T032 [US3] Renglón de preparación en `HojaDeTienda` y bloque «En Uber Eats» (mismo componente) en la tarjeta de la tienda de Uber en web/src/features/plataformas/ResumenPage.tsx

## Phase 6: User Story 4 — El estado se mantiene al día solo (P2)

**Goal**: el aviso `store.status.changed` refresca las tabletas.

**Independent Test**: un aviso firmado de cambio de estado deja `AvisoRecibido.StoreStatusChanged` y el handler publica el evento a esa empresa.

- [ ] T033 [P] [US4] Test: un `store.status.changed` autenticado marca `StoreStatusChanged`, uno duplicado no; el handler publica `platform.store.status_changed` solo a la empresa del aviso, en server/internal/app/pedidos_de_plataforma_test.go y server/internal/integration (test del webhook existente)
- [ ] T034 [US4] Efecto del aviso en `procesar` (borra el caché de esa conexión) (server/internal/app/pedidos_de_plataforma.go) y publicación en server/internal/httpapi/handlers_webhook_plataforma.go
- [ ] T035 [P] [US4] Test: el canal de /events invalida la consulta de tiendas al oír `platform.store.status_changed`, en web/src/shared/entrantes/useEntrantes.test.ts
- [ ] T036 [US4] Escuchar el evento en web/src/shared/entrantes/useEntrantes.ts (invalidar la llave de `useEstadoDeTiendas`)

## Phase 7: Polish

- [ ] T037 Sección «Estado de la tienda (spec 115)» en docs/mecanica/plataformas.md: rutas, scope (research R2), motivos, simulación local, qué probar en la tienda de prueba
- [ ] T038 `make api-build && make api-test`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`
- [ ] T039 `/revision-de-codigo` (incluye security-auditor por la lista blanca) y corregir con test
- [ ] T040 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree con datos restaurados (`make db-restaurar`) y `PLATFORM_ORDERS_SIMULATED=true`; capturas solo en test-results/
- [ ] T041 `make ci-local`, PR a develop, CI verde, merge con develop al día

## Dependencies

- Phase 2 bloquea todo. US1 (T009–T016) antes de US2 y US3 (reusan cliente, servicio, hoja). US4 depende de US1 (la consulta que refresca). US2 y US3 son independientes entre sí.
- Dentro de cada historia: test → implementación.

## Parallel examples

- Fase 2: T002, T004, T006, T008 en paralelo.
- US2: T017, T019, T021, T025 (tests) en paralelo; luego T018, T020, T022, T026.

## Implementation strategy

MVP = Fase 2 + US1 (ver el estado). Después US2 (lo que Uber más mira y quien opera más usa), US3 y US4. Una sola subida: la migración solo agrega filas.
