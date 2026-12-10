# Implementation Plan: Cobrar sin abrir caja, como ajuste del negocio

**Branch**: `110-cobrar-sin-arqueo` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/110-cobrar-sin-arqueo/spec.md`

## Summary

Un booleano por empresa, `business_settings.charge_without_register` (apagado por omisión). Encendido,
el cobro que no encuentra turno abierto de la caja principal inserta el pago con
`register_session_id` nulo y su `business_date` (la columna ya es nullable desde 0007 y Ventas ya es
por día). El resto de la caja ya sabe tratar «una caja sin arqueo» (spec 047): con el ajuste
encendido, toda caja se trata como `counts_cash = false` **al leerla** (no se escribe la columna), y
así abrir turno se niega, los gastos en efectivo salen fuera de corte sin preguntar y el front ya
etiqueta y filtra esas cajas. La restricción `cash_registers_primary_counts` (0099) no se toca: el
ajuste de la empresa manda sobre la columna mientras está encendido.

**Una migración (0144)**, aditiva:
- `alter table business_settings add column charge_without_register boolean not null default false`
  (solo metadatos en Postgres ≥ 11; la API anterior no la lee).
- `alter table order_payment_voids alter column register_session_id drop not null` (devolver el
  pago mal cobrado sin turno, FR-009). La API anterior nunca selecciona esa columna (solo la usa en
  `where` e `insert`), así que un nulo no le rompe ningún scan.

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, Chakra UI v3, TanStack Query

**Storage**: PostgreSQL con RLS por empresa; una columna nueva y un `drop not null` (0144)

**Testing**: `go test` (unitarios de `domain`, integración contra Postgres bajo `appRoleStore` con
`inTheThreeCases`), vitest, Playwright a 1024×600

**Target Platform**: tabletas de 7 a 10 pulgadas (1024×600), API Linux

**Project Type**: web-service + SPA

**Performance Goals**: un cobro sin turno agrega una lectura `for share` de la fila de ajustes de su
empresa (una fila); nada más en el camino con caja

**Constraints**: la API anterior convive con la nueva durante la subida; el ajuste nace apagado

**Scale/Scope**: cualquier empresa; por empresa, no por sucursal

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Reglas puras en `domain` (`CanEnableChargeWithoutRegister`, `PaymentVoidableWithoutShift`, `EffectiveCountsCash`); candados y transacciones en `app`; consultas en `queries/*.sql` + `make sqlc`; handler fino nuevo `SetChargeWithoutRegister`. |
| II. Errores | Sentinels nuevos `ErrRegisterOpenForSetting` (409 `CASH_SESSION_OPEN`) y `ErrChargesWithoutRegister` (409 `CHARGES_WITHOUT_REGISTER`), mapeados solo en `httpapi.Error`. |
| III. Dinero | No cambia ningún cálculo. Test `TestUnCobroSinCajaSeCuentaUnaSolaVez`: el cobro sin turno sale una vez en Ventas por método del día y en ningún corte; y al apagar y abrir caja, un pedido ya cobrado no entra al turno (`TestApagarElAjusteNoMeteAlTurnoLoYaCobrado`). |
| IV. TDD | Bordes enumerados en *Formas de fallar*, cada uno con su test antes del código. Integración bajo `appRoleStore` con `inTheThreeCases` para las consultas nuevas. |
| IV. Migración tolera versión anterior | 0144 aditiva (columna con default; `drop not null` sobre una columna que la API anterior no lee). Durante el traslape el ajuste está apagado en toda empresa. Su test `migration_0144_test.go`; su Down se niega con devoluciones sin turno y lleva renglón en `guardedDownCleanup`. |
| V. Seguridad | El endpoint nuevo cuelga de `RequirePermission(PermCashConfigure)`; nada se decide por rol. El front decide mostrar el interruptor con `can('cash.configure')`, solo como espejo. |
| VI. YAGNI | Sin «cierre del día» ni resumen por correo sin caja; sin ajuste por sucursal; sin tocar `counts_cash`. |
| VII. Idioma | Identificadores en inglés (`charge_without_register`, `chargeWithoutRegister`); textos en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Sí: el pago sin turno guarda día, método, propina, terminal y quién cobró, los mismos hechos que uno con turno. «Más de una caja vendiendo a la vez» no se cierra más: el cobro sin turno solo usa una caja para resolver la terminal (la principal de la sucursal, como hoy). |
| Tableta | Interruptor de 44 px (`Interruptor` de la misma página), confirmación con `ConfirmSheet`, aviso de Caja con componentes comunes; sin `<select>`. |
| Permisos, no roles | `cash.configure` en servidor y `can()` en el front. |

Resultado: pasa sin excepciones.

## Diseño

### Backend

1. **Leer el ajuste**. `GetBusinessSettings` trae `charge_without_register`. Consultas nuevas en
   `settings.sql`: `GetChargeWithoutRegister` (sin candado, `coalesce(..., false)`) y
   `LockChargeWithoutRegister` (`for share`, para las transacciones que deciden con él).
2. **Cambiar el ajuste** (`CashReportService.SetChargeWithoutRegister`, patrón de
   `SetCashCloseOpenerMode`): en una transacción, `LockChargeWithoutRegisterForUpdate`; si no cambia,
   nada; al encender, `OpenSessionRegisterNames` (cajas de la empresa con turno abierto, bajo RLS) y
   `domain.CanEnableChargeWithoutRegister(abiertas)` → `ErrRegisterOpenForSetting` con los nombres;
   `SetChargeWithoutRegister`; bitácora `settings.charge_without_register` (antes/después). Ruta
   `PUT /settings/charge-without-register` `{ "enabled": bool }` (ausente = 400), permiso
   `cash.configure`.
3. **Candados** (SC-004). El cambio toma la fila de ajustes `for update` y LUEGO lee los turnos
   abiertos. La apertura (`OpenSession`) toma la caja `for update` (como hoy) y luego el ajuste
   `for share`; encendido → `ErrChargesWithoutRegister`. Si la apertura confirma primero, el cambio
   ve su turno; si el cambio confirma primero, la apertura ve el ajuste. El cobro sin turno toma el
   ajuste `for share`, así que apagarlo espera a los cobros en curso y ningún pago sin turno nace con
   un turno ya abierto. Orden: caja → ajustes (apertura); turno → ajustes → caja (cobro, solo cuando
   NO hay turno); ajustes → lectura de turnos sin candado (cambio). Sin ciclo.
4. **Cobro** (`OrdersService.Charge`): si `LockOpenPrimarySession` no da turno,
   `LockChargeWithoutRegister`; apagado → `ErrNoOpenRegister` (como hoy); encendido →
   `LockPrimaryRegisterForShare` para la terminal (`resolveTerminal` con la principal de la sucursal) y
   `RegisterSessionID: nil`. Sin `ClaimCounterOrder` (no hay turno al cual reclamar).
   `chargeOrderFrom.ShiftOpen` ya acepta el pedido sin turno.
5. **Devolución** (`recordRefundParts`): sin turno y con salida del cajón, con el ajuste encendido se
   registra sin movimiento de caja (no hay cajón que cuadrar); apagado, `ErrCashRefundNeedsOpenRegister`
   como hoy.
6. **Devolver un pago** (`VoidPayment`): un pago sin turno se devuelve si
   `domain.PaymentVoidableWithoutShift(ajuste, díaDelPago, hoy)` (ajuste encendido y mismo día de
   negocio); el renglón de `order_payment_voids` va con turno nulo. Con turno, sin cambios.
7. **Cajas como «sin arqueo»** (`domain.EffectiveCountsCash(counts, chargeWithoutRegister)`): la usan
   `OpenSession` (antes de pedir conteo y dentro de la tx: `ErrChargesWithoutRegister`),
   `paymentRegisterState` (gastos: fuera sin preguntar), `SetPaymentInCount` y `CashRegisters`
   (`GET /cash-registers`, que el front ya lee para etiquetar «sin arqueo» y filtrar `cajasConTurno`).
   `AllCashRegisters` (Administrar) sigue mostrando la columna tal cual.
8. **Estado de caja** (`EstadoDeCaja`, `GET /cash-status`): agrega `chargeWithoutRegister`.
9. **Nombres sin turno** (`usedFolioNames`): con el ajuste encendido, `FolioNamesUsedOnBusinessDay`
   (pedidos sin turno de la sucursal del día de negocio de hoy). Apagado, el periodo de la 108.
10. **Reclamo al abrir** (`ListOrphanCounterOrders`): agrega `and not exists (select 1 from
    order_payments p where p.order_id = o.id)`. Un pedido con un cobro ya tiene su dinero fuera de
    corte; meterlo al turno pondría en el corte una venta sin su dinero (FR-012). La red del cobro
    (`ClaimCounterOrder`) no cambia: un pedido a medio cobrar entra al turno donde se cobra lo que
    falta, como decidió la 108.
11. **Entregados** (`desdeCuandoSeVenLosEntregados`): con el ajuste encendido, medianoche.
12. **Resumen diario, propinas por turno, fondo fijo, movimientos de caja**: sin cambios; necesitan
    turno y con el ajuste no lo hay (spec, *Decisiones*).

### Front

1. `posApi.cashStatus` y `BusinessSettings`: `chargeWithoutRegister?: boolean` (opcional: el front
   sube antes que la API).
2. `cajaCerrada.tsx`: `AvisoDeCajaCerrada` no se pinta y `useCobrarConCaja` cobra directo cuando
   `chargeWithoutRegister`.
3. **Ajustes › Caja**: interruptor «Cobrar sin abrir caja», solo con `can('cash.configure')`.
   Encender pide confirmación (`ConfirmSheet`) con lo que deja de existir; apagar no. El 409
   `CASH_SESSION_OPEN` se muestra con el nombre de la caja. Disposición: la elegida en *Pantallas y
   maquetas*.
4. **Caja** (`/caja`, `turno.tsx`): con el ajuste encendido, en vez de «No hay cajas configuradas»,
   el aviso de que el negocio cobra sin abrir caja con su enlace a Ajustes; el histórico sigue en su
   pestaña. Disposición: la elegida en *Pantallas y maquetas*.
5. `mensajes`: textos de `CHARGES_WITHOUT_REGISTER` y `CASH_SESSION_OPEN`.

### Formas de fallar (constitución IV) y su test

| Borde | Decisión | Test |
|---|---|---|
| Ajuste apagado: nada cambia | Default false; cobro sin turno sigue 409 | integración existente de la 108 + migración |
| Encender con turno abierto | 409 con nombres | integración |
| Encender y abrir a la vez | Ajustes `for update` vs `for share` | integración con dos transacciones: nunca ajuste encendido y turno abierto |
| Abrir con el ajuste encendido | 409 `CHARGES_WITHOUT_REGISTER` | integración |
| Cobro sin turno cuenta una vez | `business_date` del día, turno nulo | `TestUnCobroSinCajaSeCuentaUnaSolaVez` (Ventas por método y ningún corte) |
| Cobro con tarjeta sin turno | Terminal de la principal de la sucursal | integración |
| Apagar con cobro en curso | Cobro toma ajustes `for share` | integración: apagar espera al cobro |
| Apagar y abrir: lo cobrado no entra | `not exists` pagos en el reclamo | `TestApagarElAjusteNoMeteAlTurnoLoYaCobrado` |
| Apagar y abrir: lo no cobrado entra | Regla de la 108 | mismo test |
| Devolución en efectivo sin turno | Sin movimiento de caja con ajuste; error sin él | integración, ambos lados |
| Devolver pago sin turno | Mismo día y ajuste encendido; ayer no | unitario `PaymentVoidableWithoutShift` + integración |
| Gasto en efectivo | Fuera sin preguntar | unitario `EffectiveCountsCash` + integración |
| Marcar un gasto para el arqueo con el ajuste | 400 | integración |
| Nombres sin turno con el ajuste | Únicos en el día | integración |
| Entregados con corte «turno»/«cierre» | Medianoche | integración del servicio |
| Cambiar sin permiso | 403 | test del router |
| `enabled` ausente | 400 | test del handler |
| RLS de las consultas nuevas | `inTheThreeCases` | integración bajo `appRoleStore` |
| Migración 0144 | Default false, `drop not null`, Down guardado | `migration_0144_test.go` + renglón en `guardedDownCleanup` |
| Front: franja y aviso | Ocultos con el ajuste | vitest de `cajaCerrada` |
| Front: confirmación al encender | Solo al encender | vitest de `BusinessSettingsPage` |

### Rollback

Primero apagar el ajuste en toda empresa que lo tenga encendido (la API anterior no cobra sin turno:
con el ajuste encendido y la API anterior, cobrar respondería «abre la caja» y abrir sí funcionaría).
Después la imagen anterior. El Down de la 0144 se niega si hay pagos devueltos sin turno; desde el
primero, el rollback de la migración es dejar la columna o restaurar el respaldo.

## Pantallas y maquetas

Dos piezas en pantallas existentes: el interruptor con su confirmación en Ajustes del negocio › Caja,
y la pantalla de Caja con el ajuste encendido. Vender y Pedidos solo dejan de mostrar la franja y el
aviso (se quita, no cambia su disposición).

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Ajustes › Caja: «Cobrar sin abrir caja» | [maquetas](https://claude.ai/artifact/7qpfXrSYmrT2xQEsZ8ERjJ) | pendiente del dueño | — |
| Caja con el ajuste encendido | [maquetas](https://claude.ai/artifact/CCuzoa4wBVDn4Kg3WeVkWp) | pendiente del dueño | — |

## Project Structure

### Documentation (this feature)

```text
specs/110-cobrar-sin-arqueo/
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
├── migrations/0144_charge_without_register.sql (+ integration/migration_0144_test.go)
├── queries/settings.sql              # Get/Lock/Set del ajuste
├── queries/cash_sessions.sql         # OpenSessionRegisterNames
├── queries/orders.sql                # FolioNamesUsedOnBusinessDay
├── queries/pedidos_de_plataforma.sql # ListOrphanCounterOrders: sin pedidos con cobro
├── internal/domain/charge_without_register.go (+ _test)
├── internal/app/cash_tolerance.go    # SetChargeWithoutRegister
├── internal/app/cash_shift.go        # OpenSession, EstadoDeCaja
├── internal/app/orders.go            # Charge, usedFolioNames, entregados
├── internal/app/devolucion.go        # recordRefundParts, VoidPayment
├── internal/app/expenses.go          # paymentRegisterState, SetPaymentInCount
├── internal/app/backoffice.go        # CashRegisters
├── internal/httpapi/handlers_cash.go, router.go, respond.go
└── internal/integration/cobrar_sin_caja_test.go
web/src/
├── api/pos.ts, api/mensajes.ts
├── shared/cajaCerrada.tsx (+ test)
├── features/admin/BusinessSettingsPage.tsx (+ test)
└── features/caja/turno.tsx (+ test)
docs/mecanica/caja-y-cobro.md, docs/mecanica/gastos.md
```

**Structure Decision**: monorepo existente `server/` + `web/`.

## Complexity Tracking

Sin violaciones.
