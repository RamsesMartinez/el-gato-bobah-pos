---
description: "Tasks de la 100 — pedidos de plataforma a mano"
---

# Tasks: Pedidos de plataforma a mano

**Input**: `specs/100-pedidos-de-plataforma-a-mano/` (plan, spec, research, data-model, contracts/api.md, contracts/mcp.md, quickstart)

**Tests**: obligatorios (constitución IV, TDD): cada test se escribe antes que su código y se ve fallar por la razón correcta. Aislamiento con `inTheThreeCases` bajo `appRoleStore`.

**Organización**: por historia del spec. US1 y US2 son P1 (las herramientas que finanzas espera); US3 y US4 son P2.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [ ] T001 Confirmar base del worktree: `cd server && go build ./... && go test ./...` y `cd web && bun run vitest run` en verde antes de tocar nada; `make test-integration` arranca contra el Postgres de pruebas (5602). Confirmar que `origin/develop` sigue en la 0130 y el permiso 42 libre.

## Phase 2: Foundational (bloquea US1, US2 y US4)

- [ ] T002 Test de la migración en `server/internal/integration/migration_0131_test.go` (base restaurada con dos empresas): las cuatro columnas existen y son nulas en todo lo existente; `orders` acepta `discount_absorbed_by` solo en pedidos con plataforma y valores `store`/`platform`; un `update` como el de la API vieja (`SetOrderDiscount` a 0 y `UpdateDraftHeader` sin nombrar las columnas) sobre filas con absorbente y total del portal puestos NO falla; el permiso 42 `orders.correct_charges` lo hereda solo el sugerido de administración; el Down se niega con valores no nulos y con un override `granted = false` del 42, y con su limpieza baja y vuelve a subir.
- [ ] T003 Escribir `server/migrations/0131_platform_order_capture.sql` (data-model.md: `set local lock_timeout = '3s'`, un `alter table` por tabla con columnas y `check … not valid`, `validate` aparte, permiso 42 y `system_role_permissions (1, 42)`; Down que se niega y limpia) hasta que T002 pase. Renglón 131 en `guardedDownCleanup` de `server/internal/integration/harness_restaurado_test.go`; `orders.discount_absorbed_by` y `order_drafts.discount_absorbed_by` en `noPersonalData` (respaldo anónimo). Correr el `db-architect` sobre la migración antes de aplicarla.
- [ ] T004 [P] `PermOrdersCorrectCharges` en `server/internal/domain/permission.go` (catálogo, sugerido admin, etiqueta «Corregir cobros de plataforma»), con su caso en los tests de permisos existentes antes del cambio.
- [ ] T005 [P] Test de regresión en `server/internal/integration/restock_net_100_test.go`: un renglón con una opción cuyo movimiento ya se repuso (`cancelacion` ligado a ese `modifier_option_id`) y luego se cancela con `RemovePieces`/`CancelarRenglon` → el neto del insumo de esa opción queda en cero, no en reposición de más; el mensaje nombra el insumo que quedó de más. Debe fallar hoy.
- [ ] T006 Cambiar `RestockCancelledLine` en `server/queries/orders.sql` a reposición neta (suma `venta`, `merma_esperada` y `cancelacion` por insumo/producto/opción/componente/almacén/tipo, `having sum <> 0`, como el query de cancelar pedido completo) y `make sqlc` hasta que T005 pase sin romper los tests de cancelación existentes.
- [ ] T007 `make sqlc` con las columnas nuevas: `GetOrder`/vista del pedido devuelve `platformPortalTotal` y `discountAbsorbedBy` (este último nulo si `discount_total = 0`), con test de la vista (`server/internal/app/orders.go`, `server/queries/orders.sql`).

## Phase 3: User Story 1 — Corregir lo cobrado (P1)

**Goal**: `order_charge_correct`: precio de renglón y descuento con absorbente en un pedido de plataforma cobrado, también en turno cerrado; saldo cero; foto del corte movida; bitácora.

