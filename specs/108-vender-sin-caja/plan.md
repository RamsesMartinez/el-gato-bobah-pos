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

**Una migración, solo un índice (0142).** `orders.register_session_id` ya es nullable (0007); lo único
que el esquema necesita es el índice parcial que sirve a las dos consultas nuevas sobre pedidos sin
turno (revisión de arquitectura, hallazgo 2): `create index concurrently orders_shiftless_by_branch on
orders (company_id, branch_id, opened_at) where register_session_id is null`, en su propia migración
sin transacción (patrón de 0138). Aditivo: la API anterior no lo nota.

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, Chakra UI v3, TanStack Query

**Storage**: PostgreSQL (RLS por empresa); un índice parcial nuevo (0142), sin tablas ni columnas

**Testing**: `go test` (unitarios de `domain`, integración contra Postgres bajo `appRoleStore`), vitest, Playwright a 1024×600

**Target Platform**: tabletas de 7 a 10 pulgadas (1024×600), API Linux

**Project Type**: web-service + SPA

**Performance Goals**: la apertura de caja agrega una consulta acotada a los pedidos sin turno de la sucursal desde el último cierre (decenas de filas, no historia)

**Constraints**: la API anterior convive con la nueva durante la subida (constitución IV); la migración es un índice concurrente, sin bloqueo de escritura

**Scale/Scope**: un local, dos tabletas, 1 sucursal hoy (diseño por sucursal)

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Regla «el turno del pedido sigue vivo» en `domain` (`OrderShiftLive`); candado y reclamo en `app` (`OrdersService`, `CashShiftService`); consultas nuevas en `server/queries/*.sql` + `make sqlc`; handlers sin cambios. |
| II. Errores | Se reusa `domain.ErrNoOpenRegister` (409 `NO_OPEN_REGISTER`) en el cobro; ningún `http.Error` nuevo. |
| III. Dinero | No se toca el cálculo. El pedido reclamado cuenta en el corte del turno que lo reclama una sola vez: test que falla nombrando «el pedido tomado sin caja» si sale en cero o dos cortes. |
| IV. TDD y bordes | Bordes enumerados abajo (sección *Formas de fallar*), cada uno con su test antes del código. Integración bajo `appRoleStore` con `inTheThreeCases` para las consultas nuevas que leen `orders`. |
| IV. Migración tolera versión anterior | La 0142 solo crea un índice (concurrente, sin transacción) y lleva su test. Durante el traslape, la API vieja sigue rechazando crear sin caja (inofensivo) y su apertura no reclama los pedidos sin turno de mostrador creados por la nueva: quedan para la siguiente apertura con la API nueva (se dice en *Rollback*). |
| V. Seguridad | Sin endpoints nuevos. Autorización igual: crear pedido y cobrar ya tienen su permiso; el botón «Abrir caja» se decide con `can('cash.operate')` y la barrera sigue en el servidor. |
| VI. YAGNI | Sin columna «pedido pendiente de turno»: el nulo ya lo dice, acotado por sucursal y por el último cierre. Sin abrir caja con fecha anterior. |
| VII. Idioma | Identificadores nuevos en inglés; textos y comentarios en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Sí: no se guarda ni se pierde ningún hecho nuevo (y la feature siguiente, «cobrar sin arqueos» por empresa, encuentra el código nuevo tolerando el turno nulo: ninguna pieza nueva supone que todo pago tiene turno) (el pedido guarda hora, sucursal y quién lo abrió como hoy). «Más de una caja vendiendo a la vez» no se cierra más de lo que ya está: el reclamo es de la principal de la sucursal, como el de plataforma. |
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
   - `LockPrimaryRegisterForShare` usa el MISMO predicado que `GetOpenPrimarySession`
     (`is_primary and is_active and branch_id = current_branch_id()`). Si no devuelve fila (la
     principal cambió mientras esperaba, spec 049: Postgres reevalúa el `where`), se reintenta una vez
     y, si sigue vacía, `ErrConflict`: nunca se crea sin el candado.
   - **Orden de candados**: con turno, solo el turno (`for share`) y después el advisory de nombres
     (como hoy). Sin turno: caja (`for share`) → advisory de nombres sin turno → insert. La apertura:
     caja (`for update`) → `orders`. El cierre: turno (`for update`). `insertPayments` (gastos) toma
     caja → turno; aquí es turno → caja solo cuando el turno NO existe, así que no hay ciclo. Techo
     aceptado: el advisory serializa los pedidos sin turno de una sucursal mientras dura el insert.
   `Create` y `DraftsService.sendAccount` quitan su `GetOpenPrimarySession` previo. La idempotencia
   por `client_uuid` sigue antes de todo.
