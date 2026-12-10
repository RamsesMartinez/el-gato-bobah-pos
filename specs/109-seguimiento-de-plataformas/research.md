# Research: Seguimiento de los pedidos de plataforma

## R1. Qué acción del POS dispara el aviso de «listo»

- **Decision**: que el pedido del POS de un pedido aceptado por API esté en `lista` o `entregada`
  (hoy el tablero solo usa `entregada`: «Entregar todo», o el último producto entregado, que cierra
  el pedido con `cerrarSiYaSeEntregoTodo`). La regla de estados vive en
  `domain.PlatformReadyStatuses`. **No se engancha en cada camino de entrega**: el proceso de fondo
  barre cada 10 s los pedidos que cumplen y que pasaron a ese estado hace ≤ 15 min, y les pide el
  aviso (`RequestDuePlatformReady`, idempotente por `ready_state is null`).
- **Rationale**: cero toques nuevos (SC-002). Un barrido no depende de que cada camino que cambia el
  estado se acuerde de encolar (el «hermano que no se movió»), cubre la API anterior durante la
  subida azul/verde (la versión vieja entrega sin conocer la columna) y es idempotente con dos
  procesos. La ventana de 15 min evita que, al subir, salga un aviso por cada pedido histórico. El
  costo: el aviso sale en ≤ 10 s y no al instante.
- **Alternatives**: encolar dentro de la transacción de entrega (rechazado: tres caminos que tocar y
  la versión vieja no encola); botón «Listo» (rechazado: toque extra); avisar al aceptar más el
  tiempo de preparación (rechazado: miente si cocina se atrasa).

## R2. Cómo se avisa sin trabar al operador y sin duplicar

- **Decision**: buzón de salida en la propia fila del pedido entrante. El proceso de fondo corre por
  empresa (lista de empresas activas de la conexión de plataforma, como el resumen diario; luego
  `AcquireTenant` de cada una para que RLS y el descifrado de credenciales usen esa empresa). El
  reclamo es una transacción corta y confirmada **antes** de llamar a la plataforma:
  `update … where id in (select id … for update skip locked) and ready_state = 'pending' and
  ready_next_at <= now() returning …`, que suma el intento y corre `ready_next_at` 60 s como candado.
  El desenlace se escribe con cerco sobre el `ready_next_at` reclamado.
- **Rationale**: la entrega nunca espera a la plataforma (FR-003, SC-003); sobrevive a reinicios;
  dos procesos no reclaman el mismo aviso (skip locked + condición repetida afuera) ni se pisan el
  desenlace (cerco); un proceso que muere a media llamada no reintenta sin tope (el intento se contó
  al reclamar).
- **Alternatives**: llamar a la plataforma dentro de la entrega (rechazado: la tableta espera y un
  fallo se volvería error del operador); goroutine sin estado (rechazado: un reinicio pierde el
  aviso).

## R3. Reintentos y alerta

- **Decision**: reintentos a 15 s, 30 s, 1, 2, 5 y 10 min y luego cada 10 min; se rinde a los 8
  intentos o a las 2 h de pedido el aviso (`domain.NextReadyAttempt`). Un rechazo definitivo de la
  plataforma (400/404/422) se rinde de inmediato; un 409 se toma como «ya estaba listo» (no
  verificado). Al rendirse: `ready_state = 'failed'` y un
  aviso por correo con el notifier de la spec 070 (`Title` propio, sin datos personales: id interno
  del pedido entrante, número corto, plataforma y la clase del fallo). Una plataforma sin la función
  (DiDi hoy) queda `unsupported`, sin alerta. Timeout de la llamada: 10 s; lote de 5 por pasada (cabe en el candado de 60 s). Un aviso que se
  vuelve a reclamar pasado el tope (el proceso murió a media llamada) se rinde sin llamar.
- **Rationale**: FR-004; quien opera no puede accionar nada. Ocho intentos en ~30 min cubren una
  caída corta sin seguir golpeando una ruta que rechaza.

## R4. La ruta de «listo» en Uber

- **Decision**: `POST {api}/v1/delivery/order/{order_id}/ready`, sin cuerpo, con el token de
  `eats.order` que ya se usa. Medido el 2026-12-10 en el sandbox: 200 `{}`; las variantes
  `/v1/eats/orders/{id}/ready` y `/v2/…` dan 404. No está en la referencia pública (aparece la
  operación OrderReady en la guía de surtido). El efecto en la app del cliente **no es verificable
  en el sandbox** (no asigna repartidor).
- **Guardia**: la lista blanca del transporte (`solo_lectura.go`) suma esta ruta con **coincidencia
  exacta** de forma (`/v1/delivery/order/<un segmento>/ready`), no por sufijo: un sufijo `/ready`
  abriría cualquier otra ruta que termine igual. `TestLaListaBlancaNoAbreElMenuNiLaTienda` se amplía.

