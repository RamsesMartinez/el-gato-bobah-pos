# Implementation Plan: Pedidos de Uber Eats completos

**Branch**: `114-uber-pedidos-completos` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/114-uber-pedidos-completos/spec.md`

## Summary

Cuatro piezas para cumplir los requisitos de pedidos de Uber:

1. **Cancelar hacia Uber**: `POST /orders/{id}/cancel` de un pedido que entró por la API de Uber
   exige un motivo de Uber; la cancelación de siempre (`CancelarConDevolucion`) corre en su
   transacción y, al final, le confirma a Uber por la ruta nueva de la lista blanca. Si Uber no
   confirma, se deshace.
2. **Rechazar**: ya manda códigos válidos; se fija con prueba y se agrega el motivo interno
   `SPECIAL_INSTRUCTIONS`.
3. **Alergias**: el intérprete del pedido lee `special_requests.allergy` por renglón y
   `cart.special_instructions`; se guardan como copia (migración 0147) y se ven marcadas en la tarjeta
   por aceptar, el tablero, el detalle y la comanda. Lo que no se puede pasar se rechaza solo.
4. **orders.failure / 1.0.0**: ya se clasifica como cancelación; se prueba de punta a punta y la liga
   `/v1/delivery/order/{id}` de 1.0.0 se lee por la ruta v2 que ya funciona.

Decisiones y su porqué en [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query

**Storage**: PostgreSQL — migración 0147, tres columnas nullable ([data-model.md](data-model.md))

**Testing**: `go test` (domain table-driven, uber con `httptest`), integración contra Postgres bajo
`appRoleStore`, vitest en web, Playwright a 1024×600 contra el `make start` del worktree

**Target Platform**: API en Linux; tabletas a 1024×600

**Project Type**: web-service + web app

**Performance Goals**: la cancelación espera a Uber a lo más 10 s

**Constraints**: transporte de Uber de solo lectura salvo lista blanca; datos de salud fuera de
logs y del respaldo anónimo; nada se prueba contra Uber en vivo

**Scale/Scope**: decenas de pedidos de Uber al día

## Constitution Check

| Principio | Cómo se cumple |
| --- | --- |
| I. Layering | `domain`: `UberCancelReason`, `ParseUberCancelReason`, alergias en `LeerPedidoDePlataforma` (`Alergia`, `Instrucciones`, `NoTransmisible`), `LineAllergy`, motivo `special_instructions`, `ErrPlatformCancelRefused`. `uber`: `CancelOrder`, ruta en lista blanca, traducción de liga 1.0.0. `app`: `PedidosDePlataformaService.CancelPOSOrder` (decide si el pedido cancela en la plataforma y arma el `CancelacionCmd` con el paso final), `OrdersService.CancelarConDevolucion` gana `CancelacionCmd.BeforeCommit`; `registrarPedido` con rechazo automático; copia de alergia e instrucciones al aceptar; `platformCancel`/`allergy`/`notes` en las vistas. `store/db`: columnas en inserts y lecturas (sqlc). `httpapi`: `CancelOrder` pasa los dos campos nuevos y llama al servicio de plataformas; mapeo de `ErrPlatformCancelRefused`. `cmd/api`: el adaptador `uberClient` implementa `CancelOrder`; DiDi y el simulado también |
| II. Errores | Sentinels de `domain` y mapeo solo en `httpapi.Error`. `ctx` del request hasta Uber, con tope de 10 s |
| III. Dinero | La cancelación usa la devolución por método de siempre; no hay cifra nueva. El total del pedido entrante no cambia |
| IV. TDD / integración | Bordes primero (abajo). Migración 0147 con su test; consultas tocadas ya llevan `inTheThreeCases`, se extienden con las columnas nuevas. Tolera la versión anterior: solo agrega columnas nullable |
| V. Seguridad | Una ruta de escritura nueva con forma exacta y su test de que lo demás sigue bloqueado; el permiso de cancelar ya existe; el detalle de alergias nunca va a logs; la liga traducida sigue atada al host de Uber |
| VI. YAGNI | Sin tabla nueva, sin permiso nuevo, sin intérprete de la forma v1; la alergia se guarda ya escrita para cocina |
| VII. Comentarios / idioma | Identificadores nuevos en inglés (`CancelOrder`, `allergy`, `platformCancel`); texto en español |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? La alergia **no**: un pedido aceptado sin copiar su alergia la pierde para cocina (queda en `raw_detail`, pero nada la reinterpreta); por eso se guarda hoy. Ninguna puerta de la tabla se cierra |

**Bordes enumerados antes del código** (cada uno con su test):

1. Uber responde 5xx, timeout o error de red al cancelar → el pedido no cambia (integración con
   decisor falso que falla; se lee el pedido, pagos y bitácora).
2. Uber responde 404 → `PLATFORM_CANCEL_REFUSED`, pedido intacto.
3. Pedido entregado o con entregas parciales → falla **antes** de llamar a Uber (el decisor falso
   cuenta cero llamadas).
4. Dos cancelaciones a la vez → una sola llamada a Uber, la otra 409.
5. Aviso `orders.cancel` / `orders.failure` después de cancelar desde el POS → sin segunda
   devolución, sin evento nuevo en la bitácora, `CancelledOrderID` en cero.
6. Pedido de mostrador, de plataforma a mano o de DiDi por API → cancela como hoy; con
   `platformReason` no llama a nadie.
7. Pedido de Uber sin `platformReason`, con llave desconocida, `other` sin detalle → 400 sin llamar
   a Uber.
8. Lista blanca: `/v1/eats/orders/x/cancel` pasa solo con POST; `…/cancel/x`, `…/a/b/cancel`,
   `…/../cancel`, `…/./cancel`, `PUT …/cancel`, `/v1/eats/stores/x/cancel` se bloquean.
9. Alergias: objeto, arreglo, nulo, `{}`, `OTHER` con y sin texto, tipo desconocido, alergia en una
   opción, texto de 1001 caracteres, `special_requests` como número o texto → resultado esperado en
   tabla.
10. Pedido que no se puede pasar: Uber recibe `SPECIAL_INSTRUCTIONS`, el pedido queda `rechazado` y
    nunca aparece en «Por aceptar»; si Uber falla, no queda fila y el aviso responde error.
11. Liga 1.0.0: `/v1/delivery/order/{id}` → `/v2/eats/order/{id}`; con otro host, con `..`, con dos
    segmentos → rechazada o tal cual según research R10.
12. `orders.failure` en sus cuatro casos (pendiente, aceptado, desconocido + pedido tardío, repetido).
13. El JSON crudo de `/orders/incoming` y del tablero sigue con `lines`/`options` como `[]`; sin
    alergia, el campo no aparece.
14. Respaldo anónimo: `order_lines.allergy` cubierta por `TestEveryColumnIsCoveredByTheAnonymousBackup`.

## Pantallas y maquetas

| Pantalla | Dónde | Cambio |
| --- | --- | --- |
| Cancelar un pedido de Uber | Pedidos › En curso › ⋮ › «Cancelar pedido» (`DevolucionSheet` en modo cancelar) | Con `platformCancel`, la hoja pide uno de seis motivos y el detalle con «Otro motivo»; el texto libre de hoy se reemplaza por el motivo |
| Tarjeta del pedido por aceptar | `TarjetaEntrante` (franja y columna «Por aceptar») | Alergia del renglón marcada e instrucciones de la orden arriba de los renglones |
| Tarjeta del tablero y comanda | `OrdersBoardPage` (renglones) y `printKitchen.ts` | Alergia del renglón marcada; instrucciones de la orden en la tarjeta y al inicio de la comanda |

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Cancelar un pedido de Uber | [maqueta](https://claude.ai/artifact/CypPehQJGVFoAHJJuA5r8m) | (pendiente del dueño) | |
| Tarjeta del pedido por aceptar | [maqueta](https://claude.ai/artifact/FvmWwpVZ4VtQS58oSCfw9x) | (pendiente del dueño) | |
| Tarjeta del tablero y comanda | [maqueta](https://claude.ai/artifact/MqVYRuE3JZD21bZrxNZmuj) | (pendiente del dueño) | |

## Project Structure

### Documentation (this feature)

```text
specs/114-uber-pedidos-completos/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/ (api.md, uber.md)
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0147_platform_order_allergies.sql
├── queries/pedidos_de_plataforma.sql, orders.sql      # columnas nuevas en insert/lecturas
├── internal/domain/
│   ├── pedido_entrante.go (+_test)                    # alergias, instrucciones, NoTransmisible
│   ├── incoming.go (+_test)                           # special_instructions
│   └── uber_cancel.go (+_test)                        # motivos de cancelación
├── internal/uber/ solo_lectura.go, pedidos.go, sin_escrituras_test.go, pedidos_test.go
├── internal/app/ pedidos_de_plataforma.go, pedidos_de_didi.go, devolucion.go, incoming_orders.go, orders.go
├── internal/httpapi/ handlers_orders.go, respond.go
├── internal/integration/ (cancelar hacia Uber, alergias, orders.failure, migración 0147)
└── cmd/api/ (adaptadores uber/didi)
web/src/
├── shared/entrantes/TarjetaEntrante.tsx (+test)
├── features/orders/OrdersBoardPage.tsx, DevolucionSheet (+test)
├── utils/printKitchen.ts (+test)
├── api/pos.ts, types/pos.ts, api/pedidosEntrantes.ts
scripts/respaldo-anonimo.sh
docs/mecanica/plataformas.md
```

**Structure Decision**: monorepo existente; ninguna carpeta nueva.

## Complexity Tracking

Sin violaciones de la constitución que justificar.
