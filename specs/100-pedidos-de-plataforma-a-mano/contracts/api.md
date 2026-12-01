# Contratos de la API — 100

Todas bajo `/api/v1`, con sesión, dinero como número JSON con dos decimales, errores por
`httpapi.Error` (`{code, error}`).

## Corrección de lo cobrado

`POST /orders/{id}/charge-correction/preview` y `POST /orders/{id}/charge-correction`
— `RequirePermission(orders.correct_charges)`, `rateLimitUser(splitWrites)`.

```json
{ "linePrices": [{"lineId": 1, "unitPrice": 110.00}],
  "discount": 0.00, "discountAbsorbedBy": "store",
  "reason": "promoción del portal", "expectedVersion": "2026-11-28T17:09:00.123456Z" }
```

- `preview` no escribe (corre la operación en una transacción que se revierte) y devuelve
  `{before, after, payment: {id, method, amountBefore, amountAfter, voided, businessDate,
  sessionClosed}, settlement?: {reportedGross, discountPlatform}, expectedVersion}`.
- Aplicar exige `expectedVersion` (resumen del pedido y de sus pagos vivos, ver research R9) y, si la
  vista previa ajustaba un pago, `paymentId` y `amountBefore`; si no coinciden, 409 `ORDER_CHANGED`.
  Devuelve la vista del pedido.
- 400 por argumentos (`ErrValidation`), 403 sin permiso, 404 pedido ajeno o inexistente (RLS), 409
  por las reglas de `ChargeCorrection` (códigos en [mcp.md](mcp.md)).

## Modificadores de un renglón

`POST /orders/{id}/lines/{lineId}/modifiers/preview` y `PUT /orders/{id}/lines/{lineId}/modifiers`
— sin permiso extra en la ruta; el servicio exige `orders.correct_charges` si el pedido tiene pagos
(el handler pasa `can(orders.correct_charges)`), igual que el resto de reglas que dependen del
estado. `rateLimitUser(splitWrites)`.

```json
{ "modifiers": [{"optionId": 1258, "quantity": 1}], "reason": "aderezo equivocado",
  "expectedVersion": "…" }
```

- Respuesta de `preview`: `{removed[], added[], lineTotalBefore, lineTotalAfter, totalBefore,
  totalAfter, restock[], deplete[], expectedVersion}`.

## Folio de plataforma (existe)

`PATCH /orders/{id}/platform-ref` acepta además `reason` opcional (1–200) que va al evento
`order.platform_ref_set`. Sin `reason` se comporta igual que hoy (la pantalla no lo manda).

## Captura (cuenta en borrador)

- `PATCH /pos/drafts/{id}` acepta `platformPortalTotal` (número ≥ 0 o `null`) y
  `discountAbsorbedBy` (`store` | `platform` | `null`). Solo en cuentas con plataforma; con otro
  valor, 400. `discountAbsorbedBy` sin descuento → 400.
- `GET /pos/drafts/{id}` y `POST /pos/drafts/quote` devuelven `platformPortalTotal`,
  `discountAbsorbedBy` y `portalDifference` (total de la cuenta − total del portal, o `null`).
- `POST /pos/drafts/{id}/send` copia los dos campos al pedido.
- `GET /orders/{id}` devuelve `platformPortalTotal` y `discountAbsorbedBy`.

## Búsqueda (sin cambio de API)

FR-019 se resuelve en el buscador local del POS (`buscarProducto.ts`) con lo que el menú ya trae:
nombre, otros nombres (spec 063), código y las opciones de cada grupo del producto. Medido: hoy no
hay emparejamientos con plataforma (`platform_item_links` = 0), así que buscar por la pareja no
encontraría nada.
