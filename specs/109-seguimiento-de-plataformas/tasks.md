---
description: "Tareas de la feature 109: seguimiento de los pedidos de plataforma"
---

# Tasks: Seguimiento de los pedidos de plataforma

**Input**: `specs/109-seguimiento-de-plataformas/` (plan.md, spec.md, research.md, data-model.md,
contracts/board-orders.md, quickstart.md)

**Tests**: obligatorios (constitución IV, TDD). Cada test se escribe antes que su código y se ve
fallar por la razón correcta. Las pruebas no llaman a la plataforma (FR-013).

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Agregar los fixtures anonimizados de seguimiento (sin entregas, `EN_ROUTE_TO_PICKUP` con repartidor, `COMPLETED`, `PICK_UP`, estado desconocido) en `server/internal/domain/testdata/uber_tracking_*.json`, sin nombres ni teléfonos reales

## Phase 2: Foundational (bloquea todas las historias)

- [X] T002 Test de la migración 0143 sobre respaldo restaurado con dos empresas: sube y baja, filas existentes intactas, los checks (`ready_coherente`, `ready_enviado`, `ready_pendiente_con_turno`, longitudes, `ready_attempts >= 0`) rechazan lo incoherente, en `server/internal/integration/migration_0143_test.go`
- [X] T003 Escribir la migración `server/migrations/0143_platform_order_fulfillment.sql` según data-model.md (tipos, 12 columnas, checks, índice parcial de pendientes, `lock_timeout`, Down en orden columnas → tipos)
- [X] T004 Cambiar `ListActiveOrders` y `ListDeliveredToday` en `server/queries/orders.sql` a un `left join lateral` sobre la fila `aceptado` más reciente del pedido (reemplaza el escalar `platform_display_id`); correr `make sqlc` antes de seguir para confirmar que sqlc lo genera
- [X] T005 [P] Sentinel `ErrPlatformFeatureUnsupported` y tipo `PlatformTracking` / estados `DeliveryState*` en `server/internal/domain/platform_fulfillment.go`

## Phase 3: User Story 1 - La plataforma se entera de que el pedido está listo (P1) — MVP

**Goal**: el pedido entregado en el POS le avisa «listo» a Uber una sola vez, sin trabar al operador.
**Independent Test**: integración con decisor falso: entregar → un aviso; plataforma fallando → reintentos y correo.

### Tests (primero)

- [X] T006 [P] [US1] Tests table-driven de `PlatformReadyStatuses` y `NextReadyAttempt` (backoff 15 s…10 min, se rinde a 8 intentos o 2 h) en `server/internal/domain/platform_fulfillment_test.go`
- [X] T007 [P] [US1] Tests del cliente de Uber con `httptest`: `MarkReady` hace `POST /v1/delivery/order/{id}/ready` sin cuerpo; 2xx ok; 400/404/409/422 → `ErrPermanentRejection`; 5xx → `ErrRespuesta`; 401 → `ErrAuth`; en `server/internal/uber/pedidos_test.go`
- [X] T008 [P] [US1] Test del guardia: la ruta `/v1/delivery/order/<id>/ready` pasa solo con POST y forma exacta; `/v1/eats/stores/x/ready`, `/v1/delivery/order/a/b/ready` y `…/ready/x` se bloquean; ampliar `TestLaListaBlancaNoAbreElMenuNiLaTienda` en `server/internal/uber/sin_escrituras_test.go` y `solo_lectura_test.go`
- [X] T009 [US1] Tests de integración en `server/internal/integration/platform_fulfillment_test.go`: (a) entregar un pedido de API con «Entregar todo» → tras una pasada, un solo `MarkReady` y `ready_state='sent'`; (b) entrega parcial no avisa hasta el último producto; (c) dos pasadas o dos procesos concurrentes → una sola llamada (dos conexiones, `skip locked`); (d) pedido del local y pedido de plataforma capturado a mano → sin aviso; (e) pedido aceptado y luego cancelado por la plataforma → sin aviso; (f) plataforma fallando → `pending` con `ready_next_at` futuro y, al octavo intento, `failed` + una alerta; (g) rechazo definitivo → `failed` + alerta de inmediato; (h) DiDi → `unsupported` sin alerta; (i) pedido entregado hace más de 15 min sin aviso → no se pide; (j) desenlace con cerco: un desenlace tardío no pisa `sent`
- [X] T010 [US1] Test de RLS con `inTheThreeCases` para `RequestDuePlatformReady`, `ClaimDuePlatformReady` y `FinishPlatformReady` en `server/internal/integration/platform_fulfillment_test.go`

