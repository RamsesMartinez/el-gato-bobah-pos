# Contrato: reenviar un reporte por correo

`POST /api/v1/reports/resend` — sesión del POS, permiso `reports.resend`.

## Petición

```json
{ "report": "daily_close", "date": "2026-11-28", "to": "configured" }
{ "report": "morning",     "date": "2026-11-28", "to": "alguien@ejemplo.com" }
{ "report": "stock_alerts","date": "2026-11-28", "to": "configured" }
```

| Campo | Regla | Rechazo |
|---|---|---|
| `report` | `daily_close` \| `morning` \| `stock_alerts` | 400 «Ese reporte no existe.» |
| `date` | `AAAA-MM-DD` que exista, no posterior al día de hoy del negocio, no anterior a 366 días | 400 con el motivo |
| `to` | `configured` o UN correo; se normaliza con `domain.NormalizeSummaryEmails` (minúsculas, sin espacios, forma válida) | 400 «Revisa el correo: …» |

Ausente cualquiera → 400. Nunca un default para un valor presente y malformado (constitución V).

## Respuestas

| Código | Cuándo | Cuerpo |
|---|---|---|
| 200 | Se mandó a uno o más | `{ "sentTo": ["a@x.com", "b@x.com"], "failed": 0 }` — `sentTo` solo lleva destinatarios a los que se entregó |
| 200 con `failed > 0` | Algún destinatario rebotó y otro sí recibió | igual, con el conteo de fallidos |
| 409 | Mismo reporte, mismo día y mismo destino en los últimos 30 s (toque doble, dos tabletas) | `{ "error": "Ya se mandó hace un momento." }` |
| 422 | No hay nada que mandar: día sin turnos cerrados / sin avisos | `{ "error": "Ese día no tiene cierre." }` / `"Ese día no tuvo avisos."` |
| 422 | `to=configured` y el reporte no tiene destinatarios | `{ "error": "No hay destinatarios configurados para este reporte." }` |
| 429 | Más de 10 reenvíos por usuario en una hora, o 30 por empresa | `Retry-After` |
| 502 | El servidor de correo rechazó a todos | `{ "error": "No se pudo mandar el correo. Intenta de nuevo." }` |
| 503 | Correo apagado en el servidor (`ErrMailDisabled`) | mensaje existente |
| 403 | Sin `reports.resend` | `PermissionDeniedMessage` |

## Efectos

- Un evento `report.resent` en la bitácora, en la misma transacción que lee los datos: `entity_type
  = 'report'`, `after = { "report": "...", "date": "...", "requestedTo": ["..."] }`, `branch_id` de la sesión. Se escribe
  **antes** de mandar (si la bitácora falla, no se manda) y con los destinatarios pedidos.
- No toca `daily_summary_sends`, `notification_email_sends` ni `notifications.email_state`: los
  envíos automáticos siguen su curso (FR-021).
- El límite de 30 s se registra al aceptar la petición, no al terminar: dos toques simultáneos ven
  el mismo candado.
