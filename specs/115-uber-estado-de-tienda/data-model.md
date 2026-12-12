# Data Model: Estado de la tienda de Uber Eats

Sin tablas ni columnas nuevas.

## StoreStatus (dominio, no se guarda)

| Campo | Tipo | Regla |
| --- | --- | --- |
| connectionId | int64 | `platform_connections.id`, leída bajo RLS |
| label | string | nombre de la tienda en el POS |
| state | `open` \| `closed` | `ONLINE` → open; cualquier otro → closed |
| reason | `paused_by_store` \| `paused_by_pos` \| `out_of_hours` \| `paused_by_platform` \| `hidden` \| `unknown` \| vacío | ver research R5; vacío si open |
| reopenable | bool | solo `paused_by_store`/`paused_by_pos` y sin falla detectada |
| pausedUntil | time \| null | `is_offline_until` |
| prepTimeMinutes | int \| null | `prep_times.default_value / 60`, redondeo hacia arriba; null si Uber no lo dio |
| checkedAt | time | hora del servidor al consultar |
| problem | `unavailable` \| `missing_permission` \| `credentials_rejected` \| `needs_recapture` \| `not_connected` \| vacío | fallo al consultar esa tienda; con problem, state/reason vacíos |

## PauseDuration (dominio)

`15m`, `30m`, `1h`, `2h`, `rest_of_day`. Cualquier otro valor → `ErrValidation`.
`PauseUntil(now, loc, d)`: now+d; `rest_of_day` = 23:59 local del día de `now`, con piso de now+15 min.

## Prep time (dominio)

Minutos enteros 5..180, múltiplos de 5. Se manda a Uber ×60 segundos (≤ 10,800).

## Permiso nuevo

`platforms.store_pause` (id 44, área `platforms`, «Pausar y reabrir tiendas de plataforma»). Herencia:
system roles 1 (admin), 2 (gerente), 3 (cajero).

## Bitácora (existente)

Acciones nuevas, `entity_type = 'platform_connection'`, `entity_id = connectionId`:

| Acción | after |
| --- | --- |
| `platform_store.paused` | `{duration, until}` |
| `platform_store.reopened` | `{}` |
| `platform_store.prep_time_changed` | before `{minutes}` (si se conocía), after `{minutes}` |
