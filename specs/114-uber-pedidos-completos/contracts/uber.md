# Contrato: lo que el POS le manda y le lee a Uber

| Acción | Petición | Éxito | Fallo |
| --- | --- | --- | --- |
| Cancelar (NUEVA escritura) | `POST /v1/eats/orders/{id}/cancel` `{"reason":"OUT_OF_ITEMS"}` o `{"reason":"OTHER","details":"…"}` | 2xx | 404 → ya no se puede; otro → no confirmó |
| Rechazar (sin cambio) | `POST /v1/eats/orders/{id}/deny_pos_order` `{"reason":{"code":"…","explanation":"…"}}` | 2xx | no confirmó |
| Leer pedido | sigue `resource_href`; `/v1/delivery/order/{id}` se lee como `/v2/eats/order/{id}` | 200 JSON | no se confirma el aviso |

Lista blanca del transporte tras esta feature: `accept_pos_order`, `deny_pos_order` (sufijo, sin
cambio), `^/v1/delivery/order/[^/]+/ready$` y `^/v1/eats/orders/[^/]+/cancel$` (forma exacta, solo
POST, sin `.`/`..`). Todo lo demás sigue bloqueado antes del socket.

## Avisos

| `event_type` | Qué hace |
| --- | --- |
| `orders.notification`, `orders.scheduled.notification` | Pedido nuevo (lee alergias e instrucciones; si no se pueden pasar, rechazo automático `SPECIAL_INSTRUCTIONS`) |
| `orders.cancel`, `orders.failure` | Cancelación (pendiente → cancelado; aceptado → cancelado con devolución; desconocido → cancelado adelantado; ya cancelado → nada) |

Ejemplo de alergia aceptado (los dos formatos):

```json
"special_requests": {"allergy": {"allergens_to_exclude": [{"type": "DAIRY"}, {"type": "OTHER", "freeform_text": "ajonjolí"}], "allergy_instructions": "soy alérgico a la leche"}}
"special_requests": [{"allergy": {"allergens_to_exclude": [{"type": "PEANUTS"}]}}]
```
