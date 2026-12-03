# Contratos HTTP

## GET /settings/cash-close  (cash.operate o cash.configure)
```json
{ "tolerance": "0.00", "openerClockOutMode": "warn" }
```

## PUT /settings/cash-close/opener-clock-out  (cash.configure)
Body `{ "mode": "warn" | "block" }`. 200 `{ "openerClockOutMode": "block" }`.
400 si `mode` falta o no es uno de los dos. 403 sin el permiso.

## GET /cash-sessions/attendance?registerId=N  (campos nuevos)
- `mode`: `"warn" | "block"` — solo significativo en `stage = "close"`; en `open` viene el de la empresa.
- `warning`: `true` cuando el cierre pasa con aviso. Entonces `ready = true`, `canAuthorize = false`, `reason` y `nextSteps` no vacíos, `authorizers = []`.

## POST /cash-sessions/close (sin cambio de esquema)
- En `warn`, `authorizedClose` es opcional e inocuo: el cierre pasa, la entrada no se toca, el motivo va al evento del aviso.
- En `block`, igual que la spec 046.

## MCP cash_session_attendance
Agrega `mode` y `warning`; `with_this_connection` en aviso: se cierra con `cash_session_close` sin `authorized_close_reason`.
