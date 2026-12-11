# Research: gestión de la integración de Uber Eats (spec 116)

Fuente: documentación de Uber descargada el 2026-12-11 (guías *Integration Configuration Flows*,
*Authentication*, *Sandbox*, *Going Live*, y la referencia *Integration Activation & Configuration
API Suite*). No se habló con Uber.

## R1. Qué token usa cada endpoint

- **Decision**: `GET /v1/eats/stores` (tiendas de la persona) y `POST …/pos_data` (activar) con el
  token de la persona (`authorization_code`, `eats.pos_provisioning`). `GET`, `PATCH` y `DELETE …/pos_data`
  con el token de lectura de la app (`client_credentials`, incluye `eats.store`).
- **Rationale**: la referencia pide `eats.pos_provisioning` solo para activar y `eats.store` para
  actualizar; no pide nada especial para leer ni para quitar. La guía dice que el token de la persona
  sirve para `GET /stores`, `POST` y `DELETE pos_data`, y que «se use solo» para eso; usar el de la
  app para quitar evita un segundo inicio de sesión en Uber.
- **Riesgo**: si Uber rechaza el `DELETE` con el token de la app (401/403), la pantalla dice que Uber
  no lo permitió. Se verifica en la tienda de prueba; el arreglo sería mover el `DELETE` al flujo de
  la persona (el mismo inicio con otra intención).
- **Alternatives**: desconectar siempre con la sesión de la persona (más seguro contra un error del
  administrador, pero agrega un inicio de sesión a una acción que ya pide permiso y confirmación).

## R2. Dónde vive la liga de regreso

- **Decision**: una pantalla del POS, `APP_BASE_URL + /plataformas/uber/regreso`. La pantalla toma
  `code`, `state` y `error` del query string y los manda por `POST` a la API con la sesión.
- **Rationale**: la sesión del POS va en un token en memoria más una cookie de refresh `HttpOnly`,
  `SameSite=Strict`, en el dominio de la API. Una liga en la API recibiría la navegación cross-site
  desde Uber **sin** sesión (la cookie Strict no viaja en esa navegación y el access token no está).
  En la pantalla, el arranque canjea la cookie con un `fetch` del mismo sitio y la petición sale
  autenticada: así el `state` se compara contra el usuario de la sesión.
- **No verificado**: que el canje de la cookie Strict funcione después de llegar desde uber.com en el
  navegador real; en local la llegada no es cross-site. Si falla, la pantalla pide iniciar sesión y
  conserva `code` y `state` en la URL (el inicio sigue vigente 10 min).
- **Alternatives**: callback en la API con cookie propia `SameSite=Lax` (otra cookie de sesión que
  cuidar).

## R3. Cómo se guarda el `state` y el verificador PKCE

- **Decision**: `state` = 32 bytes de `crypto/rand` en base64url; el servidor guarda
  `{empresa, usuario, verificador, vence}` en un mapa en memoria, 10 min. Al regresar se **borra
  antes** de canjear (un solo uso aunque el canje falle). Se compara empresa y usuario contra la
  sesión.
- **Rationale**: un valor aleatorio guardado del lado del servidor no se puede falsificar, igual que
  uno firmado, y además es de un solo uso por construcción. El verificador PKCE no viaja nunca por el
  navegador (si fuera dentro de un `state` firmado, viajaría por la URL y PKCE no protegería nada).
- **Techo** (`ponytail:`): una réplica. Una subida entre el inicio y el regreso pierde el inicio y la
  pantalla pide empezar de nuevo. Con varias réplicas, el camino es Redis con el verificador cifrado.
- **Alternatives**: tabla en la base (migración y limpieza para un dato de 10 minutos); Redis (hoy es
  solo caché y puede caer).

## R4. PKCE con Uber

- **Decision**: mandar `code_challenge` (S256) y `code_verifier`.
- **Rationale**: es el estándar (RFC 7636) para `authorization_code`; un servidor que no lo soporta
  ignora los parámetros. La documentación de Uber Eats no lo menciona.
- **No verificado**: que Uber lo acepte; se ve en la tienda de prueba. Si Uber rechazara el canje por
  el `code_verifier`, quitarlo es borrar dos parámetros.

## R5. Qué se manda al activar

```json
{
  "integrator_store_id": "egb-<connection_id>",
  "integrator_brand_id": "egb-c<company_id>",
  "is_order_manager": true,
  "require_manual_acceptance": false,
  "webhooks_config": {
    "webhooks_version": "1.0.0",
    "delivery_status_webhooks": { "is_enabled": true }
  }
}
```

- **Decision**: `integrator_store_id` = `egb-<id de la conexión>` (único en todo el sistema; la
  conexión se crea en la misma transacción, antes de llamar a Uber), `integrator_brand_id` =
  `egb-c<company_id>`. Sin `store_configuration_data` (Uber pide no meter datos personales; no hay nada que
  guardar). Sin `integration_enabled` (en el alta está obsoleto): los pedidos se encienden con el
  interruptor.
- **Rationale**: es la configuración con la que el POS ya opera la tienda de prueba (114 y 111). Los
  identificadores no llevan datos personales y sirven al soporte de Uber.

## R6. Cambiar sin pisar lo demás

- **Decision**: cada cambio lee `GET pos_data`, toma `webhooks_config` como JSON crudo, cambia solo
  `delivery_status_webhooks.is_enabled` (creando el objeto si no existe) y manda `PATCH` con
  `integration_enabled` y ese `webhooks_config` completo. Las claves que el POS no conoce viajan
  intactas.
- **Rationale**: el `PATCH` reemplaza `webhooks_config` entero (medido por la sesión que orquesta).

## R7. Política de privacidad

- **Decision**: el producto no tiene una. No se escribe en el repositorio (nombraría al responsable
  legal y sus datos de contacto, que son del negocio). Propuesta: el dueño la publica en una página
  propia fuera de este repositorio (por ejemplo, en el sitio de la empresa que vende el sistema) y
  registra esa dirección en las dos apps de Uber.

## R8. Desconectar con pedidos vivos

- **Decision**: se niega con pedidos `pendiente` de esa conexión (409 con cuántos). Los aceptados
  siguen; su aviso de «listo» puede fallar y se rinde como cualquier aviso. La conexión queda
  `is_active = false`.
- **Rationale**: ver la tabla de decisiones del spec.

## R9. Simulación local

- **Decision**: con `PLATFORM_ORDERS_SIMULATED=true`, la URL de autorización apunta directo a la liga
  de regreso con `code=simulated` y el `state` real; el canje da dos tiendas de mentira (una con el
  id de una tienda ya conectada si la hay); activar, leer, cambiar y quitar viven en memoria.
- **Rationale**: es como la 115 y DiDi simulado: todo el flujo se prueba en local sin Uber, y el
  `state` se valida igual que en producción.
