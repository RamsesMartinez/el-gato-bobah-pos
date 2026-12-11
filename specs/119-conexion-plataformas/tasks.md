# Tasks: Conexión de plataformas que se entiende sin contexto

**Input**: [spec.md](spec.md), [plan.md](plan.md), [research.md](research.md), [quickstart.md](quickstart.md)

**Tests**: TDD obligatorio (constitución IV). Cada tarea de test va antes de su implementación y se ve en rojo.

Pantalla: implementa la fila «Plataformas › Conexión · A · Dos paneles» de la sección Maquetas de [plan.md](plan.md).

## Phase 1: Setup

Sin tareas: no hay dependencias, esquema ni configuración nuevos.

## Phase 2: Foundational

- [X] T001 Pasar `PlatformConnection` y `LlaveDePedidos` a `useQuery` con llaves compartidas (`['platform-credentials', id]`, `['platform-signing-key', id]`) para que el panel lea el mismo estado sin pedirlo dos veces; al guardar, invalidar la llave en vez de remontar con `refreshKey`, en web/src/features/plataformas/conexion.tsx y web/src/features/plataformas/ConexionPage.tsx

## Phase 3: User Story 4 - Los avisos de entrega sobreviven a apagar y encender (P1)

**Independent test**: `go test ./internal/uber/ -run UpdateIntegration`.

- [X] T002 [US4] Test en rojo: encender desde apagado sin pedir avisos manda `delivery_status_webhooks.is_enabled=true` conservando las demás llaves del bloque; encender pidiendo avisos apagados gana lo pedido; tienda encendida sin `webhooks_version` no fuerza los avisos, en server/internal/uber/integration_test.go
- [X] T003 [US4] Implementar en `UpdateIntegration`: al encender desde apagado y con `deliveryNotices == nil`, pedir los avisos encendidos (comentario con el porqué medido en #471), en server/internal/uber/integration.go

## Phase 4: User Story 5 - Nada de «otro sistema» falso (P1)

**Independent test**: vitest de `IntegracionDeTienda` y `go test ./internal/uber/`.

- [X] T004 [P] [US5] Test en rojo: con aceptación manual y sin el dato de quién recibe, la hoja no dice «otro sistema» y sí el aviso de la tableta, en web/src/features/plataformas/IntegracionDeTienda.test.tsx
- [X] T005 [US5] Quitar `OrderManager` del dominio, de la lectura de Uber y del doble de pruebas (server/internal/domain/platform_integration.go, server/internal/uber/integration.go, server/internal/uber/integration_test.go, server/internal/app/uber_integration.go); quitar `orderManager` del tipo y el aviso (web/src/api/integracionUber.ts, web/src/features/plataformas/IntegracionDeTienda.tsx)

## Phase 5: User Story 1 - Entender de un vistazo si la plataforma está lista (P1)

**Independent test**: vitest de `ConexionPage`; recorrido a 1280×854.

- [X] T006 [US1] Tests en rojo en web/src/features/plataformas/ConexionPage.test.tsx: panel «Acceso a Uber Eats» con «Credenciales de la app» y «Llave de pedidos» y estado de conjunto («Listo» / «Falta»); lo que falta lleva el control sólido; DiDi con un solo renglón y el secreto anterior dentro del panel a media rotación; sin permiso, un solo aviso y ningún «Cambiar»; Rappi y plataformas no conectables sin panel de acceso. Ajustar los textos de los tests existentes.
- [X] T007 [US1] Renglones del panel: `PlatformConnection` → «Credenciales de la app · Guardadas/Faltan/Hay que volver a capturarlas», (i) que abre la ayuda de hoy, «Cambiar»/«Conectar»/«Volver a capturar»; `LlaveDePedidos` → «Llave de pedidos · Guardada/Falta/Hay que volver a ponerla», «Cambiar»/«Poner»; sin el «Pídele a…» por renglón; (i) de 44 px que abre la ayuda en diálogo; la llave visible también sin tiendas en Uber, en web/src/features/plataformas/conexion.tsx
- [X] T008 [US1] Panel «Acceso a {plataforma}» (`bg.muted`, `l3`) con encabezado e insignia de conjunto y el aviso único sin permiso, en web/src/features/plataformas/ConexionPage.tsx

## Phase 6: User Story 2 - Saber qué hace cada acción de una tienda (P1)

**Independent test**: vitest de `ConexionPage`.

- [X] T009 [US2] Tests en rojo: panel «Tiendas»; «Pedidos y avisos» abre la hoja de la tienda; «Emparejar platillos» lleva a emparejar (Uber y DiDi ligada); «Quitar» en su propia columna fija a la derecha y con su confirmación, en web/src/features/plataformas/ConexionPage.test.tsx
- [X] T010 [US2] Panel «Tiendas» con renglones de 64 px, «Pedidos y avisos» y «Emparejar platillos», en web/src/features/plataformas/ConexionPage.tsx; renombrar «Emparejar» en `DiDiAuthorization`, en web/src/features/plataformas/conexion.tsx

## Phase 7: User Story 3 - Un solo camino para agregar una tienda (P2)

**Independent test**: vitest de `ConexionPage`.

- [X] T011 [US3] Tests en rojo: un solo «Agregar tienda» por pestaña; en Uber abre hoja con «Conectar desde Uber Eats» y «Ya la conectó el soporte de Uber» (que despliega el alta de hoy); en DiDi despliega el alta directo; sin tiendas no hay formulario desplegado, en web/src/features/plataformas/ConexionPage.test.tsx
- [X] T012 [US3] Botón único en el encabezado de «Tiendas», hoja inferior de dos caminos para Uber que cierra con «Cancelar», alta plegada por omisión, en web/src/features/plataformas/ConexionPage.tsx

## Phase 8: Polish

- [X] T013 /revision-de-codigo sobre el diff; cada hallazgo corregido con su test
- [X] T014 Prueba con usuario nuevo a 1280×854 (y 2K) contra el `make start` del worktree: SC-001, SC-002, SC-003, SC-006; capturas solo en test-results/ o el scratchpad
- [ ] T015 `make ci-local` verde; PR a develop

## Dependencies

- T001 antes de T007–T008. US4 y US5 (backend y hoja) son independientes de la pantalla.
- US1 → US2 → US3 tocan el mismo archivo: en orden.
- T004 [P] en paralelo con T002–T003.

## Implementation strategy

MVP: US4 + US5 (defectos de #471). Después la pantalla: US1, US2, US3. Cierre: T013–T015.
