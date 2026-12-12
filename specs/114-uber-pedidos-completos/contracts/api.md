# Contrato: API del POS

## POST /orders/{id}/cancel  (permiso `orders.cancel`, sin cambio)

Cuerpo, campos nuevos opcionales:

```json
{ "reason": "…", "devolver": true, "cardFolio": "",
  "platformReason": "out_of_items|kitchen_closed|customer_asked|too_busy|cannot_meet_note|other",
  "platformReasonDetails": "texto, obligatorio con other" }
```

- Pedido con `platformCancel: true`: `platformReason` obligatorio (400 `VALIDATION` sin él o
  desconocido; `other` sin detalle de 3–180 caracteres → 400). `reason` se ignora: el motivo guardado
  es el texto del motivo de Uber.
- Pedido sin `platformCancel`: `platformReason` se ignora; todo como hoy.
- Respuestas nuevas: 409 `PLATFORM_DID_NOT_CONFIRM` (ya existe: Uber no respondió o falló), 409
  `PLATFORM_CANCEL_REFUSED` (Uber ya no permite cancelarlo). En los dos el pedido no cambió.
- 204 y evento `order.updated` como hoy.

## Campos nuevos en respuestas

| Respuesta | Campo | Nota |
| --- | --- | --- |
| `BoardOrder` (tablero) y `OrderView` (detalle) | `platformCancel?: boolean` | Solo `true` cuando aplica; ausente en los demás |
| `BoardLine` y renglón de `OrderView` | `allergy?: string` | Ausente sin alergia |
| `BoardOrder` | `notes?: string` | Instrucciones de la orden; `OrderView.notes` ya existe |
| `PedidoPendiente` (`GET /orders/incoming`) | `instructions?: string` | Instrucciones de la orden |
| `RenglonPendiente` | `allergy?: string` | En platillo y en opción |
| Cerrados (`/orders/platform-not-delivered`) | motivo `special_instructions` | Texto «Alergias o instrucciones que no se pudieron pasar» |

Todos opcionales: el front nuevo puede llegar antes que el backend y al revés.

Durante el traslape, la API anterior pinta en «Cerrados» el motivo `special_instructions` vacío
(no lo conoce; no truena).
