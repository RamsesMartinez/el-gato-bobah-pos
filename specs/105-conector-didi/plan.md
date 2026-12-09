# Implementation Plan: Conector de DiDi Food

**Branch**: `105-conector-didi` | **Date**: 2026-12-08 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/105-conector-didi/spec.md`

## Summary

Recibir los pedidos de DiDi Food por su webhook, aceptarlos solos ante DiDi y meterlos al POS por el
mismo camino que los de Uber (pedido entrante → pedido del POS pagado, en la sucursal y turno de la
tienda), cancelar en el POS lo que DiDi cancela, y conectar DiDi desde Plataformas con el mismo
componente que Uber más el paso de autorizar la tienda. Sin migración: se reutilizan las tablas de
credenciales, llaves, conexiones, avisos y pedidos entrantes (research R1).

## Decisiones del dueño (2026-12-08, no se re-litigan)

- Autorizado de punta a punta hasta producción sin volver a preguntar (PR a develop con CI verde,
  release a main, respaldo previo con `respaldo-gatobobah.sh`, `readyz` 200). En producción DiDi
  queda apagado (sin `DIDI_ENV` ni credenciales): subir no conecta nada.
- Pantalla sin pausa de maquetas: el bloque de DiDi copia el componente y la disposición de la
  conexión de Uber; `tablet-ui-reviewer` y la prueba de usuario nuevo a 1024×600 sí corren.
- El dueño está dormido: las dudas se resuelven con la mejor recomendación y se escriben aquí; solo
  se detiene antes de producción si algo cruza una puerta del principio VIII o pierde datos.
- (Coordinador, 2026-12-08) La app de prueba y la de producción de DiDi se separan como en Uber
  (research R2); el enlace del POS usa *Get Authorization Web Page*, no el de grupos del portal.

## Decisiones de esta sesión (la mejor recomendación, escrita)

| # | Decisión | Dónde |
|---|---|---|
| D1 | Sin migración; el token de tienda vive en memoria, no en la base | research R1 |
| D2 | `DIDI_ENV` por despliegue (`sandbox`/`production`/vacío = apagado) | R2 |
| D3 | El responsable del pedido aceptado solo es quien capturó las credenciales de DiDi | R3 |
| D4 | Confirmar después de responder, con reintentos hasta el plazo; el pedido se ve en «por aceptar» mientras tanto | R4 |
| D5 | Deduplicar por tipo+pedido; un aviso `fallido` se reprocesa (arregla también el defecto de Uber que perdía el pedido en el reintento) | R5 |
| D6 | Una regla de dinero en `domain` (subtotal, descuento, quién paga, envío de tienda, efectivo) | R6 |
| D7 | Cancelación de un aceptado: cancelar con devolución en el POS; lo que no se puede, log y aviso `procesado` | R7 |
| D8 | JSON o formulario; `data` objeto o texto | R8 |
| D9 | `DecisorDePedidos` recibe la tienda | R9 |
| D10 | Leer el menú de DiDi para emparejar con la pantalla de siempre | R10 |
| D11 | Solicitudes de cancelación/reembolso del cliente: se guardan y no se responden; la tienda no activa recibirlas en DiDi | spec, Assumptions |
| D12 | Confirm Cash Payment fuera: se confirma en DiDi Store mientras tanto | spec |

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript/React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, internal/secrets (KMS/AES-GCM); Chakra UI v3. Sin
dependencias nuevas (MD5, JSON y HTTP de la stdlib).

**Storage**: PostgreSQL con RLS; sin cambios de esquema.

**Testing**: `go test` table-driven en `domain` y `didi` (httptest), integración contra Postgres real
bajo `appRoleStore` con `inTheThreeCases`; vitest en web.

**Target Platform**: VM Linux (API en contenedor azul/verde), tabletas de 7–10" a ~1024×600.

**Project Type**: web-service + web-app (monorepo `server/` + `web/`).

**Performance Goals**: respuesta al aviso < 6 s siempre (objetivo < 500 ms: solo base local);
pedido en cocina < 10 s en el camino feliz.

**Constraints**: confirmar antes de 5 min; 1 llamada de token cada 30 s por tienda; los secretos
nunca en logs ni en la base en claro; ninguna escritura hacia DiDi fuera de confirmar/cancelar/enlace.

**Scale/Scope**: decenas de pedidos de DiDi al día por empresa; una o pocas tiendas.

## Capas (principio I)

| Pieza | Capa | Archivo |
|---|---|---|
| Sobre del aviso, llave de deduplicación, firma MD5 en tiempo constante, ids de 64 bits | `domain` | `server/internal/domain/didi.go` |
| Traducción del pedido y regla del dinero (R6), motivos de cancelación (R13) | `domain` | `server/internal/domain/didi_order.go` |
| Cliente HTTP de DiDi: token con caché y límite, confirmar, cancelar, enlace, menú; transporte con lista cerrada; errores sin URL | borde (paquete propio) | `server/internal/didi/` |
| Adaptador al vocabulario del negocio (`PlatformClient`) y fábrica | `cmd/api` | `server/cmd/api/main.go` (`didiClient`) |
| Recepción de avisos de DiDi, cancelación, aceptación automática con reintentos | `app` | `server/internal/app/pedidos_de_didi.go` |
| Aceptar/Rechazar con la tienda; desglose del dinero al crear el pedido | `app` | `server/internal/app/pedidos_de_plataforma.go` |
| Credenciales de DiDi guardan también la llave de firma; ambiente por plataforma | `app` | `server/internal/app/platform_credentials.go` |
| Alta de tienda con `app_shop_id` generado; enlace y estado de autorización | `app` | `server/internal/app/menus_de_plataforma.go` |
| Ruta `/webhooks/didi` con respuesta `errno`; rutas de autorización | `httpapi` | `handlers_webhook_plataforma.go`, `handlers_menus_plataforma.go`, `router.go` |
| `DIDI_ENV` y su validación; simulación solo en desarrollo | `config` | `server/internal/config/config.go` |
| Consultas: `GetIncomingOrder` con tienda, `InsertCancelledIncomingOrder`, reintento de aviso fallido, credencial con `updated_by` | `queries` (sqlc) | `server/queries/pedidos_de_plataforma.sql`, `platform_credentials.sql` |
| Pantalla: variante DiDi del componente de conexión, alta sin elegir tienda, autorizar y estado | `web` | `web/src/features/admin/PlataformasPage.tsx`, `web/src/api/plataformas.ts` |
| Aviso firmado de prueba en local | `scripts` | `scripts/didi-aviso-de-prueba.sh`, `make didi-aviso-de-prueba` |

## Constitution Check

| Principio | Cumple | Cómo |
|---|---|---|
| I Layering | Sí | Tabla de capas; la traducción y el dinero en `domain`, sin I/O |
| II Errores y contexto | Sí | Sentinels de `domain`; el reintento de fondo tiene contexto con plazo y `WaitGroup` que espera el apagado; errores de DiDi sin URL (secreto en query) |
| III Dinero | Sí | Una regla R6 con tests que nombran el concepto duplicado (efectivo + en línea = total; propina y envío de DiDi fuera) |
| IV TDD / integración | Sí | Tests de borde primero; consultas nuevas bajo `appRoleStore` con `inTheThreeCases`; sin migración (nada que probar contra base restaurada) |
| IV Migración tolera la versión anterior | N/A | Sin migración |
| V Seguridad | Sí | Firma antes de creer el cuerpo, tiempo constante, mismo 401 para tienda desconocida, evento de seguridad sin cuerpo, límite por IP, secretos cifrados con AAD de la sesión, transporte con lista cerrada |
| VI YAGNI | Sí | Sin cola persistente, sin tabla de tokens, sin responder solicitudes de reembolso |
| VII Comentarios | Sí | Porqué en el código; identificadores nuevos en inglés |
| VIII Puertas | Sí | Ninguna se cierra: pedido crudo completo conservado (promociones reconstruibles); sucursal de la tienda en el pedido; «saber de quién es un pedido» no empeora (aceptación automática atribuida a quien configuró) |
| Tableta | Sí | Mismo componente; sin `<select>`; 44 px; prueba a 1024×600 |
| Texto para quien opera | Sí | Sin internals en pantalla; ayuda en pasos detrás del ícono |

¿Se puede agregar después al mismo costo? Sí para todo lo que queda fuera (token en base, confirmar
efectivo, responder solicitudes, barrido tras reinicio). Nada de esto exige rellenar un hecho no
registrado.

## Pantallas y maquetas

El dueño eligió copiar la disposición de Uber el 2026-12-08; sin maquetas.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Plataformas › conexión con DiDi | Sin maquetas | Disposición de Uber | Decisión del dueño 2026-12-08: mismo componente, solo cambian campos, ayuda y el paso de autorizar la tienda |

Disposición: en «Conexión con las plataformas» aparece una fila «Didi» idéntica a la de Uber
(`PlatformConnection`, campos «App ID»/«App Secret», ayuda en pasos del portal de DiDi). La fila
«Pedidos de Didi» (`LlaveDePedidos`) se muestra sin «Poner la llave» (la llave es el App Secret) y
solo con «Retirar la anterior» durante una rotación. En «Tus tiendas», una tienda de DiDi muestra
«Falta autorizar en DiDi» con «Autorizar en DiDi» (abre el enlace) y «Ya autoricé», o «Ligada · el
acceso vence el 7 ene». En «Conectar una tienda», al elegir Didi no se pide tienda: se explica en una
línea que DiDi pedirá autorizarla después. Alto: igual que hoy; la fila de la tienda gana a lo más un
renglón de botones.

## Project Structure

```text
specs/105-conector-didi/
├── plan.md  research.md  data-model.md  quickstart.md  contracts/api.md  tasks.md

