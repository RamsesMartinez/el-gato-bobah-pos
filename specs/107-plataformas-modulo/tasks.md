---
description: "Tareas de Plataformas como módulo propio, precio por tienda y liquidaciones"
---

# Tasks: Plataformas como módulo propio, con precio por tienda y liquidaciones

**Input**: `specs/107-plataformas-modulo/` (plan.md, spec.md, research.md, data-model.md, contracts/api.md, quickstart.md)

**Tests**: TDD obligatorio (constitución IV): cada tarea de código va precedida por su test, que se ve fallar por la razón correcta.

**Capturas**: ninguna tarea guarda capturas en el repo; las e2e escriben en `test-results/`.

## Phase 1: Setup

- [ ] T001 Confirmar número de migración libre (0139 si la 106 no llegó a develop) revisando `server/migrations/` en `origin/develop`; crear `server/migrations/0139_platform_store_prices.sql` vacío con `make migrate-new name=platform_store_prices` y renombrar al número

## Phase 2: Foundational (esquema y regla de precio; bloquea US1 y US3)

- [ ] T002 Test de migración contra respaldo restaurado con dos empresas (`restoredStore`, `migrarAbajoHasta`): relleno solo con UNA tienda candidata (con dos tiendas de la misma plataforma que emparejan el mismo producto NO se copia), `company_id` de cada fila copiada = el de su tienda, opciones igual, filas `manual` no se copian, Down borra tablas y función y deja intacta la tabla por plataforma; tras el Up, las sentencias de la versión anterior (upsert `on conflict (product_id, platform_id)` de captura y de sincronía, y su lectura por plataforma) siguen funcionando (SC-007), en `server/internal/integration/migracion_0139_test.go`
- [ ] T003 Migración 0139: tablas `platform_store_product_prices` y `platform_store_option_prices` (FK compuestas con `company_id` on delete cascade, PK `(connection_id, …)`, índices `(product_id)`/`(modifier_option_id)`, trigger `set_updated_at`, RLS `tenant_isolation` con `nullif`, default de `company_id` con `nullif`, grants a `gatobobah_app`), función `pricing_branch_id(bigint)` (data-model), índice parcial `platform_incoming_orders (company_id, order_id) where order_id is not null`, relleno de una sola tienda candidata, Down; en `server/migrations/0139_platform_store_prices.sql`
- [ ] T004 Verificar que `TestEveryCompanyTableIsIsolated`, `TestEveryCompanyFKIncludesCompanyID`, `TestEveryColumnIsCoveredByTheAnonymousBackup` y `TestEveryGuardedDownHasItsTestCleanup` pasan con las tablas nuevas (`make test-integration -run 'TestEvery'`); ajustar la migración si alguno truena
- [ ] T005 Consultas en `server/queries/platform_prices.sql`: `ListEffectivePlatformProductPrices` / `ListEffectivePlatformOptionPrices` (tienda activa de la plataforma en `pricing_branch_id(company)` con `distinct on … order by c.id` → fila `manual` → nada), `ListStoreProductPrices` / `ListStoreOptionPrices` (por conexión, para la sincronía y la comparación), `SyncStoreProductPrice` / `SyncStoreOptionPrice`, `ListStoreProductPricesWithNames` / `ListStoreOptionPricesWithNames` (para «Menú y precios»); upserts manuales con `source = 'manual', synced_at = null` en el `do update`; borrar `ListProductPlatformPricesOfPlatform`, `ListOptionPlatformPricesOfPlatform`, `SyncProductPlatformPrice`, `SyncOptionPlatformPrice` y `CountConnectionsOfPlatform` si quedan sin consumidor; `make sqlc`

## Phase 3: User Story 1 — cada tienda tiene sus precios (P1) 🎯 MVP

**Independent Test**: dos tiendas de Uber en la misma sucursal; cada lectura copia sus precios; la captura manual cobra el de la tienda; menú = cobro.