### Implementation

- [X] T011 [US1] `PlatformReadyStatuses` y `NextReadyAttempt` en `server/internal/domain/platform_fulfillment.go`
- [X] T012 [US1] Ampliar la lista blanca con la ruta exacta de «listo» en `server/internal/uber/solo_lectura.go` y agregar `MarkReady` + `ErrPermanentRejection` en `server/internal/uber/pedidos.go` (timeout 20 s)
- [X] T013 [US1] Consultas `RequestDuePlatformReady`, `ClaimDuePlatformReady` (`for update skip locked`, cuenta el intento, candado 60 s), `FinishPlatformReady` (con cerco) en `server/queries/platform_fulfillment.sql` + `make sqlc`
- [X] T014 [US1] `DecisorDePedidos` suma `MarkReady` y `FetchTracking` en `server/internal/app/pedidos_de_plataforma.go`; el simulado (`server/internal/app/incoming_orders.go`) confirma «listo» y responde `ErrPlatformFeatureUnsupported` al seguimiento; actualizar los dobles de prueba (`decisorFalso`, `fakeClient`)
- [X] T015 [US1] `PlatformFulfillmentService` con `RunPeriodically(ctx, every, companies)` y la pasada de aviso por empresa (`AcquireTenant`, barrido, reclamo, llamada, desenlace, alerta por el notifier) en `server/internal/app/platform_fulfillment.go`; sin datos personales en logs
- [X] T016 [US1] Adaptadores en `server/cmd/api/main.go`: `uberClient.MarkReady` traduce `ErrPermanentRejection`; `didiClient` y `simulatedDiDi` → `ErrPlatformFeatureUnsupported`; arrancar el proceso cada 10 s con `activeCompanies` y el notifier de alertas
- [X] T016b [US1] Test (de integración, porque necesita una pasada real) en `server/internal/integration/platform_fulfillment_test.go` que capture el log (`slog`) de una pasada de aviso fallida y una de seguimiento con repartidor y falle si aparece el nombre del repartidor, su vehículo, el del cliente o el cuerpo de la respuesta (FR-011)

## Phase 4: User Story 2 - Quien opera ve dónde va el repartidor (P2)

**Goal**: la tarjeta dice el estado de la entrega, repartidor, vehículo y hora estimada.
**Independent Test**: con fixtures, el servicio guarda el estado y el tablero lo devuelve; la tarjeta pinta cada texto.

### Tests (primero)

- [X] T017 [P] [US2] Tests table-driven de `ParseUberTracking` con los fixtures de T001 (estados, sin entregas → `unassigned`, `PICK_UP` → terminado sin estado, desconocido → nulo, JSON roto → error, nombre vacío → nulo, nombre de 300 → recortado, hora estimada de la entrega o del pedido) en `server/internal/domain/platform_fulfillment_test.go`
- [X] T018 [P] [US2] Test del cliente: `FetchOrder` hace `GET /v2/eats/order/{id}` en `server/internal/uber/pedidos_test.go`
- [X] T019 [US2] Integración en `server/internal/integration/platform_fulfillment_test.go`: (a) una pasada guarda estado, repartidor, vehículo, hora y `delivery_state_at`; (b) una segunda pasada antes de 55 s no consulta; (c) estado igual no mueve `delivery_state_at`; (d) terminal (`COMPLETED`) pone `tracking_ended_at` y deja de consultar; (e) pedido de más de 3 h o cancelado no se consulta; (f) fallo de la plataforma conserva el último estado; (g) RLS de `ClaimDueTracking` y `SaveTracking` con `inTheThreeCases`
- [X] T019b [US2] Integración: aceptado en el POS y `DENIED` en Uber → `platform_cancelled_at`, una alerta, seguimiento terminado, pedido del POS y su cobro intactos; segunda pasada sin segundo correo (FR-014), en `server/internal/integration/platform_fulfillment_test.go`; columna `platform_cancelled_at` en la 0143 y consulta `MarkPlatformCancelled`
- [X] T020 [US2] Integración del contrato: `GET /orders/active` y `/orders/delivered` traen `platformTracking` con los campos, y lo OMITEN (JSON crudo) en un pedido del local; las dos listas con `inTheThreeCases`, en `server/internal/integration/platform_fulfillment_test.go`
- [X] T021 [P] [US2] Tests de `seguimiento.ts` (texto por estado, renglón sin separador suelto, ausente → nada) en `web/src/features/orders/seguimiento.test.ts`

### Implementation

