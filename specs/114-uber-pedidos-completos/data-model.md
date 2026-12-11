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
- **Down**: `drop column` de las tres. Pierde las alergias guardadas: el `raw_detail` del pedido
  entrante las conserva, así que no hay guarda que se niegue (se anota en `guardedDownWithoutCleanup`
  si la prueba lo exige).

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