## R5. Seguimiento: consulta y frecuencia

- **Decision**: `GET {api}/v2/eats/order/{order_id}` (lectura; ya pasa el guardia). Cada pedido
  entrante `aceptado` (la fila más reciente de su pedido), cuyo pedido del POS no está cancelado,
  con seguimiento no terminado y recibido hace menos de 3 h, se consulta como máximo **una vez por
  minuto**; el ciclo corre cada 10 s y reclama solo los que tocan (`tracked_at` más viejo que 55 s)
  con el mismo patrón `for update skip locked` del aviso, corriendo `tracked_at`.
- **Rationale**: Uber no tiene avisos del repartidor y no documenta límite de tasa. Con 10 pedidos
  activos son ~600 consultas/hora, del orden de las que ya se hacen por avisos; los estados del
  repartidor cambian en minutos. 3 h acota un pedido que nadie cerró.
- **Termina** (`tracking_ended_at`): el pedido no es `DELIVERY_BY_UBER`; el estado del pedido es
  `FINISHED`, `CANCELED` o `DENIED`; la entrega está `COMPLETED` o `FAILED`; o la plataforma no tiene
  la función.
- Un fallo de consulta solo deja un log sin datos personales y conserva el último estado.

## R6. Interpretar la respuesta

- **Decision**: `domain.ParseUberTracking(raw)` (puro, table-driven con el fixture anonimizado):
  toma la **última** entrega de `deliveries[]`; estados `SCHEDULED→unassigned`,
  `EN_ROUTE_TO_PICKUP→to_pickup`, `ARRIVED_AT_PICKUP→at_pickup`, `EN_ROUTE_TO_DROPOFF→to_dropoff`,
  `COMPLETED→delivered`, `FAILED→failed`; sin entregas en `DELIVERY_BY_UBER` → `unassigned`; estado
  desconocido → nulo (no se inventa). Textos de la plataforma recortados (nombre 100, vehículo 200)
  y vacío → nulo. `delivery_state_at` solo se mueve si el estado cambió. Repartidor: `first_name`; vehículo: `vehicle.make`, `model`,
  `color` unidos; **no** se guardan teléfono, foto ni placa. Hora estimada: `estimated_pickup_time`
  de la entrega, o `estimated_ready_for_pickup_at` del pedido si no hay.
- Esquema según la referencia pública v2 (ejemplo de la página); los estados reales del repartidor
  quedan **no verificados** hasta un pedido real.

## R6b. Aceptado aquí, cancelado allá

- **Decision**: si el detalle dice `DENIED` o `CANCELED` en un pedido aceptado, el intérprete marca
  `PlatformCancelled`; el proceso guarda `platform_cancelled_at` (solo la primera vez, `where … is
  null`), termina el seguimiento, nos manda un correo (notifier 070, `platform_order_cancelled_upstream`,
  sin datos personales) y deja un log con ids. **No** cancela el pedido del POS ni mueve cobro o
  inventario: la cancelación con devolución ya existe para cuando la plataforma AVISA
  (`orders.cancel`); hacerlo por una lectura que no se entiende (28 de 35 pedidos de la tienda de
  prueba, hipótesis no verificada de que sea cosa del sandbox) reescribiría ventas reales en
  producción sin que nadie lo decida. La tarjeta lo dice en rojo y «Cerrados» lleva la etiqueta.
- **Alternatives**: cancelar con devolución como con el aviso (rechazado: principio III, y el caso no
  está entendido); callarlo (rechazado: un pedido entregado que la plataforma no pagará pasa sin
  rastro).

## R7. Lugar para DiDi (principio VIII)

- **Decision**: `DecisorDePedidos` suma `MarkReady(ctx, tienda, pedido)` y
  `FetchTracking(ctx, tienda, pedido) ([]byte, error)`; el de DiDi responde
  `domain.ErrPlatformFeatureUnsupported`. El intérprete se elige por nombre de plataforma en `app`.
  Los estados guardados son los del dominio, no los de Uber, así que la pantalla no cambia al
  conectar DiDi (FR-012).

## R8. Diferencia visual

- **Decision**: reusar `platformBrand` (`web/src/features/plataformas/marca.ts`): cuadro de
  iniciales con el color de la plataforma junto al título, título = número corto de la plataforma,
  franja izquierda del color de la plataforma en la tarjeta. «Propio» no es plataforma (reparto del
  negocio) y no lleva marca. Disposición final: la que elija el dueño en `/maquetas`.

## R9. Datos personales

- Nombre y vehículo del repartidor viven en `platform_incoming_orders`, que el respaldo anónimo ya
  trunca entera (`scripts/respaldo-anonimo.sh`, paso que borra): `TestEveryColumnIsCoveredByTheAnonymousBackup`
  las da por cubiertas sin tocar el script. Ningún log del proceso de fondo lleva nombre, vehículo
  ni cuerpo de la respuesta.
