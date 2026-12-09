# Data Model: Conector de DiDi Food

**Sin migración** (ver research R1). Todo vive en tablas que ya existen; lo nuevo es cómo las usa DiDi.

| Tabla (existente) | Uso de DiDi | Notas |
|---|---|---|
| `delivery_platforms` | La fila «Didi» de cada empresa | El servicio encuentra la fábrica por el nombre `Didi` (como `Uber Eats`) |
| `platform_credentials` | `client_id` = App ID (entero de 64 bits como texto), `client_secret_encrypted` = App Secret, `updated_by` = quien configuró y responde por la aceptación automática | AAD `credential\|empresa\|plataforma\|client_secret` |
| `platform_webhook_keys` | `key_primary_encrypted` = App Secret; al cambiar el secreto, el anterior queda de secundaria | Se escribe al guardar credenciales de DiDi; rotación de la 021 |
| `platform_connections` | `external_store_id` = `app_shop_id` generado por el POS (`egb` + 24 hex aleatorios), `label`, `branch_id` | Único por empresa+plataforma+tienda; la vista `candidatas_del_aviso` lo resuelve sin empresa |
| `platform_webhook_events` | `event_id` = llave de deduplicación (R5), `event_type` = `type` de DiDi, `raw_body` = cuerpo crudo | Un `fallido` se vuelve a procesar |
| `platform_incoming_orders` | `external_order_id` = `order_id` exacto, `display_id` = `order_index`, `decide_before` = llegada + 4 min 30 s, `total` = total de la regla R6, `raw_detail` = el pedido (`data`) crudo | `cancelado` sin datos si la cancelación llega primero |
| `platform_incoming_order_lines` | renglón por platillo y renglón hijo por opción; `external_item_id` = `app_item_id` | Emparejamiento por `platform_item_links` |
| `orders` | `platform_order_ref` = `order_id`, `subtotal`, `discount_total`, `discount_absorbed_by`, `delivery_fee`, `total`, `opened_by` = R3 | Lo crea la aceptación |
| `order_payments` | «Didi efectivo» por el efectivo, «Didi en línea» por el resto | `SeedPlatformPaymentMethods` los crea al dar de alta la tienda |

## Tipos de dominio nuevos

- `DiDiNotice` (sobre): `AppID`, `AppShopID`, `Type`, `OrderID`, `ApplyID`, `DeliveryStatus` (texto
  exacto), `Data` (bytes crudos de `data`). `EventKey()` = llave de R5.
- `DiDiOrder`: `PedidoDePlataforma` + desglose: `Subtotal`, `Discount`, `Absorber *string`,
  `DeliveryFee`, `Total`, `Cash`, `PaidInCash bool`, `ShopID`.
- `DiDiCancelReason(code string) int`.
- `VerifyDiDiSignature(body, sign, keys)`.

## Estados del pedido entrante de DiDi

```
(aviso orderNew) ──► pendiente ──(confirmación DiDi OK + pedido POS)──► aceptado
                         │  └──(tableta: Rechazar → Cancel Order)────► rechazado
                         └──(orderCancel)───────────────────────────► cancelado
(orderCancel sin pedido conocido) ─────────────────────────────────► cancelado (sin datos)
aceptado ──(orderCancel)──► sigue aceptado; el pedido del POS pasa a cancelada con devolución
```

## Respaldo anónimo

Sin columnas nuevas: nada que clasificar. `raw_body`/`raw_detail` ya los trunca
`scripts/respaldo-anonimo.sh`.