**Independent Test**: quickstart §2 pasos 1–2 y §1 (`TestChargeCorrection*`).

- [ ] T008 [P] [US1] Tests table-driven de `domain.ChargeCorrection` en `server/internal/domain/charge_correction_test.go`, uno por regla 1–10 de data-model.md: pedido sin plataforma; cancelado/reembolsado/con devolución; no saldado; sin pago de plataforma «en línea»; pago en efectivo de plataforma; pago con `covered`/`split_of`; Δ = 0 solo cambia absorbente; ajuste al pago de mayor monto; queda negativo; queda en cero con propina; queda en cero sin propina → anular; turno cerrado con foto `declared ≠ expected` o `affects_cash_drawer` o sin fila → rechazo; pago con terminal; pago sin turno (sin foto); precio inválido o descuento > subtotal; absorbente sin descuento. Cada nombre dice el defecto que atrapa.
- [ ] T009 [US1] Implementar `server/internal/domain/charge_correction.go` y los sentinels (`ErrNotPlatformOrder`, `ErrChargeCorrectionNeedsSettled`, `ErrNoPlatformPayment`, `ErrChargeCorrectionSplit`, `ErrChargeCorrectionTooLarge`, `ErrClosedShiftCountedMethod`, `ErrOrderHasRefund`, `ErrOrderChanged`) y la acción `AuditOrderChargeCorrected` en `server/internal/domain/audit.go` hasta que T008 pase.
- [ ] T010 [US1] Mapear los sentinels en `server/internal/httpapi/respond.go` (409 con sus códigos, `ORDER_CHANGED` incluido), con test de mapeo antes.
- [ ] T011 [US1] Tests de integración en `server/internal/integration/charge_correction_100_test.go` bajo `appRoleStore`: corrección de descuento en turno cerrado (`TestChargeCorrectionKeepsClosedShiftSummary`: suma de pagos del turno por método = foto, nombrando el método que divergió); precio de renglón en turno abierto; pago que queda en cero se anula con su registro; `TestChargeCorrectionNeverTouchesClosedShiftCash` (efectivo de plataforma en turno cerrado → rechazo y nada cambia); vista previa no escribe nada; `expectedVersion` viejo tras cobrar o anular otro pago → `ORDER_CHANGED`; cierre de turno concurrente con la corrección termina con foto y lista iguales; liquidación capturada se muestra y no se modifica; bitácora con antes, después, motivo y fecha de negocio; `inTheThreeCases`.
- [ ] T012 [US1] Consultas en `server/queries/orders.sql` y `server/queries/cash_sessions.sql`: pagos vivos del pedido con método, plataforma del método, `affects_cash_drawer`, terminal, `covered`, turno; foto del método del turno con candado; `UpdateOrderPaymentAmount`; `MoveSessionTotal` (expected y declared por Δ, devuelve filas); actualizar precio y total de renglón; descuento y absorbente del pedido; `make sqlc`.
- [ ] T013 [US1] `OrdersService.PreviewChargeCorrection` y `CorrectCharge` en `server/internal/app/charge_correction.go`: tx, `GetOrderForUpdate`, `LockSessionStatusForShare` del pago, `domain.ChargeCorrection`, escribir renglones/pedido/pago o anulación/foto (exactamente una fila), `RecalcOrderTotals`, bitácora; la vista previa corre lo mismo y revierte; `expectedVersion` = resumen del pedido y sus pagos vivos; hasta que T011 pase.
- [ ] T014 [US1] Handlers en `server/internal/httpapi/handlers_charge_correction.go` (`POST /orders/{id}/charge-correction/preview` y `POST /orders/{id}/charge-correction`, `DecodeStrict`, dinero validado, motivo 1–200) con `RequirePermission(orders.correct_charges)` y `rateLimitUser(splitWrites)` en `router.go`; tests de handler para 400 (precio NaN, motivo vacío, absorbente desconocido) y 403 de un cajero tanto en la vista previa como al aplicar.
- [ ] T015 [US1] Herramienta `order_charge_correct` en `server/internal/httpapi/mcp_tools_100.go` (args de contracts/mcp.md, `strictPreview`, refs `order`, catálogo en `server/internal/domain/apitoken.go` con `ScopeWriteSales` y el permiso nuevo, pistas en `toolFixByCode`); tests de argumentos antes; `TestEveryToolMatchesItsRouteGate` y `TestEveryWriteToolWithIDsDeclaresItsRefs` en verde.
- [ ] T016 [US1] En `server/internal/integration/mcp_100_test.go`: vista previa no escribe; aplicar con clave; misma clave → misma respuesta y un solo evento; token de otra empresa → no encontrado.

