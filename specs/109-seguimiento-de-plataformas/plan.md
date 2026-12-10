# Implementation Plan: Seguimiento de los pedidos de plataforma

**Branch**: `109-seguimiento-de-plataformas` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/109-seguimiento-de-plataformas/spec.md`

## Summary

Al quedar sin nada por entregar, un pedido que entró por la API de Uber Eats deja un aviso de
«listo» pendiente en su fila (misma transacción que la entrega); un proceso de fondo lo manda a
Uber con reintentos y, si se rinde, nos avisa por correo. El mismo proceso consulta cada minuto el
estado de la entrega de los pedidos activos y guarda estado, repartidor, vehículo y hora estimada.
El tablero de Pedidos muestra marca de la plataforma, número corto como título y el seguimiento, en
«En curso» y «Cerrados». Decisiones y su porqué en [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query

**Storage**: PostgreSQL — migración 0142, columnas en `platform_incoming_orders` ([data-model.md](data-model.md))

**Testing**: `go test` (domain table-driven, uber con `httptest`), integración contra Postgres bajo
`appRoleStore`, vitest en web

**Target Platform**: API en Linux; tabletas a 1024×600

**Project Type**: web-service + web app

**Performance Goals**: aviso de «listo» en ~1 s tras la entrega; seguimiento ≤ 1 consulta por
pedido activo por minuto

**Constraints**: la entrega no espera a la plataforma; sin datos personales en logs; transporte de
Uber de solo lectura salvo lista blanca

**Scale/Scope**: decenas de pedidos de plataforma activos a la vez como máximo

## Constitution Check

| Principio | Cómo se cumple |
| --- | --- |
| I. Layering | `domain`: `SignalsPlatformReady`, `NextReadyAttempt`, `ParseUberTracking`, `PlatformTracking`, sentinel `ErrPlatformFeatureUnsupported`. `uber`: `MarcarListo`, `TraerPedido` (HTTP, sin negocio). `app`: `requestPlatformReady` (en las entregas) y `PlatformFulfillmentService` (proceso de fondo, por empresa). `store/db`: consultas sqlc nuevas en `queries/platform_fulfillment.sql` y los dos `List…` del tablero. `httpapi`: solo el DTO del tablero. `cmd/api`: adaptadores `uberClient`/`didiClient` y arranque del proceso |
| II. Errores | Sentinels de `domain`; el rechazo definitivo se clasifica en `uber` (`ErrRechazoDefinitivo`) y se traduce en el adaptador. El proceso de fondo recibe el `ctx` del arranque y termina con él |
| III. Dinero | No toca dinero |
| IV. TDD / integración | Bordes primero (abajo). Migración con su test de integración; consultas de empresa con `inTheThreeCases`; tolera la versión anterior (solo agrega) |
| V. Seguridad | Ruta nueva de escritura en la lista blanca con coincidencia exacta y su test; sin endpoint nuevo; sin PII en logs ni en el correo |
| VI. YAGNI | Sin botón nuevo, sin tabla nueva, sin cola externa; el intérprete se elige por nombre de plataforma |
| VII. Comentarios / idioma | Identificadores nuevos en inglés; en el paquete `uber`, cuyos métodos hermanos están en español (`AceptarPedido`), los nuevos siguen en inglés (`MarkReady`, `FetchOrder`). Texto en español |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? El seguimiento y el aviso sí; ninguna puerta de la tabla se cierra. DiDi entra implementando dos métodos (FR-012) |

**Bordes enumerados antes del código** (cada uno con su test):

1. Entrega parcial: el aviso sale solo con el último producto (`DeliverLine`, integración).
2. Doble entrega concurrente / doble toque: un solo `pending` (`RequestPlatformReady` con
   `ready_state is null`), integración.
3. Dos procesos de la API reclamando el mismo aviso: `update … returning` atómico; integración.
4. Pedido del local o de plataforma capturado a mano: no hay fila entrante → cero filas.
5. Pedido cancelado por la plataforma: `state <> 'aceptado'` → no se pide ni se reclama.
6. Reinicio: el estado está en la base; el reclamo vencido (`ready_next_at` pasado) se retoma.
7. Credenciales ausentes o ilegibles: falla transitoria → reintento y, al rendirse, correo.
8. Rechazo definitivo (404): `failed` de inmediato y correo.
9. DiDi: `unsupported`, sin correo ni reintento.
10. Respuesta de seguimiento con estado desconocido, sin entregas, tipo `PICK_UP`, JSON roto
    (`ParseUberTracking`, table-driven).
11. Pedido de más de 3 h: no se consulta.
12. La ruta `/ready` no abre otra ruta terminada igual (test del guardia).
13. `platformTracking` ausente en el JSON crudo del tablero cuando no hay nada.

## Pantallas y maquetas

Cambia la disposición de la **tarjeta de pedido en «En curso»** (marca, título con número corto,
renglón de seguimiento) y del **renglón de «Cerrados»** (marca, número corto, «Entregado al
cliente» / «Con el repartidor»). Componentes existentes: `platformBrand` (`marca.ts`), `Badge`,
la tarjeta y el renglón actuales de `OrdersBoardPage.tsx`. Presupuesto: el renglón de seguimiento
es uno solo de `xs` y solo aparece en pedidos con entrega de la plataforma; la tarjeta del local no
cambia de alto.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Pedidos › En curso (tarjeta) | [maqueta](https://claude.ai/artifact/PoV1T3qJpLDXEx9JWJMzdQ) | pendiente del dueño | — |
| Pedidos › Cerrados (renglón) | [maqueta](https://claude.ai/artifact/UWoUio2AnF9JzpYV5QrVrx) | pendiente del dueño | — |

## Project Structure

### Documentation (this feature)

```text
specs/109-seguimiento-de-plataformas/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/board-orders.md
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0142_platform_order_fulfillment.sql
├── queries/platform_fulfillment.sql           # pedir, reclamar y marcar aviso; seguimiento
├── queries/orders.sql                          # ListActiveOrders / ListDeliveredToday
├── internal/domain/platform_fulfillment.go(+_test)
├── internal/domain/testdata/uber_tracking_*.json   # anonimizados
├── internal/uber/pedidos.go, solo_lectura.go (+ tests)
├── internal/app/platform_fulfillment.go(+_test)
├── internal/app/orders.go                      # requestPlatformReady en las entregas
├── internal/app/pedidos_de_plataforma.go       # DecisorDePedidos + simulado
├── internal/httpapi/…                          # DTO platformTracking
├── internal/integration/platform_fulfillment_test.go, test de la 0142
└── cmd/api/main.go                             # adaptadores y arranque del proceso
web/src/
├── features/orders/OrdersBoardPage.tsx (+test)
├── features/orders/seguimiento.ts (+test)      # textos por estado
└── types/pos.ts                                # platformTracking?
docs/mecanica/plataformas.md                    # sección de la spec 109
```

**Structure Decision**: monorepo existente `server/` + `web/`; sin paquetes nuevos.

## Complexity Tracking

Sin violaciones.
