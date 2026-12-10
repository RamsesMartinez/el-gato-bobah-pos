# Implementation Plan: Avisos de plataformas auditados

**Branch**: `106-webhooks-auditados` | **Date**: 2026-12-09 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/106-webhooks-auditados/spec.md`

## Summary

Tres piezas sobre la puerta pública `POST /api/v1/webhooks/{plataforma}`:

1. **Firma antes que ambiente** en `RecibirAviso` (Uber), con una regla de ambiente en `domain`
   (`ClassifyEnvironment`) que nunca pierde un aviso firmado de este ambiente y que en producción
   rechaza el que se declara `sandbox` (research R1).
2. **Un renglón por aviso** en una tabla nueva, `platform_webhook_deliveries` (migración 0139), sin
   empresa obligatoria: se escribe con el rol del negocio (insert) y se lee solo con el de la consola
   (research R2–R4).
3. **Lectura en la consola de plataforma** (`/api/v1/platform/webhooks…`, `web/src/consola/`) y
   **correo** por cada rechazo y por cada ambiente desconocido, reusando el `alerts.Notifier` de la
   spec 070 con su ventana de 15 minutos (research R5).

Más un **extra** en commit propio: `make nuevo-worktree` con features de tres dígitos (research R8).

## Decisiones de esta sesión (la mejor recomendación, escrita)

| # | Decisión | Dónde |
|---|---|---|
| D1 | Regla de ambiente: vacío o el propio → procesa; producción + `sandbox` → rechaza (400, sin reintento); cualquier otro valor → procesa y avisa | R1 |
| D2 | La auditoría se escribe en la capa `app` (servicio propio), al final de la petición, una sola inserción por aviso, sin `update` | R2 |
| D3 | Tabla con `company_id` NULLABLE dentro del esquema de RLS de siempre (pasa `TestEveryCompanyTableIsIsolated`), con política de inserción que admite fila sin empresa y política de lectura `using (true)` solo para `gatobobah_platform` | R3 |
| D4 | Cuerpo como `bytea`, no `text`: una puerta pública recibe bytes arbitrarios (UTF-8 inválido, `\0`) y un `text` haría fallar la inserción justo del aviso raro que queremos ver | R3 |
| D5 | El nombre de la sucursal se guarda como copia en el renglón; la consola NO gana permiso sobre `branches` | R3 |
| D6 | Contra abuso: lo que el límite por IP corta (429) no se guarda. Lo NO autenticado anónimo (firma, inválido, demasiado grande, apagada): 8 KB de cuerpo, 30 cuerpos/min y 20 MB/día de cuerpos, 60 renglones/min y 5,000/día por proceso, el exceso contado en el log. Lo que nombra una tienda conectada: 20 renglones/min por tienda, aparte. IPv6 por /64 en el limitador | R4 |
| D7 | Correo solo para lo que exige firma válida (ambiente rechazado o desconocido); `ServerAlert` gana `Title`; agrupa por plataforma + razón | R5 |
| D10 | Con `UBER_EATS_ENV` vacío la puerta de Uber responde 404; la regla de ambiente decide solo con `UBER_EATS_ENV` | R1 |
| D11 | La auditoría se escribe después de responder (`Flush`), nunca con el detalle del error de Postgres en el log | R2 |
| D12 | Todo texto se limpia (UTF-8 válido, sin `\0` ni caracteres de control/formato) antes de guardar | R6 |
| D8 | El valor del encabezado se guarda acotado a 128 caracteres; al correo va además saneado con `SanitizeAlertText` | R6 |
| D9 | `nuevo-worktree` y `worktree-env` aceptan 1–999; los puertos usan `n % 100` (o 100 si da 0) y el proyecto de compose usa el número completo (`egb106`) | R8 |

## Decisiones del dueño (2026-12-09, no se re-litigan)

- Maquetas: lista **A** (filtros arriba), detalle **A** (dos columnas).
- **Se guarda el cuerpo completo de TODOS los avisos** (aceptados, repetidos, fallidos y rechazados),
  incluidos los de DiDi con datos del cliente, y la consola lo muestra: acceso permitido al staff. Se
  documenta en `docs/security-owasp.md` con sus pruebas: qué rol lee qué, que `gatobobah_app` (el POS)
  no lee lo de otras empresas ni lo sin empresa, y que nada de eso llega al journal ni al correo. Los
  topes de lo NO autenticado (D6) se mantienen.
- Retención: sin poda (regla vigente del 2026-10-22).
- La regla de ambiente (D1/D10) y «sin correo por rechazos sin autenticar» (D7) quedan como se plantearon.

## Pendiente antes del release a producción (fuera de esta feature, que llega a develop)

- Observar el valor real de `X-Environment` que manda Uber sandbox (api-dev con esta versión lo deja en
  la consola y en un correo de «ambiente desconocido») (resultado, 2026-12-10: es `production`, no se puede
  rechazar; ver docs/mecanica/plataformas.md). La regla no es un control contra atacantes (R1).

## Technical Context

**Language/Version**: Go 1.27.3 (server), TypeScript + React 19 (consola, CSS propio sin Chakra)

**Primary Dependencies**: chi, pgx + sqlc, goose; nada nuevo

**Storage**: PostgreSQL — tabla nueva `platform_webhook_deliveries`; RLS y GRANT para
`gatobobah_app` (insert/select propio) y `gatobobah_platform` (select)

**Testing**: `go test` (domain table-driven; integración bajo `appRoleStore` y `platformRoleStore`
con `inTheThreeCases`), vitest para la consola

**Target Platform**: API Linux; consola en navegador de escritorio (sigue la vara de 44 px)

**Project Type**: web-service + SPA de consola

**Performance Goals**: la inserción de auditoría no agrega más de ~5 ms a la respuesta del aviso
(estimado: un `insert` de un renglón)

**Constraints**: la auditoría nunca cambia la respuesta a la plataforma; cero datos del cliente en
journal o correo; la consola no gana permisos sobre tablas del negocio

**Scale/Scope**: decenas a cientos de avisos al día por empresa; el techo lo pone el límite por IP
(300/min/IP) ante un barrido

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | `domain`: `ClassifyEnvironment`, `WebhookOutcome`/razones, `WebhookDeliveryFilter.Validate`, `WebhookAlert`, recortes de encabezados. `app`: `WebhookAuditService.Record`, `PlatformService.WebhookDeliveries/WebhookDelivery/WebhookBranches`, cambio de orden en `RecibirAviso`. `httpapi`: arma la entrega desde la petición (lista permitida de encabezados), llama al servicio, reporta el correo. `store/db`: sqlc. |
| II. Errores | sentinels existentes (`ErrAmbienteEquivocado`, `ErrFirmaInvalida`, `ErrValidation`); un fallo de auditoría se registra con `slog` y no se propaga. Contexto: `context.WithoutCancel(r.Context())` con plazo de 2 s para la inserción, nunca `Background()`. |
| III. Dinero | No aplica. |
| IV. TDD / RLS | Test de regresión del ambiente antes del arreglo (unitario de `ClassifyEnvironment` + integración del aviso firmado). Tabla nueva: `inTheThreeCases` bajo `appRoleStore`, lectura bajo `platformRoleStore`, `TestEveryCompanyTableIsIsolated` la recoge sola. Migración con su test (base con dos empresas). Columnas nuevas clasificadas en el respaldo anónimo (la tabla se trunca como `platform_webhook_events`). |
| IV. Tolerancia a la versión anterior | Migración solo aditiva (tabla nueva). La versión vieja no la conoce y no la toca. |
| V. Seguridad | Tests que acompañan el GRANT (security-auditor M4): recorrido de `role_table_grants` que exige exactamente el conjunto de tablas de `gatobobah_platform`; la consola no puede `insert/update/delete` la auditoría; bajo `appRoleStore` una empresa no ve renglones de otra ni sin empresa (sembrados a propósito) ni inserta con otra empresa; la política de plataforma lleva `to gatobobah_platform`; con `app.company_id` heredado la consola ve todo. `docs/security-owasp.md` corrige la frase de «solo companies y platform_operators» y gana la sección de la 106. Endpoint público sin cambio de respuesta para un aviso no autenticado (FR-001: misma respuesta diga lo que diga el ambiente). Lista permitida de encabezados; la firma nunca se guarda. Consola: GRANT nuevo solo sobre la tabla nueva, con test en `consola_sin_permisos_test.go`/`migracion_consola_test.go` y renglón en `docs/security-owasp.md`. Filtros inválidos → 400. Revisión de `security-auditor`. |
| VI. YAGNI | Sin cola ni worker: inserción síncrona. Sin jsonb ni índices GIN. El cupo anti-abuso es un contador en memoria (`// ponytail:` con su techo). |
| VII. Idioma | Identificadores nuevos en inglés; texto de consola y comentarios en español. |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Lo único irrecuperable es el aviso que llega y no se guarda: por eso se guarda todo hoy. Ninguna puerta de la tabla se cierra. |
| Restricciones UI | El POS no gana nada. Consola: sin `<select>` ni `input type="date"` nativos (filtros en hoja inferior propia de la consola, fechas por intervalos predefinidos; ver Maquetas), controles ≥ 44 px. |

