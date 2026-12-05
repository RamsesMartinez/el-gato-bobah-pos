---

description: "Tareas de la referencia de pedido"
---

# Tasks: Referencia de pedido

**Input**: `specs/104-referencia-de-pedido/` (plan.md, spec.md, research.md, data-model.md, contracts/api.md)

**Tests**: obligatorios (constitución IV): cada tarea de código va precedida por su test, que se ve
fallar por la razón correcta. Las capturas van a `test-results/`, nunca al repo.

Rutas: `server/` (Go) y `web/src/` (React). Las tareas de pantalla citan la fila de «Maquetas» del
plan que implementan.

## Phase 1: Setup

- [X] T001 Confirmar que 0137 y 0138 siguen libres contra `origin/develop` (renumerar si 102, 103 o fix/fk-por-empresa ya tomaron números) en `server/migrations/`

## Phase 2: Foundational (bloquea todas las historias)

### Dominio

- [X] T002 [P] Test table-driven de `NewOrderReference` (código corto completado con ceros, fecha AAMMDD, sufijo de 6 del alfabeto, código inválido rechazado, generador inyectado que repite → sufijos distintos en llamadas sucesivas), `ParseOrderReference` (minúsculas, espacios alrededor y en medio, 17/19 caracteres, `O`/`I`/`L`/`0`/`1` en el sufijo, letras en la fecha), `ParseReferenceSuffix`, `ValidBranchCode` (`cen`→`CEN`, `ce-n`, `AB`, `ABCDEFG`, vacío, `CAFÉ`) y `OrderLabel` (con referencia, sin referencia con número, sin nada → vacío, nunca `#0`, con y sin nombre) en `server/internal/domain/order_reference_test.go`
- [X] T003 Implementar `NewOrderReference`, `ParseOrderReference`, `ParseReferenceSuffix`, `ValidBranchCode`, `OrderLabel` y el alfabeto en `server/internal/domain/order_reference.go`

### Migración

- [X] T004 Test de migración contra base restaurada con dos empresas y una segunda sucursal: códigos derivados del nombre (acentos, choque dentro de la empresa, mismo código permitido en otra empresa), check `{3,6}` rechaza un código de 7 por SQL, update en minúsculas queda en mayúsculas, el código ya se puede cambiar, `headquarters_code('a'|'--'|'ñ'|slug largo)` da 3-6, dos pedidos con `daily_number = 0` en el mismo turno se aceptan, `orders_reference_key` rechaza una referencia repetida en la empresa y la acepta en otra, Down renumera, resiembra `folio_counters` y re-agrega `orders_folio_turno_key`; medir el tiempo de 0138 en `server/internal/integration/migration_0137_test.go`
- [X] T005 Escribir `server/migrations/0137_order_reference.sql` (lock_timeout, columna `reference`, check `not valid`, quitar `orders_folio_turno_key`, `branch_code_from_name`, relleno de códigos con temporales, check `{3,6}`, trigger de update sin inmutabilidad y con `upper`, `headquarters_code` redefinida; Down del plan, punto 3)
- [X] T006 Escribir `server/migrations/0138_order_reference_index.sql` (`NO TRANSACTION`: índice `concurrently` + `add constraint … using index`; Down: `drop constraint`)
- [X] T007 Clasificar `orders.reference` en `noPersonalData` y actualizar el porqué de `branches.code` en `server/internal/integration/respaldo_anonimo_test.go`

### Consultas y creación