2. **Nombre del pedido sin turno** (`resolverFolio` recibe `*int64`).
   - Con turno: igual que hoy.
   - Sin turno: candado `LockShiftlessFolioNames` (advisory de transacción con llave
     `folio:sin-turno:<empresa>:<sucursal actual>`: los advisory son globales a la base y no pasan por
     RLS), y los «usados» son `FolioNamesUsedWithoutShift`: los nombres de TODOS los pedidos sin turno
     de la sucursal abiertos después del último cierre de su caja principal (de mostrador y de
     plataforma por API). Es un superconjunto de lo que la siguiente apertura reclama (que deja fuera
     los de plataforma de otro día): de más solo evita nombres, nunca deja pasar un repetido. El
     `where` del periodo («sin turno, esta sucursal, después del último cierre») es UNO, escrito igual
     en las dos consultas y editado junto.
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
     genérico). Los nombres usados se llevan EN MEMORIA desde `FolioNamesUsedInSession` tras reclamar
     los de plataforma, y se agrega cada nombre al reclamar cada pedido (renombrados incluidos): si el
     de un huérfano ya está, se renombra en el mismo ciclo con `domain.SiguienteFolioLibre`
     (`RenameOrderFolio`). La apertura nunca falla por un 23505 del índice de nombres, aunque dos
     huérfanos traigan el mismo (los creados por la API anterior, por `move_lines` o por plataforma
     no toman el advisory).
   - **Fecha de negocio**: el reclamado conserva la suya (el día en que se tomó: la venta ocurrió ese
     día, como el pedido de antes de medianoche en un turno que cruza la medianoche, caso que ya
     existe). El cobro cuenta en el día y el turno del PAGO, como hoy (0080). Así un día sin caja
     abierta muestra lo que se vendió ese día, y el corte de hoy lo que se cobró hoy.
   - **Red de seguridad en el cobro** (revisión de arquitectura, hallazgo 1): dentro de la tx del
     cobro, con el turno ya tomado `for share`, si el pedido trae turno nulo y NO vino por la API de
     una plataforma, se reclama al turno del pago (`ClaimCounterOrder`: `update orders … where id = $1
     and register_session_id is null and not exists (platform_incoming_orders …)`) antes de insertar
     el pago. Cubre lo que el periodo del reclamo no alcanza (más viejo que el último cierre o que las
     24 h, la caja principal cambió, un turno abierto y cerrado por la API anterior). Sin esto, el
     pago caería en un turno y la venta en ninguno (defecto de la 031 D5). Los pagos previos del
     pedido no se mueven.
4. **«El turno del pedido sigue vivo»** (`domain.OrderShiftLive(hasSession, sessionStatus,
   orderStatus)`): turno abierto, **o** sin turno y pedido abierto/listo. Lo usan los cinco lugares
   que hoy comparan `session_status == 'abierta'`: dar productos (`canGiveLines`), quitar un renglón
   sin pagar (`devolucion`), cambiar opciones sin permiso (`line_modifiers`), la forma del cobro
   (`chargeOrderFrom.ShiftOpen`) y `CanSplit` de la vista. `canReceiveLines` acepta dos pedidos sin
   turno (turnos iguales incluido el nulo).
5. **Cobro**: sin cambios (sigue `ErrNoOpenRegister` dentro de la tx). El mensaje del sentinel se
   queda; el texto para quien opera lo pone el front.

### Front

1. **Franja común** `web/src/components/FranjaDeAviso.tsx` (nueva, extraída de `AvisoDeTurnoViejo`):
   fondo `orange.subtle`, icono, texto truncado y acciones; `minH="44px"`, `py={0}`, `flexShrink={0}`,
   así mide 44 px + borde con o sin botón. `AvisoDeTurnoViejo` pasa a usarla (un solo estilo).
2. `web/src/shared/AvisoDeCajaCerrada.tsx` (nuevo, sobre la franja común): «La caja está cerrada.
   Puedes vender; para cobrar hay que abrirla.» Botón «Abrir caja» → `/caja` solo con
   `can('cash.operate')`; sin el permiso, «Pídele a alguien que pueda abrirla». Sin «Ahora no».
   Lee `['cash','status']`.
