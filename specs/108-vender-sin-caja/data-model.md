# Data Model: Tomar pedidos con la caja cerrada

Sin tablas ni columnas nuevas. Un índice parcial (0142): `orders (company_id, branch_id, opened_at)
where register_session_id is null`, para los pedidos sin turno de una sucursal en un periodo.

## Pedido (orders)

| Campo | Pedido sin turno | Tras reclamarlo |
|---|---|---|
| `register_session_id` | nulo | el turno que se abrió |
| `business_date` | fecha del reloj al tomarlo | no cambia |
| `branch_id` | sucursal actual (trigger 0076) | no cambia |
| `folio_name` | único entre los sin turno de la sucursal desde el último cierre | igual, o renumerado si chocara |
| `reference` | la de siempre (spec 104) | no cambia |

Transición: sin turno → (apertura de la caja principal de su sucursal, o el primer cobro con turno
abierto si la apertura no lo alcanzó) → con turno. No hay vuelta. Un pedido de plataforma por API
sigue su regla de siempre.

## Reglas

- `OrderShiftLive(hasSession, sessionStatus, orderStatus)` = `sessionStatus == 'abierta'` o
  (`!hasSession` y `orderStatus ∈ {abierta, lista}`).
- Cobrar exige turno abierto de la caja principal (sin cambio).
