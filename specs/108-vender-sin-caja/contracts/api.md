# Contratos: Tomar pedidos con la caja cerrada

Sin endpoints nuevos. Cambia el comportamiento de dos existentes:

| Endpoint | Antes, con la caja cerrada | Ahora |
|---|---|---|
| `POST /orders` | 409 `NO_OPEN_REGISTER` | 201, pedido sin turno |
| `POST /drafts/{id}/send` (enviar cuenta) | 409 `NO_OPEN_REGISTER` | 200, pedido sin turno |
| `POST /orders/{id}/pay` | 409 `NO_OPEN_REGISTER` | sin cambio |
| `POST /cash-sessions` (abrir) | reclama plataforma del día | además reclama los de mostrador de la sucursal desde el último cierre |

`GET /cash/status` (lo que lee la franja) no cambia: `open: false` con la caja cerrada.
