# Data Model — migración 0150

`set local lock_timeout = '3s'`. Todo con RLS (`nullif`), `company_id`, llaves compuestas con `company_id` y GRANT a `gatobobah_app`.

## `platform_connections.menu_manager`

`text not null default 'platform' check (menu_manager in ('platform','pos'))`. La API anterior no la
conoce y sus inserts toman el valor por omisión.

## `platform_menu_changes` — cambios por subir

| Columna | Tipo | Nota |
|---|---|---|
| id | bigint identity | |
| connection_id | bigint | FK compuesta, cascade |
| action | text | `price`, `add`, `remove` |
| external_id | text null | artículo publicado; en `price` y `remove` |
| product_id | bigint null | producto que entra; en `add`; FK compuesta, cascade |
| price | numeric(10,2) null | en `price` y `add`; `>= 0`, y `> 0` en `add` |
| created_by | bigint | FK compuesta a users |
| created_at | timestamptz | |

- Check: `add` lleva producto y precio y no lleva external_id; `price` lleva external_id y precio;
  `remove` lleva solo external_id.
- Índice `(company_id, connection_id)`.
- Únicos parciales `(connection_id, external_id) where external_id is not null` y `(connection_id, product_id) where product_id is not null`: guardar otra vez
  sobre el mismo artículo reemplaza (precio ↔ quitar).

## `platform_menu_uploads` — subidas y respaldos

| Columna | Tipo | Nota |
|---|---|---|
| id | bigint identity | |
| connection_id | bigint | FK compuesta, **no action**: borrar la tienda no se lleva los respaldos |
| status | text | `in_progress`, `uploaded`, `rejected`, `unconfirmed` |
| previous_menu | jsonb not null | el vigente al subir |
| sent_menu | jsonb not null | lo enviado |
| changes | jsonb not null | los cambios por subir tal como se reclamaron (id, acción, artículo, producto, precio): cerrar borra solo los que siguen iguales, así una edición posterior no se pierde |
| change_count | integer | |
| restored_from | bigint null | FK `(company_id, connection_id, restored_from)` a la misma tabla, no action: solo un respaldo de esa tienda |
| created_by, created_at, finished_at | | `(status = 'in_progress') = (finished_at is null)`; autor con FK compuesta |

- Único parcial `(connection_id) where status in ('in_progress','unconfirmed')`: la siguiente subida espera a
  que la anterior se compruebe. Cerrar es `update … where status = <el leído>`.
- `unique (company_id, connection_id, id)` para la llave de `restored_from`. GRANT sin `delete`.
- La lista de subidas no trae los `jsonb`.
- Índice `(company_id, connection_id, created_at desc)`.
- No se podan: es lo único que permite volver atrás. Miden ~40 KB comprimidas cada una.
- Transiciones: `in_progress → uploaded | rejected | unconfirmed`; `unconfirmed → uploaded | rejected`.
- **`jsonb` y no texto**: conserva los números exactos; el orden de llaves no importa a Uber.

## `platform_item_availability` — agotado en la plataforma

| Columna | Tipo | Nota |
|---|---|---|
| connection_id, external_id | PK | FK compuesta de la tienda, cascade (borrar la tienda ya se niega con `sent_out`); `external_id` de 1 a 200 |
| name | text | para el panel de «Se acabó» sin leer el menú |
| manual_out | boolean | alguien lo agotó a mano |
| manual_by, manual_at | | `manual_out = (manual_by is not null)`; autor con FK compuesta |
| sent_out | boolean | lo último que Uber confirmó por el POS |
| already_out | boolean | ya estaba agotado en Uber: no se toca |
| attempts, next_at, alerted_at | | reintentos y candado |

El barrido atiende también las filas `sent_out` de tiendas que ya no maneja el POS, hasta reactivarlas.
Una tienda a cargo del POS o con `sent_out` no se desconecta ni se borra: primero se regresa a Uber Eats.

Al regresar la tienda a Uber Eats, `manual_out` queda en falso y se borran las filas con `sent_out` falso: si
no, volver al POS meses después agotaría un platillo viejo. Reconectar una tienda la deja a cargo de Uber
Eats.

Se borra la fila cuando no hay causa y `sent_out` es falso. **No** referencia el menú leído, por la
misma razón que las parejas: podar lecturas no debe olvidar qué agotó el POS.

## Down

Se niega si hay subidas, tiendas a cargo del POS o filas `sent_out` (perdería los respaldos y qué agotó), con su renglón en
`guardedDownCleanup`.

## Respaldo anónimo

`previous_menu`, `sent_menu`, `changes`, `name`, `external_id`, `action`, `status`, `menu_manager`: catálogo
público, sin datos personales; van a `noPersonalData` con su porqué.