## Phase 4: User Story 2 — Editar modificadores de un renglón (P1)

**Goal**: `order_line_modifiers_set` con reposición neta y descuento de inventario.

**Independent Test**: quickstart §2 paso 3.

- [ ] T017 [P] [US2] Tests de `domain.ModifierEditPlan` en `server/internal/domain/modifier_edit_test.go`: mín/máx por grupo (el error nombra el grupo), opción de otro grupo o de un grupo que el producto no admite, opción inactiva que entra (y que sale sí se permite), «No Aplica» con otra del mismo grupo, cambio de cantidad = sale y entra, precio con la lista de la plataforma, precio que cambia con pagos → `ErrModifiersChangePriceWithPayments`, sin pagos → total nuevo; y `IsNotApplicableOption` («No Aplica», «no aplica», «NO APLICA», con y sin acento).
- [ ] T018 [US2] Implementar `server/internal/domain/modifier_edit.go` hasta que T017 pase; sentinels y `AuditOrderLineModifiersChanged`.
- [ ] T019 [US2] Tests de integración en `server/internal/integration/line_modifiers_100_test.go` (`TestLineModifiersEditRestocksAndDepletes`): cambiar un aderezo de $0 por otro en un pedido pagado y entregado repone el neto del que sale y descuenta la receta del que entra en el almacén del renglón, y nada más se mueve; «quitar, agregar, quitar» la misma opción deja neto cero; quitar una opción y luego cancelar el renglón no repone dos veces; renglón sin movimientos ligados no mueve inventario; merma esperada encendida también se repone y descuenta; pedido con pagos y cambio de precio → rechazo; pedido con pagos sin el permiso → 403; pedido cancelado → rechazo; `inTheThreeCases`.
- [ ] T020 [US2] Consultas (`server/queries/stock.sql`, `server/queries/orders.sql`): neto de movimientos del renglón por opción; reponer neto de opciones dadas; reemplazar `order_line_modifiers` del renglón; `make sqlc`.
- [ ] T021 [US2] `OrdersService.PreviewLineModifiers` y `SetLineModifiers` en `server/internal/app/line_modifiers.go` (candado del pedido, renglón, grupos y lista de precios, `ModifierEditPlan`, reposición neta, `descontarRenglon` filtrado a las opciones que entran, `RecalcOrderTotals`, bitácora; vista previa revierte) hasta que T019 pase.
- [ ] T022 [US2] Handlers en `server/internal/httpapi/handlers_line_modifiers.go` (`POST …/modifiers/preview`, `PUT …/modifiers`; el permiso de corregir cobros se exige en el servicio cuando hay pagos, el handler pasa si el usuario lo tiene) y rutas en `router.go` con `rateLimitUser(splitWrites)`; tests de handler.
- [ ] T023 [US2] Herramienta `order_line_modifiers_set` en `mcp_tools_100.go` (refs `order` y `modifier_option`, catálogo, pistas) y su caso de punta a punta en `mcp_100_test.go`.

## Phase 5: User Story 3 — Folio por el MCP (P2)

**Goal**: `order_platform_ref_set`.

**Independent Test**: quickstart §2 paso 4.

