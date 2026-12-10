# Research: Plataformas como módulo propio

## R1. Precio por tienda: tablas nuevas, no cambiar la llave de la vieja

- **Decision**: dos tablas nuevas, `platform_store_product_prices (connection_id, product_id)` y
  `platform_store_option_prices (connection_id, modifier_option_id)`. La tabla por plataforma
  (`product_platform_prices`, `modifier_option_platform_prices`) se queda como precio capturado a
  mano.
- **Rationale**: la API anterior corre junto a la nueva durante la subida y lee y escribe la tabla
  por plataforma con `on conflict (product_id, platform_id)`. Cambiar esa llave o esa tabla rompe a
  la anterior (constitución IV). Las tablas nuevas solo las lee la nueva. Además separa dos cosas
  distintas que hoy comparten tabla con una columna `source`: lo que copió la plataforma (por
  tienda, sin autor humano) y lo que alguien capturó (por plataforma).
- **Alternatives**: agregar `connection_id` nullable a la tabla vieja y cambiar la PK: rompe el
  `on conflict` de la versión anterior. Duplicar filas por tienda en la vieja: la PK no lo permite.

## R2. Relleno de lo ya copiado

- **Decision**: la 0140 copia cada fila `source = 'platform'` de la tabla vieja a la tienda que tiene
  ese producto (u opción) emparejado con `is_capture_price` y `confirmed_at`, de la misma plataforma,
  **solo si es UNA tienda**. Con dos o más candidatas no se copia: la fila vieja no dice de cuál vino
  y copiarla a las dos sería un hecho falso con «lo pone la plataforma». La próxima lectura de cada
  tienda la copia con su origen real; mientras, rige el manual o el margen. `synced_at = coalesce(synced_at, updated_at)`. `on conflict do nothing`.
- **Rationale**: es el único dato que dice de qué tienda vino el precio; copiarlo a todas las
  tiendas inventaría precios. Un producto sin pareja de captura no tiene tienda y se queda solo en la
  tabla vieja, donde la versión nueva lo ignora; la siguiente lectura de menú lo vuelve a copiar si
  vuelve a estar emparejado.
- **Ignorar las filas `platform` viejas**: desde esta versión el precio por plataforma efectivo solo
  toma filas `manual`. Una fila `platform` vieja sin tienda que la respalde dejaría «Lo pone Uber»
  pegado a un precio que nadie actualiza.
- **Borrarlas** va en una subida posterior: la versión anterior las lee.

## R3. La regla de la captura manual, en una sola consulta

- **Decision**: `ListEffectivePlatformProductPrices(platform_id)` y su gemela de opciones:
  1. Por producto, el precio de la tienda activa de esa plataforma en la sucursal de precios; si
     varias lo tienen, la de menor `id` (la conectada primero). Trae `synced_at`.
  2. Si ninguna, la fila `manual` de la tabla por plataforma (sin `synced_at`).
  3. Si tampoco, no hay fila y el que llama aplica el margen (como hoy).
- **Rationale**: la usan `MenuService.Build` (lo que muestra la pantalla) y `listaDePreciosQ` (lo que
  cobra el servidor); con una sola consulta no pueden divergir (SC-002). El contrato del menú
  (`platformPrices`, `platformSynced`) no cambia: el front de Vender, `precioPlataforma.ts` y el
  cuadre con el portal siguen igual, y el candado «Lo pone {plataforma}» sigue saliendo de
  `platformSynced`.
- **Captura a mano**: los upserts manuales ponen `source = 'manual', synced_at = null`; si no, una
  captura sobre una fila vieja `platform` quedaría ignorada por la regla nueva (RA1).
- **Rechazo**: se rechaza con `ErrPlatformPriceManaged` si el precio efectivo del producto
  trae `synced_at` (viene de una tienda). Mismo predicado que el candado de la pantalla.
- **Alternatives**: mandar al front los precios por tienda y resolver allá: dos copias de la regla.
  Preguntar la tienda al capturar: lo prohíbe la constitución (no decidir en el momento).

## R4. La sucursal de precios no puede tronar

- **Decision**: función `pricing_branch_id(p_company bigint)`: `nullif(app.branch_id, '')` si está
  puesto y es sucursal activa de la empresa; si no, la única sucursal activa; si hay varias, la matriz
  activa (`is_headquarters`); si no hay matriz activa, null (ninguna tienda cuenta y rige manual o
  margen).
