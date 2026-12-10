# Contrato: pedidos del tablero

`GET /api/v1/orders/active` y `GET /api/v1/orders/delivered` (sin cambio de ruta ni de permiso).
Cada pedido suma un campo **opcional**; los existentes no cambian.

```json
{
  "platformName": "Uber Eats",
  "platformDisplayId": "AC537",
  "customerName": "Ana",
  "platformTracking": {
    "deliveryState": "to_pickup",
    "courierName": "Bruce",
    "courierVehicle": "Honda Wave rojo",
    "pickupEta": "2026-12-10T14:32:00Z"
  }
}
```

- `platformTracking` falta (no `null` con campos) cuando el pedido no entró por API o no hay nada
  conocido. Dentro, cada campo es opcional.
- `deliveryState` ∈ `unassigned | to_pickup | at_pickup | to_dropoff | delivered | failed`.
- El front lo declara opcional (`platformTracking?:`) para que `tsc` obligue a la guarda.

## Plataforma (salida, no la expone el POS)

| Acción | Ruta | Cuerpo | Éxito |
| --- | --- | --- | --- |
| Listo | `POST /v1/delivery/order/{order_id}/ready` | vacío | 2xx |
| Seguimiento | `GET /v2/eats/order/{order_id}` | — | 200 JSON |
