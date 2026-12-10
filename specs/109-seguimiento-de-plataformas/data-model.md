# Data Model: Seguimiento de los pedidos de plataforma

Migración **0143** (`0143_platform_order_fulfillment.sql`). Solo agrega: columnas nulables (o con
default constante), dos tipos enum, checks y un índice parcial en `platform_incoming_orders`. La
versión anterior de la API nombra columnas en sus inserts y no usa ninguna nueva, así que convive
con el esquema nuevo durante la subida azul/verde (constitución IV). `set local lock_timeout =
'3s'`; índice sin `concurrently` porque la tabla es chica (decenas de filas por día).

## Tipos

```sql
create type platform_ready_state as enum ('pending', 'sent', 'failed', 'unsupported', 'cancelled');
create type platform_delivery_state as enum
  ('unassigned', 'to_pickup', 'at_pickup', 'to_dropoff', 'delivered', 'failed');
```

## Columnas nuevas en `platform_incoming_orders`

| Columna | Tipo | Significado |
| --- | --- | --- |
| `ready_state` | `platform_ready_state` null | Nulo: no se ha pedido. `pending` → `sent` / `failed` / `unsupported` |
| `ready_requested_at` | timestamptz null | Cuándo se pidió el aviso |
| `ready_sent_at` | timestamptz null | Cuándo la plataforma lo confirmó |
| `ready_attempts` | smallint not null default 0 | Intentos reclamados (se cuenta al reclamar) |
| `ready_next_at` | timestamptz null | Próximo intento; también es el candado y el cerco del reclamo |
| `delivery_state` | `platform_delivery_state` null | Último estado conocido de la entrega; nulo = no se sabe |
| `delivery_state_at` | timestamptz null | Cuándo cambió `delivery_state` por última vez (puerta VIII: con `ready_sent_at` deja medir cuánto espera una bolsa lista; no se reconstruye después) |
| `courier_name` | text null (1..100) | Nombre de pila del repartidor (dato personal) |
| `courier_vehicle` | text null (1..200) | Marca, modelo y color del vehículo |
| `pickup_eta` | timestamptz null | Hora estimada de recogida |
| `platform_cancelled_at` | timestamptz null | Cuándo la consulta vio el pedido cancelado o rechazado en la plataforma estando aceptado en el POS (constancia; el pedido del POS no se toca) |
| `tracked_at` | timestamptz null | Última consulta (o reclamo) del seguimiento |
| `tracking_ended_at` | timestamptz null | Cuándo dejó de consultarse |

Checks:

- `ready_coherente`: `(ready_state is null) = (ready_requested_at is null)`.
- `ready_enviado`: `(ready_state = 'sent') is not distinct from (ready_sent_at is not null)` sobre
  filas con `ready_state` no nulo; nulo-nulo lo cubre `ready_coherente`.
- `ready_pendiente_con_turno`: `ready_state is distinct from 'pending' or ready_next_at is not null`
  (un `pending` sin próximo intento quedaría atascado sin alerta).
- `ready_attempts >= 0`; longitudes de `courier_name` (1..100) y `courier_vehicle` (1..200). El
  intérprete trunca y convierte `''` en nulo antes de guardar: el check es segunda barrera, no la
  que rechaza lo que manda la plataforma.

Índice parcial: `(company_id, ready_next_at) where ready_state = 'pending'`. **Sin índice para el
seguimiento**: un parcial `where tracking_ended_at is null` conservaría todo el histórico, y
`tracked_at` cambia cada minuto (los updates dejarían de ser HOT). El reclamo del seguimiento usa el
índice existente `(company_id, order_id)` sobre pocas filas del día.

## «El pedido entrante de un pedido»

`order_id` no es único. Para pedir el aviso y para el seguimiento se toma **la fila `aceptado` más
reciente** del pedido (`order by i.id desc limit 1`). El tablero toma la más reciente sin filtrar
el estado, para que un entrante `cancelado` con pedido siga dando su número; el seguimiento solo
existe en filas `aceptado`, así que lo que muestra es el mismo.

## Cancelación

Un pedido aceptado que la plataforma cancela **no cambia** su fila entrante (sigue `aceptado`;
`CancelIncomingOrder` solo toca `pendiente`): lo que cambia es `orders.status = 'cancelada'`. Por
eso el pedido del aviso y el reclamo del seguimiento unen `orders` y exigen
`o.status in ('abierta','lista','entregada')`.

## Transiciones del aviso

```text
null ──(barrido: pedido del POS en lista/entregada hace ≤ 15 min, entrante aceptado)──▶ pending
pending ──(pedido del POS cancelado)──▶ cancelled
pending ──(reclamo: lote de 5, `= any(array(… for update skip locked))`; attempts+1, ready_next_at = now+60 s)──▶ pending reclamado
reclamado ──(2xx; cerco ready_next_at = el reclamado)──▶ sent
reclamado ──(sin la función)──▶ unsupported
reclamado ──(rechazo definitivo | 8 intentos | 2 h | reclamado de nuevo pasado el tope)──▶ failed  + correo
reclamado ──(fallo transitorio)──▶ pending, ready_next_at = backoff
```

El desenlace se escribe con cerco (`where id = $1 and ready_state = 'pending' and ready_next_at =
$reclamado`): una llamada lenta que perdió el candado no pisa el desenlace de otro proceso. La
llamada a la plataforma tiene timeout de 10 s: el lote de 5 cabe en el candado de 60 s.

## Respaldo anónimo

`platform_incoming_orders` se trunca entera en `scripts/respaldo-anonimo.sh`; las columnas de texto
nuevas quedan cubiertas sin cambiar el script. El nombre del repartidor sí viaja en el respaldo
nocturno de producción, como ya viaja el del cliente.

## Lectura en el tablero

`ListActiveOrders` y `ListDeliveredToday` cambian el escalar `platform_display_id` (hoy `limit 1`
sin orden) por un `left join lateral` a la fila entrante más reciente del pedido, de donde salen
`display_id`, `delivery_state`, `courier_name`, `courier_vehicle` y `pickup_eta`.