- [X] T008 Agregar `reference` + `on conflict on constraint orders_reference_key do nothing` a `CreateOrder`, consulta `OrderBranchCode` (sucursal explícita, la de la caja del turno, o `current_branch_id()`) y `LockSessionFolioNames` en `server/queries/orders.sql`; `make sqlc`
- [X] T009 Test de integración bajo `appRoleStore`: crear pedido de mostrador guarda referencia con el código de su sucursal y la fecha de negocio, `daily_number = 0`, no toca `folio_counters`; dos pedidos concurrentes del mismo turno tienen nombres y referencias distintos; un reenvío con el mismo `client_uuid` sigue siendo idempotente (no se lee como choque); cambiar el código no cambia la referencia de un pedido viejo; `OrderBranchCode` con `inTheThreeCases` (otra empresa, conexión reciclada, sin empresa); con el reloj fijo a la 1:00 y un turno abierto la víspera, la fecha de la referencia es la `business_date` del pedido, en `server/internal/integration/order_reference_test.go`
- [X] T010 Helper `insertWithReference` (lee código, genera, reintenta hasta 5 con `pgx.ErrNoRows`) y su uso en `createInTx`; candado de nombres dentro de `resolverFolio` (después del `for share`, sin turno no se toma); quitar `NextFolioNumber` de `createInTx` en `server/internal/app/orders.go`
- [X] T011 Pasar renglones a pedido nuevo: referencia propia con la sucursal y fecha del origen, sin contador, en `server/internal/app/move_lines.go` (test en T009)
- [X] T012 Aceptar pedido de plataforma: referencia con la sucursal de la tienda, número 0, `turnoYFolio` y `ReclamarPedidosDePlataformaHuerfanos` sin contador, reclamar no cambia la referencia; `PedidoAceptado.Reference`, en `server/internal/app/pedidos_de_plataforma.go` y `server/queries/pedidos_de_plataforma.sql` (test de integración en `order_reference_test.go`)

**Checkpoint**: todo pedido nuevo nace con referencia.

## Phase 3: User Story 1 — El ticket ya no dice cuántos pedidos van (P1) 🎯 MVP

**Goal**: la referencia sustituye al «#N» en todo lo que se ve.

**Independent Test**: dos pedidos seguidos muestran referencias sin «#» en ticket, comanda, tablero y cobro.

### Backend

- [X] T013 [US1] `o.reference` en las lecturas de pedido y tablero, `FindOrderByPlatformRef`; `Reference` en `OrderView`, vista de tablero, vistas de :747/:926/:1012 y conflicto de folio de plataforma con `domain.OrderLabel` en `server/queries/orders.sql` y `server/internal/app/orders.go`
- [X] T014 [P] [US1] `Reference` en `AccountView` en `server/internal/app/accounts.go` (+ consulta que la alimenta)
- [X] T015 [P] [US1] `domain.OrderLabel` en pendientes al cerrar, `PendingOrder`, ventas del turno, pagos devueltos, devoluciones y deudores en `server/internal/app/cash_deps.go`; `NoOwingOrders` en `server/internal/domain/fiado.go`; `o.reference` en `server/queries/cash_sessions.sql` y `server/queries/cash_history.sql`; test de `NoOwingOrders` con referencia en `server/internal/domain/fiado_test.go`
- [X] T016 [P] [US1] `Reference` en `SessionSaleView` y reporte de caja en `server/internal/app/backoffice.go` y `server/internal/app/cash_report.go`
- [X] T017 [P] [US1] Bitácora: `o.reference` en `server/queries/audit.sql` y `orderLabel` con `domain.OrderLabel` en `server/internal/app/audit_read.go` (test existente actualizado)
- [X] T018 [US1] Guardia en Go: test que recorre `server/internal/**/*.go` (sin tests) y truena si una línea arma `#%d`/`"#" +` con `Number`/`DailyNumber` fuera de `domain/order_reference.go` (las plantillas de `mailtpl` no nombran pedidos hoy; si alguna llega a hacerlo, entra a la guardia), en `server/internal/domain/no_order_number_test.go`

### Web

