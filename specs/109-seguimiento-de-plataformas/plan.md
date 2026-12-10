# Implementation Plan: Seguimiento de los pedidos de plataforma

**Branch**: `109-seguimiento-de-plataformas` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/109-seguimiento-de-plataformas/spec.md`

## Summary

Al quedar sin nada por entregar, un pedido que entró por la API de Uber Eats recibe, en ≤ 10 s, un
aviso de «listo» pendiente en su fila (lo pide un proceso de fondo que barre los pedidos recién
entregados); el mismo proceso lo manda a Uber con reintentos y, si se rinde, nos avisa por correo. El mismo proceso consulta cada minuto el
estado de la entrega de los pedidos activos y guarda estado, repartidor, vehículo y hora estimada.
El tablero de Pedidos muestra marca de la plataforma, número corto como título y el seguimiento, en
«En curso» y «Cerrados». Decisiones y su porqué en [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query

**Storage**: PostgreSQL — migración 0143, columnas en `platform_incoming_orders` ([data-model.md](data-model.md))

**Testing**: `go test` (domain table-driven, uber con `httptest`), integración contra Postgres bajo
`appRoleStore`, vitest en web

**Target Platform**: API en Linux; tabletas a 1024×600

**Project Type**: web-service + web app

**Performance Goals**: aviso de «listo» en ≤ 10 s tras la entrega; seguimiento ≤ 1 consulta por
pedido activo por minuto

**Constraints**: la entrega no espera a la plataforma; sin datos personales en logs; transporte de
Uber de solo lectura salvo lista blanca

**Scale/Scope**: decenas de pedidos de plataforma activos a la vez como máximo

## Constitution Check

| Principio | Cómo se cumple |
| --- | --- |
| I. Layering | `domain`: `PlatformReadyStatuses`, `NextReadyAttempt`, `ParseUberTracking`, `PlatformTracking`, sentinel `ErrPlatformFeatureUnsupported`. `uber`: `MarkReady`, `FetchOrder` (HTTP, sin negocio). `app`: `PlatformFulfillmentService` (proceso de fondo, por empresa: barre, reclama y anota). `OrdersService` solo arma `platformTracking` en `Board` y `DeliveredToday` (no encola nada). `store/db`: consultas sqlc nuevas en `queries/platform_fulfillment.sql` y los dos `List…` del tablero. `httpapi`: sin cambios (el tablero ya serializa `BoardOrder`). `cmd/api`: adaptadores `uberClient`/`didiClient` y arranque del proceso |
| II. Errores | Sentinels de `domain`; el rechazo definitivo se clasifica en `uber` (`ErrPermanentRejection`) y se traduce en el adaptador. El proceso de fondo recibe el `ctx` del arranque y termina con él |
| III. Dinero | No toca dinero |
| IV. TDD / integración | Bordes primero (abajo). Migración con su test de integración; consultas de empresa con `inTheThreeCases`; tolera la versión anterior (solo agrega) |
| V. Seguridad | Ruta nueva de escritura en la lista blanca con coincidencia exacta y su test; sin endpoint nuevo; sin PII en logs ni en el correo |
| VI. YAGNI | Sin botón nuevo, sin tabla nueva, sin cola externa; el intérprete se elige por nombre de plataforma |
| VII. Comentarios / idioma | Identificadores nuevos en inglés; en el paquete `uber`, cuyos métodos hermanos están en español (`AceptarPedido`), los nuevos siguen en inglés (`MarkReady`, `FetchOrder`). Texto en español |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? El seguimiento y el aviso sí; ninguna puerta de la tabla se cierra. DiDi entra implementando dos métodos (FR-012) |

**Bordes enumerados antes del código** (cada uno con su test):

1. Entrega parcial: el pedido sigue `abierta` hasta el último producto, así que el barrido no lo
   toma antes (integración con `DeliverLine`).
2. Doble entrega / doble toque / dos procesos barriendo: un solo `pending` (`ready_state is null`
   dentro del update), integración.
3. Dos procesos reclamando el mismo aviso: `for update skip locked` + condición repetida afuera,
   integración con dos conexiones concurrentes; desenlace con cerco (una llamada lenta no pisa `sent`).
4. Pedido del local o de plataforma capturado a mano: no hay fila entrante → cero filas.
5. Pedido aceptado que la plataforma canceló: su fila entrante sigue `aceptado`, pero
   `orders.status = 'cancelada'` → no se pide, no se reclama y no se consulta (integración).
6. Reinicio: el estado está en la base; el reclamo vencido (`ready_next_at` pasado) se retoma, y el
   intento ya contado acota los reintentos.
6b. Subida azul/verde: un pedido que la API anterior entrega también lo toma el barrido.
6c. Al subir, los pedidos históricos no reciben aviso (ventana de 15 min).
6d. Dos filas entrantes con el mismo `order_id`: se usa solo la `aceptado` más reciente.
7. Credenciales ausentes o ilegibles: falla transitoria → reintento y, al rendirse, correo.
8. Rechazo definitivo (404): `failed` de inmediato y correo.
9. DiDi: `unsupported`, sin correo ni reintento.
10. Respuesta de seguimiento con estado desconocido, sin entregas, tipo `PICK_UP`, JSON roto,
    nombre vacío o de 300 caracteres (`ParseUberTracking`, table-driven).
11. Pedido de más de 3 h: no se consulta.
12. La ruta `/ready` no abre otra ruta terminada igual (test del guardia).
12b. Aceptado en el POS y DENIED/CANCELED en Uber: constancia, un correo, sin tocar el pedido; la
    segunda pasada no repite el correo (integración).
13. `platformTracking` ausente en el JSON crudo del tablero cuando no hay nada.

## Pantallas y maquetas

### Maquetas

Opción **A · Franja y marca** en las dos pantallas (elegida por el dueño el 2026-12-10):

- **Pedidos › En curso (tarjeta)**: un pedido de plataforma lleva una franja izquierda de 4 px
  (`ACCENT_W`) del color de la plataforma y, a la izquierda del título, el cuadro de iniciales de
  `platformBrand` (`marca.ts`). El título es el número corto de la plataforma (`AC537`); si no hay,
  el nombre o la referencia como hoy. El renglón gris dice «Uber Eats · Domicilio · Ana · hora».
  Debajo, solo con entrega de la plataforma, un renglón `xs` con ícono de moto: el estado en
  negritas, nombre y vehículo del repartidor si existen y «recoge h:mm». La tarjeta del local no
  cambia.
- **Pedidos › Cerrados (renglón)**: misma franja e iniciales; título «AC537 · Ana»; renglón gris
  «Uber Eats · Domicilio · hora»; a la derecha, antes del total, la etiqueta «Entregado al cliente»
  (verde) o «Con el repartidor» (azul) cuando el último estado lo permite.

Ajustes de la revisión de tableta (2026-12-10), parte de la opción elegida:

- **Franja**: `borderLeftWidth={ACCENT_W}` con `borderLeftColor` propio (no la `.stripe` absoluta de
  la maqueta), fijado aparte del `borderColor` naranja de «debe» para que no lo pise. El color sale
  de un campo nuevo `accent` en `PlatformBrand` (Uber `#06c167`, DiDi `#fc4c02`, Rappi `#ff441f`,
  genérica `#71717a`): el negro de Uber desaparece en tema oscuro. `marca.ts` sigue siendo el único
  lugar con colores de marca.
