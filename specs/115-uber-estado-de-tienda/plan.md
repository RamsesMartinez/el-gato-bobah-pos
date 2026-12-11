# Implementation Plan: Estado de la tienda de Uber Eats desde el POS

**Branch**: `115-uber-estado-de-tienda` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/115-uber-estado-de-tienda/spec.md`

## Summary

El POS consulta y cambia el estado de cada tienda de Uber Eats conectada: abierta o cerrada (con
motivo y hora de regreso), pausar por una duración cerrada, reabrir, y el tiempo de preparación por
omisión. Son las tres capacidades de tienda que Uber exige para verificar la integración. El estado
**no se guarda**: se le pregunta a Uber al abrir el control, cada 45 s mientras está a la vista y
cuando llega el aviso `store.status.changed`. Las dos escrituras nuevas entran a la lista blanca del
transporte de `internal/uber` como formas exactas. Un permiso nuevo, `platforms.store_pause`
(migración **0147**, solo agrega filas), da pausar y reabrir por herencia a admin, gerente y cajero;
el tiempo de preparación queda en `platforms.configure`. Cada escritura deja su renglón en la
bitácora.

## Technical Context

**Language/Version**: Go 1.27.3 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query. Ninguna nueva.

**Storage**: PostgreSQL. Sin tablas ni columnas nuevas: una migración de datos de catálogo
(permiso) y la bitácora existente.

**Testing**: `go test` (unitarios en `domain` y `uber` con `httptest`), integración con
`appRoleStore` + `inTheThreeCases`, prueba de la 0147 sobre respaldo con dos empresas, vitest en web.

**Target Platform**: API Linux en contenedor; tabletas 1024×600 (Chromium).

**Project Type**: web-service + SPA.

**Performance Goals**: El control se pinta en < 1 s con Uber respondiendo; cada consulta a Uber
acotada a 10 s. El servidor guarda el último estado de cada tienda **15 s en memoria** (se borra al
escribir y al llegar el aviso): varias tabletas en Pedidos consultando cada 45 s no multiplican las
llamadas a Uber, cuyo límite no está documentado.

**Constraints**: Cero escrituras a Uber fuera de las rutas exactas; nada de pruebas contra Uber
(solo `httptest` con cuerpos de la documentación y simulación local).

**Scale/Scope**: 1–3 tiendas de Uber por empresa; 2–4 tabletas consultando cada 45 s.

## Constitution Check

| Principio | Cómo se cumple |
| --- | --- |
| I. Capas | `uber` (HTTP de Uber, sin negocio) → adaptador en `cmd/api` (`uberClient`) traduce errores a sentinels de `domain` → `app.PlatformStoreStatusService` (orquesta, bitácora en tx) → `httpapi` handlers finos. Reglas puras (duraciones, hora de regreso, motivos, tiempo de preparación) en `domain/platform_store_status.go`. |
| II. Errores | Sentinel nuevo en `domain` (`ErrPlatformStoreReopenBlocked`) + los existentes (`ErrPlatformUnavailable`, `ErrCredentialsMissingScopes`, `ErrPlataformaSinCredenciales`); mapeo solo en `httpapi.Error`. ctx propagado; cada llamada a Uber con `context.WithTimeout` 10 s. |
| III. Dinero | No toca dinero. |
| IV. TDD | Tests primero: `domain` table-driven (duraciones, «resto del día» después de 23:30, motivos, 5–180 min), `uber` con `httptest` (cuerpos exactos, mapeo de 200/204, 400 por falla detectada, 403, 5xx), lista blanca (positivos y negativos), integración (permisos, conexión bajo RLS con `inTheThreeCases`, bitácora), migración 0147. |
| IV. Migración tolerante | 0147 solo inserta un permiso y sus filas de herencia; la API anterior ignora un permiso que no conoce. Down con guarda (igual que 0134) y su renglón en `guardedDownCleanup`. |
| V. Seguridad | `RequirePermission` en servidor (`platforms.store_pause`, `platforms.configure`); la conexión se lee bajo RLS (otra empresa → 404); duración y minutos validados antes de hablar con Uber (400); lista blanca exacta en el transporte con test de lo que sigue bloqueado; ningún texto de Uber llega a la pantalla ni al log. |
| VI. YAGNI | Caché de 15 s en memoria del proceso (`ponytail:` con techo: una réplica; con varias, cada una pregunta). Sin tabla de estado (vive en Uber), sin modo «ocupado», sin DiDi, sin ensanchar `PlatformClient`: capacidad opcional por aserción (`StoreStatusManager`), como ya se hace con `StoreAuthorizer`. |
| VII. Idioma | Identificadores en inglés; textos y comentarios en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Un historial del estado de la tienda no se reconstruye, pero nadie lo pide y Uber lo conserva; lo irrecuperable que sí importa —quién pausó y por cuánto— queda en la bitácora. No cierra ninguna puerta de la tabla: el control es por conexión (tienda), no «la» tienda. |
| Tableta | Control en hoja inferior, botones ≥ 44 px, sin `<select>` (el tiempo de preparación va con `Picker` en pasos de 5 min), un solo estilo (componentes de `web/src/components`). |

Sin violaciones: Complexity Tracking vacío.

## Pantallas y maquetas

Una sola pieza de interfaz nueva —el **control de la tienda de Uber**— con la opción **C** elegida
por el dueño (2026-12-10):

- **Pedidos (encabezado)**: a la derecha del renglón del título, un botón de 44 px por plataforma
  conectada: «● Uber Eats · Abierta» (punto verde) o «● Uber Eats · Pausada hasta 15:30» (punto
  naranja). Con varias tiendas de Uber, un solo botón que resume (abierta si todas lo están; si no,
  «N pausadas»). Lo ve quien tenga `platforms.store_pause` o `platforms.configure`; sin tiendas de
  Uber activas no aparece. Tocarlo abre la **hoja inferior** del control.
- **Franja al pausar**: solo en la pestaña «En curso» (como la de caja cerrada), **arriba** de la de
  caja cuando las dos aparecen, mientras alguna tienda de Uber esté cerrada por pausa (de la tienda o
  del POS). Usa `FranjaDeAviso` (44 px) y el mismo `Button size="xs" variant="outline" minH="44px"`
  que «Abrir caja»: «**Uber Eats está pausada.** No entran pedidos hasta las 15:30.» + «Reabrir».
  **La ve cualquiera que vea Pedidos**; «Reabrir» solo con `platforms.store_pause`, y sin él el texto
  termina en «…pide que la reabran». Con varias tiendas pausadas, «Reabrir» abre la hoja.
  Fuera de horario NO pinta franja (es lo normal de noche).
- **Hoja del control** (por tienda): nombre, estado en palabras («Abierta: recibe pedidos» /
  «Pausada por el POS · vuelve a las 15:30» / «Cerrada · fuera de horario»), «Actualizado 14:52»;
  con `platforms.store_pause`: abierta → «Pausar por» y cinco botones (15 min, 30 min, 1 h, 2 h,
  Resto del día); pausada reabrible → «Reabrir ahora»; cerrada por horario, Uber o soporte → texto de
  qué hacer, sin botón. Con `platforms.configure`: renglón «Tiempo de preparación · 15 min ›» que
  abre el `Picker` (5 a 180 min en pasos de 5). Fallo: mensaje para quien opera y «Reintentar» **arriba, bajo el
  estado** (nunca bajo el pliegue). La hoja lleva `maxH` en dvh con scroll interno.
- **Plataformas › Resumen**: la tarjeta de la tienda de Uber suma el bloque «En Uber Eats: abierta ·
  Actualizado …» con las mismas acciones y «Preparación: 15 min ›» (mismo componente que la hoja).

Presupuesto a 1024×600 (medido sobre la pantalla real): el botón cabe en el renglón del título sin
partirlo (borde derecho en 1012 px, alto del renglón 45 px); la franja cuesta 45 px solo mientras hay
pausa. Con las dos franjas (pausa + caja cerrada) y el encabezado, el tablero empieza en y≈159 y
le quedan ~440 px. La barra del POS no se toca.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Control de la tienda de Uber (desde Pedidos y desde Plataformas › Resumen) | [maquetas](https://claude.ai/artifact/PGdKkZrqLNMwynQD2q6meq) | C | Abierta no le quita alto al tablero; pausada, la franja no se puede ignorar y reabre en un toque |

## Project Structure

### Documentation (this feature)

```text
specs/115-uber-estado-de-tienda/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── api.md          # endpoints del POS
│   └── uber.md         # lo que se manda y se espera de Uber
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0147_store_pause_permission.sql             # permiso + herencia
├── internal/domain/
│   ├── platform_store_status.go (+_test)                   # estado, motivos, duraciones, minutos
│   ├── permission.go                                       # PermPlatformsStorePause, etiqueta, mensaje
│   └── audit.go                                            # 3 acciones de bitácora
├── internal/uber/
│   ├── store_status.go (+_test)                            # StoreStatus, SetStoreStatus, SetPrepTime
│   └── solo_lectura.go (+_test)                            # dos formas exactas más
├── internal/app/
│   ├── platform_store_status.go (+_test)                   # servicio, simulación en memoria
│   └── pedidos_de_plataforma.go                            # store.status.changed → efecto
├── internal/httpapi/
│   ├── handlers_platform_store_status.go                   # GET / pause / reopen / prep-time
│   ├── handlers_webhook_plataforma.go                      # publica platform.store.status_changed
│   └── router.go, respond.go                               # rutas, permisos, mapeo de errores
├── internal/integration/
│   ├── platform_store_status_test.go                       # permisos, RLS 3 casos, bitácora
│   └── migration_0147_test.go
└── cmd/api/main.go                                         # uberClient implementa StoreStatusManager
web/src/
├── api/tiendasDePlataforma.ts                              # cliente HTTP
├── app/permissions.ts                                      # 'platforms.store_pause'
├── shared/tienda-plataforma/                               # control (hoja) y su consulta
├── features/orders/OrdersBoardPage.tsx                     # entrada desde Pedidos
├── features/plataformas/ResumenPage.tsx                    # entrada desde Plataformas
├── shared/entrantes/useEntrantes.ts                        # escucha platform.store.status_changed
└── shared/audit/labels.ts                                  # etiquetas de las 3 acciones
docs/mecanica/plataformas.md                                # sección «Estado de la tienda (spec 115)»
```

**Structure Decision**: web-service + SPA existentes; lo nuevo cuelga de los paquetes que ya
hablan con Uber y del módulo Plataformas.

## Complexity Tracking

Sin violaciones.
