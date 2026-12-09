# Research: Conector de DiDi Food

Fuente: documentación de DiDi (pública con la cabecera de origen del portal, declarada confidencial
por DiDi: se cita por nombre de sección y no se copia) y lo medido en el portal
(`~/gatobobah-datos/didi-hallazgos.md`, fuera del repositorio).

## R1. Sin migración: qué se guarda y dónde

- **Decision**: no hay migración. Las credenciales van en `platform_credentials` (`client_id` = App
  ID, `client_secret_encrypted` = App Secret), la llave de firma de los avisos en
  `platform_webhook_keys` (= el mismo App Secret, guardado al capturar las credenciales), la tienda en
  `platform_connections` con `external_store_id` = el `app_shop_id` que genera el POS, y los avisos y
  pedidos en `platform_webhook_events` / `platform_incoming_orders` / `platform_incoming_order_lines`
  como los de Uber. El token de cada tienda NO se guarda: vive en memoria del cliente de DiDi.
- **Rationale**: *Get Authtoken* es una lectura sin efectos («will not generate a new token») que
  devuelve el token vigente y su vencimiento a partir de App ID + App Secret + `app_shop_id`, que ya
  están guardados. Persistir el token agrega un segundo secreto en reposo, una columna cifrada que
  clasificar para el respaldo anónimo y una migración, sin comprar nada: tras un reinicio cuesta una
  lectura por tienda, dentro del límite de 1 cada 30 s. El encargo lo pedía guardado; se resuelve así
  con la mejor recomendación y queda escrito aquí.
- **Alternatives**: columnas `auth_token_encrypted`/`auth_token_expires_at` en
  `platform_connections` (rechazada por lo de arriba); tabla propia de tokens (más aún).
- **Puerta del principio VIII**: ninguna se cierra. ¿Se puede agregar después al mismo costo? Sí: si
  algún día hace falta el token en la base, es una columna que se llena desde la API, sin hecho
  perdido. El pedido crudo (`raw_body`, `raw_detail`) se conserva completo, así que promociones,
  quién las pagó y efectivo se pueden reconstruir siempre (puerta «Promociones de plataforma»
  abierta).

## R2. Prueba y producción separadas

- **Decision**: variable `DIDI_ENV` (`sandbox` | `production` | vacía = DiDi apagado), igual que
  `UBER_EATS_ENV`. app-dev usa la app de prueba con tiendas de prueba; producción, la app «en
  directo» con la tienda real. Cada despliegue tiene su base, así que las credenciales y tiendas de
  un ambiente nunca se mezclan con las del otro. La pantalla dice de cuál app copiar.
- **Rationale**: DiDi: «Sólo las aplicaciones en el mismo entorno pueden asociarse con una tienda»
  (medido en el portal 2026-12-08). El host de la API es el mismo para las dos apps; lo que cambia es
  la app.
- **Consecuencia**: en producción `DIDI_ENV` queda vacío al subir: DiDi no aparece y no se conecta
  nada. Encenderlo es poner `DIDI_ENV=production` en el `.env` de la VM y capturar las credenciales:
  lo hace el dueño cuando DiDi apruebe.
- `PLATFORM_ORDERS_SIMULATED` sigue solo en desarrollo y tampoco arranca con `DIDI_ENV=production`.

## R3. Aceptar solo: quién queda como responsable

- **Decision**: el pedido aceptado solo se crea con `opened_by` y `decided_by` = la persona que
  capturó las credenciales de DiDi (`platform_credentials.updated_by`); la bitácora nombra a DiDi
  como autor (`ActorPlatform`), igual que hoy.
- **Rationale**: la constitución pide que un pedido de plataforma se acepte y salga a cocina sin
  preguntar, y que lo decidible se decida al configurar. Quien configuró DiDi decidió que sus pedidos
  se aceptan solos; esa persona responde. Inventar un usuario de sistema ya se rechazó (0073), y
  volver nullable `orders.opened_by` rompería joins que hoy son internos.
