# Plataformas de reparto

Notas de mecánica de esta área: lo que no se ve en el código ni en la pantalla y ya costó un defecto. Se leen **antes** de tocar precios por plataforma, emparejamiento, menús publicados, pedidos crudos y credenciales. Vienen de `AGENTS.md` (se movieron el 2026-11-07 porque las instrucciones que carga cada sesión pasaron de 150 mil caracteres); los principios siguen en la constitución.

- **El precio de `product_platform_prices` NO es el precio al que se vende en la plataforma.** Es
  una copia que se captura **después**, a mano, para que el ticket del POS cuadre con lo que la
  plataforma **ya cobró**. La dirección de la verdad es de arriba hacia abajo: manda lo publicado en
  Uber, DiDi o Rappi, y el POS va detrás.

  De ahí se siguen tres cosas que se han interpretado al revés y cuestan números falsos:
  - **El markup por plataforma (`delivery_platforms.price_markup_pct`, hoy 35%) es solo un valor por
    omisión para lo que nadie ha capturado.** No describe lo que el negocio cobra. Cualquier cálculo
    de margen o de comisión hecho sobre él describe una tienda hipotética.
  - **Una diferencia de precio contra la plataforma casi siempre significa «el POS está
    desactualizado», no «la plataforma está mal».** La acción normal es actualizar abajo.
  - **Un precio de plataforma muy por debajo del de mostrador es un dedazo de captura, no una
    promoción**, y hoy nada lo detecta. Medido el 2026-09-15: `Sodas explosivas` se publica en Uber
    a $110.00 y el POS la tenía capturada a $34.75 — dos ventas registradas a menos de un tercio.
  - **Con la API de la plataforma conectada, el precio lo pone la plataforma y se sobrescribe solo**
    (decidido el 2026-09-28; regla en la constitución, *Restricciones del producto*). La captura a
    mano queda para las plataformas no conectadas, y la pantalla lo dice: bloqueado con «Lo pone
    Uber» en el POS y un aviso fijo en la tienda. Construido en la spec 026: la mecánica está en
    «Emparejar con la plataforma» más abajo y las decisiones en
    [docs/emparejamiento-de-plataformas.md](../emparejamiento-de-plataformas.md).
- **Emparejar con la plataforma** (spec 026, 0077). Cuatro cosas que no se ven en la pantalla:
  - **Una pareja apunta a un producto O a una opción** (`product_id` / `modifier_option_id` según
    `local_kind`, con `check`). Antes la opción se guardaba en `product_id`; la 0077 aborta si
    encuentra una así en vez de adivinar.
  - **El precio lo escribe la lectura del menú, POR TIENDA** (spec 107, 0140): en
    `platform_store_product_prices` / `platform_store_option_prices`. Ver «Precio por tienda» abajo.
  - **La copia de precios avisa al POS** por `OnPricesSynced`, que httpapi conecta al caché del
    menú y al canal de avisos. Un camino nuevo que escriba precios fuera de un handler tiene que
    avisar igual, o las tabletas cobran con el precio viejo hasta 24 horas.
  - **El producto genérico** (`products.system_kind = 'platform_unpaired'`, inactivo, sale en la
    comanda) recibe los renglones de pedidos de plataforma sin pareja. Se resuelve con
    `ensure_platform_unpaired_product(empresa)`, que filtra por la empresa explícita: con un
    `where system_kind = …` a secas, como owner devolvía el de otra empresa.
- **Menús de plataforma** (spec 020): se lee el menú publicado de una tienda y se compara contra el
  catálogo. Cuatro cosas que no son obvias y que cuestan caro si se olvidan:
  - **La garantía de que nada escribe en la plataforma vive en el TRANSPORTE**, no en una revisión:
    [solo_lectura.go](../../server/internal/uber/solo_lectura.go) rechaza todo verbo distinto de `GET`
    antes de abrir el socket, y `sin_escrituras_test.go` parsea el AST del paquete para que el
    intento falle en `go test`. El `PUT` de menú de Uber es reemplazo total y no hay deshacer.
  - **El emparejamiento tiene DOS vecinos que podrían borrarlo**, y los dos están cerrados:
    `platform_item_links` **no** referencia `platform_menu_items` (para que podar lecturas no se
    lleve el trabajo manual) y su FK a `products` es `on delete restrict` (porque el reorg de datos
    del §6 sí borra productos). Los cubre `emparejamiento_sobrevive_test.go`, y su fallo sería
    silencioso y semanas después.
  - **El id de la tienda vive en `platform_connections`, NUNCA en el entorno.** Una empresa tendrá
    varias sucursales y cada una es una tienda distinta arriba; la llave única incluye
    `external_store_id` por eso. **Y NO se teclea**: `GET /admin/platform-menus/available-stores`
    lo trae de la plataforma y la pantalla ofrece "Nombre — Ciudad". Es el único dato del alta que
    una persona no puede producir ni verificar de memoria, y ese endpoint es el MISMO que servirá
    cuando exista el consentimiento del comerciante — ahí solo cambia de dónde sale el token, no la
    pantalla. Deja el campo escrito a mano como salida, nunca como el camino.
  - **Instrumentar sus pantallas son TRES lugares**, no dos: `pantallasMedibles` y
    `rolesPorPantalla` en [uso.go](../../server/internal/domain/uso.go), más `PANTALLAS` en
    [rutas-medidas.ts](../../web/src/app/rutas-medidas.ts). Falta el mapa de roles y los eventos se
    descartan todos, en silencio.