- [X] T019 [US1] `orderRef(o)` (referencia, o `#N` solo con número > 0, nunca `#0`) y `orderRefShort(o)` (6 del final) con su test en `web/src/utils/orderRef.ts` y `web/src/utils/orderRef.test.ts`; `reference?: string | null` en `web/src/types/pos.ts`, `web/src/api/sales.ts`, `web/src/api/backoffice.ts`
- [X] T020 [US1] Guardia estática: `web/src/sin-numero-de-pedido.test.ts` truena con `#${…number|dailyNumber|numero}`, `#{…number…}`, `Pedido #`, `Venta #` o `key={…number}` fuera de `utils/orderRef.ts`
- [X] T021 [P] [US1] Ticket (Maquetas fila «Ticket», B): nombre en su renglón y referencia en renglón propio 16 px centrado; título del documento con la referencia; pre-cuenta sin referencia; `sampleTicketOrder()` con referencia de ejemplo; test en `web/src/utils/printReceipt.test.ts`; `web/src/utils/printReceipt.ts`
- [X] T022 [P] [US1] Comanda (Maquetas fila «Ticket»): folio grande = nombre o referencia, `.num` = referencia en negro 800, título con referencia; test en `web/src/utils/printKitchen.test.ts`; `web/src/utils/printKitchen.ts`
- [X] T023 [P] [US1] Tablero (Maquetas fila «Tablero», C): título = nombre o referencia completa; renglón gris con `orderRefShort` (con `title`/`aria-label` completos) solo si hay nombre; también en cerrados; test en `web/src/features/orders/OrdersBoardPage.test.tsx`; `web/src/features/orders/OrdersBoardPage.tsx`
- [X] T024 [P] [US1] Cobro (Maquetas fila «Tablero»): encabezado nombre o referencia, renglón gris con referencia completa solo si hay nombre, toast y aviso de pasar renglones con etiqueta, botón «Cobrar» a secas; test en `web/src/shared/CobrarSheet*.test.tsx`; `web/src/shared/CobrarSheet.tsx`
- [X] T025 [P] [US1] POS: `web/src/features/pos/POSPage.tsx`, `Ticket.tsx`, `cuentaEnPantalla.ts`, `cuentaImpresa.ts` pasan de número a referencia (tests de esos archivos actualizados)
- [X] T026 [P] [US1] `web/src/features/orders/CancelPendingSheet.tsx`, `web/src/features/orders/DevolucionSheet.tsx`, `web/src/shared/entrantes/ColumnaPorAceptar.tsx` (ramifica por `reference`) con etiqueta; tests actualizados
- [X] T027 [P] [US1] Corte y reporte de caja: `web/src/features/caja/turno.tsx` (`key={o.id}`, nombre truncable y referencia aparte sin encoger) y `web/src/features/caja/reporte.tsx` (referencia en la celda, nombre en renglón `xs`); tests actualizados
- [X] T028 [P] [US1] Ventas: celda «Folio» con nombre y referencia, columna sin orden (`Table.ColumnHeader`), comentario viejo borrado; detalle con la referencia en su renglón bajo el título, en `web/src/features/sales/SalesPage.tsx` y `web/src/features/sales/SaleDetailDialog.tsx`; tests actualizados

**Checkpoint**: US1 completa; `bun run vitest run` y `go test ./...` verdes.

## Phase 4: User Story 2 — Encontrar un pedido por su referencia (P1)

**Independent Test**: buscar la referencia en minúsculas en Ventas encuentra el pedido; `#12` encuentra uno viejo del periodo; `K7M3PX` encuentra el del periodo.

- [X] T029 [US2] `SalesFilter` decide por forma (referencia → sufijo de 6 → número 1-5 dígitos → folio de plataforma), test table-driven en `server/internal/domain/sales_test.go`; `server/internal/domain/sales.go`
- [X] T030 [US2] `FindSaleByReference`, `FindSalesByReferenceSuffix`, `FindSalesByLegacyNumber`; `o.reference` en las listas; `sort=folio` ordena por `opened_at`, en `server/queries/sales.sql`; `make sqlc`
- [X] T031 [US2] Test de integración `inTheThreeCases` bajo `appRoleStore` de las tres búsquedas (otra empresa no aparece) en `server/internal/integration/order_reference_test.go`
- [X] T032 [US2] `buscarPorFolio` usa la decisión del dominio en `server/internal/app/sales.go`
- [X] T033 [P] [US2] Buscador de Ventas «Referencia o folio de plataforma», `minW` 200 px, en `web/src/features/sales/SalesPage.tsx`; test
- [X] T034 [P] [US2] «Todas las cuentas» y «Pasar a otro pedido»: filtro *contiene* sobre la referencia normalizada desde 3 caracteres (y número viejo), sin repetir la referencia en el hint, en `web/src/features/pos/TodasLasCuentasSheet.tsx` y `web/src/shared/cobro/MoveToOrder.tsx`; tests

