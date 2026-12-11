# Research: Pedidos de Uber Eats completos

Fuente: documentación de Uber descargada el 2026-12-10 (fuera del repo, en texto): Quality &
Performance Standards, Order Integration Guide, Webhooks Guide, Cancel Order (v1), Deny Order (v1),
Get Order Details (v2), Order Suite (v1 delivery), Integration Activation Suite, API Changelog.

## R1. Ruta y cuerpo de la cancelación

- **Decision**: `POST {api}/v1/eats/orders/{order_id}/cancel` con cuerpo
  `{"reason": "<CÓDIGO>", "details": "<texto>"}`; `details` solo con `OTHER`. Códigos:
  `OUT_OF_ITEMS`, `KITCHEN_CLOSED`, `CUSTOMER_CALLED_TO_CANCEL`, `RESTAURANT_TOO_BUSY`,
  `CANNOT_COMPLETE_CUSTOMER_NOTE`, `OTHER`. `cancelling_party` no se manda (solo Uber Direct).
  Éxito: 2xx (`{}`). Pedido en estado final o inexistente: 404.
- **Rationale**: es la única ruta documentada de cancelación para pedidos de marketplace; la misma
  familia `/v1/eats/orders/{id}/…` que aceptar y rechazar, que ya se usan contra el sandbox.
- **Lista blanca**: se agrega como **forma exacta** `^/v1/eats/orders/[^/]+/cancel$` con `POST`,
  igual que `readyRoute` y con los mismos rechazos de `.`/`..`. No como sufijo: `/cancel` es un sufijo
  demasiado común.
- **Alternatives considered**: la ruta `/v1/delivery/order/{id}/cancel` de la suite nueva no
  aparece en la referencia descargada; no se adivina (lección del detalle del pedido, 404 en siete
  formas).

## R2. Cuándo confirma Uber y qué pasa en el POS

- **Decision**: la cancelación del POS corre en **una transacción**: cancelar en la base (con
  candado del pedido, devolución, bitácora) y, **al final y todavía dentro de la transacción**,
  confirmarle a Uber. Si Uber no confirma, la transacción se deshace y el pedido queda como estaba.
  Mismo patrón que aceptar desde la 093 («Aceptar registra primero y le confirma a la plataforma al
  final»). Tope de la llamada: 10 s.
- **Errores**:
  - Red, timeout, 5xx, 401/403 → `domain.ErrPlatformDidNotConfirm` (409 `PLATFORM_DID_NOT_CONFIRM`,
    ya existe): «Uber Eats no confirmó la cancelación; el pedido sigue vivo».
  - 404 → `domain.ErrPlatformCancelRefused` (nuevo, envuelve `ErrConflict`, 409
    `PLATFORM_CANCEL_REFUSED`): «Uber Eats ya no permite cancelar este pedido».
  - Otro 4xx (400/422, cuerpo inválido) → `ErrPlatformDidNotConfirm` con log; no debería pasar
    porque el código sale de la lista cerrada.
- **Hueco aceptado**: Uber confirma y el `commit` falla. El pedido queda vivo en el POS hasta que
  llega el aviso de cancelación/fallido de Uber, que lo cancela con el camino de la 093. Se documenta
  con `ponytail:`.
- **Validación previa**: lo que el POS no puede cancelar (entregado, entregas parciales, ya
  cancelado) falla dentro de la transacción **antes** de llamar a Uber, así que Uber nunca cancela
  algo que el POS deja vivo.
- **Concurrencia**: dos tabletas → la segunda espera el candado (`GetOrderForUpdate`), encuentra
  `cancelada` y recibe 409 sin llamar a Uber. Un aviso de Uber a media cancelación también espera el
  candado y después es no-op (ya cancelado).
- **Alternatives considered**: llamar a Uber antes de la transacción (como rechazar). Descartada:
  un pedido entregado o con entregas parciales quedaría cancelado en Uber y vivo en el POS.

## R3. Idempotencia con el aviso de Uber

