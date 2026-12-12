# API del POS (spec 116)

Todas bajo `/api/v1/admin/platform-menus` (ya exige `platforms.configure`). Errores con el formato de
siempre (`httpapi.Error`).

| Método y ruta | Permiso extra | Límite | Cuerpo | Respuesta |
|---|---|---|---|---|
| `POST /uber/connect/start` | `platforms.credentials` | usuario (contador de enlaces) | — | `{authorizeUrl}` |
| `POST /uber/connect/return` | `platforms.credentials` | usuario **e** IP | `{state, code?, error?}` | `{attempt, stores:[{externalStoreId, name, address, alreadyConnected, branchName}]}` |
| `POST /uber/connect/activate` | `platforms.credentials` | usuario | `{attempt, externalStoreId}` | `{connectionId, label}` |
| `GET /connections/{id}/integration` | — | — | — | `{ordersEnabled, deliveryNotices, manualAcceptance, orderManager, checkedAt}` |
| `PATCH /connections/{id}/integration` | `platforms.credentials` | usuario | `{ordersEnabled?, deliveryNotices?}` | igual que GET, leído después |
| `DELETE /connections/{id}/integration` | `platforms.credentials` | usuario | `{confirm}` (el nombre de la tienda) | 204 |

Códigos de error nuevos:

| Código | HTTP | Cuándo |
|---|---|---|
| `CONNECT_ATTEMPT_INVALID` | 400 | `state` o `attempt` desconocido, vencido, usado, o de otra empresa/usuario |
| `UBER_AUTHORIZATION_DENIED` | 400 | regreso con `error` (la persona canceló o negó) |
| `PLATFORM_STORE_HAS_PENDING_ORDERS` | 409 | desconectar con pedidos por aceptar; `details.count` |
| `PLATFORM_STORE_NOT_CONNECTED` | 409 | Uber dice que la tienda ya no está conectada a la app (404 de `pos_data`) |
| `PLATFORM_STORE_TAKEN` | 409 | la tienda está activa en otro negocio de este sistema |
| `PLATFORM_STORE_STILL_CONNECTED` | 409 | `DELETE /connections/{id}` (quitar) de una tienda de Uber activa |
| `VALIDATION` | 400 | `confirm` distinto del nombre; `PATCH` sin cambios |

Los de siempre: `PLATFORM_UNAVAILABLE`, `PLATFORM_CREDENTIALS_REJECTED`, `PLATFORM_NOT_CONFIGURED`,
`NOT_FOUND` (conexión de otra empresa, inactiva o que no es de Uber).
