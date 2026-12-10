# Implementation Plan: Tomar pedidos con la caja cerrada

**Branch**: `108-vender-sin-caja` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/108-vender-sin-caja/spec.md`

## Summary

Crear un pedido (y enviar una cuenta) deja de exigir la caja principal abierta: sin turno, el pedido
nace con `register_session_id` nulo. Cobrar sigue exigiéndola (`LockOpenPrimarySession` dentro de la
transacción del cobro, sin cambios). Al abrir la caja principal, la misma transacción que hoy reclama
los pedidos de plataforma huérfanos reclama también los pedidos tomados sin caja en esa sucursal
desde el cierre anterior de esa caja. En el front, Vender deja de bloquearse y Vender y Pedidos
muestran la franja «La caja está cerrada»; cobrar con la caja cerrada da un aviso accionable.

**Sin migración.** `orders.register_session_id` ya es nullable (0007) y el índice único de nombres
por turno (0061) es parcial sobre el turno; todo se resuelve con consultas nuevas y servicio.

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, Chakra UI v3, TanStack Query

**Storage**: PostgreSQL (RLS por empresa); sin cambios de esquema

**Testing**: `go test` (unitarios de `domain`, integración contra Postgres bajo `appRoleStore`), vitest, Playwright a 1024×600

**Target Platform**: tabletas de 7 a 10 pulgadas (1024×600), API Linux

**Project Type**: web-service + SPA

**Performance Goals**: la apertura de caja agrega una consulta acotada a los pedidos sin turno de la sucursal desde el último cierre (decenas de filas, no historia)

**Constraints**: la API anterior convive con la nueva durante la subida (constitución IV); sin migración, no hay esquema que tolerar

**Scale/Scope**: un local, dos tabletas, 1 sucursal hoy (diseño por sucursal)

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Regla «el turno del pedido sigue vivo» en `domain` (`OrderShiftLive`); candado y reclamo en `app` (`OrdersService`, `CashShiftService`); consultas nuevas en `server/queries/*.sql` + `make sqlc`; handlers sin cambios. |
| II. Errores | Se reusa `domain.ErrNoOpenRegister` (409 `NO_OPEN_REGISTER`) en el cobro; ningún `http.Error` nuevo. |
| III. Dinero | No se toca el cálculo. El pedido reclamado cuenta en el corte del turno que lo reclama una sola vez: test que falla nombrando «el pedido tomado sin caja» si sale en cero o dos cortes. |
| IV. TDD y bordes | Bordes enumerados abajo (sección *Formas de fallar*), cada uno con su test antes del código. Integración bajo `appRoleStore` con `inTheThreeCases` para las consultas nuevas que leen `orders`. |
| IV. Migración tolera versión anterior | No hay migración. Durante el traslape, la API vieja sigue rechazando crear sin caja (inofensivo) y su apertura no reclama los pedidos sin turno de mostrador creados por la nueva: quedan para la siguiente apertura con la API nueva (se dice en *Rollback*). |
| V. Seguridad | Sin endpoints nuevos. Autorización igual: crear pedido y cobrar ya tienen su permiso; el botón «Abrir caja» se decide con `can('cash.operate')` y la barrera sigue en el servidor. |
| VI. YAGNI | Sin columna «pedido pendiente de turno»: el nulo ya lo dice, acotado por sucursal y por el último cierre. Sin abrir caja con fecha anterior. |
| VII. Idioma | Identificadores nuevos en inglés; textos y comentarios en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Sí: no se guarda ni se pierde ningún hecho nuevo (el pedido guarda hora, sucursal y quién lo abrió como hoy). «Más de una caja vendiendo a la vez» no se cierra más de lo que ya está: el reclamo es de la principal de la sucursal, como el de plataforma. |
| Tableta | Franja de una línea (~44 px) reusando el estilo de `AvisoDeTurnoViejo`; botón de 44 px; sin `<select>`. |
| Permisos, no roles | `can('cash.operate', user)`, igual que el botón actual de Vender. |

Resultado: pasa sin excepciones.

## Diseño

### Backend

1. **Turno del pedido dentro de la transacción** (`app/orders.go`, nuevo `saleSessionInTx`).
   `createInTx` deja de recibir el turno leído afuera y lo resuelve adentro:
   - `LockOpenPrimarySession` (`for share`, la misma del cobro). Si hay turno, el pedido va ahí y un
     cierre que corre a la vez espera (cierra también la carrera vieja de «leí el turno, se cerró,
     inserté»).
   - Si no hay: `LockPrimaryRegisterForShare` (nueva: la caja principal activa de la sucursal actual,
     `for share`) y se vuelve a leer el turno. La apertura toma esa caja `for update`
     (`GetCashRegisterForUpdate`), así que o la apertura confirma primero y el pedido ve su turno, o
     el pedido confirma primero y la apertura lo ve al reclamar. Nunca queda fuera de los dos.
   - Sin turno tras el candado → el pedido nace con turno nulo.
   `Create` y `DraftsService.sendAccount` quitan su `GetOpenPrimarySession` previo. La idempotencia
   por `client_uuid` sigue antes de todo.
2. **Nombre del pedido sin turno** (`resolverFolio` recibe `*int64`).
   - Con turno: igual que hoy.
   - Sin turno: candado `LockShiftlessFolioNames` (advisory de transacción con llave
     `folio:sin-turno:<sucursal actual>`), y los «usados» son `FolioNamesUsedWithoutShift`: los
     nombres de pedidos sin turno de la sucursal actual abiertos después del último cierre de su caja
     principal, que es exactamente el conjunto que la siguiente apertura va a reclamar (incluye los de
     plataforma por API de ese periodo, que también pueden entrar).
   - `NombresDisponibles` y `bindDraftName` usan el mismo helper (`usedFolioNames`): sin turno, el
     conjunto de arriba, en vez de «nada».
   - `move_lines.newOrderLike` pasa el turno del origen tal cual (puede ser nulo).
3. **Reclamo al abrir** (`cash_shift.go` → `ReclaimOrphanOrders`, que envuelve a
   `ReclamarPedidosDePlataformaHuerfanos`):
   - Primero los de plataforma por API, con su regla de hoy sin tocar (mismo día de negocio).
   - Después `ListOrphanCounterOrders`: turno nulo, sucursal del turno, sin fila en
     `platform_incoming_orders` (no vino por la API), abierto después del último cierre de esa caja
     (sin cierre previo: las 24 h anteriores a la apertura). Sin filtro de día: el pedido de ayer
     tomado sin caja entra hoy (no se cobró: no trae dinero de otro día) y conserva su
     `business_date`.
   - Cada uno con `ClaimPlatformOrder` + `ClaimPlatformOrderPayments` (las mismas: el update ya es
     genérico). Antes de reclamar, si su nombre ya está en el turno (`FolioNamesUsedInSession` tras
     reclamar los de plataforma), se renombra con `domain.SiguienteFolioLibre` (`RenameOrderFolio`):
     la apertura nunca falla por un 23505 del índice de nombres.
4. **«El turno del pedido sigue vivo»** (`domain.OrderShiftLive(hasSession, sessionStatus,
   orderStatus)`): turno abierto, **o** sin turno y pedido abierto/listo. Lo usan los cinco lugares
   que hoy comparan `session_status == 'abierta'`: dar productos (`canGiveLines`), quitar un renglón
   sin pagar (`devolucion`), cambiar opciones sin permiso (`line_modifiers`), la forma del cobro
   (`chargeOrderFrom.ShiftOpen`) y `CanSplit` de la vista. `canReceiveLines` acepta dos pedidos sin
   turno (turnos iguales incluido el nulo).
5. **Cobro**: sin cambios (sigue `ErrNoOpenRegister` dentro de la tx). El mensaje del sentinel se
   queda; el texto para quien opera lo pone el front.

### Front

1. `web/src/shared/AvisoDeCajaCerrada.tsx` (nuevo): franja de una línea con el estilo de
   `AvisoDeTurnoViejo` (naranja, icono, 44 px). Lee `['cash','status']`. Botón «Abrir caja» →
   `/caja` solo con `can('cash.operate')`; sin el permiso, el texto «Pídele a alguien que pueda
   abrirla». Sin «Ahora no»: mientras esté cerrada, no se puede cobrar, y eso no se descarta.
2. `POSPage`: se quita el bloqueo «No hay caja abierta»; la franja va donde hoy va
   `AvisoDeTurnoViejo`. «Cobrar» con la caja cerrada abre el diálogo `AvisoCobrarSinCaja` (maqueta A):
   «La caja está cerrada», «Para cobrar este pedido hay que abrir la caja. El pedido ya está en
   cocina y se queda guardado.», «Ahora no» y «Abrir caja» (solo con `cash.operate`; sin él, «Pídele a
   alguien que pueda abrir la caja.»), en vez de la hoja.
3. Pedidos (`features/orders`): la franja arriba del tablero; su botón «Cobrar» igual.
4. `CobrarSheet.loQueLee`: `NO_OPEN_REGISTER` → «La caja está cerrada» / «Ábrela para cobrar»; la
   carrera (se cerró con la hoja abierta) cae aquí.
5. `useEnviarCuenta`: el caso `NO_OPEN_REGISTER` ya no ocurre al enviar; se quita.

### Formas de fallar (constitución IV) y su test

| Borde | Decisión | Test |
|---|---|---|
| Folio por turno: dos pedidos sin turno con el mismo nombre | Candado por sucursal + usados = conjunto que se reclamará | integración: dos creaciones sin caja no repiten nombre |
| Al reclamar, nombre ya usado en el turno | Se renombra con `SiguienteFolioLibre`; la apertura no falla | integración: huérfano de plataforma y de mostrador con el mismo nombre → apertura OK, nombres distintos |
| Corte: el reclamado cuenta una vez | Reclamar fija el turno; el cobro va al mismo turno | integración `TestUnPedidoTomadoSinCajaSeCuentaEnUnSoloCorte`: sale en las ventas del turno que lo reclama y en ningún otro |
| Pedido de ayer reclamado hoy | Sin filtro de día; conserva su fecha | integración: business_date de ayer, turno de hoy |
| Otra sucursal | Reclamo por sucursal | integración con dos sucursales |
| Cerrar con pedidos sin cobrar | El reclamado es del turno: el cierre lo ve como hoy; el creado después del cierre no lo bloquea | integración |
| Cancelar / quitar renglón / opciones / entregar sin turno | `OrderShiftLive` | unitario de `domain` + integración de quitar renglón |
| Mover/pasar | Entre dos sin turno sí; sin turno ↔ turno abierto no | unitario de `canReceiveLines`/`canGiveLines` |
| Inventario y costo | El insert no cambia; reclamar solo toca el turno | integración: movimientos de existencia iguales antes y después de reclamar |
| Idempotencia `client_uuid` | Sigue antes del turno | integración: reenvío con caja cerrada y después abierta devuelve el mismo pedido |
| Dos tabletas: abrir mientras se crea | Candado de la caja principal `for share` vs `for update` de la apertura | integración con dos transacciones: la apertura retenida, el pedido espera y entra al turno |
| Plataforma por API | Regla y consultas intactas; se excluye del reclamo nuevo | los tests existentes de reclamo de plataforma siguen verdes |
| Cobrar sin caja | `ErrNoOpenRegister` como hoy | test existente + vitest del aviso |
| RLS de consultas nuevas | `inTheThreeCases` | integración bajo `appRoleStore` |

### Rollback

Sin migración: volver a la imagen anterior basta. Lo que queda: pedidos sin turno de mostrador
creados con la nueva. La API anterior no los reclama al abrir (su consulta pide plataforma), así que
no saldrían en ningún corte hasta reclamarlos a mano o volver a subir la nueva antes de abrir caja.
Por eso el rollback se hace con la caja abierta o se vuelve a subir antes de la siguiente apertura.

## Pantallas y maquetas

Dos piezas en pantallas existentes: la franja «La caja está cerrada» (Vender y Pedidos) y el aviso
al tocar «Cobrar» con la caja cerrada.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Franja de caja cerrada (Vender, Pedidos) | [maquetas](https://claude.ai/artifact/TeUEAkFdCwDxKtZUEwj2P5) | A | Franja de una línea arriba, la misma en Vender y Pedidos; se ve desde cualquier parte de la pantalla (dueño, 2026-12-10) |
| Aviso al cobrar sin caja | [maquetas](https://claude.ai/artifact/TeUEAkFdCwDxKtZUEwj2P5) | A | Diálogo «La caja está cerrada» con «Abrir caja» (solo con permiso) y «Ahora no»; el botón Cobrar siempre significa cobrar (dueño, 2026-12-10) |

## Project Structure

### Documentation (this feature)

```text
specs/108-vender-sin-caja/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/api.md
└── tasks.md
```

### Source Code

```text
server/
├── queries/cash_sessions.sql         # LockPrimaryRegisterForShare
├── queries/orders.sql                # LockShiftlessFolioNames, FolioNamesUsedWithoutShift, RenameOrderFolio
├── queries/pedidos_de_plataforma.sql # ListOrphanCounterOrders
├── internal/domain/order_shift.go    # OrderShiftLive (+ _test)
├── internal/app/orders.go            # saleSessionInTx, resolverFolio(*int64), usedFolioNames
├── internal/app/drafts.go            # sendAccount sin pre-chequeo, bindDraftName
├── internal/app/cash_shift.go        # ReclaimOrphanOrders
├── internal/app/pedidos_de_plataforma.go
├── internal/app/move_lines.go, devolucion.go, line_modifiers.go
└── internal/integration/vender_sin_caja_test.go
web/src/
├── shared/AvisoDeCajaCerrada.tsx (+ test)
├── features/pos/POSPage.tsx, useEnviarCuenta.ts
├── features/orders/… (tablero)
└── shared/CobrarSheet.tsx
docs/mecanica/caja-y-cobro.md         # sección nueva
scripts/nuevo-worktree.sh, scripts/tests/nuevo-worktree-test.sh   # EXTRA (commit propio)
```

**Structure Decision**: monorepo existente `server/` + `web/`.

## Complexity Tracking

Sin violaciones.
