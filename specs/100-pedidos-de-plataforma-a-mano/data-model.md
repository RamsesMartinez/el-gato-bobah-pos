# Data Model: Pedidos de plataforma a mano

## Migración 0131 (`0131_platform_order_capture.sql`) — solo agrega

| Tabla | Columna | Tipo | Regla |
|---|---|---|---|
| `orders` | `discount_absorbed_by` | `text null` | `check (discount_absorbed_by in ('store','platform'))`; `check (discount_absorbed_by is null or delivery_platform_id is not null)` |
| `orders` | `platform_portal_total` | `numeric(10,2) null` | `check (platform_portal_total is null or (platform_portal_total >= 0 and delivery_platform_id is not null))` |
| `order_drafts` | `discount_absorbed_by` | `text null` | solo `check (discount_absorbed_by in ('store','platform'))` |
| `order_drafts` | `platform_portal_total` | `numeric(10,2) null` | solo `check (platform_portal_total >= 0)` |
| `permissions` | fila 42 `orders.correct_charges`, área `orders` | | `system_role_permissions (1, 42)`: solo el sugerido de administración |

- **Tolera la versión anterior corriendo**: las cuatro columnas son nulas y sin default que la API
  vieja tenga que mandar. Los `check` se cumplen con `null`. Un pedido viejo que la API vieja pone
  en descuento 0 con `discount_absorbed_by` puesto por la nueva violaría el segundo check: la API
  nueva limpia `discount_absorbed_by` en el mismo `update` que baja el descuento, y la vieja no lo
  conoce, así que su `SetOrderDiscount` a 0 **sobre un pedido con absorbente puesto** fallaría. Se
  evita con el check escrito como `discount_absorbed_by is null or delivery_platform_id is not null`
  (sin exigir descuento > 0 en la base); la regla «solo con descuento» vive en `domain` y en el
  servicio. Así la versión vieja nunca choca.
- **Ningún `check` cruzado en `order_drafts`**: `UpdateDraftHeader` reescribe la cabecera completa y la
  API vieja no nombra las columnas nuevas; si le quita el descuento o la plataforma a una cuenta con
  absorbente o total del portal, un `check` cruzado le daría 500. Las reglas cruzadas viven en
  `domain` y la API nueva limpia las dos columnas en el mismo `UpdateDraftHeader`.
- **`discount_absorbed_by` vale solo con `discount_total > 0`**: la base puede quedar con absorbente y
  descuento 0 (la API vieja baja el descuento sin conocer la columna). Vista, reportes y MCP lo leen
  como nulo en ese caso; test.
- **`null` en un pedido de plataforma con descuento es «no se registró»**, no «la tienda» (11 pedidos
  así en el respaldo). Nadie lo lee como `store` ni se rellena desde `platform_settlements`.
- **Candados**: `set local lock_timeout = '3s'` y un solo `alter table` por tabla (columnas + `check
  not valid`), y luego `validate` (patrón de la 0122). Si no consigue el candado, la API nueva no
  arranca y la vieja sigue atendiendo.
- **Down**: se niega si hay valores no nulos en las columnas nuevas de `orders` u `order_drafts` (son
  hechos irrecuperables) o si una empresa le quitó `orders.correct_charges` a un rol. Luego borra el
  permiso 42 (overrides, sugeridos, catálogo) y las columnas. Renglón en `guardedDownCleanup`
  (`harness_restaurado_test.go`) que pone en nulo las cuatro columnas y borra los overrides del 42.
- **Respaldo anónimo**: `orders.discount_absorbed_by` y `order_drafts.discount_absorbed_by` → 
  `noPersonalData` (dos valores, sin persona). `platform_portal_total` es número.

## Entidades y reglas (en `domain`)

### ChargeCorrection (pura)

Entrada: renglones vivos (id, cantidad, `unit_price`, `modifiers_total`), precios unitarios nuevos
por renglón, descuento actual y nuevo (monto, absorbente), `delivery_fee`, pagos (id, método,
monto, propina, `affects_cash_drawer`, `auto_declare`, plataforma del método, turno abierto o
cerrado, `covered`/`split_of`), si hay devoluciones, plataforma del pedido.

Salida: renglones con `line_total` nuevo, subtotal, total, y **un** ajuste de pago (id, monto
viejo, monto nuevo, si se anula, si el turno está cerrado) o error.

Reglas (cada una es un caso de la tabla de tests):

1. Pedido sin plataforma → `ErrNotPlatformOrder`.
2. Pedido cancelado o reembolsado, o con devolución → `ErrConflict` con texto.
3. Pedido no saldado (pagado ≠ total) → `ErrChargeCorrectionNeedsSettled`.
4. Ningún pago con método de la plataforma del pedido que no afecte cajón → `ErrNoPlatformPayment`.
5. Algún pago con `covered` o `split_of` → `ErrChargeCorrectionSplit`.
6. Δ = total nuevo − total viejo. Δ = 0 → sin ajuste de pago (sí puede cambiar el absorbente).
7. El ajuste va al pago de plataforma «en línea» de mayor monto; si tras el ajuste quedaría < 0 →
   `ErrChargeCorrectionTooLarge`; = 0 con propina > 0 → mismo error; = 0 sin propina → anular.
8. Turno cerrado: se decide con la **foto**, no con el catálogo de hoy. Se mueve solo si la fila de
   `register_session_totals` de ese método existe, tiene `declared = expected` y
   `affects_cash_drawer = false`; si no → `ErrClosedShiftCountedMethod`. Un pago con
   `card_terminal_id` se rechaza siempre (`session_terminal_counts`). Un pago con
   `register_session_id` nulo (de plataforma, en espera de turno) no tiene foto que mover.
9. Un pago que afecta cajón en turno cerrado **no se toca nunca**; como el ajuste nunca lo elige,
   la regla se verifica en el test con un pedido que mezcla efectivo de turno cerrado y plataforma.
10. Precio unitario y descuento validados con `ValidMoney`, redondeados con `Round2`; descuento ≤
    subtotal; total ≥ 0.

### ModifierEditPlan (pura)

Entrada: producto del renglón, grupos permitidos con mín/máx y opciones (id, grupo, activa,
`max_per_line`, precio en la lista del pedido), selección vieja y nueva (opción, cantidad),
cantidad del renglón, si el pedido tiene pagos.

Cambiar la cantidad de una opción que se queda se trata como salir y entrar completa.

Salida: opciones que salen, opciones que entran, `modifiers_total` nuevo por unidad, `line_total`
nuevo, o error (grupo fuera de mín/máx nombrando el grupo, opción de otro grupo, opción inactiva
que entra, `MODIFIERS_CHANGE_PRICE_WITH_PAYMENTS`, «No Aplica» con otra del mismo grupo).

### NotApplicableOption

Se reconoce por nombre normalizado (`no aplica`, sin acentos ni mayúsculas). Excluyente dentro de su
grupo al capturar (FR-018) y al editar. Solo nombre: no se agrega columna (YAGNI; se puede marcar
después al mismo costo).

## Bitácora (`audit_events`)

| Acción | Antes | Después |
|---|---|---|
| `order.charge_corrected` | renglones (id, precio, total), subtotal, descuento, absorbente, total, pago (id, monto) | lo mismo + `reason`, `businessDate`, `sessionClosed`, `voidedPaymentId` |
| `order.line_modifiers_changed` | opciones (id, nombre, cantidad, precio), `line_total` | lo mismo + `reason`, movimientos repuestos y descontados |
| `order.platform_ref_set` (existe) | folio anterior | folio + `reason` cuando viene |
