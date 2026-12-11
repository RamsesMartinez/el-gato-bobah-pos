# Implementation Plan: Conectar, consultar, cambiar y desconectar la tienda de Uber Eats desde el POS

**Branch**: `116-uber-integracion` | **Date**: 2026-12-11 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/116-uber-integracion/spec.md`

## Summary

Los cuatro endpoints de configuración de integración que Uber exige para producción, desde
Plataformas › Conexión de Uber Eats:

- **Conectar** (*Activate Integration*): flujo OAuth `authorization_code` con scope
  `eats.pos_provisioning` y PKCE S256. El inicio y la autorización viven **en memoria del proceso**
  (10 min, un solo uso), ligados a empresa y usuario. La liga de regreso es una pantalla del POS
  (`/plataformas/uber/regreso`) que manda `code` y `state` a la API con la sesión del navegador. La
  API canjea el código, lista las tiendas de la persona (`GET /v1/eats/stores` con su token,
  paginado) y, al elegir, hace `POST /v1/eats/stores/{id}/pos_data` con ese token y da de alta (o
  reactiva) la conexión del POS. El token de la persona nunca sale del proceso.
- **Consultar** (*Retrieve*): `GET …/pos_data` con el token de la app.
- **Cambiar** (*Update*): `GET` y luego `PATCH …/pos_data` con `integration_enabled` y el
  `webhooks_config` **completo leído**, cambiando solo `delivery_status_webhooks.is_enabled`.
- **Desconectar** (*Remove*): `DELETE …/pos_data` con el token de la app; se niega con pedidos por
  aceptar; la conexión del POS queda `is_active = false`.

Sin migración (la 0149 queda libre): la conexión, su sucursal y `is_active` ya existen; tres
consultas sqlc nuevas. Tres acciones de bitácora nuevas. Sin permiso nuevo.

## Technical Context

**Language/Version**: Go 1.27.3 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc; Chakra UI v3, TanStack Query. Ninguna nueva (PKCE y
`state` con `crypto/rand` y `crypto/sha256` de la stdlib).

**Storage**: PostgreSQL, sin cambios de esquema. Inicio de conexión y autorización de la persona en
memoria del proceso.

**Testing**: `go test` (dominio, `uber` con `httptest`, lista blanca, servicio con Uber falso),
integración con `appRoleStore` + `inTheThreeCases`, vitest en web, e2e local con Uber simulado.

**Target Platform**: API Linux en contenedor; tabletas 1024×600 (Chromium).

**Project Type**: web-service + SPA.

**Performance Goals**: Cada llamada a Uber acotada a 10 s (la lista de tiendas, 30 s y 10 páginas
máximo).

**Constraints**: Cero llamadas reales a Uber en pruebas; cero escrituras fuera de formas exactas;
el token de la persona no se guarda ni se registra.

**Scale/Scope**: 1–3 tiendas de Uber por empresa; conectar es una acción de una vez por tienda.

## Constitution Check

| Principio | Cómo se cumple |
| --- | --- |
| I. Capas | `uber`: OAuth y `pos_data` (HTTP, sin negocio). Adaptador `uberClient` en `cmd/api` traduce errores a sentinels de `domain`. `app.UberConnectService` (inicio, regreso, activar; memoria con TTL) y `app.PlatformIntegrationService` (leer, cambiar, desconectar; bitácora en tx). `domain`: PKCE, `state`, reglas de la configuración visible y de confirmar desconexión. `httpapi`: handlers finos. |
| II. Errores | Sentinels nuevos en `domain` (`ErrConnectAttemptInvalid`, `ErrPlatformStoreHasPendingOrders`, `ErrPlatformStoreNotConnected`, `ErrUberAuthorizationDenied`); mapeo solo en `httpapi.Error`; ctx propagado; timeouts por llamada. |
| III. Dinero | No toca dinero. |
| IV. TDD | Tests primero: `domain` (PKCE contra el vector del RFC 7636, `state` de 32 bytes, vista de la configuración, nombre de confirmación), `uber` con `httptest` (URL de autorización exacta, canje con `code_verifier` y `redirect_uri`, paginación de tiendas, cuerpo de activar, PATCH que conserva claves desconocidas, DELETE, mapeo de 401/403/404/5xx), lista blanca (positivos y negativos por método), servicio (state ajeno, vencido, repetido, error de Uber), integración (permisos, RLS 3 casos, bitácora, desconectar con pedido por aceptar, reactivar). |
| IV. Migración tolerante | No hay migración. La API anterior ignora las acciones de bitácora nuevas; una conexión inactiva ya la ignoran el aviso y el estado de tienda. |
| V. Seguridad | `RequirePermission` en servidor (`platforms.credentials` para conectar, cambiar y desconectar; `platforms.configure` para ver). `state` aleatorio de 256 bits guardado del lado del servidor, de un solo uso, 10 min, ligado a empresa+usuario (CSRF); PKCE S256; `redirect_uri` fija desde `APP_BASE_URL`, nunca de la petición. Regreso limitado por usuario y por IP. Token de la persona solo en memoria, 10 min, nunca en respuesta ni log. Lista blanca por método y ruta exacta. Ningún texto de Uber llega a pantalla o log. |
| VI. YAGNI | Memoria del proceso en vez de tabla o Redis (`ponytail:` con techo: una réplica; una subida a media conexión pide empezar de nuevo). Sin permiso nuevo, sin desactivar por el aviso `store.deprovisioned`, sin selector de sucursal, sin DiDi. |
| VII. Idioma | Identificadores en inglés; textos y comentarios en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Sí: lo único irrecuperable —quién conectó, cambió o desconectó— queda en la bitácora. La conexión sigue siendo por sucursal (no cierra «más de una sucursal»). |
| Tableta | Hojas inferiores y botones de 44 px, interruptores con `Switch` del tema, sin `<select>`, un solo estilo (componentes de `web/src/components`). |

Sin violaciones: Complexity Tracking vacío.

## Pantallas y maquetas

Dos piezas de interfaz, las dos dentro del módulo Plataformas:

1. **Conexión de Uber Eats** (`/plataformas/conexion`, pestaña Uber): botón «Conectar con Uber Eats»
   (solo con `platforms.credentials` y el acceso a la app capturado) y, por cada tienda de «Tus
   tiendas», la **configuración de la integración**: recibe pedidos sí/no, avisos de entrega, avisos
   si la tienda acepta primero en la tableta de Uber o si el POS no maneja los pedidos; interruptores
   con permiso; «Desconectar de Uber Eats» apartado y con confirmación que pide escribir el nombre.
   El alta por lista de la app («Conectar otra tienda») sigue, como segunda opción.
2. **Regreso de Uber** (`/plataformas/uber/regreso`): «Conectando con Uber Eats…» → lista de tiendas
   de la cuenta (nombre, dirección, «Ya conectada») → confirmar → «Listo» con ir a emparejar el menú.
   Errores: permiso negado, inicio vencido o ya usado, cuenta sin tiendas, Uber no confirmó.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Conexión de Uber Eats (conectar + configuración por tienda) | [maquetas](https://claude.ai/artifact/4EhRU31d5J9qpeVXBgratN) | pendiente | pendiente |
| Regreso de Uber (elegir la tienda) | [maquetas](https://claude.ai/artifact/XzVU2yhS119CnM6FWXjAQr) | pendiente | pendiente |

## Project Structure

### Documentation (this feature)

```text
specs/116-uber-integracion/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── api.md          # endpoints del POS
│   └── uber.md         # lo que se manda y se espera de Uber
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── queries/menus_plataforma.sql                 # FindPlatformConnectionByStore, SetPlatformConnectionActive,
│                                                #  CountPendingIncomingOrdersOfConnection
├── internal/domain/
│   ├── platform_integration.go (+_test)         # PKCE, state, vista de configuración, confirmación
│   └── audit.go                                 # 3 acciones
├── internal/uber/
│   ├── integration.go (+_test)                  # AuthorizeURL, ExchangeCode, MerchantStores,
│   │                                            #  ActivateIntegration, IntegrationConfig,
│   │                                            #  UpdateIntegration, RemoveIntegration
│   ├── solo_lectura.go (+_test)                 # pos_data: POST/PATCH/DELETE exactos
│   └── sin_escrituras_test.go                   # métodos nuevos que escriben
├── internal/app/
│   ├── uber_connect.go (+_test)                 # inicio, regreso, activar (memoria + simulación)
│   └── platform_integration.go (+_test)         # leer, cambiar, desconectar (bitácora en tx)
├── internal/httpapi/
│   ├── handlers_platform_integration.go
│   └── router.go, respond.go, handlers.go       # rutas, permisos, límites, errores
├── internal/integration/platform_integration_test.go
└── cmd/api/main.go                              # uberClient implementa IntegrationManager
web/src/
├── api/integracionUber.ts
├── app/routes.ts                                # /plataformas/uber/regreso
├── features/plataformas/ConexionPage.tsx        # botón conectar + bloque por tienda
├── features/plataformas/IntegracionDeTienda.tsx # configuración, interruptores, desconectar
├── features/plataformas/RegresoDeUberPage.tsx   # elegir la tienda
└── shared/audit/labels.ts                       # etiquetas de las 3 acciones
docs/mecanica/plataformas.md                     # sección «Conectar la tienda de Uber (spec 116)»
```

**Structure Decision**: web-service + SPA existentes; lo nuevo cuelga de `internal/uber` y del
módulo Plataformas, igual que la 115.

## URLs para el portal de Uber

| App de Uber | Campo | Valor |
|---|---|---|
| Prueba (ligada a app-dev) | Redirect URI | `https://app-dev.elgatobobah.com/plataformas/uber/regreso` |
| Producción | Redirect URI | `https://app.elgatobobah.com/plataformas/uber/regreso` |
| Ambas | Privacy policy URL | No existe en el producto; la publica el dueño fuera de este repositorio (ver research.md R7) |

La liga sale de `APP_BASE_URL` + `/plataformas/uber/regreso`; si `APP_BASE_URL` de un ambiente
cambia, cambia la liga que hay que registrar.

## Complexity Tracking

Vacío.