- [ ] T006 [P] [US1] Tests de dominio: `PriceSync` ya no recibe número de tiendas; compara contra los precios de ESA tienda; sin cambio y ya de la plataforma no escribe; borrar `ErrSeveralStoresSamePlatform` y su test, en `server/internal/domain/pairing_test.go`
- [ ] T007 [US1] `PriceSync` sin el parámetro y sin el sentinel, en `server/internal/domain/pairing.go`
- [ ] T008 [US1] Tests de integración bajo `appRoleStore` en `server/internal/integration/platform_store_prices_test.go`: (a) dos tiendas de la misma plataforma, cada lectura copia lo suyo y no toca lo de la otra (reemplaza `TestTwoStoresOfTheSamePlatformDoNotCopyPrices`); (b) el mismo producto en las dos tiendas toma la de menor id; (c) tienda inactiva y tienda de otra sucursal no cuentan; (d) sin tienda con precio cae a la fila manual y luego al margen; (e) `MenuService.Build().PlatformPrices/PlatformSynced` y `listaDePreciosQ` dan lo mismo para producto, opción (delta) y margen (SC-002); (f) un pedido manual de plataforma cobra el precio de la tienda; (g) captura a mano rechazada (`ErrPlatformPriceManaged`) si el efectivo viene de tienda, aceptada si no; (h) regresión RA1: fila vieja `source='platform'` sin tienda + captura manual → el efectivo devuelve lo capturado; (i) bitácora `price.synced` lleva `connectionId`; (k) un pedido que entra por API se cobra con lo que manda la plataforma aunque haya precios por tienda distintos (FR-007); (j) `inTheThreeCases` sobre las dos tablas, la consulta efectiva y la lista por tienda; actualizar `TestAGoodReadCopiesThePlatformPriceAndLocksIt` en `server/internal/integration/platform_pairing_test.go` a la tabla por tienda
- [ ] T009 [US1] `syncPrices` escribe por tienda (`ListStore*`, `SyncStore*`), sin contar tiendas, con `connectionId` en la bitácora, en `server/internal/app/pairing.go`
- [ ] T010 [US1] `MenuService.Build` con `ListEffectivePlatform*Prices` en `server/internal/app/menu.go`
- [ ] T011 [US1] `listaDePreciosQ` con `ListEffectivePlatform*Prices` en `server/internal/app/orders.go`
- [ ] T012 [US1] `productManaged`/`optionManaged` por el precio efectivo (con `synced_at`) en `server/internal/app/platform_prices.go`
- [ ] T013 [US1] `catalogoLocal` compara cada tienda contra SU precio (tienda → manual → margen) en `server/internal/app/menus_de_plataforma.go`, con su caso en el test de T008
- [ ] T014 [US1] Test + endpoint `GET /admin/platform-menus/connections/{id}/prices` (arreglos siempre `[]`, 404 ajeno) en `server/internal/app/menus_de_plataforma.go`, `server/internal/httpapi/handlers_menus_plataforma.go`, `server/internal/httpapi/router.go`; test en `server/internal/integration/platform_store_prices_test.go` sobre el JSON crudo

## Phase 4: User Story 2 — módulo con pestañas y chips (P1)

**Independent Test**: a 1280×854 y 1024×600, módulo debajo de Menú, pestaña Uber «2», chips, cambio de tienda; quien solo ve ventas ve solo Liquidaciones.