- [ ] T024 [US3] Test: `PATCH /orders/{id}/platform-ref` con `reason` deja el motivo en `order.platform_ref_set`; sin `reason` igual que hoy; `reason` de 201 letras → 400 (`server/internal/integration/` o test de handler existente del folio).
- [ ] T025 [US3] `reason` opcional en `SetOrderPlatformRef` (`server/internal/httpapi/handlers_orders.go`, `OrdersService.SetPlatformRef`) hasta que T024 pase.
- [ ] T026 [US3] Herramienta `order_platform_ref_set` en `mcp_tools_100.go` (vista previa con `attention` si el folio lo tiene otro pedido, buscado bajo RLS), catálogo con `orders.platform_ref`, y su caso en `mcp_100_test.go`.

## Phase 6: User Story 4 — Captura que cuadra con el portal (P2)

**Goal**: opción A de «Maquetas» (plan.md): total del portal y diferencia en el encabezado, hoja «¿Por qué no cuadra?», promoción con absorbente, defectos medidos.

**Independent Test**: quickstart §3.

- [ ] T027 [US4] Backend de la cuenta: tests en `server/internal/integration/` y de dominio para `PATCH /pos/drafts/{id}` con `platformPortalTotal` y `discountAbsorbedBy` (solo cuentas con plataforma; absorbente sin descuento → 400; quitar la plataforma o el descuento limpia las columnas en el mismo `UpdateDraftHeader`), `portalDifference` en `GET`/quote, y que `send` los copia al pedido; luego el cambio en `server/queries/drafts.sql`, `server/internal/app/drafts.go`, `drafts_quote.go` y el handler, con `rateLimitUser(descuentoWrites)` intacto.
- [ ] T028 [P] [US4] Test y arreglo de FR-020 en `web/src/features/pos/cambioEnOtraTableta.test.ts` / `cambioEnOtraTableta.ts` (y `FotoDeCuenta` en `web/src/stores/accionesPropias.ts`): bajar el precio sin cobro no avisa «se cobró»; un cobro real (lo cobrado sube) sí. El test se ve fallar primero.
- [ ] T029 [P] [US4] Test y arreglo de FR-018 en `web/src/features/pos/seleccionModificadores.test.ts` / `seleccionModificadores.ts`: elegir otra opción en un grupo con «No Aplica» la apaga, y elegir «No Aplica» apaga las demás.
- [ ] T030 [P] [US4] Test y arreglo de FR-024 en `web/src/features/pos/Ticket.test.tsx` / `Ticket.tsx`: con 14 renglones ninguno mide menos que su contenido (`flexShrink={0}`) y la lista desplaza.
- [ ] T031 [P] [US4] Test y arreglo de FR-021: el renglón y la comanda escriben «Extra: …» cuando el nombre de la opción se repite en otro grupo del renglón (`web/src/features/pos/` donde se arma el resumen del renglón, y el texto de comanda del servidor si lo arma él).
- [ ] T032 [P] [US4] Test y arreglo de FR-022: el cobro con método de plataforma no ofrece propina (`web/src/shared/CobrarSheet.tsx` y su test).
- [ ] T033 [P] [US4] Test y arreglo de FR-019 en `web/src/features/pos/buscarProducto.test.ts` / `buscarProducto.ts`: palabras en otro orden y otra puntuación («cheese ottogi» encuentra «Ramen Cheese - Ottogi»), y por nombre de opción (devuelve el producto y la opción para dejarla elegida al abrir la hoja, en `POSPage.tsx`/`ModifierSheet.tsx`).
- [ ] T034 [US4] Encabezado de plataforma en `Ticket.tsx` (Maquetas, fila «Cuenta de plataforma», opción A): campo «Total en {plataforma}» (`truncate`, ≥ 44 px, guardado en la cuenta con el PATCH) y botón de diferencia; tests de componente (sin total no hay botón; de más, de menos, cuadra; nombre de plataforma largo).
- [ ] T035 [US4] Hoja «¿Por qué no cuadra?» (componente nuevo en `web/src/features/pos/`, reusa `PlatformPriceDialog`/`OptionPriceFields` dentro de la hoja): alto acotado en dvh con la lista como única zona con scroll y el bloque de promoción fijo al pie; filas de producto y opción con su precio de plataforma; corregir precio con el aviso «para los pedidos siguientes; antes $X» solo con `platform_prices.capture` y nunca con plataforma conectada («Lo pone {plataforma}»); diferencia de menos sin «Es promoción»; «Es promoción» con monto (por omisión la diferencia) y quién la paga; promoción vigente editable y quitable; se cierra al cuadrar. Tests de componente, incluido «con 10 filas el botón final es alcanzable».
- [ ] T036 [US4] «Enviar y cobrar» con diferencia ≠ 0 abre primero la hoja con «Cobrar así, por $X»; cuadrando cobra directo (FR-025). Test.
- [ ] T036b [US4] El detalle del pedido (`GET /orders/{id}` y su pantalla en `web/src/features/sales/` u `orders/`) y la lista de ventas muestran un descuento con absorbente como «Promoción de {plataforma} · la paga la tienda/{plataforma}», distinto del descuento de mostrador; nulo con plataforma y descuento > 0 se muestra «Descuento» sin absorbente (no registrado). Test de componente y de la vista antes del cambio (FR-017, Historia 4 escenario 4).
- [ ] T037 [US4] Subir a 44 px «Limpiar» del buscador, «Buscar opción…» y «Ver archivadas» (medidos en 36–40 px), con su test.
- [ ] T038 [US4] e2e en `web/e2e/` (capturas a `test-results/` por variable de entorno): capturar el caso de Uber a 1280×854 hasta «Cuadra» sin descuento, corrigiendo el precio desde la hoja; caso con promoción absorbida por la tienda; medir a 1024×600 con 6 renglones (si quedan < 4 visibles, plegar el encabezado a una línea). Cerrar lo que cree.

