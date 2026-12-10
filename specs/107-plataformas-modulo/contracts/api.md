# Contratos de API (feature 107)

Todas bajo `/api/v1`, con sesión. Errores con el formato de `httpapi.Error`.

## Cambian por dentro, sin cambiar de forma

- `GET /menu` — `platformPrices[platformId][productId]` y `platformSynced` salen de los precios
  efectivos (research R3). Misma forma.
- `PUT /platform-prices/product` y `/modifier-option` — 409 `PLATFORM_PRICE_MANAGED` cuando el precio
  efectivo viene de una tienda (antes: cuando la fila tenía `source = platform`).
- `POST /orders` (y cuenta en captura) con `deliveryPlatformId` — cobra con los precios efectivos.

## Nuevos

### GET /admin/platform-menus/connections/{id}/prices

Permiso `platforms.configure`. Los precios copiados de esa tienda.

```json
{ "products": [{ "productId": 1, "name": "…", "basePrice": "62.00", "price": "84.00", "syncedAt": "…" }],
  "options":  [{ "optionId": 9, "name": "…", "basePrice": "10.00", "priceDelta": "14.00", "syncedAt": "…" }] }
```

Arreglos siempre presentes (`[]`). 404 si la tienda no es de la empresa.

### GET /platform-settlements

Permiso `sales.view`. Parámetros: los del rango de Ventas (`preset`, `from`, `to`), `platformId`
(obligatorio), `connectionId` (opcional), `page` (≥1), `pageSize` (1–100, por omisión 50).
Inválido o presente y malformado → 400.

```json
{ "range": { "from": "2026-12-07", "to": "2026-12-13" },
  "total": 24,
  "items": [{ "orderId": 1, "orderNumber": 120, "businessDate": "2026-12-08", "createdAt": "…",
              "status": "entregada", "total": "186.00", "platformOrderRef": "8C21F…",
              "connectionId": 3, "storeLabel": "…", "settled": false,
              "commissionAmount": null, "netAmount": null }] }
```

Orden fijo: `created_at desc, id desc`. Excluye cancelados, reembolsados y fusionados: el mismo
predicado que el resumen, así que `total` es igual a `vendido.orders` del resumen con los mismos
parámetros.

### GET /platform-settlements/summary (ampliado)

Acepta además `platformId` y `connectionId` opcionales; sin ellos responde como hoy salvo que ahora
excluye también los pedidos fusionados (antes los contaba dos veces). Mismo `where` que la lista.
