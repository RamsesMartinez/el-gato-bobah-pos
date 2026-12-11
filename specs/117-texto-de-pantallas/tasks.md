# Tasks: Quitar el exceso de texto de las pantallas

**Input**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [quickstart.md](quickstart.md)

**Tests**: TDD (constitución IV). Cada tarea de pantalla empieza por su test, que se ve en rojo
por la razón que nombra («el subtítulo sigue», «hay dos avisos», «la ayuda se ve sin abrir el (i)»),
y luego el cambio. Los tests que buscaban el texto viejo se actualizan en la misma tarea.

**Maquetas**: ninguna fila; el plan no cambia disposición (sección «Pantallas y maquetas»).

Rutas relativas a `web/src/`.

## Phase 1: Setup

- [X] T001 Recorrido a 1024×600 de todas las pantallas con capturas en `web/test-results/recorrido-117/` (FR-001; resultado en plan.md y research.md)
- [X] T002 Regla en la constitución 1.33.0 y en `.claude/agents/tablet-ui-reviewer.md` y `.codex/agents/tablet-ui-reviewer.toml` (FR-009, US3)

## Phase 2: Foundational

- [X] T003 Test de `components/LabelWithInfo.test.tsx`: la ayuda no se ve hasta tocar el (i) y se vuelve a esconder
- [X] T004 `components/LabelWithInfo.tsx`: título + `InfoButton` (aria-label en pregunta) + texto desplegable

## Phase 3: User Story 1 — Plataformas (P1) 🎯 MVP

**Goal**: Plataformas sin subtítulos bajo controles y con a lo más un aviso por hoja.

**Independent Test**: `bun run vitest run src/features/plataformas src/shared/tienda-plataforma src/shared/entrantes src/features/admin/Emparejar*` en verde, y la hoja «En Uber Eats» a 1024×600 con dos renglones de interruptor y un solo aviso.

- [X] T005 [US1] Hoja «En Uber Eats» en `features/plataformas/IntegracionDeTienda.tsx` (+ `.test.tsx`): sin hora de consulta, interruptores sin subtítulo, (i) en «Avisos de entrega», un aviso por prioridad sin permiso › otro sistema › aceptar primero, confirmación de apagar acortada
- [X] T006 [P] [US1] Bloque de tienda en `shared/tienda-plataforma/BloqueDeTienda.tsx` y `textos.ts` (+ `tiendaDePlataforma.test.tsx`): «Abierta», mensaje de reabrir bloqueado en una línea
- [X] T007 [P] [US1] Resumen en `features/plataformas/ResumenPage.tsx` (+ test): sin título «En Uber Eats» en el recuadro, «{X} se lleva a mano»
- [X] T008 [P] [US1] Conexión en `features/plataformas/ConexionPage.tsx` y `conexion.tsx` (+ tests): «{X} se lleva a mano», quitar la nota de autorizar en DiDi, «La llave actual sigue sirviendo…» detrás del (i)
- [X] T009 [P] [US1] Menú y precios en `features/plataformas/MenuDePlataformaPage.tsx` y `MenuYPreciosPage.tsx` (+ tests): nota de «Solo en un lado» al (i), sin título «Precios de {tienda}», sin «Se copian al leer…»
- [X] T010 [P] [US1] Liquidaciones en `shared/LiquidacionSheet.tsx` (+ test): sin «Copia los importes…»
- [X] T011 [P] [US1] Regreso de Uber en `features/plataformas/RegresoDeUberPage.tsx` (+ test): párrafo y confirmación acortados
- [X] T012 [P] [US1] Emparejar en `features/admin/EmparejarPage.tsx` (+ test): sin «Al confirmar pasa sola a la siguiente.»
- [X] T013 [P] [US1] Pedidos por aceptar en `shared/entrantes/ColumnaPorAceptar.tsx` (+ test): aviso de aceptado sin «Ya está en cocina.»

## Phase 4: User Story 2 — Impresión y Negocio (P2)

**Goal**: las dos pantallas con más texto sobrante con la regla aplicada.

**Independent Test**: `bun run vitest run src/features/admin src/shared` en verde; a 1024×600 ninguna tarjeta de Impresión ni de Negocio con frase gris bajo el título.

- [ ] T014 [P] [US2] Impresión en `features/admin/PrintSettingsPage.tsx` (+ test): lo de la tabla del plan; (?) de impresión directa a 44 px; `Switch` → `Interruptor` centrados
- [ ] T015 [US2] Negocio en `features/admin/BusinessSettingsPage.tsx` (+ test): Identidad con (i) y aviso de una línea al cambiar el código; Zona horaria, Nombres de los pedidos, Entregados, Costo de envío y Contar sin ver con (i); pista de Caja acortada
- [ ] T016 [P] [US2] Secciones de Negocio (+ sus tests): `shared/pwa/InstallAppSection.tsx`, `shared/CobrarSinAbrirCaja.tsx`, `features/admin/settings/BranchCodesSection.tsx`, `features/admin/CostSettingsSection.tsx`, `features/admin/InventorySettingsSection.tsx`, `features/admin/WarehousesSettings.tsx`, `features/admin/CountLimitsSettings.tsx`

## Phase 5: Polish

- [ ] T017 Lo que queda fuera del PR, listado en #466 con pantalla, texto y propuesta (FR-005, SC-003), marcando lo que cambia disposición
- [ ] T018 `bun run lint`, `bun run vitest run`, `bun run build` en verde
- [ ] T019 `/revision-de-codigo` y lo que encuentre, con su test
- [ ] T020 Prueba con usuario nuevo a 1024×600 contra el `make start` del worktree, datos restaurados; capturas en `web/test-results/` (SC-004)

## Dependencies

- T003–T004 antes de las tareas que usan `LabelWithInfo` (T005, T008, T009, T014–T016).
- US1 y US2 son independientes entre sí; T017–T020 al final.

## Parallel

Dentro de US1, T006–T013 tocan archivos distintos. Dentro de US2, T014 y T016 en paralelo; T015
comparte página con T016 solo por import.

## Implementation Strategy

MVP = US1 (Plataformas, el caso que señaló el dueño). Luego US2. US3 ya quedó en T002.