- [ ] T014b [US2] Test + `branchName` en la lista de conexiones (`ListarConexiones`, su consulta y `ConexionDePlataforma` en `web/src/api/plataformas.ts`) para que Resumen y Conexión digan la sucursal de cada tienda (FR-014), en `server/queries/menus_plataforma.sql`, `server/internal/app/menus_de_plataforma.go` y `server/internal/integration/platform_store_prices_test.go`
- [ ] T015 [P] [US2] Tests de navegación en `web/src/app/nav.test.ts` y `web/src/app/routes.test.ts`: módulo `platforms` debajo de `menu` con 4 secciones; Menú con un solo destino; permisos por sección (`/plataformas/liquidaciones` → `sales.view`, resto → `platforms.configure`); `moduleOf('/plataformas/3/emparejar')` marca Menú y precios; solo `sales.view` → módulo con solo Liquidaciones
- [ ] T016 [US2] `nav.ts` (módulo nuevo, ícono `LuBike`, `ModuleId` `platforms`, alias de Emparejar), `routes.ts` (permisos por sección), `rutas-medidas.ts` (una pantalla por sección) y `server/internal/domain/uso.go` (`pantallasMedibles` y `rolesPorPantalla` de las 4 pantallas nuevas) con su test en `server/internal/domain/uso_test.go`
- [ ] T017 [P] [US2] Test del riel: con los 9 módulos a 1280×854 la lista no desplaza (`scrollHeight <= clientHeight` con alturas de 64 px), en `web/src/app/MenuRail.test.tsx`
- [ ] T018 [US2] Botón del riel angosto a 64 px y comentarios de `AppShell.tsx` actualizados, en `web/src/app/MenuRail.tsx` (RA8)
- [ ] T019 [P] [US2] Tests de `Segmented` con conteo opcional y de las pestañas por plataforma: distintivo con iniciales y colores propios (sin archivo de logo), conteo solo con 2+ tiendas, chips solo con 2+, estado en `?p=&t=` sobrevive a recargar, en `web/src/components/Segmented.test.tsx` y `web/src/features/plataformas/PestanasDePlataforma.test.tsx`
- [ ] T020 [US2] `Segmented` con `count` opcional en `web/src/components/Segmented.tsx`; `web/src/features/plataformas/marca.ts` (fondo, texto y borde por plataforma, dos temas) y `PestanasDePlataforma.tsx` (pestañas + chips, lee/escribe `?p=&t=`) — Maquetas: pestañas A
- [ ] T021 [US2] Rutas en `web/src/App.tsx`: `/plataformas` redirige a la primera sección que la sesión puede abrir; `/plataformas/resumen|menu|liquidaciones|conexion` con `RequirePermission` por sección; `/plataformas/:id/emparejar` se conserva; test en `web/src/app/routes.test.ts`
- [ ] T022 [P] [US2] Tests de Resumen en `web/src/features/plataformas/ResumenPage.test.tsx`: tarjeta por tienda (recibe pedidos, sucursal, sin pareja, menú leído), «sin liquidar de la semana» sale del endpoint de resumen con `preset=week` y la tienda, el acceso a Liquidaciones lleva `?p=&t=&preset=week`, DiDi sin conectar muestra aviso con botón a Conexión, un solo `Page` (cuenta `max-width: 1150px`), ningún texto con «Prueba»
- [ ] T023 [US2] `web/src/features/plataformas/ResumenPage.tsx` y la cáscara común de sección (título + pestañas en un renglón, un solo `Page`) — Maquetas: módulo B, Resumen
- [ ] T024 [P] [US2] Tests de Menú y precios en `web/src/features/plataformas/MenuYPreciosPage.test.tsx`: tienda conectada muestra lectura, diferencias, sin pareja, Emparejar y su lista de precios con candado «Lo pone {plataforma}» y fecha; Rappi muestra buscador, lista acotada en dvh, tocar el precio abre `NumericKeypad`, guardar llama `PUT /platform-prices/product`; un solo `Page`
- [ ] T025 [US2] `MenuDePlataformaPage` recibe la tienda por prop (sin su selector propio) en `web/src/features/admin/MenuDePlataformaPage.tsx` (actualizar su test); `web/src/features/plataformas/MenuYPreciosPage.tsx` y `web/src/api/plataformas.ts` (`preciosDeLaTienda`) — Maquetas: módulo B, Menú y precios
- [ ] T026 [P] [US2] Tests de Conexión en `web/src/features/plataformas/ConexionPage.test.tsx`: solo la plataforma de la pestaña; acceso a la app, llave, lista de tiendas con sucursal y «Recibe pedidos»; alta con la plataforma ya elegida; quitar con `ConfirmSheet` apartado; DiDi conserva autorización; sin «Prueba»/«Pruebas» (incluida la ayuda de credenciales)
- [ ] T027 [US2] Mover `PlatformConnection`, `LlaveDePedidos`, `Alta`, `DiDiAuthorization` a `web/src/features/plataformas/` (sin `Page` propio), `ConexionPage.tsx`, quitar «Pruebas (Testing)»/«de prueba («Prueba»)» de la ayuda; borrar `web/src/features/admin/PlataformasPage.tsx` y mover sus tests vigentes a `ConexionPage.test.tsx` — Maquetas: módulo B, Conexión

## Phase 5: User Story 3 — Liquidaciones (P2)

**Independent Test**: cifras = lista para periodo y plataforma; capturar desde un renglón mueve las cifras.

