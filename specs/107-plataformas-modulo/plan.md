# Implementation Plan: Plataformas como módulo propio, con precio por tienda y liquidaciones

**Branch**: `107-plataformas-modulo` | **Date**: 2026-12-09 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/107-plataformas-modulo/spec.md`

## Summary

Cuatro piezas, en este orden de riesgo:

1. **Precio por tienda** (migración 0139, aditiva): dos tablas nuevas de precios copiados por tienda
   conectada (producto y opción). La lectura del menú de una tienda escribe solo ahí, sin el freno
   de «varias tiendas de la misma plataforma». La lista de precios de plataforma que usan el menú
   del POS y el cobro de la captura manual se arma con UNA consulta: precio de la tienda activa de
   esa plataforma en la sucursal de precios (la conectada primero si varias tienen el producto), si
   no el capturado a mano por plataforma, si no el margen. El documento del menú conserva su forma
   (`platformPrices`, `platformSynced`), así que la pantalla de Vender no cambia y el servidor cobra
   lo mismo que muestra. La tabla por plataforma se queda: es la de captura manual (Rappi) y la que
   sigue leyendo la versión anterior durante la subida.
2. **Módulo Plataformas** en el menú lateral con cuatro secciones y pestañas por plataforma con
   chips por tienda; la pantalla larga de hoy se parte en componentes que se reusan.
3. **Liquidaciones**: lista paginada de pedidos de plataforma con su liquidación, y el resumen de
   las cinco cifras con el mismo `where`, acotables por plataforma y tienda.
4. **Timbre al máximo** y **textos sin «Pruebas»**.

## Decisiones del dueño (2026-12-09, no se re-litigan)

Las siete del encargo (spec, *Contexto*). Maquetas ya elegidas: módulo, opción B
(<https://claude.ai/artifact/UyZFxzvVegX2f54UmjYxqt>); pestañas, opción A
(<https://claude.ai/artifact/44JuMGtgMaeuX4ymqfQowp>).

## Decisiones de esta sesión (la mejor recomendación, escrita)

| # | Decisión | Dónde |
|---|---|---|
| D1 | Tablas nuevas por tienda en vez de cambiar la llave de `product_platform_prices`: la versión anterior sigue leyendo la vieja sin errores | research R1 |
| D2 | La tabla por plataforma queda como precio capturado a mano; sus filas `source = 'platform'` se ignoran desde esta versión y se borran en una subida posterior | R1, R2 |
| D3 | Relleno: cada precio `platform` viejo se copia a la tienda que tiene emparejado ese producto/opción | R2 |
| D4 | Regla de la captura manual: tienda activa de la plataforma en la sucursal de precios → la de menor `id` (dada de alta primero) si varias → manual por plataforma → margen. Una consulta, usada por el menú y por el cobro | R3 |
| D5 | Sucursal de precios = `pricing_branch_id()`: la elegida en la sesión, o la única activa, o la matriz. Nunca truena: el menú es de toda la empresa y no puede caerse por ambigüedad | R4 |
| D6 | La captura a mano se rechaza (409 `PLATFORM_PRICE_MANAGED`) si el precio efectivo viene de una tienda | R3 |
| D7 | Liquidaciones va con el permiso de ver ventas (el mismo del servidor); las otras tres secciones con configurar plataformas | R5 |
| D8 | La tienda de un pedido es la de su pedido entrante; los capturados a mano no tienen tienda y solo salen en «Todas» | R6 |
| D9 | Logos: ninguno. Nombre más un distintivo con el color de la plataforma (ninguna guía pública lo permite a integradores) | R7 |
| D10 | Timbre: amplitud 0.97 (pico < 1.0, sin recorte) | R8 |
| D11 | Se quitan del cliente: la etiqueta «Pruebas (Testing)» de la ayuda de credenciales y la tarjeta de «pedido que no entró» de la maqueta | R9 |
| D12 | Rutas nuevas bajo `/plataformas/*`; `/plataformas` redirige a Resumen y `/plataformas/:id/emparejar` se conserva | R10 |

## Ajustes de la revisión de arquitectura (2026-12-09)

`db-architect` y `tablet-ui-reviewer` pidieron cambios; todos se aceptan y quedan aquí y en
research/data-model/contracts:

| # | Hallazgo | Ajuste |
|---|---|---|
| RA1 | La captura a mano sobre una fila vieja `platform` no cambiaba `source` y quedaba ignorada | Los upserts manuales ponen `source = 'manual', synced_at = null` (R3) |
| RA2 | El relleno copiaba el precio a dos tiendas si las dos tenían el producto emparejado | Relleno solo con UNA tienda candidata; con varias, la próxima lectura (R2) |
| RA3 | Índices: faltaban por `product_id`/`modifier_option_id`; sobraba `(company_id, connection_id)` | Ajustado en data-model; RLS y default con `nullif` |
| RA4 | `pricing_branch_id` sin `nullif`, sin caso «sin matriz» | `nullif`; sin matriz devuelve null y cae a manual/margen (R4) |
| RA5 | «Menor id» y «conectada primero» eran dos criterios | Uno: menor `platform_connections.id` (la dada de alta primero) |
| RA6 | `platform_incoming_orders.order_id` no es único: subconsulta escalar tumbaría la lista | `left join lateral … order by i.id limit 1`; filtro con `exists`; índice parcial `(company_id, order_id)` en la 0139 |
| RA7 | Lista y resumen con predicados distintos; faltaba `merged_into_order_id is null` | Un solo predicado en lista, conteo y resumen: plataforma, rango, tienda, no fusionado, no cancelado ni reembolsado (R6) |
| RA8 | Nueve módulos no caben en el riel a 1280×854 (8×72 px ya va al límite) | El botón del riel angosto baja de 72 a 64 px (9×64 + 8×4 + divisor ≈ 617 px de ~630); test que lo mide |
| RA9 | Prefijo `/plataformas` en permisos, `moduleOf` y medición rompe Liquidaciones y Emparejar | Permisos por sección en `ROUTE_PERMISSIONS`; Emparejar pertenece a «Menú y precios»; una pantalla medida por sección; `/plataformas` redirige a la primera sección que la sesión puede abrir |
| RA10 | Liquidaciones a 1024×600 dejaba ~2 renglones | Título y pestañas en un renglón; las cinco cifras en UNA fila con desplazamiento propio (patrón de Ventas); periodo y chips en un renglón; tabla en `Page fill` con paginador al pie |
| RA11 | Pestañas y cifras se reinventarían | Se amplía `Segmented` (conteo opcional) para pestañas y chips; las cifras de plataforma salen de un componente común extraído de `SalesSummaryTiles` y lo usan Ventas y Liquidaciones; «incluye/excluye» por `InfoButton` (sin hover en tableta) |
| RA12 | `Page` anidado y Conexión con todas las plataformas juntas | Un solo `Page` por sección; Conexión muestra solo la plataforma de la pestaña y el alta la trae ya elegida; test que cuenta un solo contenedor `max-width: 1150px` |
| RA13 | Lista de precios de Rappi sin diseño de edición | Buscador arriba, caja con `maxH` en dvh, renglones ≥ 44 px, tocar el precio abre `NumericKeypad` y se confirma por renglón |
| RA14 | «Sin liquidar» de Resumen y de Liquidaciones podían diferir | El acceso desde Resumen viaja con `?p=&t=&preset=week`, y el conteo de Resumen usa el mismo endpoint de resumen con esa semana |
| RA15 | Distintivo de color en tema oscuro | Fondo, texto y borde propios por plataforma, probados en los dos temas; el activo de la pestaña es el color del negocio |
| RA16 | Acciones destructivas pegadas a «Cambiar» | «Quitar tienda» apartado y con `ConfirmSheet` |

**Ponytail anotado**: el menú cacheado es por empresa; con selector de sucursal futuro, la caché
tendría que separarse por sucursal porque la regla de precio depende de ella.

**Traslape de la subida**: la API anterior sigue copiando a la tabla por plataforma durante los
segundos de traslape; esas copias no llegan a las tablas por tienda hasta la siguiente lectura de la
nueva. Revertir a la anterior es seguro: conserva lo suyo y el Down solo borra lo nuevo.

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript/React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose; Chakra UI v3, TanStack Query. Sin dependencias
nuevas.

**Storage**: PostgreSQL con RLS. Migración 0139 aditiva (dos tablas, una función, relleno).

**Testing**: `go test` table-driven en `domain` (regla de sincronía por tienda, filtro de
liquidaciones), integración contra Postgres real bajo `appRoleStore` con `inTheThreeCases` (precios
por tienda, lista de liquidaciones), prueba de migración contra respaldo restaurado con dos
empresas; vitest en web.

**Target Platform**: VM Linux (API azul/verde), equipo de mostrador 1280×854; revisado también a
1024×600.

**Project Type**: web-service + web-app (monorepo `server/` + `web/`).

**Performance Goals**: la consulta de precios efectivos corre una vez por plataforma al armar el
menú (3 plataformas) y una vez por pedido manual; cientos de filas por empresa.

**Constraints**: migración que tolera a la versión anterior corriendo; nada escribe en la
plataforma; la pantalla de Vender no cambia de contrato.

**Scale/Scope**: pocas tiendas por empresa (1 a 4); ~200 productos; decenas de pedidos de
plataforma al día.

## Capas (principio I)

| Pieza | Capa | Archivo |
|---|---|---|
| `PriceSync` sin el parámetro de tiendas: compara contra los precios de ESA tienda | `domain` | `server/internal/domain/pairing.go` |
| Filtro de liquidaciones (rango, plataforma, tienda, página) con su `Validate` | `domain` | `server/internal/domain/settlements_filter.go` (nuevo) |
| Tablas, relleno, `pricing_branch_id()` | migración | `server/migrations/0139_platform_store_prices.sql` |
| Precios efectivos, precios de una tienda, sincronía por tienda | queries | `server/queries/platform_prices.sql` |
| Lista, conteo y resumen de liquidaciones con el mismo `where` | queries | `server/queries/settlements.sql` |
| Sincronía por tienda y su bitácora con la tienda | `app` | `server/internal/app/pairing.go` |
| Menú del POS y cobro manual con precios efectivos | `app` | `server/internal/app/menu.go`, `orders.go` |
| Rechazo de captura a mano si el efectivo viene de tienda | `app` | `server/internal/app/platform_prices.go` |
| Precios de una tienda para «Menú y precios»; la comparación de diferencias de una tienda contra SU precio (tienda → manual → margen), no el de la plataforma | `app` | `server/internal/app/menus_de_plataforma.go` (`catalogoLocal`) |
| Lista de liquidaciones | `app` | `server/internal/app/settlements.go` |
| Rutas nuevas (lista de liquidaciones, precios de tienda) | `httpapi` | `handlers_settlements.go`, `handlers_menus_plataforma.go`, `router.go` |
| Módulo en el riel | web | `web/src/app/nav.ts`, `routes.ts`, `rutas-medidas.ts`, `App.tsx` |
| Pestañas por plataforma y chips por tienda: `Segmented` ampliado (conteo) + distintivo de `marca.ts` | web | `web/src/components/Segmented.tsx`, `web/src/features/plataformas/PestanasDePlataforma.tsx` (nuevo, delgado) |
| Cifras de plataforma comunes a Ventas y Liquidaciones | web | `web/src/components/CifrasDePlataforma.tsx` (extraído de `SalesSummaryTiles`) |
| Riel a 64 px por botón | web | `web/src/app/MenuRail.tsx` |
| Resumen, Menú y precios, Liquidaciones, Conexión | web | `web/src/features/plataformas/*Page.tsx` (nuevos) |
| Conexión: se reusan `PlatformConnection`, `LlaveDePedidos`, `Alta`, `DiDiAuthorization` | web | se mueven de `features/admin/PlataformasPage.tsx` |
| Timbre | web | `web/src/shared/entrantes/alarma.ts` |
| Medición de uso: pantallas nuevas | `domain` + web | `server/internal/domain/uso.go`, `web/src/app/rutas-medidas.ts` |

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Tabla de capas arriba; la regla de precio vive en una consulta sqlc, la sincronía en `domain.PriceSync` |
| II. Errores | Sentinels de `domain` (`ErrPlatformPriceManaged`, `ErrValidation`); mapeo solo en `httpapi.Error`; se borra `ErrSeveralStoresSamePlatform` |
| III. Dinero | Precios `numeric(10,2)`, `Round2` en frontera; la lista y el resumen de liquidaciones usan el mismo predicado; cancelados/reembolsados fuera de lo vendido (test que lo nombra) |
| IV. TDD | Tests primero: dominio de sincronía, integración de precios por tienda (dos tiendas, misma sucursal, otra sucursal, inactiva), cobro = menú, migración con respaldo restaurado de dos empresas, aislamiento en los tres casos, test de la alarma |
| IV. Migración tolera versión anterior | Solo agrega: tablas nuevas, función nueva, relleno por `insert`; la tabla vieja no se toca. Borrar sus filas `platform` va en una subida posterior |
| IV. FK compuestas | Las cuatro FK nuevas son compuestas con `company_id` (`TestEveryCompanyFKIncludesCompanyID`) |
| V. Seguridad | Rutas bajo `RequirePermission`; parámetros de liquidaciones inválidos → 400; nada de PII nueva; nada escribe en la plataforma |
| VI. YAGNI | Sin precio por tienda editable a mano (lo pone la plataforma); sin selector de «tienda de precios»; sin logos |
| VII. Idioma | Identificadores nuevos en inglés; textos en español |
| VIII. Puertas | Ver abajo |
| Restricciones de producto | 44 px, `Picker` para el periodo, componentes comunes (`Page`, `Button`, tarjetas), sin «Pruebas», texto para quien opera |

### Principio VIII: ¿se puede agregar después al mismo costo?

- **Precio por tienda**: NO se podía después al mismo costo: cada lectura con dos tiendas que no
  copia es un precio que no queda registrado. Por eso entra ya.
- **Más de una sucursal**: las tiendas ya guardan su sucursal; la regla filtra por la sucursal de
  precios, así que con el selector futuro funciona sin cambio de datos.
- **Saber de quién es un pedido / varias cajas**: no se tocan.
- **Lista de productos por plataforma**: la llave nueva `(tienda, producto)` es la que esa puerta
  necesita para el nombre y el estado por tienda; no se cierra.
- **Promociones de plataforma**: no se tocan.

## Pantallas y maquetas

Todas las pantallas nuevas están en las maquetas elegidas por el dueño; no hay pantalla sin
maqueta. Ajustes a la maqueta elegida por decisiones posteriores del propio dueño (no requieren
nueva elección): sin «Elegir tienda de precios» (cada tienda tiene sus precios, decisión 3), sin la
tarjeta de «pedido que no entró» y sin la etiqueta «Pruebas» (decisión 7), chips de tienda también
en Liquidaciones (decisión 4), distintivo de color en vez de logo (D9).

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Módulo Plataformas (riel y panel de 4 secciones) | <https://claude.ai/artifact/UyZFxzvVegX2f54UmjYxqt> | B | El dueño la eligió el 2026-12-09: las listas largas tienen pantalla completa |
| Pestañas por plataforma con chips por tienda | <https://claude.ai/artifact/44JuMGtgMaeuX4ymqfQowp> | A | El dueño la eligió: conteo en la pestaña y chips solo con 2+ tiendas |
| Resumen | B del módulo | B | Estado por tienda y accesos a Menú y precios y Liquidaciones |
| Menú y precios | B del módulo | B | Lectura, sin pareja, diferencias y precios de la tienda; Rappi: lista de precios a mano |
| Liquidaciones | B del módulo | B | Cinco cifras arriba y la tabla paginada; periodo con `Picker` |
| Conexión | B del módulo | B | Acceso a la app, llave y lista de tiendas por plataforma |

Reparto del alto a 1280×854 (estimado con las medidas del riel y del `Page`): encabezado con título
y pestañas ~76 px, chips ~52 px, contenido ~680 px. A 1024×600 las pestañas envuelven debajo del
título (~128 px) y quedan ~370 px; con los ajustes RA10 Liquidaciones deja ~300 px para la tabla (5 a 6 renglones).

## Project Structure

### Documentation (this feature)

```text
specs/107-plataformas-modulo/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/api.md
└── tasks.md
```

### Source Code

```text
server/
├── migrations/0139_platform_store_prices.sql
├── queries/platform_prices.sql, settlements.sql
├── internal/domain/pairing.go, settlements_filter.go, uso.go
├── internal/app/pairing.go, menu.go, orders.go, platform_prices.go, menus_de_plataforma.go, settlements.go
├── internal/httpapi/handlers_settlements.go, handlers_menus_plataforma.go, router.go
└── internal/integration/ (precios por tienda, lista de liquidaciones, migración 0139)

web/src/
├── app/nav.ts, routes.ts, rutas-medidas.ts, App.tsx
├── api/plataformas.ts, settlements.ts
├── features/plataformas/ (nuevo: PestanasDePlataforma, ResumenPage, MenuYPreciosPage, LiquidacionesPage, ConexionPage, marca.ts)
├── features/admin/PlataformasPage.tsx (se reparte en features/plataformas/ y se borra)
└── shared/entrantes/alarma.ts
```

**Structure Decision**: monorepo existente; el módulo nuevo vive en `web/src/features/plataformas/`
y lo de `features/admin/PlataformasPage.tsx` se mueve ahí sin reescribirse.

## Complexity Tracking

Sin violaciones de la constitución que justificar.

**Lo que queda para una subida posterior** (constitución IV, agregar y después quitar):

- Borrar de `product_platform_prices` y `modifier_option_platform_prices` las filas
  `source = 'platform'` (la versión anterior las lee durante esta subida).
