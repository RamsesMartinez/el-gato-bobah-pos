# Research: Pedidos de plataforma a mano

Lo medido se midió el 2026-12-01 contra el respaldo de producción de esa madrugada, restaurado en el
worktree con dueños y GRANT. Aquí van los hechos del mundo y las decisiones; los montos, folios e
ids de pedidos del negocio no van (repositorio público).

## R1. ¿El POS descuenta inventario doble al pedir extra de lo que ya viene incluido? (inciso C)

- **Decisión**: no es un defecto. No se abre rama `fix/`.
- **Evidencia**: el producto del caso tiene dos grupos de opciones distintos: «elige el ingrediente»
  (incluido, mínimo 1 y máximo 1, opciones a $0) y «ingrediente extra» (mínimo 1, máximo 8, con una
  opción «No Aplica» para cumplir el mínimo). La misma materia prima existe como opción en los dos
  grupos, cada una con su propia receta. El pedido guardó la opción del grupo incluido **y** la del
  grupo extra; `descontarRenglon` → `StockGraph.ExpandSale` generó un movimiento por cada opción
  (uno con `modifier_option_id` de la incluida y otro con el de la extra), ninguno repetido. Dos
  opciones elegidas son dos porciones: es la receta.
- **Lo que sí estaba mal fue la captura**: el portal no traía elección de ingrediente incluido, y el
  grupo obligatorio obligó a escoger uno; además quedaron «No Aplica» y un extra juntos en el mismo
  grupo. Las dos cosas entran en la Historia 4 (FR-018 y la ayuda de «incluido»).
- **Medición transversal**: 35 renglones de la empresa tienen dos opciones distintas cuyas recetas
  comparten un insumo (73 pares: 43 dentro del mismo grupo, 30 entre grupos). En ninguno se repite
  el mismo `modifier_option_id`: cada movimiento corresponde a una opción elegida.

## R2. ¿Qué tiendas están conectadas por API?

- **Decisión**: diseñar para precios manuales, respetando el bloqueo existente cuando haya conexión.
- **Evidencia**: `platform_connections` = 0 filas, `platform_credentials` = 0, `platform_menu_reads`
  = 0 en las dos empresas. El POS ya bloquea la corrección de precio de una fila con `source =
  platform` (`PLATFORM_PRICE_MANAGED`); se reusa esa regla.

## R3. Cómo se corrige un pago de plataforma en un turno cerrado sin romper el corte

- **Hecho**: un turno cerrado guarda una foto por método en `register_session_totals` (`expected`,
  `declared`, `tips`, `affects_cash_drawer`); el historial de caja lee esa foto, y la lista de pagos
  del turno se lee en vivo de `order_payments` (+ `order_payment_voids`).
- **Decisión**: al ajustar un pago «en línea» de un turno cerrado, en la misma transacción se mueven
  `expected` **y** `declared` de la fila de ese método por la misma diferencia. Lista (pagos en vivo)
  y resumen (foto) se siguen derivando del mismo predicado y la diferencia del método sigue en cero.
  Lo vigila un test de integración que suma los pagos del turno por método y los compara con la foto.
- **Restricción**: solo métodos con `delivery_platform_id` = plataforma del pedido y
  `affects_cash_drawer = false`, y en turno cerrado se decide con la foto: la fila del método existe
  (exactamente una fila afectada), `declared = expected` y `affects_cash_drawer = false` en la foto.
  `auto_declare` del catálogo no sirve: se puede cambiar después del cierre y la foto no lo guarda.
  Un pago con terminal de tarjeta se rechaza (`session_terminal_counts` también es foto).
- **Carrera con el cierre**: dentro de la transacción, `GetOrderForUpdate` y después
  `LockSessionStatusForShare(payment.register_session_id)`, el mismo orden que `VoidPayment`. Un
  cierre simultáneo termina antes (y aquí se ve cerrado) o espera a que esto acabe (y su foto ya
  lee el monto nuevo). Test de concurrencia.
- **Huella**: el corte cerrado cambia sin un renglón visible en él; la huella es el evento
  `order.charge_corrected` (append-only). El resumen diario ya enviado no se reenvía. Se documenta en
  `docs/mecanica/caja-y-cobro.md`; un «pago corregido» visible se puede agregar después al mismo
  costo, leyendo la bitácora.
- **Alternativas rechazadas**: (a) dejar la foto y anotar un `cash_session_adjustments` → el
  resumen dejaría de cuadrar con la lista, que es justo lo que prohíbe el principio III; además sus
  `kind` son de conteo de efectivo. (b) Reabrir el turno → reescribe un corte firmado entero.

## R4. Cómo queda el pago: actualizar en sitio, o anular y volver a cobrar

- **Decisión**: si el monto nuevo es positivo, se **actualiza `order_payments.amount` en sitio** y la
  bitácora guarda el antes y el después (`order.charge_corrected`). Si el monto nuevo es cero, se
  **anula** con el mismo registro que `VoidPayment` (`order_payment_voids`), sin pasar por la regla
  de «turno cerrado» de esa función (que sigue intacta para todos los demás caminos).
- **Por qué no anular y crear otro pago**: el pago nuevo llevaría otra fecha y otro turno, y
  movería el dinero de día; el cobro de la plataforma ocurrió en el turno original.
