# Lo que el POS manda a Uber (y nada más)

| Método | Ruta exacta | Cuerpo |
| --- | --- | --- |
| GET | `/v1/delivery/store/{id}/status` | — |
| GET | `/v1/delivery/store/{id}` | — |
| POST | `/v1/delivery/store/{id}/update-store-status` | `{"status":"OFFLINE","is_offline_until":"2026-12-10T21:30:00Z","reason":"Paused from POS"}` o `{"status":"ONLINE"}` |
| POST | `/v1/delivery/store/{id}/update-store-prep-time` | `{"default_prep_time":1200}` |

Lista blanca del transporte (POST): `^/v1/delivery/store/[^/]+/update-store-status$` y
`^/v1/delivery/store/[^/]+/update-store-prep-time$`, rechazando segmentos `.` y `..`, igual que
`readyRoute`. Sigue bloqueado: `POST /v1/delivery/store/{id}` (datos de la tienda),
`update-fulfillment-configuration`, holiday-hours, PUT/PATCH/DELETE en cualquier ruta, sufijos
(`…/update-store-status/x`), prefijos (`/x/v1/delivery/…`) y `{id}` = `.`/`..`.
