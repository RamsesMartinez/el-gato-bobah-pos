# Tasks: Pedidos de Uber Eats completos

**Input**: Design documents from `specs/114-uber-pedidos-completos/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: obligatorios (constitución IV, TDD). Cada test se ve en rojo por la razón correcta antes
de su código. Los números de borde citan la lista «Bordes enumerados» del plan.

## Phase 1: Setup

- [ ] T001 Migración `server/migrations/0147_platform_order_allergies.sql`: `platform_incoming_order_lines.allergy` (1..1000), `platform_incoming_orders.special_instructions` (1..1000), `order_lines.allergy` (1..4000), nullables con su `check`; Down que suelta las tres (data-model.md)
- [ ] T002 Test de integración de la migración en `server/internal/integration/migration_0147_test.go` sobre la base restaurada de un respaldo real con dos empresas (`restoredStore`, `migrarAbajoHasta(146)`, `seedCompanyWithStores` ×2, patrón de `migration_0145_test.go`): el conteo de pedidos y renglones no cambia al subir, las columnas existen, los `check` rechazan `''` y el exceso, un insert sin ellas (versión anterior) sigue funcionando, y Down/Up ida y vuelta
- [ ] T003 `scripts/respaldo-anonimo.sh`: borrar `order_lines.allergy` en el paso 5 y contarla en `FUGAS`; `TestEveryColumnIsCoveredByTheAnonymousBackup` en verde (borde 16)

## Phase 2: Foundational

- [ ] T004 Agregar las columnas a las consultas en `server/queries/pedidos_de_plataforma.sql` (`InsertIncomingOrder`, `InsertIncomingOrderLine`, `ListLinesOfIncomingOrders`, `ListPendingIncomingOrders`, `GetIncomingOrder`) y `server/queries/orders.sql` (`CreateOrderLine`, `ListOrderLines`, `ListLinesOfActiveOrders`, `SplitOffOrderLine` copia `allergy`) y correr `make sqlc`

## Phase 3: User Story 1 — Cancelar en Uber un pedido aceptado (P1)

**Goal**: cancelar desde el POS un pedido de Uber le avisa a Uber con un motivo soportado; si Uber no confirma, nada cambia.

**Independent Test**: integración con decisor falso: éxito, 5xx, 404, entregado, dos a la vez, aviso posterior.

- [ ] T005 [P] [US1] Tests table-driven de `ParseUberCancelReason` (6 llaves, desconocida, `other` sin detalle/corto/largo) y de `Label()`/`PlatformCode()` en `server/internal/domain/uber_cancel_test.go` (borde 7)
- [ ] T006 [P] [US1] Tests del guardia en `server/internal/uber/sin_escrituras_test.go` y `solo_lectura_test.go`: `POST /v1/eats/orders/x/cancel` pasa; `…/cancel/x`, `…/a/b/cancel`, `…/../cancel`, `…/./cancel`, `PUT …/cancel`, `/v1/eats/stores/x/cancel` bloqueados; el resto de la lista sigue igual (borde 8)
- [ ] T007 [P] [US1] Tests `httptest` de `Client.CancelOrder` en `server/internal/uber/pedidos_test.go`: ruta y cuerpo exactos (`reason`, `details` solo con OTHER); 2xx ok; 404 → `ErrPermanentRejection`; 5xx → `ErrRespuesta`; 401 → `ErrAuth`; tope de 10 s
- [ ] T008 [US1] Implementar `domain.UberCancelReason`, `ParseUberCancelReason` y `ErrPlatformCancelRefused` en `server/internal/domain/uber_cancel.go`
- [ ] T009 [US1] Implementar `cancelRoute` en `server/internal/uber/solo_lectura.go` y `Client.CancelOrder` en `server/internal/uber/pedidos.go`
- [ ] T010 [US1] `CancelOrder(ctx, store, orderID, code, details)` en la interfaz `DecisorDePedidos` (`server/internal/app/pedidos_de_plataforma.go`), en el simulado (`server/internal/app/incoming_orders.go`), en DiDi (devuelve `ErrPlatformFeatureUnsupported`) y en los adaptadores de `server/cmd/api/` (uber: 404 → `ErrPlatformCancelRefused`, otro → `ErrPlatformDidNotConfirm`)
- [ ] T011 [US1] Tests de integración en `server/internal/integration/uber_cancel_test.go` bajo `appRoleStore`: éxito (pedido cancelado, devolución por método de Uber, bitácora con el motivo, decisor llamado una vez con el código); 5xx y 404 (pedido, pagos y bitácora intactos, error correcto); entregado / con entregas (cero llamadas); dos a la vez (una llamada, otra 409); sin `platformReason` (400, cero llamadas); mostrador y DiDi-API (cancelan como hoy, cero llamadas); después llega `orders.cancel` y `orders.failure` (sin segunda devolución ni evento, `CancelledOrderID` 0); `inTheThreeCases` para la lectura del pedido entrante por `order_id`; por HTTP, un usuario sin `orders.cancel` recibe 403 y Uber cero llamadas (bordes 1–7)
- [ ] T012 [US1] `CancelacionCmd.BeforeCommit func(ctx context.Context) error` ejecutado al final de la transacción de `CancelarConDevolucion` en `server/internal/app/devolucion.go`
- [ ] T013 [US1] `PedidosDePlataformaService.CancelPOSOrder` en `server/internal/app/platform_cancel.go`: busca el entrante aceptado del pedido; si su plataforma cancela por API exige el motivo, arma el texto guardado y el `BeforeCommit`; si no, cancela como hoy; consulta nueva `GetAcceptedIncomingByOrder` en `server/queries/pedidos_de_plataforma.sql`
- [ ] T014 [US1] `platformCancel` en `BoardOrder` y `OrderView` (`server/internal/app/orders.go` y la consulta del tablero), solo `true` si aplica
- [ ] T015 [US1] Handler `CancelOrder` en `server/internal/httpapi/handlers_orders.go` acepta `platformReason`/`platformReasonDetails` y llama a `CancelPOSOrder`; mapeo de `ErrPlatformCancelRefused` a 409 `PLATFORM_CANCEL_REFUSED` en `server/internal/httpapi/respond.go` con su test en `respond_test.go`
- [ ] T016 [P] [US1] Tests de `DevolucionSheet` en `web/src/features/orders/DevolucionSheet.test.tsx`: con `platformCancel` el motivo arranca vacío y el botón apagado con «Elige el motivo» en gris; el Picker ofrece los 6 motivos sin códigos; «Otro motivo» pide texto («Escribe el motivo»); el monto no se edita («Se devuelve $X»); `onConfirmar` recibe la llave y el detalle; sin `platformCancel` todo como hoy (Maqueta: Cancelar un pedido de Uber, C)
- [ ] T017 [US1] Implementar en `web/src/features/orders/DevolucionSheet.tsx`, `web/src/features/orders/OrdersBoardPage.tsx`, `web/src/api/pos.ts` (`cancelOrder` con `platformReason`), `web/src/types/pos.ts` (`platformCancel?`) y el mensaje de los dos 409 en el mapeo de errores del front (Maqueta: Cancelar un pedido de Uber, C)

## Phase 4: User Story 2 — Alergias e instrucciones (P1)

**Goal**: la alergia se lee, se guarda y se ve marcada en la tarjeta por aceptar, el tablero, el detalle y la comanda; lo que no se puede pasar se rechaza solo.

**Independent Test**: aviso firmado con alergias → tarjeta, aceptar, tablero y comanda; aviso ilegible → rechazado automático.

- [ ] T018 [P] [US2] Tests table-driven en `server/internal/domain/pedido_entrante_test.go`: `special_requests` objeto, arreglo, nulo, `{}`, número/texto (NoTransmisible), `OTHER` con y sin texto, tipo desconocido, alergia en opción, texto de 1001, `cart.special_instructions` normal y de 1001; formato «Sin: lácteos, cacahuate, «ajonjolí» · «…»» (borde 9)
- [ ] T019 [P] [US2] Tests de `LineAllergy` en `server/internal/domain/pairing_test.go` (o archivo nuevo): solo platillo, platillo + opción («Perlas: Sin: gluten»), sin alergia → vacío, total > 4000 lo marca el intérprete como NoTransmisible (borde 15)
- [ ] T020 [P] [US2] Test en `server/internal/domain/incoming_test.go`: `special_instructions` → `SPECIAL_INSTRUCTIONS` con su texto, y no aparece entre los motivos que ofrece la pantalla
- [ ] T021 [US2] Implementar en `server/internal/domain/pedido_entrante.go` (`Alergia`, `Instrucciones`, `NoTransmisible`), `LineAllergy` y el motivo en `server/internal/domain/incoming.go`
- [ ] T022 [US2] Tests de integración en `server/internal/integration/uber_allergies_test.go`: aviso firmado con alergias → `/orders/incoming` trae `allergy` en platillo y opción e `instructions` (JSON crudo: `lines`/`options` siguen `[]`, sin `allergy` cuando no hay); aceptar copia `order_lines.allergy` y `orders.notes`; partir la cuenta conserva la alergia; pedido NoTransmisible → Uber recibe `SPECIAL_INSTRUCTIONS`, el entrante queda `rechazado` con `decided_by` = quien capturó las credenciales y bitácora `autoRejected`, nunca en pendientes; con el rechazo fallando no queda fila y el aviso responde error; capturando `slog` durante el aviso, la aceptación y el rechazo automático, el texto de la alergia no aparece (FR-014) (bordes 10, 13, 14)
- [ ] T023 [US2] Implementar: guardar alergia e instrucciones en `saveIncomingOrder`/`insertarRenglones`, rechazo automático en `registrarPedido` (misma transacción, la plataforma al final), copia al aceptar en `copiarRenglones` y `accept`, y los campos en `PedidoPendiente`/`RenglonPendiente`, tablero y `OrderView` (`server/internal/app/pedidos_de_plataforma.go`, `server/internal/app/orders.go`)
- [ ] T024 [P] [US2] Componente `AvisoDeAlergia` en `web/src/components/AvisoDeAlergia.tsx` con su test (tokens semánticos, `sm`, «Alergia» en negritas, sin `lineClamp`)
- [ ] T025 [P] [US2] Tests de `TarjetaEntrante` en `web/src/shared/entrantes/TarjetaEntrante.test.tsx`: alergia bajo el platillo y la opción; plegada dice «N productos · Alergia»; abierta con línea fija «Alergia en N productos» fuera del scroll; instrucciones del pedido fuera del scroll (Maqueta: Tarjeta del pedido por aceptar, A)
- [ ] T026 [US2] Implementar en `web/src/shared/entrantes/TarjetaEntrante.tsx` y tipos en `web/src/api/pedidosEntrantes.ts` (Maqueta: Tarjeta del pedido por aceptar, A)
- [ ] T027 [P] [US2] Tests: tarjeta del tablero con alergia e instrucciones en `web/src/features/orders/OrdersBoardPage.test.tsx`; comanda con «ALERGIA: …» invertido con `print-color-adjust: exact` e «INSTRUCCIONES: …» en `web/src/utils/printKitchen.test.ts` (o el test existente de la comanda) (Maqueta: Tarjeta del tablero y comanda, A)
- [ ] T028 [US2] Implementar en `web/src/features/orders/OrdersBoardPage.tsx`, `web/src/utils/printKitchen.ts` y `web/src/types/pos.ts` (`allergy?` en renglones, `notes?` en `BoardOrder`) (Maqueta: Tarjeta del tablero y comanda, A)

## Phase 5: User Story 3 — orders.failure y la liga de 1.0.0 (P2)

**Goal**: el aviso de pedido fallido hace lo mismo que la cancelación; la liga nueva se lee.

**Independent Test**: avisos firmados de `orders.failure` y de pedido nuevo con liga v1.

- [ ] T029 [P] [US3] Tests `httptest` en `server/internal/uber/pedidos_test.go` de `ligaDeLaPlataforma`/`TraerDetalleDePedido`: `/v1/delivery/order/{id}` se pide como `/v2/eats/order/{id}`; otro host, `..`, dos segmentos, `…/ready` → como hoy (rechazada o tal cual) (borde 11)
- [ ] T030 [US3] Implementar la traducción en `server/internal/uber/pedidos.go` con su `ponytail:` (research R10)
- [ ] T031 [US3] Tests de integración en `server/internal/integration/uber_failure_test.go`: `orders.failure` con pendiente, aceptado, desconocido + pedido tardío y repetido, igual que `orders.cancel`; `orders.scheduled.notification` entra como pedido nuevo; pedido nuevo con liga v1 entra completo (borde 12)

## Phase 6: User Story 4 — Rechazar con motivo soportado (P3)

- [ ] T032 [P] [US4] Test en `server/internal/uber/pedidos_test.go` que recorre cada motivo de `incomingRejectReasons` (más `special_instructions`) y comprueba el cuerpo exacto `{"reason":{"code","explanation"}}` contra la lista documentada de Deny Order

## Phase 7: Polish

- [ ] T033 Documentar en `docs/mecanica/plataformas.md`: cancelar hacia Uber (orden, errores, idempotencia), alergias (formato, rechazo automático, traslape), `orders.failure` y la liga de 1.0.0, y que encender 1.0.0 y las alergias se hace en la tienda de Uber
- [ ] T034 `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`
- [ ] T035 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree (base restaurada, `PLATFORM_ORDERS_SIMULATED=true`): cancelar un pedido de Uber, leer una alergia en «Por aceptar», tablero y comanda; cerrar los pedidos de prueba (quickstart.md)

## Dependencies & Execution Order

- Setup (T001–T003) → Foundational (T004) → US1, US2, US3, US4 (independientes entre sí).
- Dentro de cada historia: tests → dominio → cliente/app → httpapi → web.
- US3 y US4 no dependen de las columnas nuevas; pueden ir antes.

## Parallel Example

- US1: T005, T006, T007, T016 a la vez (archivos distintos).
- US2: T018, T019, T020, T024, T025, T027 a la vez.

## Implementation Strategy

MVP = US1 + US2 (los dos requisitos que hoy fallan y que Uber verifica). US3 y US4 son pruebas y una
traducción chica; entran en la misma subida.
