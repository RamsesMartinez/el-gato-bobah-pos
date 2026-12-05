# Catálogo y sucursales

Notas de mecánica de esta área: lo que no se ve en el código ni en la pantalla y ya costó un defecto. Se leen **antes** de tocar sucursales, versión del menú y cambios de catálogo por SQL. Vienen de `AGENTS.md` (se movieron el 2026-11-07 porque las instrucciones que carga cada sesión pasaron de 150 mil caracteres); los principios siguen en la constitución.

- **Sucursales** (spec 025, 0076): cajas, pedidos, tiendas de plataforma y existencias guardan
  `branch_id`; catálogo, empleados y lo fiscal siguen por empresa. Tres cosas que muerden:
  - **«La sucursal» la resuelve SOLO la base**: `branch_for_company(empresa)` y su envoltura
    `current_branch_id()`. Con una sucursal activa la devuelven; con dos y sin selector truenan con
    `EGB01`, que `store.DomainError` traduce a `domain.ErrBranchAmbiguous` (409 `BRANCH_AMBIGUOUS`).
    No escribas en Go un «toma la matriz»: es justo el adivinar que mezcla las ventas de dos locales.
  - **Un insert sin `branch_id` lo llena un trigger con la sucursal de la EMPRESA DE LA FILA**, no
    la de la sesión. Por eso un insert como owner para otra empresa funciona sin pasarla. Un pedido
    toma la de la caja de su turno; uno de plataforma, la de su tienda (explícita en `CreateOrder`).
    Un movimiento de almacén con `order_id` toma la de su pedido (0078): antes tomaba la de la
    empresa, y con dos sucursales toda venta tronaba con `BRANCH_AMBIGUOUS`. Una tabla nueva que
    cuelgue de un pedido necesita el mismo trigger, no el genérico.
  - **La matriz nace en `CreateCompany`, no en un trigger sobre `companies`**: `pg_restore` carga con
    COPY, que dispara triggers, y duplicaría la matriz que el respaldo ya trae. Un script que cree
    empresas a mano crea también su matriz (ver `docs/corte-produccion/01_nueva_empresa.sql`).
- **Un cambio de catálogo por SQL directo ya NO necesita borrar el menú guardado** (spec 034).
  Diez tablas —las que lee el menú del POS: `products`, `categories`, `modifier_groups`,
  `modifier_options`, `product_modifier_groups`, `product_channels`, `channels`,
  `delivery_platforms` y los dos precios por plataforma— tienen triggers de sentencia que suben
  `catalog_versions` de cada empresa tocada, sin importar quién escribe ni si puso
  `app.company_id`. La llave del menú en Redis y su `ETag` llevan esa versión, y la tableta revisa
  cada minuto y al volver al frente (304 si no cambió). No hagas `DEL pos:menu:*` ni
  `POST /admin/reload` para el menú: ya no hace falta.

  Origen: el 2026-10-10 un script desligó un grupo de extras de un producto; el menú guardado solo
  se borraba desde las pantallas de administración, la tableta siguió ofreciendo el grupo y el
  servidor rechazó la venta una y otra vez hasta que alguien borró el caché a mano. Si el menú
  llega a leer **otra tabla**, agrégala a la lista de la migración 0093 (en una migración nueva) y
  a `TestEveryMenuTableBumpsTheVersion`: una tabla sin trigger es exactamente ese camino. Y si
  aun así una tableta manda algo que ya no vale, el servidor responde `MENU_CHANGED` y la tableta
  recarga y pide elegir de nuevo.