- [X] T022 [US2] `ParseUberTracking` en `server/internal/domain/platform_fulfillment.go`
- [X] T023 [US2] `FetchOrder` en `server/internal/uber/pedidos.go`; `uberClient.FetchTracking` en `server/cmd/api/main.go`
- [X] T024 [US2] Consultas `ClaimDueTracking` y `SaveTracking` en `server/queries/platform_fulfillment.sql` + `make sqlc`; pasada de seguimiento en `server/internal/app/platform_fulfillment.go` (intérprete por nombre de plataforma)
- [X] T025 [US2] `BoardOrder.PlatformTracking *PlatformTracking` (`omitempty`) armado en `Board` y `DeliveredToday` de `server/internal/app/orders.go`
- [X] T026 [US2] `platformTracking?` en `web/src/types/pos.ts`; `seguimiento.ts` en `web/src/features/orders/`; renglón de seguimiento en la tarjeta de `web/src/features/orders/OrdersBoardPage.tsx` según «Maquetas» fila «Pedidos › En curso (tarjeta)» del plan (una línea, estado en negritas, «recoge h:mm», nombre y vehículo; tokens de color)

## Phase 5: User Story 3 - Un pedido de plataforma se reconoce de un vistazo (P2)

**Goal**: marca, franja y número corto en «En curso» y «Cerrados».
**Independent Test**: en el test de la página, un pedido de Uber muestra iniciales, franja y «AC537» de título; uno del local, como hoy.

- [X] T027 [P] [US3] Test de `marca.ts`: `accent` por plataforma (Uber verde, genérica gris) y «Propio» no es plataforma, en `web/src/features/plataformas/marca.test.ts`
- [X] T028 [US3] Tests en `web/src/features/orders/OrdersBoardPage.test.tsx`: tarjeta de plataforma con título = número corto, iniciales, nombre del cliente, sin `Origen` duplicado; tarjeta del local sin cambios; plataforma capturada a mano (sin número) con marca y su nombre/referencia de título; la franja usa `borderLeftColor` y no la pisa «debe»
- [X] T029 [US3] `accent` en `PlatformBrand` (`web/src/features/plataformas/marca.ts`) y la marca en la tarjeta y en el renglón de «Cerrados» de `web/src/features/orders/OrdersBoardPage.tsx` según las dos filas de «Maquetas» del plan

## Phase 6: User Story 4 - En «Cerrados», entregado al repartidor o al cliente (P3)

- [X] T030 [US4] Test en `web/src/features/orders/OrdersBoardPage.test.tsx`: renglón de «Cerrados» con `delivered` → «Entregado al cliente», con `to_dropoff` → «Con el repartidor», sin dato → ninguna
- [X] T031 [US4] Etiqueta roja «Cancelado en Uber Eats» y renglón rojo en «En curso» cuando `platformCancelled` (FR-014), con su test en `OrdersBoardPage.test.tsx`
- [X] T031a [US4] Etiqueta de estado (`Badge` subtle verde/azul) a la derecha del renglón de «Cerrados» en `web/src/features/orders/OrdersBoardPage.tsx`, según la fila «Pedidos › Cerrados (renglón)» de «Maquetas»

## Phase 7: Polish & Cross-Cutting

- [X] T032 [P] Sección «Seguimiento y aviso de listo (spec 109)» en `docs/mecanica/plataformas.md`: disparador, barrido de 15 min, reclamo con cerco, reintentos y correo, consulta cada minuto hasta 3 h, cancelación vía `orders.status`, nombre del repartidor en el respaldo de producción, y lo no verificado en sandbox
- [ ] T033 `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`
- [ ] T034 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree con base restaurada (quickstart.md), capturas solo en `test-results/`; entregar y cobrar los pedidos de prueba creados

## Dependencies

- Phase 2 (T002–T005) antes de toda historia. T003 después de T002 (test primero); T004 después de T003.
- US1 (T006–T016) es el MVP y no depende de US2–US4.
- US2 depende de T014 (interfaz) y T015 (el servicio); US3 y US4 solo del front y de T025 (US4 usa `platformTracking`).
- Polish al final.

## Parallel Execution Examples

- US1: T006, T007 y T008 en paralelo (archivos distintos); luego T011/T012 en paralelo.
- US2: T017, T018 y T021 en paralelo.
- US3: T027 en paralelo con los tests de US2 del front.

## Implementation Strategy

MVP = Phase 1–3 (el aviso de «listo»). Luego US2 (seguimiento), US3 y US4 (pantalla), y Polish.
Un commit pequeño por bloque, firmado.
