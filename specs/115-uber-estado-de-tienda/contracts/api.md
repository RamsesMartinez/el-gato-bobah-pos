# Contrato HTTP del POS

Todas bajo `/api/v1`, con sesión. Errores con la forma de siempre (`httpapi.Error`).

## GET /platform-stores/status

Permiso: solo sesión de la empresa (cualquiera que vea Pedidos ve la franja). Las acciones sí piden permiso.
Respuesta servida de un caché de 15 s por tienda, que se borra al escribir y con el aviso de Uber.

200:
```json
[{ "connectionId": 7, "label": "Gato Bobah Centro", "state": "closed", "reason": "paused_by_pos",
   "reopenable": true, "pausedUntil": "2026-12-10T21:30:00Z", "prepTimeMinutes": 15,
   "checkedAt": "2026-12-10T20:52:03Z" },
 { "connectionId": 9, "label": "Otra", "problem": "unavailable", "checkedAt": "…" }]
```
Solo tiendas **activas** de Uber Eats de la empresa (RLS). Siempre un arreglo (vacío si no hay).
Un fallo de Uber en una tienda no tumba la respuesta: va en `problem` de esa tienda.

## POST /platform-stores/{connectionId}/pause

Permiso: `platforms.store_pause`. Cuerpo `{"duration": "30m"}`.
200: el `StoreStatus` de esa tienda releído. 400 duración inválida; 404 conexión ajena/inexistente/no
Uber; 502 `PLATFORM_UNAVAILABLE`; 409 `PLATFORM_MISSING_PERMISSION`… (códigos según `respond.go`).

## POST /platform-stores/{connectionId}/reopen

Permiso: `platforms.store_pause`. Sin cuerpo. 200 `StoreStatus`. 409 `STORE_REOPEN_BLOCKED` cuando
Uber detectó una falla.

## PUT /platform-stores/{connectionId}/prep-time

Permiso: `platforms.configure`. Cuerpo `{"minutes": 20}` (5..180, múltiplo de 5). 200 `StoreStatus`.

## Evento por /events

`platform.store.status_changed` (sin datos) a la empresa: tras un aviso `store.status.changed`
autenticado y tras cada escritura del POS.