## Phase 5: User Story 3 — Configurar el código de cada sucursal (P2)

**Independent Test**: cambiar el código a `cen` guarda `CEN`; el siguiente pedido empieza por `CEN000`; uno viejo conserva el suyo.

- [X] T035 [US3] `ListBranches` y `SetBranchCode` en `server/queries/branches.sql`; `CreateCompany` con `branch_code_from_name` en `server/queries/companies.sql`; `make sqlc`
- [X] T036 [US3] Test de integración `inTheThreeCases` bajo `appRoleStore`: listar, cambiar, 400 forma, 409 repetido en la empresa, permitido en otra, 404 sucursal ajena; empresa nueva nace con código válido, en `server/internal/integration/branches_code_test.go`
- [X] T037 [US3] `BranchesService` (`List`, `SetCode` con `ValidBranchCode`, 23505 → `ErrConflict`) en `server/internal/app/branches.go`
- [X] T038 [US3] Handlers `GET /branches` y `PATCH /branches/{id}/code` con `RequirePermission(business.configure)` en `server/internal/httpapi/handlers_branches.go`, `server/internal/httpapi/router.go`; test de handler (400 cuerpo malformado, 403 sin permiso)
- [X] T039 [US3] Sección «Sucursales» (Maquetas fila «Sucursales», B): renglón por sucursal y diálogo «Cambiar» con referencia de ejemplo en vivo y mensajes del servidor, en `web/src/features/admin/settings/BranchCodesSection.tsx`, `web/src/features/admin/BusinessSettingsPage.tsx`, `web/src/api/admin.ts`; test `BranchCodesSection.test.tsx` y revisar `SettingsLayout` tests

## Phase 6: User Story 4 — MCP y reportes (P3)

- [X] T040 [US4] Test de una herramienta MCP de pedidos que devuelve `reference` en `server/internal/httpapi/mcp_*_test.go` (sin cambio de código esperado)

## Phase 7: Polish

- [X] T041 Actualizar tests y e2e que afirmaban `#N` (`web/e2e/fecha-y-folio.spec.ts` y los que use la suite): la fecha de la referencia es la fecha de negocio
- [X] T042 [P] Anotar la regla en `docs/mecanica/catalogo-y-sucursales.md` (referencia, código editable, `folio_counters` a borrar después)
- [X] T043 `cd server && go build ./... && go test ./...`, `make test-integration`, `cd web && bun run lint && bun run vitest run && bun run build`
- [X] T044 Recorrido (e2e `referencia-de-pedido.spec.ts` a 1280×854 y, en R4, a 1024×600: la referencia no se recorta en tablero, cuenta ni Ajustes y los botones del diálogo miden 44 px; 2K solo en maquetas) con usuario nuevo a 1280×854 y 2K contra el `make start` del worktree (quickstart 4-7), cerrar los pedidos de prueba
- [X] T045 `make ci-local` verde

## Dependencies

- Phase 2 bloquea todo. T003 antes de T010-T018. T005/T006 antes de T008 (sqlc lee migraciones).
- US1 y US2 dependen de Phase 2; US2 depende de T019 para el front. US3 depende de T005 (check y trigger).
- US4 depende de T013.

## Parallel Example

```text
T014, T015, T016, T017 (archivos distintos del servidor) a la vez.
T021-T028 (archivos distintos del front) a la vez después de T019.
```

## Implementation Strategy

MVP = Phase 2 + US1. Luego US2, US3, US4 y Polish. Todo va en una sola subida (la migración y el
código que la usa); `folio_counters`/`order_counters` se borran en una subida posterior.