- **Decision**: sin cambios en `cancelPlatformOrder`: con el pedido del POS ya cancelado,
  `CancelarConDevolucion` responde conflicto y la rama «ya cancelado» lo vuelve no-op sin aviso a la
  tableta. Se deja una prueba de integración nueva que lo fija para el caso «lo canceló el POS hacia
  Uber».

## R4. Cómo sabe la pantalla que el pedido cancela en Uber

- **Decision**: `BoardOrder` y `OrderView` llevan `platformCancel: true` cuando el pedido entró por
  la API de una plataforma cuyo cliente cancela (hoy solo Uber). Se decide en `app` con el nombre de
  la plataforma, igual que `orderDeciderFor`. La hoja de cancelar pide el motivo de Uber solo con esa
  marca; el servidor **exige** el motivo para esos pedidos y lo ignora en los demás.
- **Rationale**: el front no debe deducirlo del nombre; el servidor es el que sabe qué cliente
  existe.

## R5. Motivos en palabras de quien opera

| Código | Texto |
| --- | --- |
| `OUT_OF_ITEMS` | Se acabó un producto |
| `KITCHEN_CLOSED` | La cocina ya cerró |
| `CUSTOMER_CALLED_TO_CANCEL` | El cliente pidió cancelar |
| `RESTAURANT_TOO_BUSY` | Hay demasiados pedidos |
| `CANNOT_COMPLETE_CUSTOMER_NOTE` | No se puede cumplir lo que pidió el cliente |
| `OTHER` | Otro motivo (detalle obligatorio, 3–180 caracteres) |

Al API viaja una llave propia en inglés (`out_of_items`, `kitchen_closed`, `customer_asked`,
`too_busy`, `cannot_meet_note`, `other`), como los motivos de rechazo: así el código de Uber no
llega al front. El motivo guardado en el pedido es el texto («Se acabó un producto» o «Otro motivo:
…»), que pasa por `domain.MotivoValido`.

## R6. Rechazo: ¿el motivo es válido?

- **Decision**: sí. `RechazarPedido` manda `{"reason":{"code":…,"explanation":…}}` y los códigos
  salen de `incomingRejectReasons` (STORE_CLOSED, ITEM_AVAILABILITY, CAPACITY, ADDRESS, OTHER), todos
  en la tabla «Allowed Reason Codes» de Deny Order. Se agrega una prueba que recorre **cada** motivo
  de `incomingRejectReasons` contra la lista documentada y el cuerpo exacto, y el motivo interno
  nuevo `special_instructions` → `SPECIAL_INSTRUCTIONS`.

## R7. Dónde vienen las alergias

- **Decision**: por renglón (platillo y opción, porque una opción es un item), en
  `special_requests.allergy` con `allergens_to_exclude: [{type, freeform_text}]` y
  `allergy_instructions`. La referencia tipa `special_requests` como `SpecialRequests[]` pero no da
  ejemplo; se aceptan **las dos formas** (objeto o arreglo de objetos). Las instrucciones de la orden
  completa vienen en `cart.special_instructions` (v2) y hoy no se leen.
- **Formato guardado**: texto ya escrito para cocina, en español, una línea:
  `Sin: lácteos, cacahuate, «ajonjolí» · «soy alérgico a la leche»`. Tipos: DAIRY lácteos, EGGS
  huevo, FISH pescado, SHELLFISH mariscos, TREENUTS nueces, PEANUTS cacahuate, GLUTEN gluten, SOY
  soya; OTHER → su `freeform_text` entre comillas; un tipo desconocido con nombre se muestra tal
  cual (no se pierde ni se rechaza).
- **No se puede pasar** (→ rechazo automático `SPECIAL_INSTRUCTIONS`):
  - `special_requests` presente y no nulo con forma que no es objeto ni arreglo de objetos, o
    `allergy` con forma ilegible;
  - `OTHER` sin `freeform_text`;
  - el texto de alergia de un renglón (con el de sus opciones) pasa de 1000 caracteres, o las
    instrucciones de la orden pasan de 1000. **No se recortan**: recortar una alergia puede cortar lo
    importante.
