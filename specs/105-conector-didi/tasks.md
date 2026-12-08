---
description: "Tareas del conector de DiDi Food"
---

# Tasks: Conector de DiDi Food

**Input**: `specs/105-conector-didi/` (plan.md, spec.md, research.md, data-model.md, contracts/api.md, quickstart.md)

**Tests**: TDD obligatorio (constitución IV): cada tarea de código va precedida por su test, que se ve fallar.

## Phase 1: Setup

- [x] T001 Test de config: `DIDI_ENV` acepta `sandbox`/`production`/vacío y rechaza otro valor; `PLATFORM_ORDERS_SIMULATED` no arranca con `DIDI_ENV=production`, en `server/internal/config/config_test.go`
- [x] T001b `DIDI_ENV` y `DiDiEnabled()` en `server/internal/config/config.go`
- [x] T002 [P] Agregar `DIDI_ENV=` comentado a `deploy/.env.example`

## Phase 2: Foundational (dominio y cliente, bloquean todo)

- [x] T003 [P] Tests del sobre: ids de 64 bits exactos (número, texto, `data` en texto), formulario, rechazos, llave de deduplicación, firma MD5 con rotación, motivos de cancelación en `server/internal/domain/didi_test.go`
- [x] T004 Sobre, llave, firma y motivos en `server/internal/domain/didi.go`
- [x] T005 [P] Tests de la regla del pedido y del dinero (R6): en línea, efectivo con reparto de DiDi (`shop_paid_money`), efectivo sin monto (= total), efectivo mayor que el total (acotado), entrega de la tienda con envío, promoción de tienda / de DiDi / mixta, propina y envío de DiDi fuera del total, opciones por unidad, precio del platillo con sus opciones, pedido sin renglones ilegible, `fulfillment_mode` para recoger, nombre «privacy protection» vacío, `order_info` anidado o plano, en `server/internal/domain/didi_order_test.go`
- [x] T006 `ParseDiDiOrder` y `DiDiOrder` en `server/internal/domain/didi_order.go`
- [x] T007 [P] Tests del cliente con httptest: token (get, vencido 10102 → refresh → get), caché hasta 10 min antes de vencer, una sola petición de token a la vez por tienda y no más de una cada 30 s, comprobar credenciales (14105/14106 rechazo; 10101 aceptado), confirmar (con token vencido: olvidar y reintentar una vez), cancelar con `reason_id`, enlace de autorización, leer menú, errores sin URL ni secreto, transporte que rechaza rutas fuera de la lista, en `server/internal/didi/didi_test.go`; lista de rutas permitidas fija en `server/internal/didi/transport_test.go`
- [x] T008 Cliente en `server/internal/didi/didi.go` y transporte acotado en `server/internal/didi/transport.go`
- [x] T009 `DecisorDePedidos.AceptarPedido/RechazarPedido` reciben la tienda: `server/internal/app/pedidos_de_plataforma.go`, `incoming_orders.go` (simulado), `server/cmd/api/main.go` (`uberClient`); `GetIncomingOrder` con `external_store_id` en `server/queries/pedidos_de_plataforma.sql`; `make sqlc`
- [x] T010 Consultas nuevas en `server/queries/pedidos_de_plataforma.sql` (`ReclaimWebhookEvent`, `GetWebhookEventIDByKey`, `InsertCancelledIncomingOrder`, `GetIncomingOrderForCancel`) y `server/queries/platform_credentials.sql` (`GetPlatformCredentialActor`); `make sqlc`

## Phase 3: User Story 1 — un pedido de DiDi entra solo (P1) 🎯 MVP

**Independent Test**: aviso `orderNew` firmado → `errno 0`, pedido en cocina, cobrado, con folio de DiDi; repetido no duplica.

- [x] T011 [US1] Test de integración (Postgres real, `appRoleStore`): `orderNew` firmado crea el entrante y la aceptación automática crea el pedido del POS con subtotal, descuento, quién paga, envío, total, pagos efectivo/en línea, folio, sucursal, bitácora `autoAccepted` en la misma transacción; un renglón emparejado va a su producto y uno sin pareja al genérico; repetido 5 veces no duplica; firma mala, tienda desconocida y `app_id` ajeno → no autenticado; `inTheThreeCases` en recepción y aceptación de fondo, en `server/internal/integration/didi_pedidos_test.go`
- [x] T012 [US1] Test de regresión del reintento: un aviso que falló se reprocesa al reintentarse (Uber y DiDi) y dos reintentos concurrentes confirman una sola vez, en `server/internal/integration/didi_pedidos_test.go`
- [x] T013 [US1] `RecibirAvisoDiDi` en `server/internal/app/pedidos_de_didi.go`: parsear, resolver tienda con firma MD5 y `app_id`, `AcquireTenant`, guardar/reclamar aviso, `orderNew` → entrante con plazo de 4 min 30 s
- [x] T014 [US1] Reclamo de aviso fallido compartido con Uber en `RecibirAviso` (`server/internal/app/pedidos_de_plataforma.go`)
- [x] T015 [US1] Aceptación automática con reintentos (0, 5, 15, 30, 60, 120, 180 s), tenant fijado por intento, `WaitGroup` + `Esperar`, callback `OnAutoAccepted`, en `server/internal/app/pedidos_de_didi.go`
- [x] T016 [US1] `Aceptar` con desglose de DiDi (subtotal, descuento, absorbente, envío, efectivo/en línea) y responsable configurado, en `server/internal/app/pedidos_de_plataforma.go`
- [x] T016b [US1] Test de handler: cuerpo de respuesta exacto por caso del contrato, 401 sin delatar tienda, y que la respuesta sale antes de que termine la confirmación ante un DiDi lento, en `server/internal/integration/didi_pedidos_test.go`
- [x] T017 [US1] Webhook: `didi` en `plataformaDeRuta`, rama DiDi con respuestas `errno` y eventos, arranque de la aceptación automática, en `server/internal/httpapi/handlers_webhook_plataforma.go`
- [x] T018 [US1] Cableado en `server/cmd/api/main.go`: fábrica `Didi` con `didiClient`, simulado de desarrollo, ambiente por plataforma, espera del apagado

