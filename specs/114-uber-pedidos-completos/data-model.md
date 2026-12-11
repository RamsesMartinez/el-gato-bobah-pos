# Data model: Pedidos de Uber Eats completos

Migración **0147** (`0147_platform_order_allergies.sql`; si la 115 llega antes a develop con la 0147,
esta renumera). Solo agrega columnas nullable: la API anterior inserta sin ellas durante la subida
(principio IV) y no lee nada nuevo.

| Tabla | Columna | Tipo | Regla | Quién la escribe |
| --- | --- | --- | --- | --- |
| `platform_incoming_order_lines` | `allergy` | `text` null | `check (allergy is null or char_length(allergy) between 1 and 1000)` | El aviso de pedido nuevo, por renglón (platillo u opción) |
| `platform_incoming_orders` | `special_instructions` | `text` null | `check (… between 1 and 1000)` | El aviso de pedido nuevo (instrucciones de la orden completa) |
| `order_lines` | `allergy` | `text` null | `check (… between 1 and 4000)` | Aceptar: la alergia del platillo más la de sus opciones (`Perlas: Sin: gluten`) |

- `orders.notes` (existente) recibe `special_instructions` al aceptar.
- Sin índices, sin FK, sin tabla nueva: RLS y GRANT ya cubren las tres tablas (las columnas heredan).
- **Respaldo anónimo**: `order_lines.allergy` se borra en el paso 5 y cuenta en `FUGAS`; las dos
  tablas `platform_incoming_*` ya se truncan; `orders.notes` ya se borra.
- **Down**: `drop column` de las tres. **Pierde de verdad** las alergias copiadas a `order_lines`:
  nada reinterpreta `raw_detail` hacia ahí. Es pérdida aceptada (como la 0072); el `drop` no se
  niega, así que no lleva renglón en `guardedDownCleanup`.
- **Tope de `order_lines.allergy`**: el dominio arma el texto del renglón (platillo + opciones) y,
  si pasa de 4000, marca el pedido `NoTransmisible` (rechazo automático) en vez de dejar que el
  `check` truene al aceptar. Sin alergia se escribe `NULL`, nunca `''`.
- **Partir la cuenta** (`SplitOffOrderLine`) copia `allergy` igual que `notes`: un renglón partido
  no pierde su alergia.
- **`orders.notes`** del pedido que nace al aceptar: hoy nadie más la escribe en ese camino; se
  pone directo con `special_instructions`.
- **Traslape azul/verde**: un aviso que atiende la API anterior durante la subida guarda el pedido
  sin alergia. En la primera subida no hay riesgo porque Uber trae las alergias apagadas hasta que
  verifica la integración; en las siguientes, las dos versiones ya las leen.

## Motivos

- `platform_incoming_orders.deny_reason` admite el valor nuevo `special_instructions` (sin `check`
  en la base: lo valida `domain.IncomingRejectReason`). La versión anterior de la API, al pintar
  «Cerrados», recibe un motivo que no conoce; ver contracts/api.md.
- `orders.cancel_reason` guarda el texto del motivo elegido para Uber («Se acabó un producto» /
  «Otro motivo: …»).

## Dominio (sin I/O)

- `PedidoDePlataforma.Instrucciones string`, `PedidoDePlataforma.NoTransmisible bool`.
- `RenglonDePlataforma.Alergia string` (formateada, ver research R7).
- `UberCancelReason` (lista cerrada de 6, con `Label()` y `PlatformCode()`), `ParseUberCancelReason(key, details)`.
- `IncomingRejectReason` `special_instructions` → `SPECIAL_INSTRUCTIONS`, no ofrecido en la pantalla.
- `ErrPlatformCancelRefused` (envuelve `ErrConflict`).
- `LineAllergy(platillo, opciones)`: la alergia del renglón del POS.
