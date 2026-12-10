# Research: Seguimiento de los pedidos de plataforma

## R1. Qué acción del POS dispara el aviso de «listo»

- **Decision**: la primera vez que un pedido que entró por la API pasa a `lista` o a `entregada`
  (hoy el tablero solo usa `entregada`: «Entregar todo», o el último producto entregado, que cierra
  el pedido con `cerrarSiYaSeEntregoTodo`). La regla vive en `domain.SignalsPlatformReady(status)`;
  `app` la aplica en los tres caminos que cambian el estado hacia allá (`SetStatus`, `DeliverAll`,
  `DeliverLine`) con una sola función, `requestPlatformReady`.
- **Rationale**: cero toques nuevos (SC-002). El tablero no tiene botón «Listo» y la columna «A
  entregar» casi nunca se llena; agregar un paso para la plataforma es un toque más por pedido, y
  es el que se olvida con tres pedidos a la vez. Si algún día existe «Listo» (`lista`), el mismo
  helper ya lo cubre.
- **Alternatives**: botón «Listo» solo en pedidos de plataforma (rechazado: toque extra y dos
  conceptos de «terminado»); avisar al aceptar más el tiempo de preparación (rechazado: miente si
  cocina se atrasa).

## R2. Cómo se avisa sin trabar al operador y sin duplicar

- **Decision**: buzón de salida en la propia fila del pedido entrante. En la transacción de la
  entrega se marca `ready_state = 'pending'` solo si estaba nulo y el pedido entrante sigue
  `aceptado` (`RequestPlatformReady`, `:execrows`). Un proceso de fondo reclama los pendientes con
  un `update … returning` atómico que corre `ready_next_at` como candado de 60 s, llama a la
  plataforma y anota el desenlace. Después del commit de la entrega se le da un empujón al proceso
  para que el aviso salga en ~1 s y no en el siguiente ciclo (15 s).
- **Rationale**: la entrega nunca espera a la plataforma (FR-003, SC-003); sobrevive a reinicios y a
  la subida azul/verde porque el estado está en la base; dos tabletas no duplican porque solo una
  transacción encuentra `ready_state is null`, y dos procesos no duplican porque el reclamo es
  atómico.
- **Alternatives**: llamar a la plataforma dentro de la entrega (rechazado: la tableta espera y un
  fallo se volvería error del operador); goroutine sin estado (rechazado: un reinicio pierde el
  aviso — es justo lo que la 105 documenta como límite de DiDi).

## R3. Reintentos y alerta

- **Decision**: reintentos a 15 s, 30 s, 1, 2, 5 y 10 min y luego cada 10 min; se rinde a los 8
  intentos o a las 2 h de pedido el aviso (`domain.NextReadyAttempt`). Un rechazo definitivo de la
  plataforma (400/404/409/422) se rinde de inmediato. Al rendirse: `ready_state = 'failed'` y un
  aviso por correo con el notifier de la spec 070 (`Title` propio, sin datos personales: id interno
  del pedido entrante, número corto, plataforma y la clase del fallo). Una plataforma sin la función
  (DiDi hoy) queda `unsupported`, sin alerta.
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
  entrante `aceptado`, con seguimiento no terminado y recibido hace menos de 3 h, se consulta como
  máximo **una vez por minuto**; el ciclo corre cada 15 s y reclama solo los que tocan (`tracked_at`
  más viejo que 55 s), corriendo `tracked_at` en el mismo `update` atómico.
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
  desconocido → nulo (no se inventa). Repartidor: `first_name`; vehículo: `vehicle.make`, `model`,
  `color` unidos; **no** se guardan teléfono, foto ni placa. Hora estimada: `estimated_pickup_time`
  de la entrega, o `estimated_ready_for_pickup_at` del pedido si no hay.
- Esquema según la referencia pública v2 (ejemplo de la página); los estados reales del repartidor
  quedan **no verificados** hasta un pedido real.

## R7. Lugar para DiDi (principio VIII)

- **Decision**: `DecisorDePedidos` suma `MarcarListo(ctx, tienda, pedido)` y
  `TraerSeguimiento(ctx, tienda, pedido) ([]byte, error)`; el de DiDi responde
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