## Phase 7: Polish & Cross-Cutting

- [ ] T039 [P] Documentar lo que no se ve en `docs/mecanica/plataformas.md` (total del portal, absorbente: nulo = no registrado, la hoja) y `docs/mecanica/caja-y-cobro.md` (un corte cerrado cambia solo por la corrección de cobro de plataforma; la foto se mueve; la huella es la bitácora; reposición neta).
- [ ] T040 `/revision-de-codigo` (hook `after_implement`) y corregir lo que encuentre con su test.
- [ ] T041 Prueba con usuario nuevo (persona de otra fonda o taquería) a 1280×854 y 2K contra el `make start` del worktree y el build servido en local (`bun run build && bun run preview`); comparar toques con la medición del plan. Cerrar pedidos creados.
- [ ] T042 `make ci-local` verde; PR a `develop`, CI verde, merge; PR de release a `main`, CI, merge, despliegue y `readyz` en producción.
- [ ] T043 Al llegar a producción: `respuesta_pos_a_finanzas_2026-12-DD.md` en el buzón pos-finanzas (sin secretos) diciendo que ya pueden corregir los 5 pedidos de noviembre y los 2 del 28-nov con las herramientas; nota en el issue sin montos ni folios sobre las dos órdenes corregidas por SQL el 28-nov sin bitácora; `make cerrar-worktree datos=1` y borrar la rama remota.

## Dependencies

- Phase 2 bloquea US1, US2 y US4 (migración, permiso, reposición neta).
- US1 y US2 son independientes entre sí; US3 solo depende de Setup.
- US4: T027 (backend de la cuenta) antes de T034–T036; T028–T033 independientes.
- Polish al final.

## Parallel

- T004 y T005 en paralelo con T002/T003.
- T008 (US1) y T017 (US2) en paralelo.
- T028–T033 en paralelo entre sí.

## Implementation Strategy

MVP = Phase 2 + US1 (lo que finanzas necesita para los 5 pedidos de noviembre), luego US2 (los dos del 28-nov), US3, US4. Todo sale en una sola subida.
