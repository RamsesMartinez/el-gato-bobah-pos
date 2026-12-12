# Research: Estado de la tienda de Uber Eats

Fuente: documentación de Uber descargada el 2026-12-10 (Store API Suite, Store Integration guide,
Webhooks guide, Authentication guide, API changelog, Quality & Performance Standards). No se copia
al repo.

## R1. Qué API usar

- **Decision**: la Store API vigente: `GET /v1/delivery/store/{id}/status`,
  `POST /v1/delivery/store/{id}/update-store-status`, `POST /v1/delivery/store/{id}/update-store-prep-time`
  y `GET /v1/delivery/store/{id}` para leer `prep_times.default_value`.
- **Rationale**: son las que nombra el requisito de Uber y las que apunta el `resource_href` del
  aviso `store.status.changed`. La anterior (`/v1/eats/store/{id}/status`) usa otro vocabulario
  (`PAUSED`, `paused_until`) y está marcada como «Previous Version».
- **Alternatives**: la API anterior — rechazada por ser la versión vieja; leer todo de Get Store
  Details — se usa solo para el tiempo de preparación, porque *Retrieve Store Status* es explícitamente
  uno de los tres requisitos.

## R2. Scope del token

- **Decision**: no se cambia el scope (`eats.store eats.order eats.report`).
- **Rationale**: la referencia de *Set Store Status* dice «Required scope: eats.store». La guía de
  autenticación lista además `eats.store.status.write` («pausar sin cambiar el horario del menú»).
  Pedir un scope que la app no tiene hace que Uber rechace el token completo (`invalid_scope`) y
  **tumbaría pedidos y menús**; no se arriesga eso por una contradicción de la documentación.
- **Consecuencia**: si Uber responde 401/403 al escribir, el POS lo dice como «La app de Uber Eats
  no tiene permiso para pausar la tienda» y el dueño activa `eats.store.status.write` en el panel de
  Uber; agregarlo al scope del token es entonces un cambio de una línea, que se hace después de
  confirmar que la app lo tiene. Queda en «lo no verificado».

## R3. Cuerpos

- Pausar: `{"status":"OFFLINE","is_offline_until":"<RFC3339>","reason":"Paused from POS"}`.
  Uber: «When setting OFFLINE, always include is_offline_until». Motivo fijo, en inglés (es para su
  soporte; no lleva nombre de quien opera).
- Reabrir: `{"status":"ONLINE"}`.
- Tiempo de preparación: `{"default_prep_time": <segundos>}`, máximo 10,800.
- Respuestas: 200 con cuerpo (estado nuevo / `prep_times`); se tolera 204. El POS **vuelve a leer**
  el estado después de escribir en vez de confiar en el cuerpo de la respuesta: una sola forma de
  interpretar el estado.

## R4. Errores que quien opera tiene que entender

| Uber | Dominio | Pantalla |
| --- | --- | --- |
| Red caída, timeout, 5xx | `ErrPlatformUnavailable` | «Uber Eats no respondió. Intenta de nuevo.» |
| 401/403 al escribir | `ErrCredentialsMissingScopes` | «La app de Uber Eats no tiene permiso para cambiar la tienda.» |
| 401/403 al leer | `ErrCredentialsRejected` | «Uber Eats no aceptó el acceso de la app. Revisa Conexión.» |
| 400 con el texto de falla detectada (changelog 2024-05-27) | `ErrPlatformStoreReopenBlocked` | «Uber Eats no permite reabrir por ahora porque detectó una falla al recibir pedidos…» |
| Otro 4xx | `ErrPlatformUnavailable` con log de su código | Mensaje genérico de no se pudo |
| Sin credenciales / ilegibles | existentes | «Falta conectar…» / «Hay que volver a capturar el acceso» |

El 400 de «outage» se reconoce por la palabra `outage` en el cuerpo (leído acotado, nunca devuelto
ni registrado), y también por `offline_reason_metadata = INCIDENT_DETECTED_ON_ORDER_MANAGEMENT_APPLICATION`
al leer el estado (entonces no se ofrece reabrir).

## R5. Motivos

| `offline_reason` | Texto | ¿Reabrir? |
| --- | --- | --- |
| `PAUSED_BY_RESTAURANT` | Pausada por la tienda | Sí |
| `PAUSED_BY_API_INTEGRATION` | Pausada desde el POS | Sí |
| `OUT_OF_MENU_HOURS` | Fuera de horario | No — «Abre sola en su horario» |
| `PAUSED_BY_UBER` | Pausada por Uber Eats | No — «Solo Uber Eats puede reabrirla» |
| `INVISIBLE` | Oculta por Uber Eats | No — «Solo el soporte de Uber Eats puede mostrarla» |
| `UNKNOWN`, vacío u otro | Cerrada | No |

Con `INCIDENT_DETECTED_ON_ORDER_MANAGEMENT_APPLICATION` en la metadata: no se ofrece reabrir aunque
el motivo sea de la tienda.

## R6. Duraciones

15 min, 30 min, 1 h, 2 h, «Resto del día». «Resto del día» = 23:59 de la zona del negocio
(`businessLocation`), con piso de 15 min: después de las 23:44 la pausa dura 15 min. La hora se
manda en UTC (`Z`), que la documentación acepta.

## R7. Refresco

`store.status.changed` es «thin»: no trae el estado. El servicio de avisos lo autentica como los
demás (firma → empresa) y el handler publica `platform.store.status_changed` a esa empresa; las
tabletas invalidan la consulta. Además: consulta al abrir, cada 45 s (caché de 15 s en el servidor; peor caso sin aviso: 60 s) mientras el control está a la
vista y tras cada escritura propia (que también publica el evento para las otras tabletas).

## R8. Desarrollo local

Con `PLATFORM_ORDERS_SIMULATED=true` el servicio usa un estado en memoria por conexión (abierta, 15
min) que pausar/reabrir/cambiar modifican, para recorrer la pantalla de punta a punta sin Uber.
`config.Validate` ya impide esa variable fuera de desarrollo.

## R9. Dónde vive el control

Lo decide la maqueta; restricción: ≤ 2 toques desde Pedidos para pausar (chip en el encabezado de
Pedidos → hoja con las duraciones) y presencia en Plataformas › Resumen. La barra del POS no tiene
ancho libre (medido).

## R10. Choque con la spec 114

La 114 corre en paralelo, también puede tomar la 0147 y toca `solo_lectura.go`. La que llegue
segunda a develop renumera su migración y resuelve el choque de la lista blanca (ambas agregan
formas exactas; se suman).
