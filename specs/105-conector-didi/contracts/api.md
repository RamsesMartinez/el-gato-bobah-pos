# Contratos: Conector de DiDi Food

## 1. Aviso de DiDi (público, sin sesión)

`POST /api/v1/webhooks/didi` — misma ruta `/webhooks/{plataforma}` que Uber, mismo límite por IP,
mismo techo de 64 KB.

Entrada: cuerpo crudo (JSON; o formulario si DiDi lo manda así), cabecera `didi-header-sign`.
Sobre: `app_id` (entero 64 bits), `app_shop_id` (texto), `type`, `timestamp`, `data` (objeto o
texto con JSON).

| Caso | HTTP | Cuerpo |
|---|---|---|
| Aceptado: procesado, repetido o tipo que no se procesa | 200 | `{"errno":0,"errmsg":"ok"}` |
| Firma ausente / incorrecta / tienda desconocida / `app_id` ajeno / ambigua | 401 | `{"errno":401,"errmsg":"unauthorized"}` + evento `webhook_no_autenticado` |
| Cuerpo ilegible, sin `type` o sin `app_shop_id` | 400 | `{"errno":400,"errmsg":"bad request"}` |
| Cuerpo > 64 KB | 413 | `{"errno":413,"errmsg":"too large"}` |
| Falla al procesar (se reintenta) | 502 | `{"errno":502,"errmsg":"retry"}` |

Lo que sale de aquí nunca distingue «tienda desconocida» de «firma mala». La confirmación ante DiDi
corre después de responder.

Eventos en tiempo real tras un `orderNew` nuevo: `platform.order.received` e `incoming.changed`; tras
la aceptación automática: `order.created`, `incoming.changed`, `platform.order.decided` (los mismos
que la aceptación desde la tableta). Tras una cancelación aplicada: `incoming.changed` y
`order.updated` si había pedido del POS.

## 2. Alta de tienda de DiDi

`POST /api/v1/admin/platform-menus/connections` (sin cambio de forma)

```json
{ "platformId": 3, "externalStoreId": "", "label": "Sucursal Centro" }
```

Para DiDi `externalStoreId` va vacío y el servidor genera el `app_shop_id`. Para otra plataforma,
vacío sigue siendo 400.

## 3. Enlace de autorización

`POST /api/v1/admin/platform-menus/connections/{id}/authorization-link` —
permiso `platforms.configure`, limitado con el contador de lecturas de plataforma.

```json
200 { "url": "https://didi-food.com/es-MX/store/ui-sdk/authorization?..." }
```

Errores: 422 `VALIDATION` si la plataforma no se liga con enlace (Uber); 412
`PLATFORM_NOT_CONFIGURED` sin credenciales; 502 `PLATFORM_UNAVAILABLE` si DiDi no responde.

## 4. Estado de la autorización

`GET /api/v1/admin/platform-menus/connections/{id}/authorization` — mismo permiso, sin el límite de lecturas (12 por hora): la pantalla lo pide al abrir y el cliente de DiDi guarda el token vigente.

```json
200 { "linked": true,  "expiresAt": "2027-01-07T18:20:00Z" }
200 { "linked": false }
```

`linked:false` = DiDi dice que esa tienda todavía no tiene token (no autorizada o desautorizada).

## 5. Credenciales (sin cambio de ruta)

`GET/PUT /api/v1/admin/platform-menus/credentials/{platformId}` — para DiDi `clientId` = App ID y
`clientSecret` = App Secret. `PUT` comprueba con DiDi y, si acepta, guarda credenciales y llave de
firma. `GET` agrega `environment` de DiDi (`sandbox`/`production`) y `keyFromCredentials: true` para
que la pantalla no ofrezca capturar la llave aparte.

## 6. Hacia DiDi (salida)

Base `https://openapi.didi-food.com`. Rutas permitidas por el transporte:

| Método | Ruta | Para |
|---|---|---|
| GET | `/v1/auth/authtoken/get` | token de tienda; comprobar credenciales |
| GET | `/v1/auth/authtoken/refresh` | renovar token vencido |
| POST | `/v1/auth/authorizationpage/getUrl` | enlace de autorización |
| POST | `/v1/order/order/confirm` | aceptar |
| POST | `/v1/order/order/cancel` | rechazar |
| GET | `/v3/item/item/list` | leer el menú para emparejar |