- **Alternatives**: usuario de sistema (rechazado en 0073); dejarlo para la tableta como Uber
  (contradice el encargo y la ventana de 5 min).

## R4. Confirmar fuera de la respuesta, con reintentos

- **Decision**: el webhook guarda y responde `errno 0`; luego un proceso de fondo del servicio
  (`AutoAccept`) confirma ante DiDi y crea el pedido. Reintenta a los 0, 5, 15, 30, 60, 120 y 180 s
  y termina cuando acepta, cuando el pedido ya no está pendiente (otra tableta, cancelación) o cuando
  pasa su `decide_before` (5 min menos 30 s de margen). Tiene contexto propio con plazo y un
  `WaitGroup` que el apagado espera (como la lectura de menú). Mientras sigue pendiente, se ve en
  «pedidos por aceptar» y quien opera puede aceptarlo o rechazarlo con el flujo de siempre.
- **Rationale**: confirmar llama a DiDi (y quizá pide token): no cabe con seguridad en 6 s. Un
  reinicio a media ventana deja el pedido visible y aceptable a mano; el barrido entre empresas tras
  un reinicio exigiría leer sin empresa fijada (una vista nueva) y no se justifica hoy.
- **Alternatives**: confirmar dentro del webhook (riesgo de pasar los 6 s); cola persistente
  (YAGNI).

## R5. Deduplicación y reintento de un aviso que falló

- **Decision**: llave del aviso = `tipo:order_id`, más `:apply_id` o `:delivery_status` cuando el
  tipo los trae; sin `order_id`, `tipo:` + SHA-256 del cuerpo. Si el aviso ya existe y su desenlace
  es `fallido` (o quedó sin cerrar), se vuelve a procesar; si quedó `procesado`/`ignorado`, se
  confirma sin tocar nada.
- **Defecto encontrado en el camino de Uber**: hoy un aviso que falla (detalle de Uber caído)
  responde 502 para que la plataforma reintente, pero el reintento choca con el `on conflict do
  nothing` y se confirma como «ya procesado»: el pedido se pierde con un 200. El reintento de un
  aviso fallido se arregla en el mismo punto para las dos plataformas, con su test de regresión.
- **Rationale**: DiDi no manda identificador de evento; el par tipo+pedido es lo único estable, y
  `orderCancelApply` se repite 6 veces con el mismo `apply_id`.

## R6. Clasificación del dinero (una regla en `domain`)

- Renglón: `sku_price` del platillo (centavos → pesos, 2 decimales), cantidad `amount`; las opciones
  (`sub_item_list`) son renglones hijos con su `sku_price` y cantidad por unidad del platillo.
- Subtotal = `order_price` (suma de `total_price` sin promoción). Si no cuadra con la suma de
  renglones, manda la suma de renglones (es lo que cobra el ticket) y se registra el desvío en log.
- Descuento = `items_discount` (promoción de platillos que vio el cliente; excluye envío).
- Quién paga: suma de `shop_subside_price` de `promotions` contra la suma de `promo_discount` de los
  renglones: todo tienda → `store`; nada tienda → `platform`; mixto → sin registrar (nulo = «no se
  registró», lectura de `domain.DiscountAbsorber`).
- Envío: solo cuando entrega la tienda (`delivery_type` 2) entra `delivery_price` como
  `delivery_fee` y dentro del total. Con reparto de DiDi el envío es de DiDi.
- Total = subtotal − descuento + envío de la tienda. Excluidos y declarados: propina
  (`total_tip_money`), cargo de servicio, pedido mínimo y recargo, que quedan en el crudo.
- Efectivo (`pay_type` 2): reparto de DiDi → lo que paga el repartidor (`shop_paid_money`); reparto
  de la tienda → `customer_need_paying_money`. Si llega en cero, el total (como se captura hoy a mano;
  DiDi lo llena al asignar repartidor). Si excede el total, se acota al total y se registra en log.
  Pago en efectivo con el método «Didi efectivo»; el resto del total con «Didi en línea». Cada peso
  en un solo método.
