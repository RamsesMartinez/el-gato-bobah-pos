# Tasks: Catálogo de sonidos para el aviso de pedido entrante

**Input**: [plan.md](plan.md), [spec.md](spec.md), [data-model.md](data-model.md),
[contracts/incoming-sound.md](contracts/incoming-sound.md), [research.md](research.md)

**TDD** (constitución IV): en cada tarea de código, el test va antes y se ve fallar.

## Phase 1: Setup

- [X] T001 Confirmar el número de migración libre en `origin/develop` (0146 si la 0145 es del arreglo paralelo) y usarlo en `server/migrations/0146_incoming_sound.sql` y en la constante del test

## Phase 2: Foundational (bloquea las tres historias)

- [X] T002 [P] Test de tabla de `IncomingSoundSettings.Validate` y del ajuste por omisión en `server/internal/domain/incoming_sound_test.go` (FR-003, FR-004, FR-005, FR-010)
- [X] T003 Catálogo, listas cerradas, `DefaultIncomingSound` y `Validate` en `server/internal/domain/incoming_sound.go`
- [X] T004 Test de integración de la migración sobre respaldo real con dos empresas (defaults del aviso de hoy, checks de rango, Down y Up de nuevo) en `server/internal/integration/incoming_sound_test.go`
- [X] T005 Migración `server/migrations/0146_incoming_sound.sql` (data-model.md): solo agrega columnas
- [X] T006 `business_settings.incoming_sound` y `delivery_platforms.incoming_sound` a `noPersonalData` en `server/internal/integration/respaldo_anonimo_test.go`
- [X] T007 [P] Test del generador de muestras: el ajuste por omisión reproduce el timbre de la spec 093 muestra por muestra, el intervalo fija el largo del búfer, el volumen escala la amplitud y ninguna muestra pasa de ±0.97; id desconocido → timbre, en `web/src/shared/entrantes/sonidos.test.ts` (FR-001, FR-005, SC-001)
- [X] T008 Catálogo de 6 sonidos generados en código con su licencia en el encabezado, en `web/src/shared/entrantes/sonidos.ts` (FR-001, FR-013, FR-014)

## Phase 3: US1 — Elegir el sonido, escuchándolo antes (P1)

**Independent test**: con `business.configure`, escuchar dos sonidos, elegir uno y dejar un pendiente: suena el elegido.

- [X] T009 [US1] Consultas `GetIncomingSoundSettings`, `ListIncomingSoundPlatforms`, `SetIncomingSoundSettings` (`:execrows`), `SetPlatformIncomingSound` (`:execrows`) en `server/queries/incoming_sound.sql`; `make sqlc`
- [X] T010 [US1] Tests de integración del servicio en `server/internal/integration/incoming_sound_test.go`: GET sin configurar = defaults con `platforms: []` en JSON crudo; PUT guarda y queda en bitácora; PUT con valores fuera de lista → `ErrValidation` sin cambios; empresa sin fila → `ErrValidation`; plataforma de otra empresa o id fuera de int16 → `ErrValidation` sin guardar nada; aislamiento con `inTheThreeCases` bajo `appRoleStore` (FR-006, FR-010, FR-015)
- [X] T011 [US1] `IncomingSoundService` (`Settings`, `SetSettings` en una tx con `auditEntity("incoming_sound.settings_changed")`) en `server/internal/app/incoming_sound.go`
- [X] T012 [US1] Test de rutas y permisos (GET con `orders.accept_incoming` o `business.configure`; PUT solo con `business.configure`) en `server/internal/httpapi/handlers_incoming_sound_test.go` (FR-009)
- [X] T013 [US1] Handlers finos `IncomingSound`/`SetIncomingSound` en `server/internal/httpapi/handlers_incoming_sound.go`, cableado en `server/internal/httpapi/router.go`, `handlers.go` y `server/cmd/api` 
- [X] T014 [P] [US1] Cliente `web/src/api/sonidoDeEntrantes.ts` (contrato)
- [X] T015 [US1] Tests de la alarma: `configurar` cambia el búfer sin encimar dos fuentes ni callar; `probar` suena una vez sin bucle y no apaga la alarma; ajuste igual no reinicia la fuente, en `web/src/shared/entrantes/alarma.test.ts` (FR-008, FR-012)
- [X] T016 [US1] `configurar(ajuste)` y `probar(ajuste)` en `web/src/shared/entrantes/alarma.ts`
- [X] T017 [US1] Test de la sección (maqueta C, fila «Maquetas» de plan.md): pestaña Base con 6 tarjetas y su ▷ con `aria-label`, `aria-pressed` en la elegida, un toque guarda, un fallo muestra alerta y deja lo guardado, ningún `<select>` ni `input[type=range]`, en `web/src/features/admin/settings/AvisoDePedidosSection.test.tsx`
- [X] T018 [US1] `AvisoDePedidosSection` (maqueta C) en `web/src/features/admin/settings/AvisoDePedidosSection.tsx` y su entrada en `BusinessSettingsPage.tsx`

