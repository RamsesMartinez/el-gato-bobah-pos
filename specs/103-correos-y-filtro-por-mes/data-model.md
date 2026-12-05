# Modelo de datos — 103

## Lo único que cambia el esquema: la migración 0134 (0133 la tomó la spec 102)

`0134_reports_resend_permission.sql` (el siguiente libre al empezar; si la 102 llega antes a
`develop` con el mismo número, se renumera). Mismo patrón que la 0119:

| Tabla | Fila |
|---|---|
| `permissions` | `(43, 'reports.resend', 'sales')` |
| `system_role_permissions` | `(1, 43)` admin y `(2, 43)` gerente — herencia a todas las empresas que no lo quiten |

- **No** se da a los roles propios existentes: un rol propio no hereda, y a diferencia de la 0119
  aquí nadie pierde algo que ya hacía (el reenvío no existía).
- Down: se niega si existe **cualquier** override con `permission_id = 43` (`granted` o no): el Up
  no repone overrides de roles propios, así que borrar un `granted = true` al bajar perdería la
  decisión de la empresa sin aviso (db-architect). Sin overrides, borra la fila de sistema y el
  permiso. Su renglón en `guardedDownCleanup`
  (`server/internal/integration/harness_restaurado_test.go`).
- Aditiva: la API anterior ignora un permiso que no conoce (constitución IV, traslape).
- `TestThePermissionCatalogMatchesTheDomain` obliga a que `domain.PermReportsResend` esté en
  `AllPermissions`, en `PermissionsFor(RoleGerente)` y en `permissionMeta`.

¿Se puede agregar después al mismo costo? (principio VIII) Sí: es un permiso nuevo, sin hechos que
se pierdan. No cierra ninguna puerta.

## Lo que el reenvío lee (sin columnas nuevas)

| Reporte | Datos del día `D` | Destinatarios «configurados» |
|---|---|---|
| `daily_close` | `DaySummaryMoney(D)` y `DaySummaryCashOuts(D)`: solo turnos **cerrados** con `business_date = D`. Sin turnos cerrados → 422 | `business_settings.daily_summary_emails` |
| `morning` | Avisos abiertos en el instante `T`: `opened_at <= T and (resolved_at is null or resolved_at > T)`, `kind <> 'expired_left'`. `T` = `sent_at` del envío `morning` de `D` si existe; si no, `D` a la hora de la mañana configurada, en la zona del negocio. Copias del aviso (`item_name`, `unit_code`, `on_hand_seen`, `min_seen`) — lo que se vio entonces | Destinatarios de avisos por tipo (la misma resolución que el envío automático) |
| `stock_alerts` | Avisos con `opened_at` dentro del día de negocio `D` (zona del negocio), `kind <> 'expired_left'`, en cualquier estado | Igual que `morning` |

- La sugerencia de compra (`buyIndexes`) depende de las existencias de **hoy**: entra solo si
  `D` es hoy. En un día pasado el correo dice lo que se vio, sin «qué comprar».
- Consultas nuevas en `server/queries/notifications.sql`: `NotificationsOpenAt(at)`,
  `NotificationsOpenedBetween(from, to)`, `MorningSentAt(period_key)` — esta última con
  `status in ('sent','empty') and sent_at is not null` (una fila `failed`/`pending` no tiene la hora
  real), y si no hay fila, la hora de la mañana configurada. Todas bajo RLS, sin nombrar
  `company_id`, con `coalesce` en cada texto que puede ser nulo (AGENTS.md §1).
- Índices: sin índice nuevo. Las dos consultas por instante no filtran por `status`, así que los
  parciales de la 0115 no las sirven y el planner usa `notifications_by_item (company_id, …)`; con
  cientos de avisos al mes por empresa son pocos miles de filas al año. **Cota**: si una empresa
  pasa de 50 mil avisos, índice `(company_id, opened_at)`.
- El reenvío de avisos es **por empresa**, como el correo automático: no filtra por sucursal.
- Sin empresa en la sesión (recuperar contraseña, aviso de error), el cargador de la marca
  (`Brand`) no lee el logo: degrada a «solo nombre» ante cualquier error o ausencia de empresa.

## Bitácora

Acción nueva `report.resent` (`domain.AuditReportResent`), `entity_type = 'report'`. Como
`entity_id` es `not null`, lleva el día como número `AAAAMMDD` (se filtra por fecha sin abrir el
json). `after = { report, date, requestedTo[] }` (los destinatarios pedidos: se escribe antes de
mandar y el resultado aún no se conoce); `branch_id` nulo (el reenvío es por empresa; resolver «la sucursal» con dos y sin selector truena dentro de la transacción); el autor es la
persona del request. Entra en `AllAuditActions` (`TestAllAuditActionsIsTheWhitelistOfThePlan`) y
en la cobertura de `audit_coverage_test.go`. `audit_events.after` ya está clasificada para el
respaldo anónimo (se verifica en la implementación). Etiqueta en el front
(`ACTION_LABELS`): «Reenvió un reporte por correo». Grupo de la bitácora: caja (toda acción lleva grupo;
el reporte más reenviado es el del cierre).

## Correo: el mensaje como tipo (sin tablas)

`mailtpl.Message` = asunto + HTML + texto + imágenes en línea. Sus campos no se exportan: solo los
`mailtpl.Render…` lo construyen, y todos pasan por la base. `mailer.Send(to string, m
mailtpl.Message)` deja de aceptar un `string` de HTML — un correo nuevo sin la base **no compila**.

| Correo | Constructor | Datos |
|---|---|---|
| Resumen del cierre | `RenderDailyClose` | empresa, día, cifras, salidas, liga |
| Avisos de inventario y resumen de la mañana | `RenderStock` (ampliado) | empresa, periodo, grupos, liga |
| Lista de compra | `RenderStock` | ídem |
| Recuperar contraseña | `RenderPasswordReset` | empresa, nombre, liga, caducidad |
| Aviso de error | `RenderServerAlert` | filas de `domain.AlertEmail` (que deja de producir HTML), traza |

`Brand` (empresa) = nombre + logo opcional (`logo_bytes`, `logo_mime` de `business_settings`).
PNG y JPEG van en línea por `cid:logo`; WebP no (Outlook de escritorio no lo pinta): cabecera solo
con nombre.

## Gastos: filtro por fecha

`ListExpenses` y `CountExpenses` llevan el MISMO predicado:
`(sqlc.narg('from')::date is null or e.expense_date >= sqlc.narg('from')) and
(sqlc.narg('to')::date is null or e.expense_date <= sqlc.narg('to'))`. Un `from`/`to` presente y
malformado es 400 (`parseDate`), nunca el default. Sin índice nuevo (cientos de gastos al mes por
empresa); si hiciera falta, `(company_id, expense_date desc, id desc)` con `create index
concurrently` en su propia migración.