- **Rationale**: `branch_for_company` truena con dos sucursales sin selector, a propósito, para que
  un pedido no caiga en la sucursal equivocada. Pero el menú es de toda la empresa y se arma en cada
  lectura: si tronara, ninguna tableta podría vender. La 0120 ya tomó la matriz como respaldo para el
  mismo caso. Con el selector futuro (`app.branch_id`) la regla ya respeta la elegida.
- **Ponytail**: con dos sucursales y sin selector, una tableta de la segunda sucursal vería precios
  de las tiendas de la matriz; hoy no hay ninguna empresa así y el pedido mismo no se puede crear sin
  selector.

## R5. Permisos de las secciones

- **Decision**: Resumen, Menú y precios, Conexión: `platforms.configure` (como hoy). Liquidaciones:
  `sales.view`, el mismo permiso con el que el servidor ya sirve el resumen; capturar:
  `platform_settlements.capture`. Quien tiene solo uno de los dos ve el módulo con lo que puede.
- **Rationale**: espejo exacto de la barrera del servidor; no se inventa un permiso nuevo.

## R6. La tienda de un pedido

- **Decision**: la de `platform_incoming_orders.connection_id` donde `order_id = orders.id`. Un
  pedido capturado a mano no tiene fila ahí: no tiene tienda y solo aparece con «Todas».
- **Rationale**: ya existe y no hay que guardar nada nuevo. `order_id` NO es único en esa tabla: la
  tienda se toma con `left join lateral … order by i.id limit 1` y el filtro por tienda con `exists`
  (una subconsulta escalar tumbaría la lista entera con dos filas). Índice parcial nuevo
  `(company_id, order_id) where order_id is not null`.
- **Predicado único** (constitución III): lista, conteo y resumen comparten `delivery_platform_id`,
  rango de `business_date`, plataforma, tienda opcional, `merged_into_order_id is null` y
  `status not in ('cancelada','reembolsada')`. Cancelados y reembolsados no se liquidan: no salen en
  la lista ni en las cifras. Con un chip de tienda, los capturados a mano no cuentan; por eso la suma
  de las tiendas puede no dar «Todas», y la pantalla lo dice.

## R7. Logos

- **Decision**: sin archivo de logo. Cada pestaña lleva el nombre y un distintivo cuadrado con las
  iniciales y el color de la plataforma (como la maqueta), sin imitar su tipografía.
- **Rationale** (revisado el 2026-12-09 en fuentes públicas): Uber Eats pide enviar todo material con
  su logo a su equipo de marca antes de publicarlo, y sus términos de API limitan el uso de marca a
  identificar a Uber como fuente; DiDi Food y Rappi no publican guía de marca para integradores. No
  hay licencia clara para ninguno. El distintivo está en un solo componente (`marca.ts`) para
  cambiarlo por el logo cuando haya permiso escrito.

## R8. Timbre

- **Decision**: amplitud del pitido 0.97 (constante con nombre), con la rampa de 5 ms que ya
  tiene. El pico queda debajo de 1.0: el destino de Web Audio recorta todo lo que pase de ±1 y eso
  es la distorsión que se evita.
- **Rationale**: no hay `GainNode`; el volumen es la amplitud de las muestras. 0.97 deja margen para
  el error de redondeo del remuestreo del navegador.

## R9. Textos del cliente

- **Decision**: la ayuda de credenciales de Uber nombra el tipo de app solo como lo escribe el portal
  en inglés («Testing»/«Production») sin «Pruebas»; la de DiDi dice «Prueba» hoy y pasa a nombrar la
  app sin calificarla. La tarjeta de «pedido que no entró» de la maqueta no se construye (las fallas
  de avisos van a la consola de staff, feature 106). La franja de entrantes no cambia: ya solo
  muestra pedidos.

## R10. Rutas

- **Decision**: `/plataformas` → redirige a `/plataformas/resumen`; `/plataformas/menu`,
  `/plataformas/liquidaciones`, `/plataformas/conexion`; `/plataformas/:id/emparejar` se queda. La
  plataforma y la tienda elegidas viajan en la búsqueda (`?p=<id>&t=<id>`) para que recargar no las
  pierda y para que los accesos de Resumen lleguen a la misma tienda.