- **Dónde se vende cada producto** (spec 092, 0118). Lugares de venta por empresa en `channels`:
  `pos` = Mostrador, `online` = Web (`qr` existe y no se usa). La decisión por producto vive en
  `product_channels` con **«sin fila = se ofrece»**: un producto nuevo o uno de antes de la 092 se
  vende en los dos sin que nadie lo marque. `product_channels.price` es el precio en ese lugar
  (null = el de mostrador; nunca cero). Cuatro cosas que muerden:
  - **Toda empresa necesita su catálogo de lugares de venta**: `CreateCompany` lo siembra y la 0118
    se lo dio a las que no lo tenían. El servicio igual lo asegura (`EnsureChannel`) antes de
    escribir: sin él, «apagar Web» insertaría cero filas y respondería bien.
  - **Leer el lugar de venta con subconsultas por código, no con un join**: cuando se agregue la
    sucursal a `product_channels`, un join multiplicaría filas. El upsert apunta a la restricción por
    nombre (`product_channels_pkey`) para que ese cambio no toque el SQL.
  - **La regla de la web vive en una sola función** (`WebSalesService.Offer`): qué se vende, a qué
    precio y si está agotado. El resumen de Ajustes y el menú público (#316) la usan; no la repitan.
  - **Oculto en mostrador lo rechaza también el servidor** (`MENU_CHANGED`) en pedidos sin
    plataforma; un pedido de plataforma no mira el lugar de venta.
- **«Vender sin existencia» y «Agotado»** (spec 092). `products.allow_oversell` (default true; la
  0118 normalizó a true los valores heredados de FUDO, que nunca se aplicaron). Con la opción
  apagada, un producto sale agotado si lo que descuenta una pieza sin extras (`domain.ExpandSale`:
  existencia propia, receta base o piezas del paquete) no alcanza en la sucursal; sin fila de
  existencia = 0. Lo que no descuenta nada nunca se agota.
  - **La existencia con la que se vende se lee SOLO por `app/sales_stock.go`** (`salesStock`,
    `lockSalesStock`). Con varios almacenes por sucursal (#65) cambia ahí por dentro y en ningún otro
    lado.
  - **El chequeo de la venta va dentro de la transacción del pedido y antes del primer descuento**,
    con un solo `select … for update` ordenado: dos tabletas que venden la última pieza no pasan las
    dos (`TestTwoCountersCannotSellTheLastPiece`). Rechaza con 409 `OUT_OF_STOCK`. Un pedido de
    plataforma nunca se revisa.
  - **La lista de agotados va aparte del menú** (`GET /pos/menu/sold-out`, sin caché): el menú se
    guarda por versión de catálogo y la existencia cambia con cada venta sin subir esa versión. No
    metas el agotado en el documento del menú.
- **Fotos del catálogo** (spec 091, runbook [medios-r2.md](../medios-r2.md)):
  - **`image_url` es la variante de 1200; la de 400 se deriva** cambiando `-1200.webp` por
    `-400.webp`. Escribir otra cosa a mano en esa columna la rechaza un check desde la 0117 (las
    filas viejas no se revisan: el check es `not valid`).
  - **La API solo borra lo que armó**: una URL que no empieza con `MEDIA_PUBLIC_BASE_URL` +
    empresa + clase + id del mismo registro se deja en paz. Por eso **duplicar un producto ya no
    copia su foto**: la llave lleva el id del original, y quitar la del duplicado habría borrado la
    del original.
  - **Una categoría sin familia se dibuja como «platillo»**. La familia es del producto (un enum),
    no de la empresa; una nueva lleva `alter type … add value`, su constante en `domain`, su
    renglón en `web/src/media/foodFamilies.ts` y su `<symbol>` en el sprite, que **cambia de
    nombre** (`food-families.v2.svg`) porque `public/` no lleva hash.
  - **El navegador prepara la foto**: Safari no codifica WebP en canvas y la pantalla lo dice al
    abrir el editor. En local, `start.sh` crea el bucket de versitygw con lectura pública; el
    almacenamiento no manda CORS, así que una prueba que lea pixeles baja la foto desde Node, no
    con `fetch` desde la página.
- **Árbol de categorías: dos niveles** (spec 099). La pantalla de venta pinta raíces y las
  subcategorías de la raíz elegida; una de tercer nivel, o una activa colgada de un padre apagado,
  desaparece de la venta sin error. Las reglas viven en `domain.CheckCategoryChange` y las aplican el
  alta y el PATCH de `/admin/categories` (el MCP: `category_create`, `category_update`). Cuatro cosas
  que no se ven:
  - **Las reglas son del servicio, no de la base**: un `insert` o `update` por SQL a mano, o el
    importador de FUDO, no las aplican. Se escribe por la API o se revisa a mano.
  - **`categories.parent_id` tiene llave compuesta con `company_id` desde la 0135 (#344)**: antes era de
    una columna y aceptaba un padre de otra empresa. El servicio sigue leyendo el padre bajo RLS, y uno
    ajeno «no existe».
  - **Categoría y padre se bloquean en una sola sentencia y en orden de id**
    (`LockCategoriesForChange`): con dos candados en el orden pedido, mover A bajo B y B bajo A a la
    vez daba deadlock (lo vigila `TestCrossedCategoryMovesDoNotDeadlock`).
  - **Puede quedar un producto activo en una categoría apagada**: un alta de producto concurrente
    espera el commit de quien apaga (la llave foránea toma `FOR KEY SHARE`) e inserta en la ya
    inactiva, y reactivar un producto no pasa por la llave. Se aceptó para no acoplar el alta de
    productos a un candado más; `categories_list` con `include_inactive` lo deja ver (productos
    activos en una inactiva).

## Llaves foráneas entre tablas de empresa (#344)

- **Toda FK entre dos tablas con `company_id` es compuesta**: `(x_id, company_id) → (id, company_id)`.
  Postgres revisa la integridad referencial saltándose RLS, así que una de una sola columna acepta el
  id de una fila de OTRA empresa, y la fila queda apuntando a un registro ajeno sin ningún error. La
  compuesta lo frena porque RLS obliga a que el `company_id` de la fila sea el de la sesión. Lo vigila
  `TestEveryCompanyFKIncludesCompanyID`, que recorre el catálogo; una excepción va en
  `singleColumnFKExceptions` con su porqué.
- **Una tabla nueva**: el padre necesita `unique (id, company_id)` **si no tiene ya uno sobre esas dos
  columnas en cualquier orden** (varios traen `*_tenant_key (company_id, id)`; mira `pg_index`, no solo
  las restricciones). Con dos equivalentes, un `pg_restore` liga las FK al que quiera y el Down que
  quita el suyo truena: le pasó a la 0135, y la 0136 quitó los siete redundantes. La columna se declara como
  `foreign key (x_id, company_id) references padre (id, company_id)`. Con `on delete set null` va la
  lista de columnas, `on delete set null (x_id)`: sin ella Postgres también pone `company_id` en null,
  y la columna es `not null`.
- **El rechazo responde 422 `REFERENCE_NOT_FOUND`** con el mismo texto para un id de otra empresa que
  para uno que no existe (`store.DomainError`): no revela que existe en otra.
- **Una semilla de prueba con un usuario, caja o turno de otra empresa ahora truena.** Antes pasaba en
  silencio, y algunas pruebas de llaves pasaban por la llave equivocada. La semilla usa lo de la
  empresa de la fila (`makeUserIn`), o corre el servicio con el rol de la app y la sesión de su empresa.
- **Se hizo en dos subidas** (constitución IV): la 0135 agregó las 89 compuestas `not valid` (frenan lo
  nuevo y conviven con la API anterior); la 0136 las validó y quitó las de una columna, después de
  contar en producción, por FK y por slug, las filas que apuntaban a otra empresa (cero, el
  2026-12-05). Una FK nueva sobre datos que ya existen sigue el mismo camino: `not valid`, lectura,
  y el `validate` en la subida siguiente; con una fila cruzada el `validate` revierte la migración
  entera y la API nueva no arranca.

## Referencia del pedido y código de sucursal (spec 104)

- **El pedido se nombra por su referencia, no por un número por turno**: 18 caracteres en mayúsculas,
  código de sucursal completado a 6 con ceros + fecha de negocio AAMMDD + 6 al azar del alfabeto
  `23456789ABCDEFGHJKMNPQRSTUVWXYZ` (sin 0/O ni 1/I/L). Una sola regla la arma, la valida y normaliza
  lo que se busca: `domain.NewOrderReference` / `ParseOrderReference` / `ParseReferenceSuffix`. El
  «#N» le decía al cliente cuántos pedidos iban.
- **La referencia es un hecho del pedido**: se escribe una vez al insertar (`orders.reference`) y no se
  recalcula. Cambiar el código de la sucursal solo afecta a los pedidos que vienen.
- **Única por empresa con `orders_reference_key`**, una restricción con nombre y no un índice parcial:
  el insert la nombra en `on conflict on constraint orders_reference_key do nothing` y reintenta con
  otro sufijo (`insertOrderWithReference`). Nombrar las columnas no se puede (sqlc no conoce
  `orders.company_id`, 0023) y un `on conflict do nothing` sin árbitro silenciaría también la
  idempotencia por `client_uuid`.
- **Los pedidos anteriores no tienen referencia** (`reference` nula) y se nombran y se buscan por su
  «#N». Los creados por la API anterior durante una subida, también. Ningún texto arma «#N» a mano:
  el servidor usa `domain.OrderLabel` y el front `web/src/utils/orderRef.ts`; los vigilan
  `TestNoServerTextNamesAnOrderByItsNumber` y `sin-numero-de-pedido.test.ts`.
- **El número por turno ya no se reparte**: los pedidos nuevos guardan `daily_number = 0` y nadie
  escribe `folio_counters`. `daily_number` sigue `not null` porque la API anterior la lee como entero.
  `folio_counters` y `order_counters` se borran en una subida posterior; mientras existan, volver al
  número es reversible (el Down de la 0137 renumera y resiembra el contador). Con todos en 0, el número
  ya no identifica: nada lo usa como llave.
- **El nombre del pedido (el animal) se elige bajo `LockSessionFolioNames`**, un candado de
  transacción por turno, siempre después del `for share` sobre el turno. Antes lo serializaba el
  contador del número.
- **El código de sucursal**: alfanumérico de 3 a 6, único en la empresa, editable desde Ajustes del
  negocio › Sucursales (`PATCH /branches/{id}/code`, `business.configure`). Lo pasa a mayúsculas el
  trigger de update (la columna es `citext` y su check acepta minúsculas, que tumbarían la referencia)
  y lo valida `domain.ValidBranchCode`. Las sucursales de antes recibieron uno derivado del nombre con
  `branch_code_from_name` (sin acentos, choque → final 2, 3…), que también usa `CreateCompany`.
  **Dos códigos no pueden dar el mismo prefijo**: «CEN» y «CEN000» pasan el único de la base pero se
  leen igual en la referencia; `SetBranchCode` y la derivación comparan completado a 6
  (`BranchCodePrefixTaken`).
- **Buscar en Ventas**: el mismo cuadro decide por la forma (`SalesFilter.SearchKind`): referencia
  completa (sin rango de fechas), sus 6 del final (lo que muestra el tablero), «#N» de 1 a 5 dígitos
  (pedido anterior) o folio de plataforma. Las dos formas cortas buscan TAMBIÉN el folio de
  plataforma: uno de DiDi de cuatro dígitos tiene la forma de un número viejo.
- **Restaurar un respaldo y bajar la 0135 truena** (visto el 2026-12-05, no lo causó esta spec):
  `pg_restore` recrea las llaves al final y varias de antes (p. ej. `cash_concepts_category_fkey`)
  quedan atadas a los índices `*_id_company_key` que creó la 0135; su Down ya no los puede borrar. Las
  pruebas de migración que bajan de la 0135 sobre una base restaurada fallan por eso.
