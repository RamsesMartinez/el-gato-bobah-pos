# Implementation Plan: Referencia de pedido

**Branch**: `104-referencia-de-pedido` | **Date**: 2026-12-05 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/104-referencia-de-pedido/spec.md`

## Summary

Cada pedido nuevo recibe al crearse una referencia de 18 caracteres (código de sucursal a 6 + fecha
de negocio AAMMDD + 6 al azar criptográfico sin confundibles), guardada como hecho del pedido y única
por empresa. Sustituye al «#N» en todo lo que se ve, imprime, busca o exporta. Los pedidos anteriores
conservan su número. El número por turno deja de asignarse (`daily_number = 0`) y `folio_counters`
deja de escribirse; se borran en una subida posterior. El código de sucursal (que ya existía, de 1 a
10 e inmutable) pasa a 3-6, editable desde Ajustes del negocio, y todas las sucursales reciben uno
derivado de su nombre. Detalle de decisiones en [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27.4 (server), TypeScript / React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query

**Storage**: PostgreSQL (RLS por empresa); migración `0136_order_reference.sql`

**Testing**: `go test` (domain table-driven), integración contra Postgres real y base restaurada,
vitest, Playwright e2e

**Target Platform**: API Linux + tableta/equipo de mostrador 1280×854, impresora térmica 58/80 mm

**Project Type**: web-service + web app

**Performance Goals**: crear pedido sin consultas extra salvo una lectura del código de sucursal

**Constraints**: subida con el negocio operando y la versión anterior corriendo (constitución IV)

**Scale/Scope**: ~40 archivos que muestran el número (inventario abajo)

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Generar/validar/nombrar en `domain` (`order_reference.go`); el servicio lee el código y reintenta; SQL en `queries/` + `make sqlc`; handler fino para `/branches`. |
| II. Errores | `domain.ErrValidation` / `ErrConflict` envueltos; el mapeo sigue en `httpapi.Error`. |
| III. Dinero | No toca dinero. |
| IV. TDD | Tabla de `NewOrderReference`/`ParseOrderReference`/`ValidBranchCode`/`OrderLabel` antes del código; test de migración con base restaurada y dos empresas; `inTheThreeCases` para `ListBranches`, `SetBranchCode` y `FindSaleByReference`; concurrencia de dos pedidos del mismo turno (nombre único, referencias distintas). |
| IV. Migración tolera la versión anterior | Solo agrega columna nullable, quita un único (relaja) y cambia funciones; `daily_number` sigue `not null`. Excepción declarada: la forma del código se estrecha en esta subida (R4) — el único efecto en la vieja es un alta de empresa con slug largo, cerrado redefiniendo `headquarters_code`. |
| V. Seguridad | `PATCH /branches/{id}/code` con `RequirePermission(business.configure)`; validación en servidor; 404 igual para sucursal de otra empresa; búsqueda parametrizada. |
| VI. YAGNI | Sin relleno retroactivo, sin pantalla de sucursales completa: solo código. |
| VII. Idioma | Identificadores en inglés (`reference`, `ValidBranchCode`), textos en español. |
| VIII. Puertas | «Más de una sucursal» ya cruzada: la referencia lleva la sucursal. «Más de una caja vendiendo a la vez»: el candado nuevo es por turno, no global. ¿Se puede agregar después al mismo costo? La referencia de pedidos ya creados **no** (sería inventarla): por eso se guarda desde el primer pedido. |

Resultado: pasa, con la excepción de R4 justificada.

## Pantallas y maquetas

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Ticket y comanda (58/80 mm) | [maqueta](https://claude.ai/artifact/BcMjf17qexw3aFRJLTejXY) | B | La referencia en su propio renglón, más grande y centrada: es lo que el cliente usa para reclamar o facturar, y cabe en una línea a 58 mm. Comanda: nombre grande y la referencia debajo, donde iba el #N. |
| Tablero de pedidos y cobro | [maqueta](https://claude.ai/artifact/FJQWp3VDoJHyLSycBXy4Ut) | C | En las tarjetas del tablero (en curso y cerrados) solo los 6 caracteres del final, donde iba el #N; la referencia completa va en el encabezado del cobro, ticket, Ventas y lo demás. |
| Ajustes del negocio › Sucursales | [maqueta](https://claude.ai/artifact/Rsss2Wyh3QrWMGKmqtzeqN) | B | Renglón con nombre y código, botón «Cambiar» que abre un diálogo con el campo y la referencia de ejemplo en vivo; se cambia rara vez y el diálogo dice que los pedidos anteriores conservan la suya. |

Medido en las maquetas (pantalla real, 1280×854, pedidos de ejemplo): 3 tarjetas completas sin
desplazar en el tablero, igual que hoy; tarjeta de 238 px, sin crecer; la referencia no se trunca.

Presupuesto de alto: en el tablero los 6 caracteres reemplazan al «#N» sin agregar renglones; en el
ticket la referencia agrega un renglón; en Ajustes es una sección nueva con una fila por sucursal.

## Inventario: todo lugar que muestra, imprime, busca o exporta el número

Cada renglón tiene su tarea en `tasks.md`. «Etiqueta» = `orderRef(o)` en web /
`domain.OrderLabel` en Go: referencia si existe, si no `#N`.