- [ ] T028 [P] [US3] Tests de dominio de `SettlementsFilter.Validate` (rango de Ventas, `platformId` obligatorio y > 0, `connectionId` opcional > 0, `page ≥ 1`, `pageSize` 1–100, malformado → `ErrValidation`) en `server/internal/domain/settlements_filter_test.go`
- [ ] T029 [US3] `SettlementsFilter` en `server/internal/domain/settlements_filter.go`
- [ ] T030 [US3] Tests de integración en `server/internal/integration/settlements_list_test.go`: `TestLaListaDeLiquidacionesYSuResumenCuentanLosMismosPedidos` (cancelado, reembolsado, fusionado y manual); filtro por tienda deja fuera los manuales; pedido con dos filas en `platform_incoming_orders` no tumba ni duplica la lista; paginación y `total`; resumen sin plataforma igual que antes salvo fusionados; `inTheThreeCases`
- [ ] T031 [US3] Consultas `ListPlatformSettlements`, `CountPlatformSettlements` y `PlatformSettlementSummary` ampliado con el mismo predicado (`sqlc.narg` plataforma/tienda, `merged_into_order_id is null`, `left join lateral … limit 1`, `exists` para tienda) en `server/queries/settlements.sql`; `make sqlc`
- [ ] T032 [US3] `SettlementsService.List` y `Summary` con plataforma/tienda en `server/internal/app/settlements.go`; handler `GET /platform-settlements` y parámetros nuevos del resumen (400 si malformados) en `server/internal/httpapi/handlers_settlements.go`, ruta en `router.go` bajo `PermSalesView`; test de handler en `server/internal/integration/settlements_list_test.go`
- [ ] T033 [P] [US3] Extraer las cifras de plataforma a `web/src/components/CifrasDePlataforma.tsx` (con `InfoButton` para incluye/excluye) y usarlo en `web/src/features/sales/SalesSummaryTiles.tsx`; test en `web/src/components/CifrasDePlataforma.test.tsx`; los tests de Ventas siguen verdes
- [ ] T034 [P] [US3] Tests de Liquidaciones en `web/src/features/plataformas/LiquidacionesPage.test.tsx`: cifras en una fila, periodo con `Picker`, chips de tienda, tabla con estado (Liquidado/Sin liquidar/Sin folio), renglón tocable abre `LiquidacionSheet`, sin permiso de captura no se ofrece capturar, guardar refresca lista y cifras, aviso de que las tiendas no suman «Todas», lista vacía con su mensaje, `?preset=week` aplicado al llegar
- [ ] T035 [US3] `web/src/api/settlements.ts` (`list`, `summary` con plataforma/tienda) y `web/src/features/plataformas/LiquidacionesPage.tsx` con `Page fill`, tabla con `flex=1 minH=0`, paginador al pie — Maquetas: módulo B, Liquidaciones

## Phase 6: User Story 4 — Conexión con varias tiendas (P2)

**Independent Test**: agregar una segunda tienda desde Conexión; aparece en la lista, en el conteo y en los chips.

- [ ] T036 [US4] Test de integración: dar de alta dos tiendas de la misma plataforma ya no deja precios sin copiar (cubierto por T008a) y quitar una tienda borra sus precios por tienda (cascade) sin tocar sus pedidos, en `server/internal/integration/platform_store_prices_test.go`
- [ ] T037 [US4] Prueba de pantalla del flujo de alta de la segunda tienda (conteo «2» y chips en las otras secciones tras el alta) en `web/src/features/plataformas/ConexionPage.test.tsx`

## Phase 7: User Story 5 — timbre al máximo (P2)

- [ ] T038 [P] [US5] Test: el pico de `tonoPorOmision` está entre 0.95 y 1.0 y ninguna muestra rebasa 1.0; el ciclo sigue en bucle, en `web/src/shared/entrantes/alarma.test.ts`
- [ ] T039 [US5] Amplitud constante `AMPLITUD_MAXIMA = 0.97` en `web/src/shared/entrantes/alarma.ts`

## Phase 8: User Story 6 — sin «Pruebas» ni fallas de avisos (P3)

- [ ] T040 [US6] Test que recorre los textos de `web/src/features/plataformas/` y `web/src/shared/entrantes/` y falla si aparece «Prueba»/«Pruebas» o un texto de falla de aviso, en `web/src/features/plataformas/sin-pruebas.test.ts`

## Phase 9: Polish

- [ ] T041 Documentar en `docs/mecanica/plataformas.md`: precio por tienda (tablas, regla, sucursal de precios, relleno, filas `platform` viejas ignoradas y su borrado posterior), liquidaciones (predicado único) y el módulo; quitar el renglón de `several_stores_same_platform`
- [ ] T042 `cd server && go build ./... && go test ./...`; `make test-integration`; `cd web && bun run lint && bun run vitest run && bun run build`
- [ ] T043 `/revision-de-codigo` y corregir lo que encuentre con su test
- [ ] T044 Prueba con usuario nuevo contra el `make start` del worktree con base restaurada (`make db-restaurar`), a 1280×854 y 1024×600, con dos tiendas de Uber; capturas solo en `test-results/`
- [ ] T045 `make ci-local` verde; PR a `develop`, CI verde, merge con develop al día

## Dependencies

- Phase 2 bloquea US1 y US3. US2 depende de T014 (precios de tienda) solo para Menú y precios; el resto de US2 es independiente.
- US3 web (T034–T035) depende de T032. US4 depende de US2 (Conexión). US5 y US6 son independientes.

## Parallel examples

- Tras T005: T006, T015, T017, T019, T028, T038 en paralelo (archivos distintos).
- En US2: T022, T024, T026 (tests) en paralelo.

## Implementation strategy

MVP = Phase 2 + US1 (el defecto de dinero). Después US2 (módulo), US3 (liquidaciones), US4–US6 y Polish. Todo en una sola PR a develop.
