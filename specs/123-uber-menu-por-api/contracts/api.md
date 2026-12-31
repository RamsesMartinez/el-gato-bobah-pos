# Contratos

Todo bajo `/api/v1`. Las de `/admin/platform-menus` piden `platforms.configure`.

| Método y ruta | Cuerpo → respuesta |
|---|---|
| `PUT /admin/platform-menus/connections/{id}/menu-manager` | `{manager: "platform"\|"pos"}` → 204 |
| `GET …/connections/{id}/published-menu` | → `{manager, readAt, items[], changes[], openUpload: null\|{id, status}, outByPos}` |
| `PUT …/connections/{id}/menu-changes` | `{action, externalId?, productId?, price?}` → `{id}` |
| `DELETE …/connections/{id}/menu-changes/{changeId}` | → 204 |
| `POST …/connections/{id}/menu-review` | `{restoreFrom?}` → `{fingerprint, changes[], skipped[], wouldBeEmpty}` |
| `POST …/connections/{id}/menu-uploads` | `{fingerprint, restoreFrom?}` → `{id, status}` |
| `GET …/connections/{id}/menu-uploads` | → `{uploads: [{id, status, changeCount, restoredFrom, by, at}]}` |
| `POST …/connections/{id}/menu-uploads/{uploadId}/check` | comprueba una sin confirmar → `{id, status}` |
| `GET /stock/platform-items?q=` | permiso de «Se acabó» → `{items: [{name, stores[], refs: [{connectionId, externalId}], out}]}`; sin `q`, los agotados a mano. Solo tiendas de la sucursal de la sesión |
| `PUT /stock/platform-items` | mismo permiso, `{refs[], out}` → `{stillOut}`: al reactivar, si sigue agotado por un «Se acabó» o porque se agotó en Uber |

- `items[]`: `{externalId, kind, name, category, price, linkedProductId, counterPrice, out: null\|"pos"\|"uber"}`.
- `changes[]` de la revisión: `{kind: "price"\|"added"\|"removed"\|"other", name, before, after, extras: [{name, price}]}`; `extras` son las opciones nuevas que se publican con lo que entra.
- `skipped[]`: cambios que ya no aplican (`product_inactive`, `item_gone`, `already_published`), con su nombre. Al cerrar la subida también salen de la lista.
- Los arreglos siempre van, aunque estén vacíos.

| Código | Cuándo |
|---|---|
| 409 `MENU_NOT_MANAGED_HERE` | la tienda la maneja Uber Eats o está desconectada |
| 409 `MENU_STILL_MANAGED_HERE` | desconectar una tienda a cargo del POS o con agotados del POS sin reactivar |
| 409 `STORE_HAS_MENU_BACKUPS` | quitar del POS una tienda con menús guardados |
| 409 `MENU_REVIEW_STALE` | la huella ya no coincide |
| 409 `MENU_UPLOAD_IN_PROGRESS` | hay otra subida de esa tienda |
| 422 `MENU_WOULD_BE_EMPTY` | la subida no dejaría ningún platillo |
| 422 `MENU_NOTHING_TO_UPLOAD` | no hay cambios |
| 409 `MENU_ITEM_ALREADY_PUBLISHED` | el producto que entra ya tiene su platillo publicado |
| 502 `PLATFORM_MENU_UNREADABLE` | no se pudo leer el menú; no se subió nada |
| 502 `PLATFORM_MENU_REJECTED` | Uber no aceptó el menú; los cambios siguen |
| 200 con `status: "unconfirmed"` | Uber no contestó, o al comprobar todavía no aparece y tiene menos de 5 minutos |

## Hacia Uber (únicas dos escrituras nuevas)

- `PUT ^/v2/eats/stores/[^/]+/menus$`
- `POST ^/v2/eats/stores/[^/]+/menus/items/[^/]+$` con `{"suspension_info":{"suspension":{"suspend_until":N,"reason":"…"}}}`
  o `{"suspension_info":{"suspension":{"suspend_until":null}}}`

Sin segmentos `.` ni `..`. Token de lectura de la app (`eats.store`).