## Phase 4: User Story 2 — conectar DiDi desde Plataformas (P1)

**Independent Test**: en local simulado, credenciales → tienda → enlace → «Ya autoricé» → «Ligada · vence …».

- [x] T019 [US2] Test de integración: guardar credenciales de DiDi guarda también la llave de firma en la misma transacción; el mismo secreto no rota; un secreto nuevo deja el anterior de secundaria; alta de tienda de DiDi genera `app_shop_id`; enlace y estado bajo `inTheThreeCases`, en `server/internal/integration/didi_conexion_test.go`
- [x] T020 [US2] `Save` de DiDi con llave de firma en transacción y ambiente por plataforma en `server/internal/app/platform_credentials.go`
- [x] T021 [US2] Alta con `app_shop_id` generado, `EnlaceDeAutorizacion`, `EstadoDeAutorizacion` en `server/internal/app/menus_de_plataforma.go`; estado de autorización en `ListarConexiones`
- [x] T021b [US2] Test de servicio de autorización: Uber no se liga con enlace (422), sin credenciales (409), enlace con el app_shop_id, en `server/internal/integration/didi_conexion_test.go`; el permiso lo cubre el test de rutas existente
- [x] T022 [US2] Rutas `POST …/connections/{id}/authorization-link` y `GET …/authorization` en `server/internal/httpapi/handlers_menus_plataforma.go` y `router.go`
- [x] T023 [P] [US2] Tests de pantalla (ayuda de DiDi sin «uber», rótulos App ID/App Secret, alta de DiDi sin elegir tienda, fila de tienda: autorizar / ya autoricé / fallo / ligada / vencida, llave solo en rotación) en `web/src/features/admin/PlataformasPage.test.tsx`
- [x] T024 [US2] API y pantalla en `web/src/api/plataformas.ts` y `web/src/features/admin/PlataformasPage.tsx`

## Phase 5: User Story 3 — DiDi cancela (P2)

**Independent Test**: `orderNew` + `orderCancel` → pedido del POS cancelado con «Cancelado en DiDi»; cancelación antes del pedido → no se confirma.

- [x] T025 [US3] Tests de integración: pendiente → cancelado; desconocido → fila cancelada y el `orderNew` tardío no confirma ni crea pedido; aceptado → pedido del POS cancelado con devolución por método; entregado → intacto con aviso procesado, en `server/internal/integration/didi_pedidos_test.go`
- [x] T026 [US3] `orderCancel` en `server/internal/app/pedidos_de_didi.go` usando `OrdersService.CancelarConDevolucion`
- [x] T027 [US3] (test en T003 y T007) Rechazo desde la tableta manda `reason_id` de DiDi (`didiClient.RechazarPedido`) en `server/cmd/api/main.go`

## Phase 6: User Story 4 — avisos guardados sin procesar (P3)

- [x] T028 [US4] Test: `orderRefundApply`, `orderFinish` y tipo inventado se guardan crudos con desenlace `ignorado` y responden `errno 0`, en `server/internal/integration/didi_pedidos_test.go`
- [x] T029 [US4] Rama por omisión en `server/internal/app/pedidos_de_didi.go`

## Phase 7: Polish

- [x] T030 [P] `scripts/didi-aviso-de-prueba.sh` y `make didi-aviso-de-prueba` (firma con el secreto del worktree, solo contra la API local)
- [x] T031 [P] `docs/mecanica/plataformas.md`: sección DiDi (lo que no se ve); `docs/apis-de-plataformas.md` §3.3 con hechos del mundo
- [x] T032 `cd server && go build ./... && go test ./...`; `make test-integration`; `cd web && bun run lint && bun run vitest run && bun run build`
- [x] T033 Prueba de usuario nuevo a 1024×600 contra el `make start` del worktree (subagente) y corrección de lo que encuentre
- [x] T034 `/revision-de-codigo` y corrección con test de cada hallazgo
- [ ] T035 `make ci-local` verde, PR a develop, merge con CI verde; release develop → main con respaldo previo y `readyz` 200

## Dependencies

- T001 → T018. T003→T004, T005→T006, T007→T008 (en paralelo entre sí). T009, T010 → US1.
- US1 (T011–T018) antes que US3 y US4 (usan la recepción). US2 puede ir en paralelo con US1 tras la fase 2.
- Polish al final.

## Parallel

- Fase 2: T003/T005/T007 a la vez.
- US2: T023 (tests web) en paralelo con T019–T022.

## Implementation Strategy

MVP = fases 1–3 (pedido que entra solo). Luego US2 (sin ella no se conecta en la vida real), US3, US4, pulido y subida.

## Estado al 2026-12-08 (para retomar)

- PR #440 a develop con CI verde salvo **CodeQL**: alerta 17 `go/weak-sensitive-data-hashing` en
  `server/internal/domain/didi.go` (MD5 del cuerpo + App Secret). Es la firma que DiDi fija; falso
  positivo como la 14 (SHA-1 de HIBP). Descartarla quedó fuera del permiso de la sesión: la descarta
  el dueño y se sigue con T035 (merge a develop, release a main con respaldo y `readyz`).