## Phase 4: US2 — Un sonido por plataforma (P1)

**Independent test**: una plataforma con sonido propio y un pendiente de ella: suena el suyo; con dos plataformas distintas, el base.

- [X] T019 [US2] Test (integración) de que `GET /orders/incoming` trae `sound` de la plataforma y lo omite con «Igual que el base», en `server/internal/integration/incoming_sound_test.go`
- [X] T020 [US2] `p.incoming_sound` en `ListPendingIncomingOrders` (`server/queries/pedidos_de_plataforma.sql`), `PedidoPendiente.Sound`, `domain.IncomingOrder.Sound` (`omitempty`) y `app/incoming_orders.go`
- [X] T021 [P] [US2] Test de `sonidoQueToca(pedidos, base)`: una plataforma → la suya; varias con el mismo → ése; distintas → el base; sin propio → el base; lista vacía → el base, en `web/src/shared/entrantes/sonidos.test.ts` (FR-007)
- [X] T022 [US2] `sonidoQueToca` en `web/src/shared/entrantes/sonidos.ts`, campo `sound` en `web/src/api/pedidosEntrantes.ts`
- [X] T023 [US2] Test de `AlertaDeEntrantes`: con ajuste y pendientes, llama `configurar` con el sonido que toca; sin ajuste (error de red) usa el por omisión, en `web/src/shared/entrantes/AlertaDeEntrantes.test.tsx`
- [X] T024 [US2] `AlertaDeEntrantes` lee el ajuste (mismo sondeo de 15 s) y configura la alarma, en `web/src/shared/entrantes/AlertaDeEntrantes.tsx`
- [X] T025 [US2] Pestañas por plataforma con «Igual que el base» en `AvisoDePedidosSection.tsx` (+ su test)

## Phase 5: US3 — Cada cuánto y volumen (P2)

**Independent test**: «cada 10 s» y 50 %: el búfer dura 10 s y la amplitud es la mitad; la sección avisa que no está al máximo.

- [X] T026 [US3] Test: `Picker` «Se repite» y «Volumen» con solo las opciones de la lista, aviso «El aviso suena al N % del volumen de la tableta.» si no es máximo, en `AvisoDePedidosSection.test.tsx` (FR-011)
- [X] T027 [US3] Los dos `Picker` y el aviso en `AvisoDePedidosSection.tsx`

## Phase 6: Polish

- [X] T028 Renglón de la spec 112 en `docs/mecanica/plataformas.md` (reemplaza «siempre al máximo» de la 107)
- [X] T029 `/revision-de-codigo` sobre el diff; cada hallazgo se corrige con su test. Corregido: lectura en vuelo que pisaba lo guardado (cancelQueries), la pantalla mandaba la lista vieja de plataformas (ahora solo la que cambia; el servidor conserva las demás), pestaña huérfana, «Sonando» sin sonar, «Escuchar» mudo en iOS tras una llamada, tope de 50 plataformas, nombres en inglés. Cada uno con su test
- [X] T030 `make db-restaurar` y prueba con usuario nuevo a 1024×600 contra el `make start` del worktree (capturas solo en `test-results/`); lo observado se anota aquí
  - Llegó en 3 toques (Ajustes → Negocio → Aviso de pedidos) tras 3 caminos equivocados (campana de avisos, Plataformas, Interfaz/Impresión). Escuchar, elegir, cada 5 s y 75 %: 7 toques; quedó guardado tras recargar. La sección cabe sin desplazar a 1024×600 (último control en y≈530 con la nota de volumen).
  - El respaldo restaurado no tiene tiendas conectadas: no aparecieron pestañas de plataforma y nada lo explicaba → se agregó «Cuando conectes una tienda…» con su test. La nota de volumen en naranja se leía como error → va en gris.
  - No verificado en pantalla: las pestañas por plataforma con una tienda conectada (cubiertas por las pruebas del componente y de integración) y que el sonido se oiga (Chromium sin audio).
- [X] T031 Gates: `go build ./... && go test ./...`, `make test-integration`, `bun run lint`, `bun run vitest run`, `bun run build`; luego `make ci-local`

## Dependencies

- Phase 2 bloquea todo. US1 antes que US2 (US2 usa el servicio, la sección y la alarma de US1). US3 solo depende de US1.
- Dentro de cada fase, el test antes que su implementación.

## Parallel

- T002 ∥ T007 (Go y web), T014 ∥ T009–T013, T021 ∥ T019–T020.

## MVP

US1 (sonido base elegible y escuchable). US2 completa el pedido del dueño; US3 es afinar.
