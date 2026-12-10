# Data model: Catálogo de sonidos (migración 0145)

## business_settings (existente, una fila por empresa) — columnas nuevas

| Columna | Tipo | Default | Regla |
|---|---|---|---|
| `incoming_sound` | text not null | `'chime'` | id del catálogo; lo valida `domain` |
| `incoming_sound_every_s` | smallint not null | `2` | check 2..15; `domain` acepta {2,3,5,10,15} |
| `incoming_sound_volume` | smallint not null | `100` | check 25..100; `domain` acepta {25,50,75,100} |

## delivery_platforms (existente, por empresa) — columna nueva

| Columna | Tipo | Default | Regla |
|---|---|---|---|
| `incoming_sound` | text null | null | null = «Igual que el base»; si no, id del catálogo |

## Compatibilidad con la versión anterior (constitución IV)

Solo agrega columnas con default o nulables: la API anterior no las lee ni las escribe, y su
`insert` de `business_settings` (siembra) y de `delivery_platforms` sigue funcionando. `add column …
default` constante no reescribe la tabla (Postgres ≥ 11). Down: quita las cuatro columnas (pierde
solo la elección de sonido, que vuelve al timbre).

## Respaldo anónimo

`incoming_sound` (las dos tablas) son texto: van a `noPersonalData` (es un id de catálogo, no un
dato de persona).

## Catálogo (en código, no en la base)

| id | Nombre en pantalla |
|---|---|
| `chime` | Timbre (el de siempre) |
| `bell` | Campana |
| `triple` | Tres pitidos |
| `low` | Grave |
| `marimba` | Marimba |
| `siren` | Sirena corta |

La lista vive en `domain` (validación) y en el front (generación); un test del front compara las dos
contra el contrato.