- **Lo que llega crudo de una plataforma NO se poda** (decidido el 2026-10-22). El aviso y el
  detalle de cada pedido (`raw_body`, `raw_detail`) y el nombre del cliente se guardan para
  siempre: el POS los va a mostrar. Una poda se construyó (#130) y se revirtió, porque lo borrado no
  se recupera. Fuera de producción los quita `scripts/respaldo-anonimo.sh`, que trunca esas tablas.
- **Credenciales de las plataformas** (0075, ampliación de la 021): el Client ID y el Client Secret
  de la app de Uber **ya no van en el entorno**. Se capturan en Plataformas → «Acceso a la app», por
  empresa, y se guardan solo si Uber entrega un token con ellas. Cuatro cosas que cuestan caro:
  - **El secreto se guarda cifrado, y en producción solo con Cloud KMS.** El paquete
    [internal/secrets](../../server/internal/secrets/) habla con KMS por REST con el token del metadata
    server de la VM; no hay SDK ni archivo de llave de Google. Cada VM tiene su cuenta de servicio
    (`pos-api-dev`, `pos-api-prod`) con un solo permiso: cifrar y descifrar con SU llave
    (`keyRings/pos-dev` o `pos-prod`, `cryptoKeys/credenciales`). En `deploy/.env` del servidor va
    `CREDENTIALS_KMS_KEY` con el nombre de la llave; **sin ella la API de producción no arranca**,
    así que se pone ANTES de desplegar. En tu máquina va `CREDENTIALS_LOCAL_KEY`, que
    `make check-env` genera y que producción rechaza.
  - **Un respaldo de producción restaurado en local trae las credenciales ilegibles**: es la
    protección funcionando. La pantalla dice «hay que volver a capturar el acceso», no un 500
    (`TestABackupFromAnotherEnvironmentNeedsRecapture`). Lo mismo con la llave de firma.
  - **El cliente armado se reusa por empresa, y no es optimización**: guarda su token, y Uber da 100
    por hora e invalida el más viejo a partir del 101. El que se comprobó al guardar es el que se
    queda atendiendo. Un servicio de credenciales por proceso, compartido por menús y pedidos.
  - **La AAD de cada cifrado es `credential|company|platform|kind`** ([domain](../../server/internal/domain/platform_credentials.go)).
    No se cambia su formato: todo lo ya guardado se cifró con él. La llave de firma usa el mismo
    tipo para la primaria y la secundaria porque rotar mueve el cifrado entre columnas.

## Pedidos por aceptar y la alerta continua (spec 093)

- **«Pendiente» lo decide el servidor, y no es solo el estado.** Un pedido de plataforma deja de
  estar por aceptar cuando la plataforma avisa que lo canceló (`orders.cancel`/`orders.failure`) **o**
  cuando pasa su `decide_before`, aunque la fila siga en `pendiente`. Hasta la 093 la cancelación se
  confirmaba y no se hacía nada, y con una alarma que suena hasta que alguien decide eso es una
  tableta sonando para siempre. La hora del filtro la pone el servicio (`@now`), no `now()`: es la
  misma con la que decide al aceptar, y se prueba con reloj fijo.
- **Desconectar cuenta igual que la lista: el vencido no cuenta** (issue #468). Uber cancela solo el
  pedido que nadie aceptó y no manda aviso; la fila queda `pendiente` días. `CountPendingIncomingOrdersOfConnection`
  filtra por `decide_before` con la hora del servicio, como `ListPendingIncomingOrders`.
- **Encender la integración manda el objeto completo** (issue #467, medido en el sandbox el 2026-12-11):
  tras apagar, Uber devuelve la tienda sin `is_order_manager` ni `webhooks_version`, y un PATCH con
  solo `integration_enabled` responde 204 sin cambiar nada. `UpdateIntegration` manda con `integration_enabled=true`
  también `is_order_manager:true`, `require_manual_acceptance:false` y `webhooks_config` con
  `webhooks_version:"1.0.0"` y los tres bloques; el GET no trae `is_order_manager`, así que no se puede depender de él.
- **Encender desde apagado pide los avisos de entrega encendidos** (issue #471, medido en el sandbox el
  2026-12-11): al apagar, Uber deja `delivery_status_webhooks` en false y el GET ya no recuerda el valor
  de antes. Si el cambio no dice nada de los avisos, `UpdateIntegration` los manda en true; si los
  pide apagados, gana lo pedido. A una tienda que ya recibe pedidos no se le tocan.
- **No hay aviso de «otro sistema recibe los pedidos»** (issue #471): salía siempre porque el GET no
  trae `is_order_manager`. El interruptor «Recibir pedidos en el POS» ya dice si este POS los recibe.
- **La hoja «Pedidos y avisos» muestra lo que Uber guardó, no lo pedido** (issue #467): Uber puede responder
  200/204 a un cambio de `pos_data` y dejarlo igual. Si lo releído no coincide con lo pedido, el interruptor
  vuelve al valor de Uber y la hoja lo dice.
- **Primero la plataforma, después la base, también al rechazar.** Si la plataforma no confirma el
  rechazo, el pedido sigue pendiente y sonando: allá también sigue esperando.
- **La tableta que pierde una carrera recibe 409 `ALREADY_DECIDED`**, también cuando choca con el
  único del folio (`orders_platform_ref`) antes del `execrows`. Antes caía a 500.
- **`PLATFORM_ORDERS_SIMULATED=true` solo en desarrollo**: aceptar y rechazar se confirman sin hablar
  con la plataforma, para probar la alerta en local. `config.Validate` no arranca con él fuera de
  `APP_ENV=development`. Los pedidos se siembran con `make entrantes-de-prueba n=…`, que solo escribe
  en la base del worktree; aceptados ya vienen pagados y se cierran entregándolos.
- **Las opciones de un pedido de plataforma son un árbol de cualquier profundidad** (el azúcar del
  bubble tea que viene dentro de un combo). La tarjeta por aceptar lo arma con `incomingLinesTree`,
  y al aceptar se reparte (`domain.SplitPlatformOptions`): lo **emparejado**, a cualquier
  profundidad, va a `order_line_modifiers` como en el mostrador (lo leen el ticket, las opciones
  vendidas y la salud de inventario); lo **sin pareja** va a la **nota** del renglón
  (`domain.PlatformLineNote`), que es lo que pintan «En preparación» y la comanda junto a las
  opciones. Una opción no se escribe en los dos lados: cocina la leería dos veces. Tres reglas:
  - **La opción entra con `price_delta` 0**: el precio del platillo que manda la plataforma ya la
    incluye, y con el precio del catálogo cualquier recálculo del renglón la cobraría dos veces.
    Por eso el ticket las imprime aunque el negocio apague «imprimir adicionales sin costo».
  - **El costo sí es copia**: el de la opción y el del renglón (platillo + opciones), como el
    mostrador. Hasta el 2026-12-10 el renglón de plataforma nacía con costo 0.
  - **El almacén no cambia**: lo descuenta el árbol completo al aceptar (`extrasEmparejados`);
    guardar la opción en el renglón no descuenta nada. Lo vigila
    `TestPairedPlatformOptionsReachTheLineWithoutChargingOrDepletingTwice`.
  La opción sin pareja no va a `order_line_modifiers` porque su `modifier_option_id` es not null; el
  árbol completo sigue en `platform_incoming_order_lines`, y pasarla después cuesta lo mismo.
- **El ticket y la comanda de un pedido que entró por API** llevan el número que el cliente ve en la
  app («Uber Eats · Pedido CBDAF»; el detalle del pedido trae `platformName` y `platformDisplayId`),
  y el ticket imprime la nota del renglón (opciones sin pareja e instrucción del cliente). En un
  pedido del POS la nota sigue sin ir al ticket del cliente: es para cocina. El folio largo
  (`platformOrderRef`) sigue fuera del papel.
  Hasta el 2026-12-10 el árbol guardaba punteros dentro de un slice que se realojaba: el primer
  platillo de cada pedido salía sin opciones y la anidada no llegaba a cocina.
- **Lo que pasa después de decidir** (pruebas reales contra el sandbox de Uber, 2026-12-10):
  - **Aceptar registra primero y le confirma a la plataforma al final, dentro de la misma
    transacción.** Antes se confirmaba primero: un pedido de $0 (regalo, 2x1) reventaba el check de
    `order_payments` y Uber quedaba con el pedido ACCEPTED mientras el POS lo dejaba pendiente y sin
    orden. Ahora lo que el POS no registra nunca se confirma, y si la plataforma no confirma la
    transacción se deshace. El costo: la transacción espera a la plataforma hasta
    `decisionTimeout` (10 s) con las existencias del pedido tomadas (`ponytail:` en `accept`). Un
    pedido de $0 nace sin pago (saldado).
  - **Un pedido aceptado que la plataforma cancela** (`orders.cancel` de Uber, `orderCancel` de
    DiDi) se cancela en el POS con devolución por el método de la plataforma, con el motivo
    «Cancelado en Uber Eats» / «Cancelado en DiDi»: sale del tablero, deja de ser venta (el neto del
    método queda en cero, sin tocar el efectivo) y lo que ya salió a cocina no repone inventario.
    Responde por la cancelación quien lo aceptó. Entregado o con entregas, no se aplica y queda el
    log `platform_cancel_not_applied`. Las tabletas reciben `order.updated` y
    `platform.order.cancelled`, que pinta un aviso con el número del cliente; nadie decide nada.
  - **El vencido no tiene estado propio**: Uber lo pasa a DENIED a los ~11.5 min y no manda aviso.
    Se deriva del plazo (`pendiente` con `decide_before` vencido) en la lista de no entregados, y un
    Aceptar tardío responde 409 `INCOMING_EXPIRED`; cancelado allá, `INCOMING_CANCELLED`; la
    plataforma que no confirma, `PLATFORM_DID_NOT_CONFIRM`. La tableta dice cada uno con sus
    palabras: antes un fallo del POS salía como «Uber Eats no lo confirmó».
  - **«Pedidos › Cerrados» lista lo que no se entregó** (`GET /orders/platform-not-delivered`,
    permiso de ver entregados, misma ventana): vencido, rechazado, cancelado antes de decidir y
    cancelado después de aceptarlo. La fila de una cancelación que llegó antes que su pedido no sale.
  - **Rechazar en el sandbox no cambia el estado del pedido en Uber**: `deny_pos_order` responde
    204 y `GET /v2/eats/order/{id}` sigue en CREATED hasta vencer. El cuerpo que mandamos
    (`reason.code` de la lista documentada y `reason.explanation`) coincide con la referencia, que
    dice que el rechazo «no necesariamente cancela el pedido de inmediato» porque la tienda podría
    aceptarlo en la tableta de Uber. No se puede saber si en producción pasa igual sin un pedido
    real; el POS ya lo da por rechazado y no hay aviso posterior que lo contradiga.
- **A un pedido que entró por la API de una plataforma no se le quitan ni se le pasan productos**
  (quitar, anular, quitar lo pendiente, pasar a otro pedido): responde «Este pedido lo cobró Uber
  Eats: no se le pueden quitar productos aquí…». Nace cobrado por la plataforma, y quitarle algo en
  el POS no cambia lo que ella cobró ni lo que deposita; antes respondía «Primero hay que devolver
  un pago», un pago que quien opera nunca registró. Vive en `loadPaymentGuard`, la validación que
  comparten los cuatro caminos. Un pedido de plataforma capturado a mano sigue como siempre.
- **Se retiran en una subida posterior**: `GET /orders/platform/pending`, `POST
  /orders/platform/{id}/accept` y los eventos `platform.order.received`/`platform.order.decided`.
  Siguen esta subida para las tabletas con el front anterior en caché; el front nuevo usa
  `/orders/incoming` y el evento `incoming.changed`.

## Cuadrar la cuenta con el portal (spec 100)

- **El total del portal se guarda** en la cuenta (`order_drafts.platform_portal_total`) y viaja al
  pedido (`orders.platform_portal_total`). La diferencia la calcula el servidor (`portalDifference`)
  y la pantalla con la misma cuenta.
- **Quién paga la promoción** (`discount_absorbed_by`: `store` | `platform`) solo vale con
  descuento: la base no lo exige (la API anterior a la 0131 baja el descuento sin conocer la
  columna), así que se lee con `domain.DiscountAbsorber`. **Nulo en un pedido de plataforma con
  descuento es «no se registró»**, no «la tienda»: nadie lo rellena desde `platform_settlements`.
- Un descuento puesto sin decir quién lo paga (el del ⋮ de la cuenta, `order_discount_set`) es de
  mostrador y limpia el absorbente.
- Corregir un precio desde «¿Por qué no cuadra?» es el mismo `platform_prices.capture` del lápiz y
  aplica a los pedidos siguientes; con la plataforma conectada (`platformSynced`) el renglón dice
  «Lo pone {plataforma}» y no se edita.

## DiDi Food por API (spec 105)

- **Prueba y producción son apps distintas, y cada despliegue habla con una.** `DIDI_ENV=sandbox`
  (app-dev: la app de prueba, que DiDi solo liga a tiendas de prueba) o `production` (la app «en
  directo» y la tienda real). Vacío = DiDi apagado: la fila no aparece en Plataformas. Al subir la
  spec 105 producción quedó **sin** `DIDI_ENV`; encender DiDi es poner `DIDI_ENV=production` en el
  `.env` de la VM y capturar las credenciales en pantalla.
- **El App Secret es también la llave de firma de los avisos** (`MD5(cuerpo crudo + secreto)` en
  `didi-header-sign`). Se guarda en `platform_webhook_keys` en la MISMA transacción que las
  credenciales; cambiar el secreto deja el anterior de secundaria (los avisos ya firmados siguen
  entrando) hasta «Retirar la anterior», que es lo único que muestra la fila «Pedidos de Didi».
- **El `app_shop_id` lo genera el POS** (`egb` + 24 hex, `external_store_id` de la conexión) y nadie
  lo teclea: con él se pide el enlace de autorización (*Get Authorization Web Page*) que abre el
  gerente de la tienda en DiDi. No es adivinable porque es lo único que identifica la tienda antes de
  verificar la firma. El enlace por grupos del portal de DiDi existe, pero el POS no lo usa.
- **El token de cada tienda NO se guarda en la base.** *Get Authtoken* es una lectura sin efectos;
  el cliente de DiDi lo guarda en memoria hasta 10 min antes de vencer, lo renueva con *Refresh*
  cuando DiDi dice que venció (10102) y nunca pide más de uno cada 30 s por tienda. Tras un reinicio
  cuesta una lectura. El `app_secret` viaja en el query string de esas llamadas: ningún error del
  paquete `internal/didi` lleva la URL.
- **El pedido se acepta solo, después de responder el aviso.** DiDi corta el aviso a los 6 s y
  cancela el pedido a los 5 min sin confirmar. El aviso guarda el pedido y responde `errno 0`; un
  proceso de fondo confirma ante DiDi y crea el pedido del POS, con reintentos a 0/5/15/30/60/120/180 s
  dentro de 4 min 30 s. Mientras no se logre, el pedido está en «por aceptar» y se puede aceptar o
  rechazar a mano. Un reinicio a media ventana NO retoma los reintentos: el pedido queda visible.
- **Responde por el pedido aceptado solo quien capturó las credenciales de DiDi**
  (`platform_credentials.updated_by`: `opened_by` y `decided_by`). La bitácora `order.created` lleva
  `autoAccepted: true`, escrita en la misma transacción: es lo que distingue después un pedido
  aceptado solo de uno aceptado en una tableta.
- **El dinero** (una regla, `domain.ParseDiDiOrder`): renglón = platillo con sus opciones
  (`total_price / amount`); descuento = `items_discount`; quién lo paga = suma de `shop_subside_price`
  contra `promo_discount` sin las promociones de envío (todo tienda → `store`, nada → `platform`,
  mixta → nulo, «no se registró»); envío solo si entrega la tienda; propina, cargo de servicio y
  envío de DiDi fuera del total. Efectivo: `shop_paid_money` (reparto de DiDi) o
  `customer_need_paying_money` (reparto de la tienda) con «Didi efectivo», el resto con «Didi en
  línea». **`shop_paid_money` llega en cero hasta que DiDi asigna repartidor**: entonces el efectivo
  es el total, como se capturaba a mano. Sin verificar con un pedido real.
- **Avisos**: la llave de deduplicación es tipo + pedido (+ `apply_id` o `delivery_status`); DiDi no
  manda id de evento. Un aviso que falló se reprocesa cuando DiDi lo reintenta (reclamo atómico en
  `ReclaimWebhookEvent`); antes de la 105 el reintento se confirmaba sin procesarse, también con Uber.
  Solicitudes de cancelación o reembolso, `orderFinish`, reparto y tipos nuevos se guardan crudos con
  desenlace `ignorado`. La tienda no debe activar en DiDi recibir solicitudes del cliente: así las
  resuelve DiDi y avisa con `orderCancel`.
- **Cancelación**: pendiente → cancelado; desconocida → fila `cancelado` sin datos (su `orderNew`
  tardío no se confirma); aceptado → pedido del POS cancelado con devolución, motivo «Cancelado en
  DiDi». Entregado, con entregas o efectivo sin caja abierta: no se aplica y queda el log
  `platform_cancel_not_applied` (hasta el 2026-12-10, `didi_cancel_not_applied`).
- **Probar en local**: `DIDI_ENV=sandbox` y `PLATFORM_ORDERS_SIMULATED=true` en el `deploy/.env` del
  worktree (DiDi simulado acepta cualquier credencial y da enlace y acceso de mentira), y
  `make didi-aviso-de-prueba secreto=… [tipo=orderCancel pedido=…] [efectivo=1]`.

## Precio por tienda (spec 107)

- **Dos tablas nuevas, no una llave nueva.** `platform_store_product_prices (connection_id,
  product_id)` y `platform_store_option_prices (connection_id, modifier_option_id)` las escribe
  solo la lectura del menú de esa tienda. La tabla por plataforma (`product_platform_prices`)
  quedó como precio capturado **a mano** (Rappi, o respaldo de una conectada); sus filas
  `source = 'platform'` las escribió la sincronía anterior, la versión nueva las ignora y **se borran
  en una subida posterior** (la versión anterior las lee durante el traslape).
- **La regla de la captura manual** (una sola función, `effectivePlatformPrices`, usada por el menú
  del POS y por el cobro): precio de la tienda activa de esa plataforma en la sucursal de precios; si
  varias tienen el producto, la dada de alta primero (menor `platform_connections.id`); si ninguna,
  el capturado a mano; si tampoco, el margen. El documento del menú no cambió de forma
  (`platformPrices`, `platformSynced`): «Lo pone {plataforma}» sale de `platformSynced`.
- **La sucursal de precios** es `pricing_branch_id(empresa)`: la elegida en la sesión, la única
  activa o la matriz; nunca truena (el menú es de toda la empresa). Con un selector de sucursal, el
  caché del menú tendrá que separarse por sucursal.
- **La captura a mano** se rechaza (409 `PLATFORM_PRICE_MANAGED`) si el precio efectivo viene de
  una tienda, y sus upserts ponen `source = 'manual'`: una fila vieja `platform` capturada encima
  pasa a ser manual.
- **El relleno de la 0140** copió cada precio `platform` viejo a la tienda que tenía ese producto
  emparejado para captura, solo si era UNA. Con dos tiendas candidatas no se copió (la fila vieja no
  dice de cuál era); la siguiente lectura de cada tienda lo pone.
- **La comparación de diferencias** de una tienda usa SU precio (tienda → manual → margen).
- **Deshacer o mover la pareja que daba el precio** borra el precio copiado de ese producto en esa
  tienda si ya ninguna pareja lo captura: si no, seguiría ganando con «lo pone la plataforma» un
  producto que la tienda ya no vende y bloquearía la captura a mano.
- Los pedidos que entran por API siguen cobrando lo que manda la plataforma; nada de esto los toca.
- Cambiar una tienda o sus precios sube la versión del catálogo (trigger de la 0093 en las tablas
  nuevas y en `platform_connections`).

## Liquidaciones en el módulo (spec 107)

- `GET /platform-settlements` (lista paginada) y `/platform-settlements/summary` comparten el MISMO
  predicado en `queries/settlements.sql`: plataforma, periodo, tienda opcional, no juntado, ni
  cancelado ni reembolsado. Se editan juntos.
- La tienda de un pedido es la de su pedido entrante; `platform_incoming_orders.order_id` NO es
  único, así que el filtro va con `exists` y el nombre con `distinct on`. Un pedido capturado a mano
  no tiene tienda: sale solo con «Todas», y por eso la suma de las tiendas puede no dar «Todas».
- Gate: «ver ventas», el mismo del resumen. Capturar sigue con su permiso y su hoja de siempre.

## El módulo en el riel (spec 107)

- Plataformas es módulo propio debajo de Menú con cuatro secciones (`/plataformas/resumen|menu|
  liquidaciones|conexion`); Emparejar (`/plataformas/:id/emparejar`) se marca dentro de Menú y
  precios. Cada sección se mide con su propio nombre (`uso.go` y `rutas-medidas.ts`).
- El botón del riel angosto bajó de 72 a 64 px para que los nueve módulos quepan a 1280×854.
- Sin logos de las plataformas: ninguna guía de marca pública lo permite a un integrador (revisado el
  2026-12-09); el distintivo es nombre e iniciales con el color de cada una (`marca.ts`).
- La interfaz del cliente no dice «Pruebas» ni distingue tiendas de prueba, y las fallas de avisos
  no se le muestran (van a la consola de staff).
- El timbre de pedido entrante suena con amplitud 0.97 (`AMPLITUD_MAXIMA`): el máximo sin recortar.
  Desde la spec 112 eso es el 100 % del volumen que elige la empresa (abajo).

## El sonido del aviso de pedido entrante (spec 112)

- Por empresa, en Ajustes → Negocio → «Aviso de pedidos» (`business.configure`): sonido base, el de
  cada plataforma con tienda conectada (nulo = el base), cada cuánto se repite (2–15 s) y volumen
  (25–100 %). Sin configurar suena el timbre de siempre, cada 2 s, al máximo.
- Los sonidos los genera `web/src/shared/entrantes/sounds.ts` (sin archivos de audio). Sus ids son
  dato guardado y la lista es la misma que `domain.IncomingSounds`: un sonido nuevo se agrega en los
  dos lados (lo vigila `sounds.test.ts`), nunca se renombra. La base no valida el id a propósito.
- Con pendientes de plataformas cuyo sonido difiere suena el base; nunca dos sonidos a la vez.
- La tableta toma un ajuste nuevo en el siguiente sondeo de 15 s; sin respuesta suena el timbre.
## El registro de avisos y la regla de ambiente (spec 106)

- **Cada petición a la puerta pública queda en `platform_webhook_deliveries`**, aceptada o
  rechazada: resultado, razón, encabezados permitidos (`X-Environment`, `Content-Type`,
  `User-Agent`, si traía firma), tamaño y cuerpo. Se lee en la consola de staff (Avisos). El POS no
  tiene pantalla ni endpoint para esto. Se escribe **después** de responder: una base lenta no
  retrasa la respuesta a la plataforma, y un fallo del registro no la cambia.
- **Lo crudo no se poda**, tampoco aquí (regla del 2026-10-22, ratificada el 2026-12-09). Lo que sí
  tiene topes es lo no autenticado: 8 KB de cuerpo y cupos por minuto y por día; el excedente se
  cuenta en el log como `webhook_audit_dropped`. Si ese conteo aparece, alguien barre la puerta.
- **La firma se verifica antes que el ambiente.** Con la firma válida:

  | Este sistema (`UBER_EATS_ENV`) | `X-Environment` recibido | Qué pasa |
  |---|---|---|
  | cualquiera | ausente o el propio | se procesa |
  | `production` | `sandbox` | 400, sin pedido ni evento guardado, correo |
  | `production` | otro | se procesa y sale correo de «ambiente desconocido» |
  | `sandbox` | otro (incluido `production`) | se procesa y sale correo |
  | vacío | — | la puerta de Uber responde 404 |

  El encabezado no va firmado: la regla protege de un mal enrutamiento, no de un atacante. Que una
  tienda de prueba de Uber nunca se conecte en producción es la barrera real.
- **`X-Environment` no distingue ambientes en Uber** (medido el 2026-12-10): el sandbox lo manda
  como `production`, igual que producción. Por eso no se puede agregar «ese valor» a la lista de
  rechazo de producción: rechazaría también los avisos reales. La regla de la tabla queda como
  aviso de mal enrutamiento y no como barrera; la barrera real sigue siendo que una tienda de
  prueba de Uber nunca se conecta en producción.
- **El sandbox de Uber entrega `resource_href` con el host de producción** (`api.uber.com`),
  aunque el aviso sea suyo y venga firmado. Ahí el token del sandbox da 401; el mismo pedido en
  `test-api.uber.com` da 200. Seguir la liga tal cual dejó un pedido real de la tienda de prueba
  en 502 en los 11 reintentos. `ligaDeLaPlataforma` ([pedidos.go](../../server/internal/uber/pedidos.go))
  reescribe al host configurado solo en sandbox y solo si el host es exactamente `api.uber.com` con
  https, sin puerto ni credenciales; cualquier otro host se rechaza (SSRF). En producción no cambia.
- **Un aviso que falla responde 5xx para que la plataforma reintente, y su cuerpo NO va al journal**
  (antes sí: el registro de peticiones vuelca los cuerpos de los 5xx, y cada reintento escribía el
  nombre del cliente de DiDi). El cuerpo vive en el registro.

## Aviso de «listo» y seguimiento del repartidor (spec 109)

- **Qué dispara el «listo»**: que el pedido del POS de un pedido aceptado por API llegue a `lista` o
  `entregada` (hoy, «Entregar todo» o el último producto). No hay botón nuevo. Lo pide un **barrido**
  del proceso de fondo (`PlatformFulfillmentService`, cada 10 s por empresa) y no cada camino de
  entrega: así lo cubre cualquier camino que cierre el pedido, también la API anterior durante una
  subida. Solo mira lo cerrado en los **últimos 15 min**: al subir, los pedidos históricos no reciben
  un «listo» tardío.
- **La ruta de Uber** es `POST /v1/delivery/order/{id}/ready`, sin cuerpo (medida en el sandbox el
  2026-12-10; no está en la referencia pública). Es la tercera escritura de la lista blanca del
  transporte, con **forma exacta** (`rutaDeListo`), no sufijo.
- **Una sola vez**: `ready_state is null` dentro del update que lo pide; el reclamo es un lote de 5
  con `= any(array(… for update skip locked))` (con `in (select …)` el planificador podía
  re-ejecutar la subconsulta por fila y reclamar todo) y la condición repetida afuera, suma el intento y corre
  `ready_next_at` 60 s como candado; el desenlace se escribe con **cerco** sobre ese valor. Sin el
  cerco, una llamada lenta que perdió el candado pisaba el `sent` de otro proceso con un `failed` y
  mandaba un correo falso (lo atrapó `TestASlowCallThatLostTheLeaseDoesNotOverwriteTheOutcome`).
- **Reintentos** 15 s, 30 s, 1, 2, 5 y 10 min; se rinde a los 8 intentos o a las 2 h, y de inmediato
  con un 400/404/422 (un 409 se toma como «ya estaba listo», sin verificar). Un aviso cuyo pedido
  se canceló se cierra como `cancelled` para que no tape la fila. Al rendirse, correo por el notifier de la spec 070; quien opera no ve nada.
  DiDi responde «no aplica» (`unsupported`), sin correo: enchufarlo es implementar `MarkReady` y
  `FetchTracking` en su adaptador.
- **Seguimiento**: `GET /v2/eats/order/{id}` como máximo una vez por minuto por pedido aceptado, con
  su pedido del POS vivo, hasta 3 h después de recibido. Uber no documenta su límite de consultas;
  los cambios del repartidor los avisa solo si la tienda tiene prendido `delivery.state_changed`
  (spec 111, abajo), y la consulta sigue de respaldo. Se guarda el último estado (`delivery_state`, en vocabulario del
  POS), nombre y vehículo del repartidor, hora estimada y `delivery_state_at` (cuándo cambió: con
  `ready_sent_at` deja medir cuánto espera una bolsa lista). Una falla de la plataforma conserva el
  último estado. Teléfono, foto y placa no se guardan.
- **Un pedido aceptado que la plataforma cancela queda `aceptado` en `platform_incoming_orders`**:
  `CancelIncomingOrder` solo toca `pendiente`. Lo que cambia es `orders.status`, y por eso el aviso y
  el seguimiento miran el pedido del POS.
- **Aceptado aquí, DENIED o CANCELED allá, sin aviso** (medido el 2026-12-10: 28 de 35 pedidos
  aceptados de la tienda de prueba; uno CANCELED con el pedido ya entregado). La consulta lo detecta,
  guarda `platform_cancelled_at`, manda un correo una vez y deja de consultar; **no** cancela el
  pedido del POS ni mueve cobro o inventario. La tarjeta dice «Uber Eats lo marca como cancelado» y
  «Cerrados» lleva la etiqueta roja. Que sea cosa del sandbox es hipótesis no verificada.
- **Datos personales**: el nombre del repartidor vive en `platform_incoming_orders`, que el respaldo
  anónimo trunca entera; sí viaja en el respaldo nocturno de producción, como el del cliente. Ningún
  log del proceso lleva nombre, vehículo ni cuerpo de la respuesta
  (`TestFulfillmentLogsCarryNoPersonalData`).
- **No verificado en el sandbox**: el efecto del «listo» en la app del cliente y los estados reales
  del repartidor (el sandbox no asigna repartidor). El intérprete sigue la referencia pública v2.

## Aviso de entrega de Uber (spec 111)

- **`delivery.state_changed` llega sin tienda** (medido el 2026-12-10 en la tienda de prueba, con
  `webhooks_config.delivery_status_webhooks.is_enabled`): `meta.store_id` nulo,
  `meta.external_order_id` vacío, y solo `meta.order_id` (el id de Uber del pedido, el
  `external_order_id` de `platform_incoming_orders`), `meta.status` y `meta.courier_trip_id`. El
  POS lo rechazaba con 400. La referencia pone `store_id` en su ejemplo, pero el esquema solo dice
  `meta: object`.
- **Con tienda, el camino de siempre; sin tienda, por el pedido.** La vista
  `order_notice_candidates` (0145, dueña `gatobobah_webhook`, como `candidatas_del_aviso`) da
  (conexión, empresa) del pedido sin empresa fijada; la llave se lee después con el tenant fijado y
  la firma decide igual. El rol del webhook solo tiene `select` sobre tres columnas de
  `platform_incoming_orders`: el nombre del cliente y el detalle crudo quedan fuera.
- **Pedido desconocido = firma inválida** (401, sin escribir nada), a propósito: distinguirlos diría
  qué pedidos existen, y el caso real es la carrera con un `orders.notification` que se está
  reintentando, que el reintento de Uber resuelve. Con una sola aplicación de Uber, dos empresas
  tienen la misma llave: por tienda sería ambiguo; por pedido no, porque el pedido es de una sola.
  Queda el mismo residuo de temporización que el camino por tienda (con un pedido real se descifra
  la llave y se calcula el HMAC); exige adivinar un UUID de Uber y se acepta.
- **El estado se traduce con el mismo mapeo que la consulta** (`domain.UberDeliveryState`) y se
  guarda solo si cambió y si `event_time` no es más viejo que `delivery_state_at` (en el `where`,
  para que la consulta de cada minuto no se cuele). Un `event_time` en el futuro vale la hora de
  recepción, igual que uno ausente o que no sea número. Un estado desconocido se confirma sin tocar nada. El aviso no trae repartidor ni hora
  estimada: eso lo sigue llenando la consulta, que no se apaga.
- **Avisos de tienda** (`store.provisioned`, `store.deprovisioned`, `store.status.changed`; medido el
  2026-12-10): la tienda viene en la RAÍZ (`store_id`), no en `meta`, y **no trae `event_id`**. Se
  resuelven con esa tienda y la misma firma; la llave de idempotencia es `sha256:` + el SHA-256 del
  cuerpo crudo (el mismo aviso reintentado es uno solo). Solo estos tipos: un pedido sin `event_id`
  sigue rechazado. El POS no hace nada más con ellos: autentican, quedan registrados y se confirman 200.

## Pedidos de Uber completos: cancelar, alergias y pedido fallido (spec 114)

Lo que exige Uber para verificar la integración («Quality & Performance Standards»).

- **Cancelar hacia Uber un pedido aceptado.** `POST /orders/{id}/cancel` de un pedido que entró
  por la API de Uber exige `platformReason` (seis llaves propias que se traducen a los códigos de
  Cancel Order v1; `other` con detalle de 3 a 180 caracteres). La cancelación de siempre
  (`CancelarConDevolucion`) corre en su transacción y **al final**, todavía dentro de ella, se le
  avisa a Uber (`CancelacionCmd.BeforeCommit`). Si Uber no confirma, se deshace y el pedido queda
  como estaba: 409 `PLATFORM_DID_NOT_CONFIRM`, o `PLATFORM_CANCEL_REFUSED` si Uber responde 404 (allá
  ya terminó). Lo que el POS no cancela (entregado, con entregas) falla antes de llamar a Uber.
  - El aviso `orders.cancel`/`orders.failure` que Uber manda después encuentra el pedido ya
    cancelado y no hace nada: sin segunda devolución ni aviso a la tableta.
  - Hueco aceptado (`ponytail:` en `CancelPOSOrder`): si Uber confirma y el commit falla, el pedido
    sigue vivo aquí hasta que llega ese aviso de Uber.
  - La ruta va en la lista blanca como forma exacta (`^/v1/eats/orders/[^/]+/cancel$`).
  - DiDi por API se sigue cancelando solo en el POS.
  - Cancelar un pedido de Uber desde la pantalla de venta o la de turno responde «cancélalo desde
    Pedidos para elegir el motivo»: solo la hoja del tablero ofrece los motivos.
- **Alergias e instrucciones de la orden** (migración 0148). Se leen de `special_requests.allergy`
  por renglón (platillo u opción; objeto o arreglo) y de `cart.special_instructions`. Se guardan ya
  escritas para cocina («Sin: lácteos, cacahuate · «…»») en `platform_incoming_order_lines.allergy`
  y `platform_incoming_orders.special_instructions`, y al aceptar se copian a `order_lines.allergy`
  (platillo y opciones juntos) y `orders.notes`. Partir la cuenta copia la alergia.
  - **Lo que no se puede pasar completo se rechaza solo** con `SPECIAL_INSTRUCTIONS`: forma
    desconocida, «otro» sin texto, alérgeno sin tipo, alergia de más de 1000 caracteres (4000 con
    las opciones) o instrucciones de más de 1000. **Una alergia nunca se recorta.** El rechazo se
    guarda (`rechazado`, `deny_reason = special_instructions`, responde quien capturó el acceso de
    Uber) en la misma transacción que el pedido y se le avisa a Uber al final: si Uber no confirma,
    no queda fila y el aviso responde error. Nunca suena en la tableta. Log
    `platform_order_auto_rejected`, sin detalle.
  - La alergia es dato de salud: no va a logs y el respaldo anónimo la borra.
  - **Un campo nuevo del pedido entrante pasa por DOS traducciones**: `Pendientes`
    (`PedidoPendiente`) y la forma común `domain.IncomingOrder` (`IncomingOrdersService.Pending`),
    que es la que sirve `GET /orders/incoming`. La prueba con usuario nuevo encontró la alergia en la
    base y ausente en la tarjeta porque solo se movió la primera; lo cubre
    `TestAllergiesReachTheCardTheBoardAndTheKitchen`.
  - En el traslape de una subida, un aviso que atiende la API anterior guarda el pedido sin
    alergia. Mientras Uber no encienda las alergias en la tienda no llegan.
- **`orders.failure` y webhooks_version 1.0.0.** Con 1.0.0 Uber manda `orders.failure` en vez de
  `orders.cancel` (se tratan igual), agrega `orders.scheduled.notification` (entra como pedido
  nuevo) y cambia la liga del detalle a `/v1/delivery/order/{id}`, cuya forma el POS no interpreta:
  el cliente la lee como `/v2/eats/order/{id}` en el mismo host (mismo id; `ponytail:` en
  `v2OrderLink`). `delivery.state_changed` no cambia.
- **La hora de un pedido programado** (migración 0149). Uber lo manda con `orders.notification`, igual
  que uno normal (medido el 2026-12-30), y la forma v2 no trae la hora: solo está en
  `GET /v1/delivery/order/{id}` → `scheduled_order_target_delivery_time_range`, y Uber deja de mandarla
  cuando el pedido se completa. Por eso cada pedido hace una segunda lectura (`FetchSchedule`, 4 s
  como máximo) y se guarda en `platform_incoming_orders.scheduled_from/_to`. Si la lectura falla, el pedido
  entra sin hora y queda `platform_order_schedule_unread` en el log. Es la hora de ENTREGA al
  cliente, no la de empezar a preparar.
- **Qué se enciende en Uber, y lo hace una persona en la tienda de prueba**: `webhooks_version`
  1.0.0 (`PATCH /pos_data`) y pedirle a Uber que encienda las alergias. Después: un pedido con
  alergia y una cancelación desde el POS.

## Estado de la tienda de Uber Eats (spec 115)

- **Las tres capacidades que Uber revisa para verificar la integración**: leer el estado
  (`GET /v1/delivery/store/{id}/status`), pausar o reabrir (`POST …/update-store-status`) y el tiempo
  de preparación (`POST …/update-store-prep-time`, que se lee de `GET /v1/delivery/store/{id}` en
  `prep_times.default_value`). Las dos escrituras son formas exactas en
  [solo_lectura.go](../../server/internal/uber/solo_lectura.go) (`exactWriteRoute`, que rechaza `.` y
  `..`); los datos de la tienda, su reparto propio y sus días festivos siguen cerrados.
- **Las escrituras de tienda van con su PROPIO token** (`storeWriteScope`:
  `eats.store eats.store.status.write`, cacheado aparte del de lectura). Medido en app-dev el
  2026-12-11: pausar con el token de lectura (`eats.store eats.order eats.report`) da 401/403, aunque la
  referencia de *Set Store Status* diga `eats.store`. No va en el token de lectura porque Uber niega el
  token ENTERO si se pide un scope que la app no tiene: una app sin `eats.store.status.write` se
  quedaría sin pedidos ni menú. Así, solo fallan pausar, reabrir y preparación, con «La app de Uber
  Eats no tiene permiso…». La app de producción necesita ese scope aprobado por Uber.
- **El detalle de la tienda viene dentro de `store`** (`{"store":{"prep_times":{"default_value":900}}}`,
  medido en el sandbox), no plano como el ejemplo de la referencia; se leen las dos formas. Si esa
  lectura falla, el estado se muestra igual y queda el log `platform_store_prep_time_unavailable`.
- **El estado no se guarda**: vive en Uber. El servidor reusa la última lectura de cada tienda 15 s
  (en memoria del proceso; con varias réplicas cada una pregunta) y la descarta al escribir y con el
  aviso `store.status.changed`, que es «delgado» (no trae el estado). Las tabletas preguntan cada
  45 s y al oír `platform.store.status_changed` por /events: peor caso sin aviso, un minuto.
- **Pausar siempre lleva hora de regreso** (Uber lo exige): 15 min, 30 min, 1 h, 2 h o «resto del
  día» (23:59 del negocio, con piso de 15 min). Se manda en UTC con el motivo fijo «Paused from POS».
- **Solo se reabre una pausa** de la tienda o del POS. Fuera de horario, pausada por Uber u oculta por
  soporte no ofrece botón; con `offline_reason_metadata = INCIDENT_DETECTED_ON_ORDER_MANAGEMENT_APPLICATION`
  tampoco, y si se intenta Uber responde 400 «…outage…» → 409 `STORE_REOPEN_BLOCKED`.
- **Bitácora en la misma transacción que la llamada a Uber**: si Uber no confirma, no queda renglón.
  Acciones `platform_store.paused|reopened|prep_time_changed` sobre `platform_connection`.
- **Permisos**: ver el estado, cualquiera con sesión (la franja de pausa es para todos); pausar y
  reabrir, `platforms.store_pause` (0147: admin, gerente y cajero por herencia); el tiempo de
  preparación, `platforms.configure`.
- **Dónde**: botón en el encabezado de Pedidos y franja arriba de «En curso» mientras haya pausa
  (maqueta C), y el mismo bloque en Plataformas › Resumen.
- **Probar en local**: con `PLATFORM_ORDERS_SIMULATED=true` el estado vive en memoria (abierta,
  15 min) y las acciones lo cambian sin hablar con Uber.
- **Lo que falta probar en la tienda de prueba de Uber**: pausar 15 min y ver en Uber Eats Orders que
  los pedidos quedan pausados; reabrir; cambiar el tiempo de preparación; que llegue
  `store.status.changed` (pide `eats.store.status.notification`) y refresque la tableta; y qué
  responde Uber si falta el scope de escritura.

## Conectar la tienda de Uber desde el POS (spec 116)

Las cuatro operaciones de *Integration Configuration* que Uber exige para producción: conectar
(*Activate*), consultar (*Retrieve*), cambiar (*Update*) y desconectar (*Remove*).

- **Conectar es OAuth `authorization_code` con `eats.pos_provisioning` y PKCE S256.** «Conectar una
  tienda desde Uber Eats» (Plataformas › Conexión, con `platforms.credentials` y el acceso a la app
  capturado) manda a la persona dueña a iniciar sesión en Uber. Uber regresa a
  `APP_BASE_URL + /plataformas/uber/regreso`, una **pantalla** del POS (no una ruta de la API: la
  cookie de sesión es `SameSite=Strict` y en la navegación desde uber.com no viaja). La pantalla manda
  solo `code`, `state` y `error` a `POST /admin/platform-menus/uber/connect/return`.
- **La liga de regreso se registra EXACTA en el portal de Uber**, una por app:
  `https://app-dev.elgatobobah.com/plataformas/uber/regreso` en la de prueba y
  `https://app.elgatobobah.com/plataformas/uber/regreso` en la de producción. Si cambia `APP_BASE_URL`,
  cambia la liga. La URL de política de privacidad no existe en el producto: la publica el dueño
  fuera de este repositorio.
- **El `state` y el verificador PKCE viven en memoria del proceso**, 10 min, ligados a empresa y
  usuario; el `state` se consume antes de canjear. Un regreso ajeno no consume el state del dueño. El
  token de la persona también vive solo en memoria (10 min) y nunca va a la base, a un log ni al
  navegador. Una subida a media conexión pide empezar de nuevo.
- **Al conectar** se manda `is_order_manager: true`, `require_manual_acceptance: false`,
  `integrator_store_id = egb-<id de conexión>`, `integrator_brand_id = egb-c<empresa>` y
  `webhooks_config` con `webhooks_version` 1.0.0 y avisos de entrega encendidos. **Recibir pedidos no
  se enciende solo**: el interruptor «Recibir pedidos en el POS» (`integration_enabled`) lo prende,
  como pide la guía de lanzamiento de Uber. La conexión del POS se da de alta (o se reactiva, con su
  sucursal, parejas y precios) con un `insert … on conflict` en la misma transacción que la llamada:
  si Uber no confirma, no queda tienda ni bitácora. Una tienda activa en **otro negocio** se rechaza
  (`candidatas_del_aviso`): con la misma tienda en dos, sus avisos quedan ambiguos y no entran en
  ninguno.
- **Cambiar lee antes**: el `PATCH` reemplaza `webhooks_config` completo, así que se manda tal cual se
  leyó, cambiando solo `delivery_status_webhooks.is_enabled`. Leer, cambiar y desconectar van con el
  token de lectura de la app (`eats.store`).
- **Desconectar**: se apaga la conexión y se cuentan los pedidos por aceptar en la misma
  transacción (con alguno, 409 y no se habla con Uber); luego `DELETE pos_data`; si Uber falla se
  vuelve a encender. Un 404 de Uber (ya no estaba) se toma como desconectada. La tienda queda
  inactiva con su emparejamiento; los pedidos ya aceptados siguen en el POS y su «listo» a Uber
  puede fallar y rendirse. Una tienda de Uber activa ya **no se «quita»**: primero se desconecta.
- **La tienda de prueba de Uber no se desconecta, ni para probar el botón, sin OK del dueño**
  (decidido el 2026-12-29). Se hizo a propósito el 2026-12-11 y no se pudo reconectar: Uber solo deja
  integrar a quien es administrador o gerente de la tienda (403 `user_not_allowed`), y ese rol lo tuvo
  que dar soporte. «Desconectar» se prueba en local, con Uber simulado.
- **Lista blanca**: `POST|PATCH|DELETE ^/v1/eats/stores/[^/]+/pos_data$` sin `.` ni `..`; nada más.
- **Bitácora**: `platform_store.connected|integration_changed|disconnected` sobre `platform_connection`.
- **Probar en local**: `UBER_EATS_ENV=sandbox` y `PLATFORM_ORDERS_SIMULATED=true`. Uber queda
  simulado entero (acepta cualquier credencial, la liga de autorización regresa directo a la
  pantalla con dos tiendas de prueba): nada de lo local habla con Uber.
- **No verificado contra Uber**: que acepte PKCE, que permita `DELETE pos_data` con el token de la
  app (la guía lo pone en la lista del token de la persona), y la llegada real desde uber.com con la
  cookie `Strict`.

## El menú de Uber Eats desde el POS (spec 123)

- **Quién maneja el menú es de cada tienda** (`platform_connections.menu_manager`: `platform`, por
  omisión, o `pos`). Con `platform` nada cambia: el precio se copia en cada lectura y el POS no escribe.
  Regresar a Uber Eats descarta los cambios sin subir y reactiva lo que agotó el POS.
- **El `PUT` reemplaza el menú completo y allá no se deshace.** Se edita el JSON que dio Uber, no una
  estructura de Go: lo que el POS no conoce (horarios, fotos, grupos, campos nuevos) viaja igual y los
  ids publicados no cambian. El menú vigente se guarda en `platform_menu_uploads` antes de mandar; esa
  fila es lo único que permite volver atrás, por eso una tienda con subidas no se borra.
- **Confirmar lleva la huella de lo revisado.** Antes del `PUT` se relee y se rearma; si el menú, los
  cambios o la última subida ya no son los revisados, `MENU_REVIEW_STALE` y se revisa otra vez. Una sola
  subida abierta por tienda (índice único parcial).
- **Sin respuesta de Uber la subida queda `unconfirmed`**, nunca «subida»: se comprueba leyendo el menú.
  Mientras siga abierta no se ofrece otra. Un proceso que muere a media subida cae en lo mismo.
- **El agotado sigue al «se acabó»**: un barrido cada 10 s compara lo que debería estar agotado
  (reportes, vender sin existencia, lo marcado a mano) con lo que el POS ya agotó, y manda solo la
  diferencia por la ruta del artículo. Lo que alguien agotó en Uber no se toca: solo se reactiva lo que
  agotó el POS. Si falla se reintenta cada vez más espaciado y, si persiste, avisa.
- **La ruta del artículo da 404 si el menú nunca se subió por la API** (documentado por Uber): en una
  tienda recién pasada al POS, los agotados empiezan a llegar después de la primera subida.
- **Lista blanca**: `PUT …/menus` y `POST …/menus/items/{id}`, exactas; otra escritura no sale del
  transporte (`internal/uber/solo_lectura.go`).
- **Nunca en la tienda real desde el ambiente de pruebas**: `test-api.uber.com` devuelve ahí el menú de
  verdad. Se prueba con Uber simulado en local y, ya desplegado, solo con la tienda de prueba.
- **En local** (`PLATFORM_ORDERS_SIMULATED=true`) el menú simulado vive en memoria y se pierde al
  reiniciar la API.