- **Objeto vacío** (`{}`, `{"allergy":null}`, lista vacía y sin texto): no es alergia.
- **Alternatives considered**: guardar el JSON estructurado y formatear en el front. Descartada:
  tres lugares (tarjeta, tablero, comanda) formatearían igual; el dominio lo hace una vez y lo
  prueba.

## R8. Rechazo automático: dónde y quién

- **Decision**: en `registrarPedido`, después de leer el detalle. Si el pedido no se puede pasar:
  dentro de una transacción se guarda el pedido entrante, se marca `rechazado` con
  `deny_reason = 'special_instructions'` y `decided_by` = quien capturó las credenciales de la
  plataforma (`configuredActor`, el mismo que responde por el aceptado solo de DiDi; el `check` de
  la 0073 exige `decided_by` en `rechazado`), y **al final** se manda el rechazo a Uber. Si Uber no
  confirma, se deshace y el aviso responde error (Uber reintenta). No suena nunca: no hay instante
  en que esté `pendiente` fuera de la transacción.
- Queda el log `platform_order_auto_rejected` (id del entrante y plataforma, sin detalle del pedido). Rechazar desde una tableta tampoco deja evento en la bitácora: el rastro es la fila `rechazado` con su motivo y quién responde.

## R9. webhooks_version 1.0.0: qué cambia

| Cambio | Efecto en el POS | Qué se hace |
| --- | --- | --- |
| `orders.cancel` deja de llegar; llega `orders.failure` | Ya se clasifica igual | Prueba de integración de punta a punta con `orders.failure` en los 4 casos |
| Llega `orders.scheduled.notification` | Ya se clasifica como pedido nuevo | Prueba de que entra |
| `resource_href` pasa a `…/v1/delivery/order/{id}` (otra forma de JSON: `order.carts[]`, `customers[]`, montos distintos, requiere `expand`) | `LeerPedidoDePlataforma` no lo entiende: el pedido **no entraría** | Ver R10 |
| `orders.failure` llega «en cuanto falla»; leer el detalle en ese instante puede fallar | La cancelación no lee el detalle | Nada |
| `delivery.state_changed` (spec 111) ya usa `/v1/delivery/order/…` | Sin cambio | Nada |

## R10. Leer el pedido con la liga de 1.0.0

- **Decision**: en el cliente de Uber, una liga con host de Uber y ruta exacta
  `/v1/delivery/order/{id}` (un segmento, sin `.`/`..`) se sigue como `/v2/eats/order/{id}` en el
  mismo host. El id es el mismo en las dos versiones (la spec 109 usa ese id contra
  `/v1/delivery/order/{id}/ready` y `/v2/eats/order/{id}` con éxito en el sandbox). Cualquier otra
  ruta se sigue tal cual, como hoy.
- **Rationale**: el intérprete de v2 está probado con un pedido real del sandbox; escribir un
  segundo intérprete para la forma v1 sin un solo pedido real con que probarlo es dinero (total,
  precios) leído a ciegas.
- **Techo** (`ponytail:`): si Uber retira `/v2/eats/order`, habrá que interpretar la forma v1. Se
  verá como `FalloRespuestaInvalida` en la consola de avisos.
- **Alternatives considered**: (a) interpretar la forma v1 — descartada por lo dicho; (b) armar
  siempre la ruta v2 con `meta.resource_id` — descartada: se separa del contrato «seguir la liga»
  para todas las formas, no solo la que se sabe traducir.

## R11. Datos de salud fuera de logs y del respaldo anónimo

- Las alergias e instrucciones no se loguean (ningún `slog` lleva el detalle).
- `platform_incoming_*` ya se truncan en `respaldo-anonimo.sh`; `order_lines.allergy` nueva se
  borra en el paso 5 y cuenta en `FUGAS`; `orders.notes` ya se borra (verificar al implementar).
