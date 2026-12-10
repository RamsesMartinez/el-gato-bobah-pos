# Implementation Plan: Catálogo de sonidos para el aviso de pedido entrante

**Branch**: `112-catalogo-de-sonidos` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/112-catalogo-de-sonidos/spec.md`

## Summary

La alarma de la spec 093 deja de tener un solo timbre fijo: cada empresa elige un sonido base, uno
por plataforma («Igual que el base» por omisión), cada cuánto se repite (2–15 s) y el volumen
(25–100 %). Los sonidos se generan en el código (cero archivos de audio). Se guarda en columnas
nuevas de `business_settings` y `delivery_platforms` (migración 0146), se lee y se escribe por
`/orders/incoming/sound`, y la pantalla es una sección nueva de Ajustes → Negocio. Sin configurar,
suena exactamente como hoy.

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query, Web Audio API

**Storage**: PostgreSQL — 3 columnas en `business_settings`, 1 en `delivery_platforms` (0146)

**Testing**: `go test` (domain, httpapi), integración contra Postgres (`make test-integration`), vitest

**Target Platform**: tabletas Android/iPad con Chromium/Safari; servidor Linux

**Project Type**: web (server/ + web/)

**Performance Goals**: el ajuste nuevo llega a una tableta que ya suena en ≤ 15 s (sondeo existente)

**Constraints**: 0 bytes de audio descargados; búfer en bucle (no temporizadores); 1280×854 y 1024×600

**Scale/Scope**: 6 sonidos, 1 sección de ajustes, 2 endpoints, 1 campo nuevo en pendientes

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Capas | `domain/incoming_sound.go` (catálogo y validación, puro) → `app/incoming_sound.go` (servicio, tx + bitácora) → `httpapi` (handler fino) → `queries/incoming_sound.sql` (sqlc). La elección del sonido por pendientes y la generación de muestras son funciones puras del front. |
| II. Errores | `domain.ErrValidation` envuelto con `%w`; mapeo solo en `httpapi.Error`. |
| III. Dinero | No aplica. |
| IV. TDD | Primero: tabla de validación en `domain`; equivalencia muestra por muestra del timbre por omisión; elección de sonido con dos plataformas; alarma que cambia de búfer sin encimar; integración con `inTheThreeCases` y prueba de la migración. |
| IV. Migración tolerante | Solo agrega columnas con default/nulables; la API anterior no las ve. Sin `rename` ni `drop`. |
| IV. RLS | Las dos tablas ya tienen RLS; la consulta nueva y el `update` por plataforma se prueban bajo `appRoleStore` en los tres casos. Una plataforma de otra empresa da 0 filas → 400. |
| V. Seguridad | `RequirePermission(business.configure)` para escribir; `RequireAnyPermission(orders.accept_incoming, business.configure)` para leer. Valores fuera de lista → 400 (no default silencioso). |
| VI. YAGNI | Sin tabla nueva, sin evento nuevo, sin permiso nuevo, sin archivos de audio. |
| VII. Idioma | ids en inglés (`chime`, `incoming_sound`), texto en español. |
| VIII. Puertas | Por empresa; por sucursal se agrega después al mismo costo (research R2). No cierra ninguna puerta de la tabla. |
| Tableta | `Picker` y botones ≥ 44 px; nada de `<select>` ni `<input type=range>`; mismo estilo de las secciones de Negocio. |

Gate: pasa, sin violaciones.

## Pantallas y maquetas

**Una pantalla cambiada**: Ajustes → Negocio gana una sección «Aviso de pedidos» en su lista de
secciones (`SettingsLayout`), con permiso `business.configure` (el de la página). Contenido:

- Sonido base: elegir de la lista y escucharlo.
- Una fila por plataforma con tienda conectada: «Igual que el base» o un sonido, y escucharlo.
- Se repite cada: 2, 3, 5, 10 o 15 s.
- Volumen: Máximo, 75 %, 50 %, 25 %; con aviso a la vista si no está al máximo.

**Opción elegida (C, el dueño, 2026-12-10)**: arriba, pestañas «Base», y una por plataforma con
tienda conectada, cada una con el nombre de lo que tiene elegido en un renglón chico. Abajo, los
sonidos como tarjetas de 52 px en dos columnas, cada una con su botón ▷ «Escuchar» al lado (52×52);
la elegida lleva ✓. En una pestaña de plataforma, la primera tarjeta, a todo el ancho, es «Igual que
el base». Debajo, dos `Picker`: «Se repite» (Cada 2/3/5/10/15 s) y «Volumen» (Máximo, 75 %, 50 %,
25 %), y bajo el volumen, si no es el máximo, «El aviso suena al N % del volumen de la tableta.»
Cada toque guarda al instante (como Asistencia), sin botón «Guardar».

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Ajustes → Negocio → Aviso de pedidos | [A, B, C](https://claude.ai/artifact/5F8Ryo3uMoWaJfKdhw9zCc) | C | Se escucha y se elige en la misma tarjeta, sin abrir una lista por prueba; es la única que cabe completa a 1024×600 (21 de 21 controles) |

## Project Structure

### Documentation (this feature)

```text
specs/112-catalogo-de-sonidos/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/incoming-sound.md
└── tasks.md
```

### Source Code

```text
server/
├── migrations/0146_incoming_sound.sql
├── queries/incoming_sound.sql                  # Get/Set ajustes, plataformas con tienda, set por plataforma
├── queries/pedidos_de_plataforma.sql           # ListPendingIncomingOrders + p.incoming_sound
├── internal/domain/incoming_sound.go(+_test)   # catálogo, listas, Validate
├── internal/domain/incoming.go                 # IncomingOrder.Sound
├── internal/app/incoming_sound.go              # IncomingSoundService (Settings, SetSettings + bitácora)
├── internal/app/incoming_orders.go, pedidos_de_plataforma.go  # pasar el sonido al pendiente
├── internal/httpapi/handlers_incoming_sound.go + router.go
└── internal/integration/incoming_sound_test.go # migración, GRANT/RLS inTheThreeCases, validación, respaldo anónimo
web/src/
├── shared/entrantes/sonidos.ts(+test)          # catálogo, generación de muestras, licencia en el encabezado
├── shared/entrantes/alarma.ts(+test)           # configurar(ajuste), probar(ajuste)
├── shared/entrantes/AlertaDeEntrantes.tsx(+test)  # lee el ajuste y elige el sonido
├── api/sonidoDeEntrantes.ts, api/pedidosEntrantes.ts (campo sound)
└── features/admin/settings/AvisoDePedidosSection.tsx(+test), BusinessSettingsPage.tsx
docs/mecanica/plataformas.md                    # renglón de la spec 112 (reemplaza el de «siempre al máximo»)
```

**Structure Decision**: web application existente (server/ + web/), sin módulos nuevos.

## Complexity Tracking

Sin violaciones que justificar.

## Revisión de arquitectura (2026-12-10)

`db-architect` y `tablet-ui-reviewer`: aprobado, sin críticos ni altos. Lo que se incorpora:

| Hallazgo | Cómo queda |
|---|---|
| El `update` de `business_settings` sin fila responde 200 sin guardar | `:execrows`; 0 filas → `ErrValidation` («primero captura los datos del negocio»), como Asistencia. Con test |
| `delivery_platforms.id` es smallint: un id de 40000 daría 500 | El servicio rechaza un id fuera de int16 con `ErrValidation` antes de llegar a pgx. Con test |
| Respaldo anónimo | `business_settings.incoming_sound` y `delivery_platforms.incoming_sound` a `noPersonalData` |
| Pestañas con `role="tab"` sin `tabpanel` | Grupo de botones con `aria-pressed` (`role="group"`, «Aviso para»), como `AddLineSheet` |
| Muchas plataformas parten la fila de pestañas | `flexWrap="nowrap"` + `overflowX="auto"` |
| La tarjeta elegida solo tiene ✓ | `aria-pressed` en cada tarjeta y en «Igual que el base» |
| ▷ solo cambia de ícono al sonar | `aria-label` «Escuchar {sonido}» / «Sonando {sonido}»; suena al volumen elegido |
| Guardado al instante sin aviso de fallo | La selección se pinta con lo que responde el servidor; un fallo muestra `role="alert"` y deja lo guardado |
| Relleno | `p={5}`, como `VentaEnWebSection` |
