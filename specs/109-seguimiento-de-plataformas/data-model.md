# Data Model: Seguimiento de los pedidos de plataforma

Migración **0142** (`0142_platform_order_fulfillment.sql`). Solo agrega: columnas nulables (o con
default constante) y dos tipos enum en `platform_incoming_orders`. La versión anterior de la API no
nombra ninguna, así que convive con el esquema nuevo durante la subida azul/verde (constitución IV).

## Tipos

```sql
create type platform_ready_state as enum ('pending', 'sent', 'failed', 'unsupported');
create type platform_delivery_state as enum
  ('unassigned', 'to_pickup', 'at_pickup', 'to_dropoff', 'delivered', 'failed');
```

## Columnas nuevas en `platform_incoming_orders`

| Columna | Tipo | Significado |
| --- | --- | --- |
| `ready_state` | `platform_ready_state` null | Nulo: nadie lo ha entregado. `pending` → `sent` / `failed` / `unsupported` |
| `ready_requested_at` | timestamptz null | Cuándo el POS lo entregó (se pidió el aviso) |
| `ready_sent_at` | timestamptz null | Cuándo la plataforma lo confirmó |
| `ready_attempts` | smallint not null default 0 | Intentos hechos |
| `ready_next_at` | timestamptz null | Próximo intento; también es el candado del reclamo |
| `delivery_state` | `platform_delivery_state` null | Último estado conocido de la entrega; nulo = no se sabe |
| `courier_name` | text null (≤ 100) | Nombre de pila del repartidor (dato personal) |
| `courier_vehicle` | text null (≤ 200) | Marca, modelo y color del vehículo |
| `pickup_eta` | timestamptz null | Hora estimada de recogida |
| `tracked_at` | timestamptz null | Última consulta (o reclamo) del seguimiento |
| `tracking_ended_at` | timestamptz null | Cuándo dejó de consultarse |

Checks:

- `platform_incoming_orders_ready_coherente`: `(ready_state is null) = (ready_requested_at is null)`.
- `platform_incoming_orders_ready_enviado`: `(ready_state = 'sent') = (ready_sent_at is not null)` —
  escrito como `ready_state is distinct from 'sent' or ready_sent_at is not null` y su inverso.
- Longitudes de `courier_name` y `courier_vehicle`.

Índices parciales (empiezan por `company_id`, como pide RLS):

- `(company_id, ready_next_at) where ready_state = 'pending'`.
- `(company_id, tracked_at) where state = 'aceptado' and tracking_ended_at is null`.

## Transiciones del aviso

```text
null ──(entrega: pedido entrante aceptado)──▶ pending
pending ──(plataforma 2xx)──▶ sent
pending ──(sin la función)──▶ unsupported
pending ──(rechazo definitivo | 8 intentos | 2 h)──▶ failed  + correo
pending ──(fallo transitorio)──▶ pending (attempts+1, ready_next_at = backoff)
```

Un pedido entrante que deja de estar `aceptado` (cancelado por la plataforma) ya no se reclama.

## Respaldo anónimo

`platform_incoming_orders` se trunca entera en `scripts/respaldo-anonimo.sh`; las columnas de texto
nuevas quedan cubiertas sin cambiar el script.

## Lectura en el tablero

`ListActiveOrders` y `ListDeliveredToday` traen, del pedido entrante más reciente del pedido (un
`left join lateral … order by i.id desc limit 1`; `order_id` no es único), `display_id`,
`delivery_state`, `courier_name`, `courier_vehicle` y `pickup_eta`.