## Pantallas y maquetas

Pantallas nuevas, todas en la consola de plataforma (`web/src/consola/`), ninguna en el POS:

0. **Shell de la consola**: `Consola.tsx` se parte en un shell con barra fija (marca, navegación
   «Empresas · Avisos» como botones con `aria-current`, «Salir», todo de 44 px) y dos vistas. «Salir» se
   mueve del encabezado de Empresas a la barra. La vista de Avisos va FUERA del contenedor `.consola`
   (960 px con scroll de página): usa uno propio de `height: 100dvh; display: flex; flex-direction:
   column`, para que la tabla tenga alto y su scroll propio funcione.
1. **Avisos de plataformas — lista (opción A, ajustada por tablet-ui-reviewer)**: una sola fila de cinco
   botones de filtro que abren hoja inferior (filas de 48 px, lista con scroll propio, alto máx. 70dvh,
   buscador sin `autoFocus`): Plataforma (Todas · Uber Eats · Didi), Resultado (Todos · Rechazados ·
   Fallidos · Aceptados · Repetidos), Empresa (buscador, «Todas», «Sin empresa»), Sucursal (deshabilitado
   sin empresa) y Fechas (Hoy · Ayer · Últimos 7 días · Últimos 30 días; sin rango libre). Presupuesto a
   600 px: barra 52 + filtros 64 + encabezado 33 + pie 57 → 8 renglones de 44 px. Columnas: hora (un
   `<button>` que abre el detalle, Enter/Espacio funcionan), plataforma, empresa · sucursal, evento,
   resultado (pastilla con la razón en segunda línea de 11 px), ambiente recibido (resaltado si es
   desconocido), tienda · tamaño en una columna tenue. `overflow-x: auto` explícito. Pie «1–50 de N
   avisos» con Anterior/Siguiente. Los filtros y la página viven en el estado del shell y sobreviven a
   abrir y cerrar el detalle; un F5 pide entrar otra vez (el acceso vive solo en memoria, a propósito,
   spec 016), así que no se persisten en la URL. Etiquetas de resultado y razón salen de un solo mapa.
