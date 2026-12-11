# Data model (spec 116)

Sin migración. Lo que existe y lo que se agrega.

## platform_connections (existe, 0071 + 0076)

| Campo | Uso aquí |
|---|---|
| `external_store_id` | `store_id` de Uber de la tienda conectada |
| `label` | Nombre de la tienda en Uber (recortado a 60) al conectar |
| `branch_id` | Sucursal; la llena `fill_branch_id` como en el alta de hoy |
| `is_active` | `false` al desconectar; `true` al reconectar |

Consultas nuevas (`queries/menus_plataforma.sql`):

- `FindPlatformConnectionByStore(delivery_platform_id, external_store_id)` → id, is_active (bajo RLS).
- `SetPlatformConnectionActive(id, is_active)` → `:execrows`.
- `CountPendingIncomingOrdersOfConnection(connection_id)` → `count(*)` de
  `platform_incoming_orders` con `state = 'pendiente'`.

## Inicio de conexión (memoria, `app.UberConnectService`)

`state → {companyID, userID, verifier, expiresAt}`; 10 min; se borra al usarse o vencer.

## Autorización de la persona (memoria)

`attemptID (32 bytes aleatorios) → {companyID, userID, userToken, stores, expiresAt}`; 10 min; se
borra al conectar. `userToken` nunca se serializa.

## Configuración de la integración (vive en Uber)

`domain.PlatformIntegration`: `OrdersEnabled`, `DeliveryNotices`, `ManualAcceptance`, `OrderManager`,
`CheckedAt`. Se calcula de `GET pos_data` (`integration_enabled`, con respaldo en
`pos_integration_enabled`; `webhooks_config.delivery_status_webhooks.is_enabled`;
`require_manual_acceptance`; `is_order_manager`).

## Bitácora (existe)

| Acción | Entidad | before / after |
|---|---|---|
| `platform_store.connected` | `platform_connection` | — / `{store, reactivated}` |
| `platform_store.integration_changed` | `platform_connection` | `{ordersEnabled, deliveryNotices}` / lo mismo |
| `platform_store.disconnected` | `platform_connection` | — / `{store}` |