3. **Disposición** (sin desbordar 600 px): Vender pasa su raíz a `Flex direction="column" h="100%"`,
   franjas con `flexShrink={0}` y el cuerpo con `flex="1" minH={0}`. En Pedidos la franja va como
   hermana ARRIBA del `Box` que se desplaza, solo en la pestaña «En curso».
4. **Aviso al cobrar** `AvisoCobrarSinCaja` (diálogo, maqueta A): «La caja está cerrada», «Para
   cobrar este pedido hay que abrir la caja. El pedido ya está en cocina y se queda guardado.»; con
   `cash.operate`: «Ahora no» y «Abrir caja»; sin él: «Pídele a alguien que pueda abrir la caja.» y
   un solo botón «Entendido». Botones de 44 px; entra a `dialogosCaben.test.tsx`.
   - **Una sola puerta**: `intentarCobrar` en Vender, la usan `cobrarLaCuenta` (ticket, píldora,
     barra angosta) y `chargeAccount` (columna de cuentas, botón naranja, «Pedidos por cobrar»); el
     tablero de Pedidos usa la misma regla en su `cobrar`. Al tocar, se hace `refetch` de
     `['cash','status']` y se decide con el resultado (no con el dato de hasta 30 s).
   - En `cobrarLaCuenta` el aviso se abre DESPUÉS de que el envío respondió (el texto dice «ya está
     en cocina»).
   - Desde la hoja «Pedidos por cobrar» el diálogo monta cerrado y se abre en el render siguiente
     (el defecto de Chakra 3.37 de `AGENTS.md` §3), con su test.
5. `CobrarSheet.loQueLee`: `NO_OPEN_REGISTER` → «La caja está cerrada» / «Ábrela para cobrar»: la
   carrera (se cerró con la hoja abierta) cae aquí. Se quita «No hay caja abierta» de `POSPage`.
6. `useEnviarCuenta`: el caso `NO_OPEN_REGISTER` ya no ocurre al enviar; se quita.
7. **No se construye**: regresar a Vender al terminar de abrir la caja (hoy «Abrir caja» ya lleva a
   `/caja` sin regreso; volver es un toque en el riel).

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
| Plataforma por API | Regla y consultas intactas; se excluye del reclamo nuevo y de la red del cobro | los tests existentes de reclamo de plataforma siguen verdes |
| Huérfano fuera del periodo (3 días sin caja, sin cierre previo) | No lo reclama la apertura; lo reclama el cobro | integración: cobrar un huérfano de hace 3 días cae en el turno del pago con su venta |
| Dos huérfanos con el mismo nombre (API anterior) | Dedupe en memoria al reclamar | integración: la apertura no truena y quedan nombres distintos |
| La principal cambia mientras se crea | Reintento y `ErrConflict`, nunca sin candado | revisión de código del predicado (no hay forma estable de cronometrarlo en test) |
| Índice 0142 | Concurrente, con Down | `migration_0142_test.go` |
| Cobrar sin caja | `ErrNoOpenRegister` como hoy | test existente + vitest del aviso |
| RLS de consultas nuevas | `inTheThreeCases` | integración bajo `appRoleStore` |

### Medición previa (T001)

En la base local restaurada (respaldo de producción del 2026-11-23): los pedidos con turno nulo que no
son de plataforma son todos de la empresa de pruebas, de julio a agosto de 2026 (anteriores a la regla
de cobrar con caja). Ninguno cae en el periodo del reclamo porque sus cajas cerraron después; solo los
alcanzaría el cobro: diez siguen abiertos o listos (vivos para `OrderShiftLive`) y, si alguien los
cobra, entran al turno del pago, que es donde entra ese dinero. La empresa real no tiene ninguno.

### Rollback

Volver a la imagen anterior basta; la 0142 puede quedarse (un índice que la anterior ignora). Lo que
queda: pedidos sin turno de mostrador creados con la nueva. La API anterior no los reclama al abrir
(su consulta pide plataforma); al volver a subir la nueva, los reclama la siguiente apertura si caen
en el periodo, y si no, la red del cobro. Lo que la API anterior cobre de esos pedidos queda con el
pago en su turno y la venta sin turno: por eso el rollback se hace con la caja abierta y se vuelve a
subir antes de cobrarlos.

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
├── migrations/0142_orders_shiftless_index.sql (+ integration/migration_0142_test.go)
├── queries/cash_sessions.sql         # LockPrimaryRegisterForShare
├── queries/orders.sql                # LockShiftlessFolioNames, FolioNamesUsedWithoutShift, RenameOrderFolio
├── queries/pedidos_de_plataforma.sql # ListOrphanCounterOrders, ClaimCounterOrder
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