server/internal/domain/didi.go, didi_order.go (+ _test.go)
server/internal/didi/didi.go, transport.go (+ _test.go)
server/internal/app/pedidos_de_didi.go (+ cambios en pedidos_de_plataforma.go, platform_credentials.go, menus_de_plataforma.go, incoming_orders.go)
server/internal/httpapi/handlers_webhook_plataforma.go, handlers_menus_plataforma.go, router.go
server/internal/config/config.go
server/queries/pedidos_de_plataforma.sql, platform_credentials.sql
server/internal/integration/didi_*_test.go
server/cmd/api/main.go
web/src/features/admin/PlataformasPage.tsx (+ test), web/src/api/plataformas.ts
scripts/didi-aviso-de-prueba.sh, Makefile
docs/mecanica/plataformas.md, docs/apis-de-plataformas.md §3.3
```

**Structure Decision**: monorepo existente; DiDi tiene su paquete de borde (`internal/didi`) como
Uber (`internal/uber`).

## Revisión de arquitectura (2026-12-08) y cómo se resuelve

Veredicto consolidado: cambios requeridos, todos de consulta, concurrencia o pantalla; ninguno de
esquema ni de puerta cerrada.

| # | Hallazgo | Resolución en este plan |
|---|---|---|
| A1 | Reprocesar un aviso «fallido» o sin cerrar sin reclamo atómico manda dos confirmaciones | Consulta `ReclaimWebhookEvent`: `update … set outcome=null, processed_at=null, failure_kind=null where id=$1 and (outcome='fallido' or (outcome is null and received_at < now() - 60 s)) returning id`; sin fila = otro lo tiene → se responde repetido. Test con dos avisos concurrentes y una sola confirmación |
| A2 | El reintento de fondo corre sin tenant | Cada intento fija la empresa con `AcquireTenant(empresa)`; su test bajo `appRoleStore` con `inTheThreeCases` cubre ese camino |
| M1 | La fila «cancelado sin datos» necesita `service_type` | `'domicilio'` fijo, documentado en la consulta; primero el `update` de pendiente, luego el `insert … on conflict do nothing`; nada lee `service_type` de una cancelada sin detalle |
| M2 | Credenciales y llave de firma en dos escrituras | Una sola transacción; si el secreto descifrado es el mismo no se rota |
| M3 | Token en memoria con dos APIs vivas; N pedidos simultáneos | Una sola petición de token a la vez por tienda (candado por tienda); el estado de la pantalla lee el token en memoria si está vigente; error de token → olvidar y reintentar una vez |
| B1/B2 | Tienda en `GetIncomingOrder`; responsable con `updated_by` | Consultas ajustadas. Si quien configuró está inactivo, el pedido se acepta igual (perder el pedido es peor) y queda el log `didi_auto_accept_actor_inactive` |
| VIII | «Saber de quién es un pedido» | La bitácora `order.created` con `ActorPlatform` y `autoAccepted: true` se escribe en la MISMA transacción que crea el pedido, y el test lo verifica: es lo que distingue aceptado solo de aceptado por una tableta. `order_lines` sigue sin snapshot de categoría (puerta a medio cerrar desde antes, no la mueve esta feature) |
| UI-1 | La ayuda y los rótulos de credenciales están fijos para Uber | Por plataforma (pasos, rótulos «App ID»/«App Secret», `aria-label`); test que abre la ayuda de DiDi y falla si dice «uber» |
| UI-2 | «Pedidos de Didi» vacío | Para DiDi la fila solo aparece durante una rotación, con «Retirar la anterior» |
| UI-3 | Cuatro botones en la fila de la tienda | Mientras falte autorizar: solo «Autorizar en DiDi» y «Ya autoricé» (sin «Emparejar»), basurero al extremo |
| UI-4/5 | «Ya autoricé» sin fallo; acceso vencido | Mensaje en la fila «DiDi todavía no confirma la autorización. Termina el paso en DiDi y vuelve a intentar», botón con `loading`; vencido → «El acceso venció · Autorizar de nuevo»; fecha con año si no es el actual |
| UI-6 | Pestaña nueva bloqueada | El enlace se genera antes y se abre con `<a target="_blank" rel="noopener">` |
| UI-7 | Texto del alta de DiDi y estado al cambiar de plataforma | «Después de conectar, autoriza la tienda en DiDi desde Tus tiendas»; al cambiar de plataforma se limpian tienda, nombre y modo manual; mensaje de error propio |

## Complexity Tracking

Sin violaciones.