- **Propina**: no se toca. Si el monto quedaría en cero con propina positiva, se rechaza.
- **Pagos que cubren renglones (cuenta dividida por productos)**: si algún pago del pedido tiene
  `covered` no vacío o `split_of`, la corrección se rechaza con un mensaje que lo dice. Hoy los
  pedidos de plataforma se cobran de una vez; YAGNI.

## R5. Quién absorbe el descuento

- **Decisión**: columna nueva `orders.discount_absorbed_by text null check in ('store','platform')`
  (y la misma en `order_drafts`). `null` = descuento de mostrador (todo lo existente). Solo se puede
  poner en un pedido de plataforma con descuento > 0 (`check`).
- **Principio VIII**: no cruza la puerta «Promociones de plataforma» (no hay tipo de promoción ni
  qué se regaló); la deja más abierta, porque guarda el hecho que sería irrecuperable (quién pagó el
  descuento). `platform_settlements.discount_platform` ya guarda lo que dice el documento de pago;
  este campo es lo que se capturó al cobrar, y pueden diferir.

## R6. El total del portal en la captura

- **Decisión**: columna nueva `platform_portal_total numeric(10,2) null` en `order_drafts` y en
  `orders`. Se captura en la cuenta, viaja con el envío y queda en el pedido.
- **Por qué persistirlo**: la cuenta en captura vive en el servidor y sobrevive a una recarga (el
  estado que no sobrevive es un borde de la constitución). Y en el pedido es el hecho que permite
  ver después «el POS cobró distinto de lo que dijo el portal» sin volver al portal: irrecuperable
  si no se guarda (principio VIII).
- **No bloquea nada**: enviar con diferencia distinta de cero se permite; solo se muestra.

## R7. Editar modificadores con inventario

- **Decisión**: función pura en `domain` (`ModifierEditPlan`) que, dado el renglón con sus opciones
  viejas y la selección nueva, valida mínimos/máximos por grupo (las mismas reglas que
  `BuildOrder`), calcula las opciones que salen y las que entran y el precio unitario de opciones
  nuevo con la lista de precios del pedido. El servicio repone los movimientos de las opciones que
  salen y descuenta la expansión de las que entran (`ExpandSale` filtrado a esas opciones).
- **Reposición NETA, no inversión de la venta** (revisión del `db-architect`): se suma por insumo,
  producto, opción, componente, almacén y tipo lo que hay en `venta`, `merma_esperada` y
  `cancelacion` del renglón, y se repone solo el neto distinto de cero. Invertir «la venta de esa
  opción» repone dos veces en «quitar, agregar, quitar» y, peor, `RestockCancelledLine` (que invierte
  toda la venta del renglón sin restar reposiciones previas) volvería a reponer la opción ya repuesta
  al cancelar el renglón después: existencias inventadas. **`RestockCancelledLine` pasa a neto
  también**, con su test de regresión («quitar una opción y cancelar el renglón deja neto cero»).
- **Almacén**: el de los movimientos del renglón; si no tiene ninguno, el de venta de la sucursal del
  pedido. **Un renglón sin movimientos ligados** (anterior a que existieran) no mueve inventario al
  editarse: no hay qué reponer, y descontar solo lo nuevo dejaría la mitad de una corrección.
- **Se repone aunque ya haya salido a cocina** (a diferencia de `ReponeInventario` al cancelar): la
  edición corrige lo que se capturó contra lo que se sirvió. Si el POS guardó catsup y salió queso,
  el catsup nunca salió del almacén. La vista previa lo dice.
- **Regla de dinero**: si el pedido tiene pagos y el precio del renglón cambia, se rechaza
  (`MODIFIERS_CHANGE_PRICE_WITH_PAYMENTS`) y se remite a la corrección de lo cobrado: así ningún
  camino deja saldo distinto de cero.
- **Merma esperada**: los movimientos `merma_esperada` ligados a una opción que sale también se
  reponen, y las que entran la descuentan si la empresa la tiene encendida.

## R8. Permisos

- **Corregir cobros**: permiso nuevo `orders.correct_charges` (id 42), por herencia solo al
  sugerido de administración. Lo exige la corrección de lo cobrado siempre, y la edición de
  modificadores cuando el pedido ya tiene pagos.
- **Folio**: `orders.platform_ref` (el de la pantalla).
- **Corregir precio por plataforma desde la captura**: `platform_prices.capture` (ya lo tienen
  admin, gerente y cajero).

## R9. MCP: vista previa y aplicar

- Patrón existente: `writeTool` del paquete `httpapi` maneja `dry_run`, `idempotency_key`, el
  registro de la llamada y las refs (#335). Cada herramienta nueva usa una ruta de **vista previa**
  (POST que no escribe: corre la operación y devuelve antes/después, `strictPreview`) y una ruta que
  **aplica**. Aplicar manda `expectedVersion`, que resume el pedido **y sus pagos** (`updated_at` del
  pedido + número, último id y suma de pagos vivos): anular o cobrar escribe `order_payments` sin
  tocar `orders.updated_at`, así que solo el `updated_at` dejaría aplicar sobre un pago que la vista
  previa no mostró. La corrección manda además el `paymentId` y su `amountBefore`. Si algo no
  coincide → 409 `ORDER_CHANGED` (FR-014).

## R10. Pantalla de captura (Historia 4)

Medición del flujo actual con un usuario nuevo: ver la sección «Medición del flujo actual» de
[plan.md](plan.md).