- **Cuadro de iniciales** de 24 px, alineado al título, sin `onClick`. Contraste aceptado: el blanco
  sobre el naranja de DiDi/Rappi queda ~3.3:1, pero el nombre de la plataforma también está escrito
  en el renglón gris; es decisión de marca de la spec 107.
- **Renglón gris** de un pedido de plataforma: sin `Origen` ni `RefCorta` (el número ya es el título
  y la marca ya dice la plataforma): «Uber Eats · Domicilio · Ana · 2/3 · hora». El cliente se
  recorta primero; la hora y el contador van al final.
- **Renglón de seguimiento** dentro del bloque del encabezado, hasta dos líneas (`lineClamp={2}`):
  estado en negritas, luego nombre y vehículo, luego «recoge h:mm». La prueba con usuario nuevo
  (2026-12-10) encontró que en una línea, con la hora primero, el nombre del repartidor quedaba
  fuera: es lo que se busca cuando llega preguntando;
  sin separador suelto si falta un dato. Colores por token: `fg.muted` para «Sin repartidor
  todavía», `fg.success` para «Entregado al cliente», `fg.error` para «La entrega falló», `fg` para
  el resto. Cuesta ~18 px por tarjeta de plataforma (estimado); con 3 productos caben dos tarjetas
  por columna a 1024×600, igual que hoy.
- **Cerrados**: etiqueta a la derecha, como eligió el dueño, con `Badge variant="subtle"`
  `colorPalette="green"` («Entregado al cliente») o `"blue"` («Con el repartidor»), nunca hex. El
  título se recorta (`minW={0}`) si el renglón trae además deuda y Devolver.
- **Cancelado en la plataforma** (FR-014): en «En curso» el renglón de seguimiento dice en rojo
  (`fg.error`) «Uber Eats lo marca como cancelado»; en «Cerrados», `Badge colorPalette="red"`
  «Cancelado en Uber Eats». Es accionable: no entregarlo a ciegas y revisarlo en la app.
- `platformTracking` ausente → sin renglón; «Sin repartidor todavía» → renglón gris.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Pedidos › En curso (tarjeta) | [maqueta](https://claude.ai/artifact/PoV1T3qJpLDXEx9JWJMzdQ) | A · Franja y marca | Se reconoce de lejos sin cambiar la forma de la tarjeta del local |
| Pedidos › Cerrados (renglón) | [maqueta](https://claude.ai/artifact/UWoUio2AnF9JzpYV5QrVrx) | A · Franja y marca | Mismo lenguaje que la tarjeta; el estado como etiqueta de color a la derecha |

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
├── migrations/0143_platform_order_fulfillment.sql
├── queries/platform_fulfillment.sql           # pedir, reclamar y marcar aviso; seguimiento
├── queries/orders.sql                          # ListActiveOrders / ListDeliveredToday
├── internal/domain/platform_fulfillment.go(+_test)
├── internal/domain/testdata/uber_tracking_*.json   # anonimizados
├── internal/uber/pedidos.go, solo_lectura.go (+ tests)
├── internal/app/platform_fulfillment.go(+_test)
├── internal/app/pedidos_de_plataforma.go       # DecisorDePedidos + simulado
├── internal/app/orders.go                      # BoardOrder.PlatformTracking
├── internal/integration/platform_fulfillment_test.go, test de la 0143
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
