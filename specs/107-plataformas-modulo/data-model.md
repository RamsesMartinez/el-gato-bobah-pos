# Data Model: Plataformas como módulo propio

## Tablas nuevas (0140)

### platform_store_product_prices

| Columna | Tipo | Regla |
|---|---|---|
| company_id | bigint not null | default `nullif(current_setting('app.company_id', true), '')::bigint`; FK a `companies` on delete cascade |
| connection_id | bigint not null | FK compuesta `(connection_id, company_id)` → `platform_connections (id, company_id)` on delete cascade |
| product_id | bigint not null | FK compuesta `(product_id, company_id)` → `products (id, company_id)` on delete cascade |
| price | numeric(10,2) not null | `check (price > 0)` |
| synced_at | timestamptz not null | cuándo se copió de la lectura |
| updated_at | timestamptz not null default now() | trigger `set_updated_at` |

- PK `(connection_id, product_id)`: ids globales (identity), igual que 0037.
- Índice `(product_id)` para el `on delete cascade` desde productos. Sin índice `(company_id, connection_id)`: la PK ya empieza por `connection_id`.
- RLS `tenant_isolation` con `nullif(current_setting('app.company_id', true), '')::bigint`;
  `select, insert, update, delete` a `gatobobah_app`.
- Sin `updated_by`: lo escribe el sistema al leer el menú; la bitácora `price.synced` guarda quién
  inició la lectura y la tienda.
- `on delete cascade` desde la tienda y el producto: son copias de lo publicado; la próxima lectura
  las rehace.

### platform_store_option_prices

Igual, con `modifier_option_id` → `modifier_options (id, company_id)` y `price_delta numeric(10,2)
check (price_delta >= 0)`. PK `(connection_id, modifier_option_id)`; índice `(modifier_option_id)`.

### Índice nuevo en platform_incoming_orders

`(company_id, order_id) where order_id is not null`: la lista de liquidaciones busca la tienda de
cada pedido. Tabla chica (decenas de filas al día): sin `concurrently`.

### pricing_branch_id(p_company bigint) returns bigint

`nullif(app.branch_id, '')` si está puesto y es una sucursal activa de la empresa; si no, la única
activa; si no, la matriz activa; si no, null. `stable`, sin `security definer`. No truena (R4).

## Relleno (0140)

```
insert into platform_store_product_prices (company_id, connection_id, product_id, price, synced_at)
select p.company_id, l.connection_id, p.product_id, p.price, coalesce(p.synced_at, p.updated_at)
from product_platform_prices p
join platform_item_links l on l.product_id = p.product_id and l.company_id = p.company_id
                          and l.is_capture_price and l.confirmed_at is not null
join platform_connections c on c.id = l.connection_id and c.company_id = l.company_id
                           and c.delivery_platform_id = p.platform_id
where p.source = 'platform'
  and (select count(*) from platform_item_links l2
         join platform_connections c2 on c2.id = l2.connection_id and c2.company_id = l2.company_id
        where l2.product_id = p.product_id and l2.company_id = p.company_id
          and l2.is_capture_price and l2.confirmed_at is not null
          and c2.delivery_platform_id = p.platform_id) = 1
on conflict do nothing;
```

Y la gemela de opciones. Corre como owner (sin RLS), por empresa vía las columnas.

## Down

Borra la función y las dos tablas. La tabla por plataforma no se tocó, así que la versión anterior
queda con lo que tenía. No hay guarda: lo que se pierde son copias que la lectura vuelve a escribir.

## Tablas existentes que se leen distinto

- `product_platform_prices` / `modifier_option_platform_prices`: desde esta versión solo cuentan sus
  filas `manual`. La sincronía ya no escribe ahí.
- `platform_settlements` + `orders` + `platform_incoming_orders`: la lista de liquidaciones.

## Liquidación en la lista (vista)

| Campo | Origen |
|---|---|
| orderId, orderNumber, businessDate, createdAt, status, total | `orders` |
| platformOrderRef | `orders.platform_order_ref` |
| connectionId, storeLabel | subconsulta a `platform_incoming_orders` + `platform_connections` (null si manual) |
| settled | existe `platform_settlements` |
| commissionAmount, netAmount | `platform_settlements` (null si sin liquidar) |

Estado mostrado: «Sin folio» si no hay `platform_order_ref`; si no, «Liquidado» o «Sin liquidar».
Cancelados, reembolsados y fusionados no salen (mismo predicado que el resumen).

## Clasificación para el respaldo anónimo

Las columnas nuevas son números y fechas: no entran a `TestEveryColumnIsCoveredByTheAnonymousBackup`.
