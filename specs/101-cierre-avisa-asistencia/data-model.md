# Data model

## business_settings (existente) — columna nueva

| Columna | Tipo | Nulo | Default | Restricción |
| --- | --- | --- | --- | --- |
| `close_opener_clock_out_mode` | `text` | no | `'warn'` | `business_settings_close_opener_clock_out_mode_valid`: `in ('warn','block')` |

- Migración 0132, aditiva, `lock_timeout 3s`. Las empresas existentes quedan en `warn` por el default.
- La API anterior no la lee; sus inserts la llenan con el default.
- RLS: la de la tabla (por `company_id`); sin GRANT nuevo (es columna de una tabla ya concedida a `gatobobah_app`).
- Respaldo anónimo: `noPersonalData` (enum de configuración).
- Down: `drop column`; pierde configuración, no hechos.

## Bitácora (audit_log) — acciones nuevas

| Acción | Actor | Sujeto | Entidad | `before` / `after` |
| --- | --- | --- | --- | --- |
| `cash.closed_with_opener_clocked_in` | quien cerró | quien abrió | `register_session` | after: `entryId`, `openSince`, `stale`, `openerClockOutMode`, `reason` (si llegó) |
| `settings.cash_close_opener_mode` | quien cambió | — | `business_settings` | `{openerClockOutMode}` antes y después |

## Estados de la puerta del cierre

| Asistencia aplica | Entrada abierta | Modo | Ready | Warn | Cierre |
| --- | --- | --- | --- | --- | --- |
| no | — | cualquiera | sí | no | normal, sin evento |
| sí | no | cualquiera | sí | no | normal, sin evento |
| sí | sí | warn | sí | sí | pasa; evento de aviso; entrada intacta |
| sí | sí | block | no | no | 409, o cierre autorizado (046) |
