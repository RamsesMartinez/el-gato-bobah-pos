# Implementation Plan: Pedidos de plataforma a mano

**Branch**: `100-pedidos-de-plataforma-a-mano` | **Date**: 2026-12-01 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/100-pedidos-de-plataforma-a-mano/spec.md`

## Summary

Dos frentes que se entregan juntos:

1. **Corregir lo que ya quedó mal (MCP, P1)**: tres herramientas con vista previa —
   `order_charge_correct` (precio de renglón y descuento con quién lo absorbe en un pedido de
   plataforma ya cobrado, también en turno cerrado, ajustando solo el pago «en línea» de esa
   plataforma y la foto del corte del método), `order_line_modifiers_set` (cambiar las opciones de
   un renglón con reposición y descuento de inventario) y `order_platform_ref_set` (folio). Cada una
   sobre rutas nuevas de la API con su vista previa que no escribe.
2. **Que el camino fácil sea el correcto (pantalla, P2)**: la cuenta de plataforma en captura lleva
   el total del portal y muestra la diferencia; desde el renglón se corrige el precio por plataforma
   (con permiso y sin conexión API); la diferencia que es promoción se registra como «promoción de
   la plataforma» con quién la absorbe; «No Aplica» es excluyente; el buscador encuentra por palabras
   en otro orden y por sabor.

Migración 0131 solo agrega (cuatro columnas nulas y un permiso). Inciso C (inventario doble):
investigado, no es defecto ([research.md](research.md) R1).

## Technical Context

**Language/Version**: Go 1.27.4 (server) · TypeScript + React 19 (web).

**Primary Dependencies**: chi, pgx + sqlc, goose, shopspring/decimal, go-sdk de MCP (existente) ·
Chakra UI v3, TanStack Query, Zustand.

**Storage**: PostgreSQL. Columnas nuevas en `orders` y `order_drafts`; permiso 42. Se escriben
`order_lines`, `order_line_modifiers`, `order_payments`, `order_payment_voids`, `stock_movements`,
`register_session_totals`, `audit_events`.

**Testing**: `go test` table-driven en `domain`; integración contra Postgres bajo `appRoleStore`
con `inTheThreeCases`; test de migración contra base restaurada con dos empresas; vitest en `web/`;
Playwright a 1280×854 (y 1024×600 angosto) contra el `make start` del worktree.

**Target Platform**: API azul/verde en la VM; front en Cloudflare Pages; equipo de mostrador táctil.

**Project Type**: web-service + web app (POS).

**Performance Goals**: las correcciones leen un pedido y sus pagos con candado: O(renglones). Sin
metas especiales.

**Constraints**: la API vieja corre junto a la nueva durante la subida; un turno cerrado no reabre;
el efectivo de un turno cerrado no se mueve; dinero `Round2` en cada frontera.

**Scale/Scope**: 3 herramientas MCP, 5 rutas nuevas, 2 ampliadas, 2 funciones de dominio nuevas,
1 migración, cambios en la cuenta del POS (encabezado de plataforma, renglón, buscador, hoja de
opciones).

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | `domain`: `ChargeCorrection`, `ModifierEditPlan`, `IsNotApplicableOption`, regla de absorbente. `app`: `OrdersService.CorrectCharge`, `PreviewChargeCorrection`, `SetLineModifiers`, `PreviewLineModifiers` (tx, candados, inventario, foto del corte, bitácora); `DraftsService` ampliado. `httpapi`: handlers finos + `mcp_tools_100.go`. `store/db`: consultas nuevas en `queries/orders.sql`, `queries/cash_sessions.sql`, `queries/stock.sql`. |
| II. Errores | Sentinels nuevos en `domain` con `%w`; códigos en `httpapi.Error` y pistas en `toolFixByCode`. `ctx` hasta la consulta. |
| III. Dinero | Precios y descuento validados con `ValidMoney` y `Round2`. **Cada peso una vez**: el descuento absorbido por la plataforma sigue siendo descuento (no entra al total) y la propina no se toca. **Lista y resumen del mismo predicado**: el ajuste de un pago de turno cerrado mueve la foto del método en la misma transacción; lo vigila `TestChargeCorrectionKeepsClosedShiftSummary`, que falla nombrando el método que divergió. |
| IV. Test-first | Bordes enumerados en el spec y en [data-model.md](data-model.md) (reglas 1–10) antes del código; tests de dominio primero; integración con `inTheThreeCases`; test de la migración 0131 contra base restaurada con dos empresas; Down con su renglón en `guardedDownCleanup`. |
| IV. Migración tolera la versión anterior | Solo agrega columnas nulas y una fila de permiso; `check` escritos para que ningún `update` de la API vieja choque ([data-model.md](data-model.md)); `not valid` + `validate`. |
| V. Seguridad | Permiso propio `orders.correct_charges` (solo admin por herencia) en las rutas que mueven dinero cobrado; rate limit por usuario; refs del MCP (#335) y lectura bajo RLS; `expectedVersion` contra cambios entre vista previa y aplicar; parámetros inválidos → 400. «¿Un atacante lo evade?»: un cajero con `platform_prices.capture` no alcanza la corrección (test 403); un token MCP de otra empresa recibe 404 (test). |
| VI. YAGNI | Sin pantalla de corrección para personas (la usa finanzas por MCP); sin tabla de correcciones (la bitácora basta); sin columna «no aplica» (se reconoce por nombre); sin pagos divididos por productos en la corrección. |
| VII. Idioma | Identificadores, códigos y acciones de bitácora en inglés; textos en español. |
| VIII. Puertas | **¿Se puede agregar después al mismo costo?** El absorbente del descuento y el total del portal **no**: son hechos del momento del cobro, irrecuperables después; por eso se guardan hoy (sin construir la feature de promociones). **Promociones de plataforma**: no se cruza (no hay tipo ni regalo) y queda más abierta. **Descuentos**: deja de valer siempre cero; ya era feature. **Una lista de productos por plataforma**: no se toca (el buscador usa lo que ya existe; no se agrega nombre por plataforma). Ninguna puerta se cierra. |
| Restricciones (pantalla) | Controles ≥ 44 px, sin `<select>` nativo (Picker), mismos componentes del tema, texto para quien opera; medido a 1280×854 y 1024×600. |

**Resultado**: pasa, sin excepciones.

## Medición del flujo actual

Usuario nuevo (persona de taquería) con Playwright y `hasTouch`, contra el respaldo de producción
del 2026-12-01, capturando los dos pedidos del caso. Tiempos de Playwright; los humanos son
estimados. Capturas fuera del repositorio.

| Pedido | Toques | Estimado humano | ¿Cuadró sin tocar el catálogo? |
|---|---|---|---|
| Uber (ramen con extra, papas con dos aderezos) | ~27 (16 sin corregir precios) | 3–4 min | No: el POS daba de más; cuadró corrigiendo tres precios por plataforma |
| DiDi (papas con aderezo) | ~15 | 1–1.5 min | No: el POS daba de menos; ningún descuento lo arregla |

Dónde se atoró, de más grave a menos:

1. **Aviso falso «se cobró en otra tableta»** al bajar un precio con la cuenta abierta (defecto →
   FR-020). Causa: `cambioEnOtraTableta` toma «falta menos y ningún renglón bajó» como un cobro.
2. **Cuadrar exige cambiar el catálogo, y la pantalla no dice que es permanente** (FR-023). «Quitar
   precio» vuelve al calculado (margen), no al anterior. Es el camino correcto cuando la lista está
   vieja; lo que falta es que se entienda y que esté a la mano del renglón, junto a la diferencia.
3. **«No Aplica» no se apaga al elegir un extra** (FR-018); un aderezo preseleccionado se queda al
   elegir otro.
4. **El mismo nombre en incluido y extra** se lee dos veces en el renglón (FR-021).
5. **Una cortesía del portal no existe en el catálogo** (el aderezo de cortesía): se dejó en la nota
   de cocina, al fondo de una hoja de 1737 px de contenido a 1024×600. Fuera de alcance: es
   configuración del catálogo (darlo de alta), no captura; se le avisa al dueño.
6. **El tamaño del producto del portal es ambiguo** («Papas» a un precio que en el POS corresponde a
   otro corte). Sin datos de pareja (0 emparejamientos) no hay forma automática; la diferencia
   contra el total del portal es lo que lo delata.
7. Menores: el cobro con método de plataforma ofrece propina (FR-022); el botón dice «Agregar» al
   editar un renglón; el folio no se ve en el encabezado; la lupa no enfoca el campo. Se corrigen
   los que caen en la pantalla que se rediseña (encabezado de plataforma). Los controles de 36–40 px
   vistos fuera de esta pantalla («Limpiar» del buscador, «Buscar opción…», «Ver archivadas») se
   suben a 44 px en esta feature: son de la misma captura.

Diferencias de tamaño: a 1024×600 la cuenta se esconde tras una barra flotante, la hoja de opciones
muestra 413 px de 1009–1737 de contenido y el grupo de extras empieza debajo del pliegue; a
1280×854 la cuenta está siempre a la derecha. Controles < 44 px vistos (fuera de la hoja de
opciones): «Limpiar» del buscador 36×36, «Buscar opción…» 40 de alto, «Ver archivadas» 36.

**Consecuencia para el diseño**: el total del portal y la diferencia viven en el encabezado de la
cuenta de plataforma, y desde ahí se llega a lo que la explica: el renglón cuyo precio corregir (con
aviso de que es para los pedidos siguientes) o «es promoción» (con quién la absorbe). El descuento de
mostrador sigue donde está.

## Pantallas y maquetas

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Cuenta de plataforma en captura (panel derecho del POS) | [maquetas](https://claude.ai/artifact/TjfN8QyExdL8WA1U5F5XW6) | A · Total arriba | La diferencia contra el portal está siempre a la vista mientras se captura; la causa se resuelve en una hoja (14 toques caso 1, 8 caso 2; 8 renglones visibles) |

**Cómo queda (opción A)**, en `Ticket.tsx` cuando la cuenta tiene plataforma:

- **Encabezado de plataforma** (52 px, debajo del nombre de la cuenta): «Total en {plataforma}» con
  campo numérico (≥ 44 px, `inputMode="decimal"`, se guarda en la cuenta en captura) y, a la
  derecha, un botón con la diferencia («$18 de más», «$26 de menos» o «Cuadra»). Sin total tecleado,
  el botón no aparece.
- **Hoja inferior «¿Por qué no cuadra?»** al tocar la diferencia: renglón resumen («La cuenta da
  $287 · Uber Eats dice $269 · $18 de más»), «Precios de {plataforma} en esta cuenta» con una fila
  ≥ 44 px por producto y por opción con precio (las opciones como «Extra: Mozzarella · Ramen queso»),
  y el botón «Es promoción de {plataforma}». La hoja se cierra sola cuando la diferencia llega a cero.
- **Corregir un precio** se hace dentro de la misma hoja (no un diálogo encima): el precio actual
  seleccionado, el aviso «Cambia el precio de {plataforma} para los pedidos siguientes; antes $119»
  y Guardar. Solo con `platform_prices.capture`; sin permiso la fila se ve sin flecha. Con la
  plataforma conectada por API, la fila dice «Lo pone {plataforma}» y no se edita.
- **«Es promoción»**: monto (lleva por omisión la diferencia de más) y quién la paga («La tienda» /
  «{plataforma}», dos botones de 44 px). Guarda el descuento de la cuenta con su absorbente; el pie
  de la cuenta muestra «Promoción de {plataforma}» en vez de «descuento».
- **La hoja tiene alto acotado** (`maxH` en dvh): la lista de precios es la única zona con scroll y el
  bloque de promoción (monto, quién la paga, «Registrar promoción») va fijo al pie; el campo de monto
  hace `scrollIntoView` al enfocarse. Test: con 10 filas la acción final es alcanzable a 1280×854 y a
  1024×600. El título cambia a «{Producto} en {plataforma}» al corregir un precio, con regreso.
- **Diferencia de menos**: la hoja no ofrece «Es promoción» y dice «Faltan $26: revisa los precios de
  {plataforma}».
- **Enviar y cobrar con diferencia ≠ 0** (con total del portal tecleado) abre primero «¿Por qué no
  cuadra?», que agrega «Cobrar así, por $287». Cuadrando, cobra directo: 0 toques de más en el caso
  común, 1 en el error. No se bloquea: la decisión del dueño es no bloquear.
- **Corregir una promoción**: con promoción registrada, el botón de diferencia («Cuadra») sigue
  tocable y abre la hoja con la promoción vigente: cambiar quién la paga (2 toques) o quitarla (1).
  Cambiar el total del portal después no recalcula la promoción: el botón vuelve a mostrar la
  diferencia nueva.
- «Total en {plataforma}» con `truncate`; el pie de la promoción en tamaño `sm`.
- **A 1024×600** (modo angosto) se mide en la implementación con 6 renglones; si quedan menos de 4
  visibles, el encabezado de plataforma se pliega a una línea con la diferencia como píldora.
- Comunes: elegir otra opción de un grupo con «No Aplica» la apaga (y viceversa); el renglón escribe
  «Extra: …» cuando el nombre de la opción se repite en otro grupo del renglón; el cobro con método
  de plataforma no ofrece propina.
- **Defecto que encontró el arnés en la pantalla actual** (FR-024): con más renglones de los que
  caben, los renglones de la cuenta se aplastan a 44 px y el texto se encima (el `minH` del renglón
  deja que el flex lo encoja en vez de desplazar). Se corrige con `flexShrink={0}` y su test.

## Project Structure

### Documentation (this feature)

```text
specs/100-pedidos-de-plataforma-a-mano/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── api.md
│   └── mcp.md
└── tasks.md
```

### Source Code (repository root)

```text
server/
├── migrations/0131_platform_order_capture.sql
├── queries/orders.sql · cash_sessions.sql · stock.sql · drafts.sql
├── internal/
│   ├── domain/
│   │   ├── charge_correction.go(+_test)      # NUEVO
│   │   ├── modifier_edit.go(+_test)          # NUEVO (incluye «No Aplica»)
│   │   ├── permission.go                     # orders.correct_charges
│   │   ├── errors / audit / apitoken.go      # sentinels, acciones, catálogo MCP
│   ├── app/
│   │   ├── charge_correction.go              # NUEVO: Preview/CorrectCharge
│   │   ├── line_modifiers.go                 # NUEVO: Preview/SetLineModifiers
│   │   ├── orders.go                         # SetPlatformRef con reason; vista con campos nuevos
│   │   └── drafts.go                         # portal total y absorbente
│   ├── httpapi/
│   │   ├── handlers_charge_correction.go     # NUEVO
│   │   ├── handlers_line_modifiers.go        # NUEVO
│   │   ├── mcp_tools_100.go · mcp_refs.go    # NUEVO: tres herramientas
│   │   └── router.go · respond.go
│   └── integration/
│       ├── charge_correction_100_test.go     # NUEVO (+ inTheThreeCases)
│       ├── line_modifiers_100_test.go        # NUEVO
│       ├── migration_0131_test.go            # NUEVO
│       └── mcp_100_test.go                   # NUEVO
web/src/features/pos/
├── Ticket.tsx · encabezado de plataforma (total del portal, diferencia, promoción)
├── renglón: corregir precio por plataforma (reusa PlatformPriceDialog y OptionPriceFields)
├── ModifierSheet.tsx · seleccionModificadores.ts  # «No Aplica» excluyente
└── buscarProducto.ts                              # palabras en otro orden y por sabor
docs/mecanica/plataformas.md · caja-y-cobro.md     # lo que no se ve
```

**Structure Decision**: las capas existentes de `server/internal` y la feature `pos` del front.

## Revisión de arquitectura (after_plan)

`db-architect` y `tablet-ui-reviewer` sobre este plan, 2026-12-01. Lo que encontraron y cómo quedó:

| Hallazgo | Severidad | Resolución |
|---|---|---|
| Reponer una opción quitada y luego cancelar el renglón repone dos veces (`RestockCancelledLine` invierte la venta sin restar reposiciones) | Grave | Reposición neta en la edición **y** en `RestockCancelledLine`, con test de regresión (research R7) |
| Corrección cruzada con el cierre deja la foto vieja | Grave | Candado del pedido y luego del turno (`LockSessionStatusForShare`), exactamente una fila de foto, test de concurrencia (R3) |
| `check` cruzados en `order_drafts` rompen a la API vieja; tabla de `orders` contradictoria | Alto | Solo checks de dominio de valor en drafts; tabla corregida (data-model) |
| Migración sin `lock_timeout` | Alto | `lock_timeout = 3s`, un `alter` por tabla, `validate` aparte |
| `expectedVersion` no ve pagos | Alto | Versión con resumen de pagos + `paymentId`/`amountBefore` (R9) |
| `auto_declare` del catálogo en vez de la foto | Alto | Se decide con la foto; terminal de tarjeta rechazada (data-model regla 8) |
| Reponer lo ya servido contradice `ReponeInventario` | Medio | Decidido por escrito: la edición corrige captura contra lo servido y repone (R7) |
| Down incompleto | Medio | Se niega con datos; renglón en `guardedDownCleanup` |
| Corte cerrado cambia sin huella visible | Medio | Bitácora + nota en `docs/mecanica/caja-y-cobro.md` |
| Hoja sin alto acotado; cobrar con diferencia sin regla; diferencia de menos sin pantalla; deshacer promoción | Alto/Medio (pantalla) | Ver «Cómo queda» arriba |

Sin puertas del principio VIII cerradas. **Veredicto tras aplicar**: aprobado.

## Complexity Tracking

Sin violaciones.

## Revisión de código (after_implement)

`go-backend-reviewer`, `security-auditor`, `tablet-ui-reviewer`, `db-architect` y un revisor de la
lógica del frente sobre el diff, 2026-12-01. Todo lo de severidad media o alta se corrigió con su
prueba en rojo primero:

| Hallazgo | Corrección |
|---|---|
| Partir un renglón tras quitarle una opción reponía de más (alto) | `ListLineSaleMovements` reparte también la reposición; `TestLineModifiersThenSplittingTheLineKeepsTheNet` |
| Sin permiso se cambiaban opciones de un pedido entregado, de turno cerrado o con algo dado por perdido | Sin `orders.correct_charges` solo un pedido vivo; `TestLineModifiersWithoutPermissionOnlyOnALiveOrder` |
| Corregir un precio reescribía quién puso el descuento | Autor y fecha se conservan si el descuento no cambia; `TestChargeCorrectionKeepsWhoSetAnUnchangedDiscount` |
| Un importe fuera de `numeric(10,2)` daba 500 | Tope en importe, subtotal y total (dominio) |
| Quién absorbe sin descuento se ignoraba | Etiqueta el descuento que ya hay o se rechaza |
| Propina en un cobro de plataforma por llamada directa | `domain.ValidarPropinaDeCanal` en el cobro |
| `modifiers` ausente vaciaba el renglón; grupo apagado exigía su mínimo | 400 sin `modifiers`; solo grupos activos |
| Monto sugerido de la promoción, sabor del buscador sobre el máximo, total del portal mal escrito revertido en silencio, cobrar con el campo enfocado | Corregidos en el frente con su prueba |
| Etiqueta del encabezado truncada, línea de promoción en dos renglones, «Quitar promoción» junto a «Guardar», error técnico en el aviso | «Total del portal», renglón de dos columnas, quitar aparte, aviso para quien opera |

No se cambió: exigir `paymentId` al aplicar (la versión ya resume los pagos vivos).

## Prueba con usuario nuevo (después de implementar)

Persona de una fonda, Playwright con `hasTouch` contra el worktree con datos restaurados, 2026-12-01.

| Pedido | Toques antes | Toques ahora | ¿Cuadró? |
|---|---|---|---|
| Uber (ramen con extra y papas) | ~27 | 16 | Sí, corrigiendo dos precios desde la hoja, sin descuento |
| DiDi con promoción de la tienda | ~15 (sin promoción) | 16 | Sí, con «Es promoción de Didi» y «La tienda» |

Lo que encontró y se corrigió con su prueba: el nombre del portal «… 500 g» no encontraba «(500g)»;
la promoción dejaba de verse en el pedido enviado; la diferencia no cambiaba hasta salir del campo;
el nombre accesible del botón no decía lo que se ve; la hoja ocupaba los 2,560 px en 2K. No se tocó:
la extra que el historial premarca («Más pedidas», comportamiento previo) y el botón de versión de
14 px del menú lateral (fuera de esta pantalla).