### Backend (datos y textos)

| # | Archivo | Qué hace hoy | Cambio |
|---|---|---|---|
| B1 | `server/queries/orders.sql` `CreateOrder` | inserta `daily_number` del contador | + `reference`, `on conflict … do nothing`; `NextFolioNumber` deja de llamarse |
| B2 | `server/queries/orders.sql` (4 lecturas de pedido/tablero, `FindOrderByPlatformRef`) | devuelven `daily_number` | + `o.reference` |
| B3 | `server/internal/app/orders.go` `createInTx` | número + nombre bajo el candado del contador | candado por turno, código de sucursal, referencia con reintento |
| B4 | `server/internal/app/orders.go` vistas (`OrderView`, tablero, :747, :926, :1012) | `Number` | + `Reference` |
| B5 | `server/internal/app/orders.go:707` conflicto de folio de plataforma | «pedido Tigre (#12)» | `domain.OrderLabel` |
| B6 | `server/internal/app/move_lines.go` `newOrderLike` y respuesta `to` | número del contador | referencia propia, `Reference` en la vista |
| B7 | `server/internal/app/pedidos_de_plataforma.go` aceptar, `turnoYFolio`, `ReclamarHuerfanos`, `PedidoAceptado` | número del turno | referencia al crear (sucursal de la tienda), número 0, `Reference` |
| B8 | `server/internal/app/accounts.go` (`AccountView`) | `Number` | + `Reference` |
| B9 | `server/internal/app/cash_deps.go` pendientes al cerrar (:468), `PendingOrder` (:493), ventas del turno (:563), pagos devueltos (:599), devoluciones (:619), deudores (:680) | `#N` armado a mano | `domain.OrderLabel` y `Reference` |
| B10 | `server/internal/domain/fiado.go` `NoOwingOrders` | `#N` | `OrderLabel` |
| B11 | `server/internal/app/cash_report.go:356`, `backoffice.go` `SessionSaleView` | `DailyNumber` | + `Reference` |
| B12 | `server/internal/app/audit_read.go` `orderLabel` + `queries/audit.sql` | «Venta #12» | `domain.OrderLabel` con `o.reference` |
| B13 | `server/internal/app/sales.go` + `queries/sales.sql` (5 listas, 2 gemelas, orden por folio) | `daily_number` | + `reference`, orden por `reference, daily_number`, `FindSaleByReference`, `FindSalesByLegacyNumber` |
| B14 | `server/queries/cash_sessions.sql` (:176, :189), `cash_history.sql` (:123, :152, :165) | `daily_number` | + `o.reference` |
| B15 | `server/queries/pedidos_de_plataforma.sql` `ClaimPlatformOrder` | asigna número | número 0 |
| B16 | MCP (`internal/httpapi/mcp*.go`) | reenvía las vistas de arriba | sin cambio de código: recibe `reference`; se verifica con un test de una herramienta de pedidos |
| B17 | Correos (`internal/mailtpl`) | no nombran pedidos | sin cambio (verificado por grep) |
| B18 | CSV (`inventory_health_csv.go`) | no lleva pedidos | sin cambio |
| B19 | `/branches` nuevo + `CreateCompany` (`queries/companies.sql`) | — / `headquarters_code(slug)` | `ListBranches`, `SetBranchCode`; matriz con `branch_code_from_name` |

### Web

| # | Archivo | Cambio |
|---|---|---|
| W1 | `web/src/utils/printReceipt.ts` (:176 título, :204 renglón, :301) | nombre en su renglón y la referencia en uno propio, 16 px centrada; pre-cuenta sin referencia — Maquetas fila «Ticket» |
| W2 | `web/src/utils/printKitchen.ts` (:75, :79, :96, :97) | folio grande = nombre o referencia; secundario = referencia — Maquetas fila «Ticket» |
| W3 | `web/src/features/pos/POSPage.tsx` (:88, :901, :907) | etiqueta |
| W4 | `web/src/features/pos/Ticket.tsx` (:124), `cuentaEnPantalla.ts` (:54, :167), `cuentaImpresa.ts` (:52) | `numero` → `referencia` |
| W5 | `web/src/features/pos/TodasLasCuentasSheet.tsx` (:61, :106) | muestra y filtra por referencia |
| W6 | `web/src/features/orders/OrdersBoardPage.tsx` (:429, :434, :660, :662) | nombre o referencia en grande; en el renglón gris solo los 6 del final (`orderRefShort`) — Maquetas fila «Tablero» |
| W7 | `web/src/shared/CobrarSheet.tsx` (:173, :392, :397, :512, :570, :573) | referencia completa bajo el nombre — Maquetas fila «Tablero» |
| W8 | `web/src/shared/cobro/MoveToOrder.tsx` (:44, :46, :76) | muestra y filtra por referencia |
| W9 | `web/src/features/orders/CancelPendingSheet.tsx` (:45) | etiqueta |
| W10 | `web/src/features/orders/DevolucionSheet.tsx` (:81) | etiqueta |
| W11 | `web/src/shared/entrantes/ColumnaPorAceptar.tsx` (:69) | «Pedido CEN000… aceptado» |
| W12 | `web/src/features/sales/SalesPage.tsx` (:172-:180 buscador, :209-:210) | etiqueta; rótulo «Referencia o folio de plataforma» |
| W13 | `web/src/features/sales/SaleDetailDialog.tsx` (:91) | etiqueta |
| W14 | `web/src/features/caja/turno.tsx` (:848, :863, :900, :903, :926) | etiqueta |
| W15 | `web/src/features/caja/reporte.tsx` (:670) | etiqueta |
| W16 | `web/src/api/*.ts`, `types/pos.ts` (:503) | `reference?: string \| null` en los tipos |
| W17 | `web/src/features/admin/BusinessSettingsPage.tsx` + `settings/BranchCodesSection.tsx` | sección «Sucursales» de `SettingsLayout`: renglón por sucursal y diálogo «Cambiar» — Maquetas fila «Sucursales» |
| W18 | `web/src/utils/orderRef.test.ts` + `sin-numero-de-pedido.test.ts` | etiqueta y guardia estática |

Lo que **no** cambia: «Corte #id», «turno #id» y «Pago N» (no son el número del pedido);
`CorreccionesDelCorte` (no nombra pedidos).

### Pruebas que hay que mover

Los ~28 tests y e2e que hoy afirman `#N` (`web/e2e/fecha-y-folio.spec.ts` entre ellos) se
actualizan a la referencia; `fecha-y-folio` cambia su afirmación de «el folio corre por turno» a
«la fecha de la referencia es la fecha de negocio».

## Bordes pensados antes del código

| Borde | Qué pasa | Test |
|---|---|---|
| Cambiar código con pedidos | la referencia vieja no cambia (no se recalcula) | integración: cambiar código, leer pedido viejo |
| Código inválido (`ce-n`, `AB`, `ABCDEFG`, vacío, acentos) | 400 | domain table + handler |
| Código repetido en la empresa | 409; en otra empresa se permite | integración bajo `appRoleStore` |
| Sucursal de otra empresa | 404 (RLS) | `inTheThreeCases` |
| Pedido anterior | sin referencia, se busca por `#N` | integración Ventas |
| Versión vieja en el traslape | escribe número del contador; la nueva escribe 0; no choca porque el único se quitó | test de migración: insert con número repetido 0 en el mismo turno pasa |
| Plataforma / webhook / huérfano reclamado | referencia al aceptar con la sucursal de la tienda; reclamar no la toca | integración |
| Dos tabletas a la vez | nombres distintos (candado por turno), referencias distintas | integración concurrente |
| Choque de sufijo | reintento | unitario con generador inyectado que repite |
| Búsqueda en minúsculas/espacios | normaliza | domain table + integración |
| Turno que cruza medianoche | fecha = `business_date` del pedido (reloj del negocio, 0062) | unitario de servicio con reloj fijo |
| Código de 7+ metido por SQL | el check lo rechaza | test de migración |

## Project Structure

### Documentation (this feature)

```text
specs/104-referencia-de-pedido/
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
├── migrations/0136_order_reference.sql
├── queries/{orders,sales,audit,cash_sessions,cash_history,pedidos_de_plataforma,companies,branches}.sql
├── internal/domain/order_reference.go (+ _test)
├── internal/app/{orders,move_lines,pedidos_de_plataforma,accounts,cash_deps,cash_report,backoffice,audit_read,sales,branches}.go
├── internal/httpapi/{handlers_branches.go,router.go}
└── internal/integration/order_reference_test.go, migration_0136_test.go
web/src/
├── utils/orderRef.ts (+ test), sin-numero-de-pedido.test.ts
├── features/admin/BranchCodesSection.tsx
└── (archivos W1-W16)
```

**Structure Decision**: monorepo existente `server/` + `web/`; sin paquetes nuevos.

## Complexity Tracking

| Violation | Why Needed | Simpler Alternative Rejected Because |
|-----------|------------|-------------------------------------|
| Check del código de sucursal estrechado en la misma subida (IV) | un código de 7+ tumbaría la creación de pedidos | dejarlo para la siguiente subida deja ese camino abierto durante todo un ciclo |

## Revisión de arquitectura (2026-12-05) — cambios incorporados

`db-architect` y `tablet-ui-reviewer` sobre este plan: cambios requeridos. Lo que se ajustó y prevalece
sobre lo escrito arriba y en research/data-model:

### Base de datos

1. **Restricción con nombre, no índice parcial.** sqlc no conoce `orders.company_id` (0023, DDL
   dinámico): `on conflict (company_id, reference) where …` rompe `make sqlc`, y un `on conflict do
   nothing` sin objetivo silenciaría también la idempotencia por `client_uuid` (un reenvío se leería
   como choque de referencia). Queda `constraint orders_reference_key unique (company_id, reference)`
   (los nulos no chocan) y el insert usa `on conflict on constraint orders_reference_key do nothing`.
2. **Dos migraciones.** `0136_order_reference.sql` (transaccional, `set local lock_timeout = '3s'`):
   columna, check `not valid`, quitar `orders_folio_turno_key`, funciones y relleno de `branches`.
   `0137_order_reference_index.sql` (`-- +goose NO TRANSACTION`): `create unique index concurrently`
   y `alter table … add constraint orders_reference_key unique using index` (cambio de catálogo breve).
   Nada construye el índice con escrituras bloqueadas.
3. **Down reversible de verdad.** 0136 Down: renumera los pedidos con `daily_number = 0` y turno,
   por turno y en orden de id, encima del máximo previo; resiembra `folio_counters` con el máximo por
   turno (`insert … on conflict do update`); re-agrega `orders_folio_turno_key`; restaura trigger,
   check `{1,10}` y `headquarters_code`; borra la columna. Los códigos derivados no se recuperan (el
   check viejo los acepta). No hay `raise exception`, así que no necesita renglón en
   `guardedDownCleanup`; si el test de migración lo pide, se agrega.
4. **Candado del nombre dentro de `resolverFolio`**, que llaman crear, pasar renglones y aceptar de
   plataforma: `pg_advisory_xact_lock(hashtextextended('folio:' || turno, 0))`, siempre DESPUÉS del
   `for share` sobre el turno. Sin turno (pedido huérfano de plataforma) no se toma: no se elige
   nombre ahí.
5. **`citext` acepta minúsculas en el check**: el trigger de update hace `new.code := upper(new.code)`
   y el servicio normaliza; test de PATCH en minúsculas seguido de un pedido.
6. **Relleno de códigos**: temporales `'T' || id` mientras el check sigue `{1,10}`, luego derivados,
   luego el check `{3,6}`. Acentos con `translate()` explícito (Ñ→N, Á→A…), probado con nombres
   acentuados.
7. **`headquarters_code(slug)`**: completa con `0` hasta 3 y corta en 6 (slugs `a`, `--`, `ñ`).
8. Orden con nulos explícito; `orders.reference` a `noPersonalData`; porqué de `branches.code`
   actualizado.
9. Puerta: mientras `folio_counters` exista, volver al número por turno es reversible; la subida que
   lo borre ya no lo es — se dice en esa subida.

### Pantallas

10. **`number` ya no es identidad**: con 0 en todos, ninguna `key` ni comparación usa `number`
    (`turno.tsx:899` → `key={o.id}`); guardia estática contra `key={…number}`. `orderRef` nunca
    devuelve `#0`.
11. **Buscar por los 6 del final**: «Todas las cuentas» y «Pasar a otro pedido» filtran con
    *contiene* sobre la referencia normalizada (desde 3 caracteres); Ventas con
    `FindSalesByReferenceSuffix` en el periodo.
12. **Ventas, columna «Folio» sin orden** (`Table.ColumnHeader`); `sort=folio` se sigue aceptando y
    ordena por `opened_at`. Se borra el comentario que decía que el folio es el número del turno.
13. **Sin repetir la referencia**: cobro muestra el renglón gris solo si hay nombre; el botón dice
    «Cobrar» a secas; en «Pasar a otro pedido» el hint no repite la referencia cuando ya es la
    etiqueta; en el tablero sin nombre el título es la referencia completa y el renglón gris no la
    repite. Los 6 del final llevan `title`/`aria-label` con la referencia completa.
14. **Donde va después del nombre, la referencia no se trunca**: `turno.tsx` (nombre truncable,
    referencia aparte sin encoger), `SaleDetailDialog` (referencia en su renglón bajo el título),
    `reporte.tsx` (referencia en la celda y nombre en un segundo renglón `xs`).
15. **Comanda**: `.num` en negro y 800 (la térmica imprime a 1 bit).
16. `ColumnaPorAceptar` ramifica por `reference`; la pre-cuenta **no** lleva referencia (es una cuenta
    sin pedido) — spec ajustada; `sampleTicketOrder()` lleva una referencia de ejemplo.
17. Archivo: `features/admin/settings/BranchCodesSection.tsx`; revisar `SettingsLayout` y sus tests.
    Buscador de Ventas: `minW` 200 px.