- Se usa `decimal` con redondeo a 2 decimales, el mismo tipo de las columnas de destino (como el
  pedido de Uber); `domain.Round2` es la versión `float64` de la misma regla.

## R7. Cancelación desde DiDi

- Pendiente → `cancelado` (como Uber). Desconocido → fila `cancelado` sin datos (la 0073 ya lo
  permite); el `orderNew` tardío choca con el único del folio y no se confirma. Aceptado → se cancela
  el pedido del POS con `CancelarConDevolucion` (devuelve lo cobrado por cada método), motivo
  «Cancelado en DiDi», responsable el mismo de R3. La fila entrante se queda `aceptado` (el check de
  la 0073 no permite `cancelado` con quien decidió).
- Si el POS no lo puede cancelar (entregado, entregas parciales, efectivo sin turno) → el aviso queda
  `procesado`, el pedido intacto y el log `didi_cancel_not_applied` con la razón. Un error de base u
  otro transitorio deja el aviso `fallido` y responde con `errno` distinto de 0 para que DiDi reintente.
- El motivo detallado no viene en `orderCancel`: el texto es fijo.

## R8. Forma del cuerpo

- JSON por omisión; `data` puede ser objeto o texto con JSON (*Webhooks*: «json or string»). La
  documentación menciona un formato de formulario configurable (*Before Start Coding*, «The body
  format (form/json) of order inject»): si el `Content-Type` es `application/x-www-form-urlencoded`
  se leen los mismos campos del formulario. La firma siempre sobre los bytes crudos.
- Los números de 64 bits se leen con `json.Number`/texto y se validan como entero decimal sin signo.

## R9. Interfaz de decisión con la tienda

- `DecisorDePedidos.AceptarPedido` y `RechazarPedido` reciben además la tienda (`external_store_id`):
  DiDi necesita el token de ESA tienda. El cliente de Uber la ignora. `GetIncomingOrder` agrega el
  `external_store_id`.

## R10. Emparejamiento

- El cliente de DiDi implementa `LeerMenu` con *Get Store Menu Details* (GET `v3/item/item/list`):
  platillos y opciones con `app_item_id`, que es el mismo id que traen los renglones del pedido. Así
  la pantalla de emparejar de siempre sirve para DiDi. `ListarTiendas` no aplica (la tienda se liga
  con el enlace): responde lista vacía.

## R11. Token y límites

- En el cliente (uno por empresa, ya cacheado por `PlatformCredentialsService`): token por tienda en
  memoria hasta 10 min antes de su vencimiento. Si falta o venció: *Get Authtoken*; con `10102`
  (vencido): *Refresh Authtoken* y otra vez *Get*. Nunca más de una llamada de token cada 30 s por
  tienda (FAQ: «Interface call limit once every 30 seconds»; *Refresh*: enfriamiento de 2 min).
  Confirmar con un error de token → se olvida el token y se reintenta una vez.
- Comprobar credenciales al guardar: *Get Authtoken* con un `app_shop_id` de sondeo; `14103/14105/
  14106` = credenciales rechazadas; `10101`/`10100`/`10002` = la app existe y el secreto cuadra.

## R12. Transporte acotado y secretos en la URL

- *Get/Refresh Authtoken* llevan `app_secret` en el query string. El error de `net/http` incluye la
  URL completa: el cliente devuelve errores sin URL y la clase de fallo, nunca `err.Error()` crudo,
  como ya exige la 0071/0073.
- Lista cerrada de rutas que el transporte deja salir (GET de token y menú; POST de enlace de
  autorización, confirmar y cancelar). Cualquier otra se rechaza antes del socket, con test que
  recorre el paquete (como `sin_escrituras_test.go` de Uber): ninguna escritura de menú, tienda ni
  zona puede salir de este paquete.

## R13. Motivos de rechazo

- Mapeo en `domain`: «Ya cerramos» → 1020, «Se acabó un producto» → 1010, «Estamos saturados» → 1030,
  «No llegamos a esa dirección» → 1080, «Otro motivo» → 1080 (*Cancel Order*, lista `reason_id`).
