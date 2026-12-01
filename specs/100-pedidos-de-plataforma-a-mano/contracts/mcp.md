# Contratos del MCP — 100

Las tres son escrituras con el contrato común (`dry_run` true o ausente = vista previa;
`dry_run: false` + `idempotency_key` = aplica; misma clave y mismos argumentos = misma respuesta;
misma clave con otros argumentos = error). Refs (#335) declarados para cada id. Las tres piden
`reason` (1–200). Escala del token: `write:orders` (la de `order_discount_set` y
`order_payment_void`). Lo que la ruta exige de permiso lo verifica `TestEveryToolMatchesItsRouteGate`.

## order_platform_ref_set — `orders.platform_ref`

| Arg | Tipo | Regla |
|---|---|---|
| `order_id` | int | > 0 (ref `order`) |
| `platform_order_ref` | texto | el folio (se normaliza como en la pantalla); vacío = quitarlo |
| `reason` | texto | 1–200 |

- Vista previa: el pedido (plataforma, folio actual) y la nota de que un folio que ya tiene otro
  pedido de la misma plataforma se rechaza al aplicar, nombrando a ese pedido.
- Aplica: `PATCH /orders/{id}/platform-ref` con `{"platformOrderRef": …, "reason": …}`.
- Estado antes/después: `GET /orders/{id}`.

## order_line_modifiers_set — `orders.correct_charges` si el pedido tiene pagos

| Arg | Tipo | Regla |
|---|---|---|
| `order_id` | int | > 0 (ref `order`) |
| `line_id` | int | > 0, renglón vivo del pedido |
| `expected_version` | texto | obligatorio al aplicar: el de la vista previa |
| `modifiers` | arreglo de `{option_id, quantity}` | la selección COMPLETA nueva del renglón (no un delta); refs `modifier_option` |
| `reason` | texto | 1–200 |

- Vista previa (`strictPreview`): `POST /orders/{id}/lines/{lineId}/modifiers/preview` → opciones que
  salen y entran (con nombre y grupo), `line_total` antes y después, total del pedido antes y
  después, insumos a reponer y a descontar (nombre, cantidad, unidad), y `expectedVersion`.
- Aplica: `PUT /orders/{id}/lines/{lineId}/modifiers` con el mismo cuerpo más `expectedVersion`.
- Errores con pista (`toolFixByCode`): `MODIFIER_GROUP_LIMITS` (nombra el grupo),
  `MODIFIERS_CHANGE_PRICE_WITH_PAYMENTS` («usa order_charge_correct»), `ORDER_CHANGED` (409: repite
  la vista previa).

## order_charge_correct — `orders.correct_charges`

| Arg | Tipo | Regla |
|---|---|---|
| `order_id` | int | > 0 (ref `order`) |
| `line_prices` | arreglo de `{line_id, unit_price}` opcional | precio unitario base nuevo del renglón (sin opciones), dinero como texto |
| `discount` | texto opcional | descuento nuevo de la orden en pesos; `"0"` lo quita |
| `discount_absorbed_by` | `store` \| `platform` | obligatorio si `discount` > 0 |
| `reason` | texto | 1–200 |

- Al menos uno de `line_prices` o `discount`.
- Vista previa (`strictPreview`): `POST /orders/{id}/charge-correction/preview` → renglones antes y
  después, subtotal, descuento (y absorbente), total, el pago que se ajusta (método, monto antes y
  después, si se anula, fecha de negocio y si su turno está cerrado), la liquidación de plataforma
  si existe (bruto reportado contra total nuevo), y `expectedVersion`.
- Aplica: `POST /orders/{id}/charge-correction` con el mismo cuerpo más `expectedVersion`.
- Errores con pista: `NOT_PLATFORM_ORDER`, `CHARGE_CORRECTION_NEEDS_SETTLED`,
  `NO_PLATFORM_PAYMENT` («el pago no es de la plataforma o es efectivo»), `CHARGE_CORRECTION_SPLIT`,
  `CHARGE_CORRECTION_TOO_LARGE`, `CLOSED_SHIFT_COUNTED_METHOD`, `ORDER_HAS_REFUND`, `ORDER_CHANGED`.