2. **Avisos de plataformas — detalle (opción A)**: título con «← Avisos», plataforma, pastilla de
   resultado, razón y código respondido, y la hora. Dos columnas: izquierda (340 px) con «Resolución»
   (empresa, sucursal, tienda, evento, razón, clase de fallo) y «Encabezados guardados» (ambiente, tipo de
   contenido, agente, si venía firma, tamaño, si se recortó u omitió); derecha con el cuerpo en un bloque
   de texto con scroll propio, con formato si es JSON y botón «Ver crudo». Todo se pinta como texto,
   nunca como HTML.

Sin `<select>` ni `input type="date"`. Todo el CSS nuevo va bajo `.avisos` con prefijo propio
(`.avisos-filtro`, `.avisos-tabla`, `.avisos-hoja`…): `consola.css` tiene `button { width: 100% }` y
`th`/`td` globales, y los `.chip` de 30 px del mapa de uso no se tocan. Cada botón nuevo declara `width:
auto` y `min-height: 44px`, y un test lee el CSS y lo verifica. Los tonos de estado (`--ok`, `--mal`,
`--aviso`, `--falla`) se declaran en el `:root` de `consola.css` (solo tema oscuro). El detalle oculta
«Ver crudo» cuando el cuerpo no es JSON y muestra también «Clase de fallo» y «Recortado/omitido».

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Lista de avisos | https://claude.ai/artifact/9iF6SsgJFjmKrvgJSe6493 | A | La tabla completa a la vista; empresa, sucursal y fechas en hoja |
| Detalle de un aviso | https://claude.ai/artifact/W4KCfzJ2BhG55WEcTbycUy | A | Metadatos, encabezados y cuerpo a la vez para depurar |

## Project Structure

### Documentation (this feature)

```text
specs/106-webhooks-auditados/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/platform-webhooks.md
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0139_platform_webhook_deliveries.sql      # tabla, RLS, GRANT
├── queries/platform_webhook_deliveries.sql              # insert (app), list/count/get/branches (consola)
├── internal/domain/webhook_delivery.go (+_test)         # ClassifyEnvironment, outcomes, filtro, alerta, recortes
├── internal/domain/server_alert.go                      # campo Title en ServerAlert / AlertEmail
├── internal/app/webhook_audit.go                        # WebhookAuditService.Record + cupo de cuerpos
├── internal/app/pedidos_de_plataforma.go                # firma antes que ambiente; resultado parcial en error
├── internal/app/pedidos_de_didi.go                      # resultado parcial en error
├── internal/app/plataforma.go                           # lectura de la consola
├── internal/httpapi/handlers_webhook_plataforma.go      # arma la entrega, registra, reporta
├── internal/httpapi/handlers_platform_webhooks.go       # GET /platform/webhooks…
├── internal/httpapi/router.go                           # rutas de la consola
└── internal/integration/*_test.go                       # aislamiento, consola, migración, regresión
web/src/consola/
├── api.ts                                               # avisos(), aviso(), sucursalesDeAvisos()
├── Avisos.tsx (+ .test.tsx)                             # lista + detalle
├── Consola.tsx                                          # navegación Empresas · Avisos
└── consola.css
scripts/worktree-env.sh, scripts/nuevo-worktree.sh, scripts/tests/nuevo-worktree-test.sh   # extra
docs/mecanica/plataformas.md, docs/security-owasp.md, AGENTS.md §2                         # documentación
```

**Structure Decision**: monorepo existente; nada nuevo fuera de `server/` y `web/src/consola/`.

## Complexity Tracking

Sin violaciones que justificar.
