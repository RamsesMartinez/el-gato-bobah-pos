# Feature Specification: Pedidos de plataforma a mano

**Feature Branch**: `100-pedidos-de-plataforma-a-mano`

**Created**: 2026-12-01

**Status**: Draft

**Input**: Solicitudes de finanzas del 28-nov y del 1-dic (buzón pos-finanzas), respuestas del POS del 1-dic y decisión del dueño del 1-dic: el descuento en pedidos de plataforma NO se bloquea; se hace que el camino fácil sea el correcto, y se dan al agente de finanzas las herramientas para corregir lo que ya quedó mal.

## Contexto medido

- **Ninguna tienda de plataforma está conectada por API** (respaldo de producción del 1-dic: 0 conexiones, 0 credenciales, 0 lecturas de menú). Hoy todos los precios por plataforma se capturan a mano. La regla «con API conectada el precio lo pone la plataforma» sigue vigente y esta feature la respeta, pero no es el caso de hoy.
- **Dos casos reales opuestos.** (1) Descuento inventado: un pedido de Uber con la lista de precios por plataforma vieja se cuadró con un descuento que no existió; el reporte quedó con un descuento falso y precios falsos. En el mismo pedido faltó un aderezo de cortesía, y en uno de DiDi se capturó un aderezo distinto. (2) Descuento faltante: cinco pedidos de plataforma de noviembre se cobraron sin la promoción que absorbe la tienda, en turnos ya cerrados; la factura global sale por lo que pagó el cliente.
- **Hay dos clases de método de pago de plataforma**: «X en línea» (la plataforma cobra; no toca el cajón) y «X efectivo» (el repartidor paga en efectivo; sí toca el cajón).
- **El corte de un turno cerrado guarda una foto por método de pago** (esperado y declarado). En los métodos «en línea» lo declarado se pone solo igual a lo esperado.
- **Medición del flujo actual** (usuario nuevo, 1280×854 y 1024×600, con el respaldo de producción): ningún total cuadró con los precios del POS; solo cuadraron corrigiendo el precio por plataforma con el lápiz del producto o la presión larga del extra, que no dicen que el cambio es para siempre. El descuento solo sirve cuando el POS cobra de más y deja registrado un descuento que no existió; cuando el POS cobra de menos (el caso de DiDi) no hay salida sin tocar el catálogo. Elegir un extra no apaga «No Aplica», y un grupo con un aderezo preseleccionado deja los dos marcados. El detalle está en [plan.md](plan.md), «Medición del flujo actual».
- **No hay inventario doble al pedir extra de lo que ya viene incluido** (investigado antes del spec, ver `research.md`): el POS guarda una opción del grupo «incluido» y otra del grupo «extra», cada una con su receta, y descuenta un movimiento por opción elegida. El caso que lo hizo sospechar fue de captura: el grupo «incluido» es obligatorio y se eligió la misma opción que en «extra», y en el grupo de extras quedaron juntos «No Aplica» y un extra.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Corregir lo cobrado en un pedido de plataforma, también en un turno cerrado (Priority: P1)

Finanzas (por el agente del MCP) encuentra en el barrido contra el portal un pedido de plataforma que se cobró sin la promoción que absorbe la tienda, o con un precio de renglón distinto del del portal. Pide una vista previa de la corrección, la revisa y la aplica con motivo. El pedido queda con el precio y el descuento correctos, el pago de la plataforma ajustado al total nuevo, saldo cero, y un rastro en la bitácora.

**Why this priority**: Es lo que bloquea hoy la factura global de noviembre (cinco pedidos) y lo que finanzas tuvo que hacer por SQL sin bitácora el 28-nov.

**Independent Test**: Con un pedido de plataforma cobrado con «Uber Eats en línea» en un turno ya cerrado, pedir la corrección de descuento en vista previa (no cambia nada), aplicarla, y comprobar total, pago, saldo cero, bitácora y que el corte del turno sigue cuadrando lista contra resumen.

**Acceptance Scenarios**:

1. **Given** un pedido de plataforma entregado y cobrado en su totalidad con el método «en línea» de su plataforma, en un turno cerrado, **When** se pide la corrección con un descuento nuevo absorbido por la tienda sin `dry_run: false`, **Then** se ve el antes y el después (renglones, subtotal, descuento, total, pago) y nada cambia.
2. **Given** la misma vista previa, **When** se aplica con motivo e `idempotency_key`, **Then** el descuento, el total y el pago quedan con los valores de la vista previa, el saldo es cero, la bitácora guarda antes, después, motivo y quién, y repetir la misma llave no aplica dos veces.
3. **Given** un pedido de plataforma con un renglón a precio viejo, **When** se corrige el precio unitario del renglón, **Then** se recalculan el importe del renglón, el subtotal, el total y el pago, y el saldo queda en cero.
4. **Given** un pedido cuyo pago (o parte de él) es en efectivo —incluido el «efectivo» de una plataforma— en un turno cerrado, **When** se pide una corrección que movería el total, **Then** se rechaza diciendo que el efectivo de un turno cerrado no se toca.
5. **Given** un pedido que NO es de plataforma, **When** se pide la corrección, **Then** se rechaza.
6. **Given** un usuario sin el permiso de corregir cobros, **When** pide aplicar, **Then** se rechaza con 403 (la vista previa también exige el permiso).

---

### User Story 2 - Editar los modificadores de un renglón ya guardado (Priority: P1)

Finanzas (por el MCP) corrige el aderezo de un renglón de un pedido abierto o pagado: cambia «Catsup» por «Queso para nachos», agrega una cortesía que faltó o quita una opción duplicada. El inventario se repone por lo que sale y se descuenta por lo que entra, y el precio del renglón se recalcula con la lista de precios del pedido.

**Why this priority**: Son los dos pendientes del 28-nov que no se pudieron corregir sin tocar inventario.

**Independent Test**: En un pedido pagado de plataforma, cambiar una opción de modificador de precio cero por otra de precio cero en vista previa y luego aplicarla; comprobar los movimientos de inventario (reposición de la vieja, descuento de la nueva), el renglón y que el total no cambió.

**Acceptance Scenarios**:

1. **Given** un renglón de un pedido pagado con la opción A (precio $0), **When** se cambia a la opción B del mismo grupo (precio $0), **Then** la vista previa muestra los insumos que se reponen y los que se descuentan, y al aplicar el inventario queda así, el total no cambia y la bitácora lo registra.
2. **Given** un renglón al que le faltó una cortesía, **When** se agrega esa opción, **Then** se descuenta su receta y el precio del renglón no cambia si la opción vale $0 en esa plataforma.
3. **Given** un cambio que cambia el precio del renglón en un pedido ya saldado, **When** se pide aplicarlo, **Then** se rechaza y se indica usar la corrección de lo cobrado (Historia 1), para que ningún pedido quede con saldo distinto de cero.
4. **Given** una selección que viola el mínimo o el máximo del grupo en ese producto, **When** se pide la vista previa, **Then** se rechaza nombrando el grupo.
5. **Given** un pedido cancelado o reembolsado, **When** se pide editar, **Then** se rechaza.

---

### User Story 3 - Cambiar el folio de plataforma por el MCP (Priority: P2)

Finanzas corrige o completa el folio de plataforma de un pedido ya guardado, con vista previa, motivo y bitácora, sin escribir por SQL.

**Why this priority**: La pantalla ya lo permite; falta para el agente.

**Independent Test**: Pedir la vista previa del folio nuevo (dice el anterior y el nuevo; avisa si otro pedido ya lo tiene), aplicarla y ver el folio y el evento en la bitácora.

**Acceptance Scenarios**:

1. **Given** un pedido de plataforma sin folio, **When** se aplica un folio con motivo, **Then** queda el folio, quién y cuándo, y el evento con el folio anterior.
2. **Given** un folio que ya tiene otro pedido de la misma plataforma, **When** se aplica, **Then** se rechaza nombrando el pedido que lo tiene (número y fecha); la vista previa avisa que así será.

---

### User Story 4 - Capturar un pedido de plataforma que cuadre con el portal (Priority: P2)

Quien atiende el mostrador captura un pedido que llegó por Uber, DiDi o Rappi. Teclea el total que dice el portal, encuentra el producto equivalente aunque el nombre no coincida, entiende qué opciones van incluidas y cuáles cuestan, y ve la diferencia entre el total del POS y el del portal. Si la diferencia es porque el precio por plataforma del POS está viejo, lo corrige ahí mismo (si tiene permiso) y el pedido cuadra sin descuento. Si es una promoción real, la registra como promoción, diciendo quién la absorbe.

**Why this priority**: Es la causa de fondo de los descuentos inventados; pero no bloquea la factura de noviembre, que se resuelve con la Historia 1.

**Independent Test**: Capturar el pedido de Uber del 28-nov (ramen con mozzarella extra, papas con dos aderezos, una de cortesía) a 1280×854 con un usuario nuevo y comprobar que cuadra con el total del portal sin descuento, corrigiendo el precio viejo desde la captura.

**Acceptance Scenarios**:

1. **Given** una cuenta de plataforma en captura, **When** quien opera teclea el total del portal, **Then** la cuenta muestra todo el tiempo la diferencia contra ese total (de más, de menos o cuadra).
2. **Given** una diferencia y un renglón cuyo precio por plataforma está capturado a mano, **When** quien tiene el permiso de precios por plataforma toca ese renglón, **Then** puede corregir el precio por plataforma del producto (o de la opción) ahí mismo y la cuenta se recalcula.
3. **Given** una plataforma conectada por API, **When** se ve ese renglón, **Then** el precio aparece como puesto por la plataforma y no se ofrece corregirlo.
4. **Given** una diferencia que es promoción, **When** quien opera elige «Promoción de la plataforma», **Then** la cuenta lleva el descuento y quién lo absorbe (tienda o plataforma), y el reporte lo distingue de un descuento de mostrador.
5. **Given** un grupo de opciones con una opción «No Aplica», **When** se elige «No Aplica» junto con otra opción del mismo grupo, **Then** el POS lo impide (son excluyentes).
6. **Given** el buscador de productos, **When** se busca con las palabras del portal en otro orden o por el sabor, **Then** aparece el producto del POS equivalente, y al abrirlo por el sabor esa opción ya viene elegida.

---

### Edge Cases

- **Corte cerrado y su resumen.** Al corregir el pago «en línea» de un turno cerrado, la lista de pagos del turno y la foto del corte (esperado y declarado del método) deben seguir de acuerdo. El método «en línea» se declara solo igual a lo esperado, así que la corrección mueve los dos y la diferencia sigue en cero; el efectivo no se mueve.
- **Liquidación de plataforma ya capturada.** Si el pedido ya tiene la liquidación del documento de pago de la plataforma, la vista previa lo avisa y muestra el bruto reportado contra el total nuevo; aplicar no reescribe la liquidación (es lo que dijo la plataforma).
- **Propina.** La propina del pago no cambia: la corrección ajusta solo el monto. Si el pago tiene propina y la corrección dejaría el monto en cero, se rechaza.
- **Varios pagos.** Si el pedido tiene más de un pago, solo se ajustan los del método «en línea» de su plataforma; si ninguno alcanza a absorber la diferencia sin quedar negativo, se rechaza.
- **Total que sube.** Si la corrección sube el total (precio de portal más alto), el pago de plataforma sube igual: la plataforma cobró eso.
- **Total cero.** Si la corrección deja el total en cero, el pago de plataforma se anula (con su registro de anulación), no queda en cero.
- **Reportes de días viejos.** Corregir un pedido de otro día cambia sus ventas de ese día; la bitácora guarda la fecha de negocio del pedido para explicarlo.
- **Devoluciones.** Un pedido con devolución registrada no se corrige con esta herramienta (se rechaza): mezclar dos correcciones de dinero sobre el mismo cobro no deja un rastro legible.
- **Pedido con la cuenta dividida o pagos con renglones cubiertos.** Lo cubierto por un pago se respeta: si la corrección haría que un pago cubra más de lo que vale lo que cubre, se rechaza.
- **Editar modificadores con el producto agotado o la opción inactiva.** Una opción inactiva no se puede agregar; quitarla sí.
- **Reintento.** La misma `idempotency_key` con otros argumentos se rechaza; con los mismos devuelve el resultado anterior.
- **Aislamiento.** Otra empresa, conexión reciclada y sin empresa: ninguna herramienta ve ni corrige un pedido ajeno.

## Requirements *(mandatory)*

### Functional Requirements

**Corrección de lo cobrado (Historia 1)**

- **FR-001**: El sistema DEBE permitir corregir, en un pedido de plataforma no cancelado ni reembolsado, el precio unitario de uno o varios renglones y el descuento de la orden, en una sola operación.
- **FR-002**: La corrección DEBE recalcular el importe de cada renglón, el subtotal, el descuento, el total y los pagos, y el pedido DEBE quedar con saldo cero si estaba saldado.
- **FR-003**: La corrección DEBE ajustar solo pagos cuyo método pertenece a la plataforma del pedido y no afecta el cajón, sin terminal de tarjeta. En un turno cerrado se decide con la foto del corte: solo si ese método se registró sin tocar el cajón y con lo declarado igual a lo esperado. Si el pedido tiene un pago que afecta el cajón en un turno cerrado y la corrección cambia el total, DEBE rechazarse.
- **FR-004**: La corrección DEBE poder aplicarse aunque el turno del pago esté cerrado, y en ese caso DEBE mover lo esperado y lo declarado del método en la foto del corte por la misma diferencia, de modo que lista y resumen sigan derivándose del mismo predicado y la diferencia del método no cambie.
- **FR-005**: El descuento corregido DEBE guardar quién lo absorbe: la tienda o la plataforma. Un descuento capturado sin esa información se considera de mostrador.
- **FR-006**: La corrección DEBE exigir motivo (1 a 200 letras), un permiso propio de «corregir cobros de plataforma» que el producto da solo al rol de administración, y DEBE dejar en la bitácora el antes y el después de renglones, descuento, total y pagos, la fecha de negocio del pedido y el motivo.
- **FR-007**: Un pedido con devolución registrada o que no sea de plataforma DEBE rechazarse.
- **FR-008**: Si el pedido tiene liquidación de plataforma capturada, la vista previa DEBE mostrarla junto al total nuevo; aplicar no la modifica.

**Edición de modificadores (Historia 2)**

- **FR-009**: El sistema DEBE permitir reemplazar el conjunto de opciones de modificador de un renglón de un pedido abierto, entregado o saldado (no cancelado ni reembolsado), validando mínimos y máximos de cada grupo del producto.
- **FR-010**: Al aplicar, el inventario DEBE reponer lo que descontaron las opciones que salen y descontar lo de las que entran, en el almacén donde se descontó el renglón, con movimientos ligados al pedido y al renglón.
- **FR-011**: El precio del renglón DEBE recalcularse con la lista de precios de la plataforma del pedido. Si el pedido tiene pagos y el precio cambia, DEBE rechazarse remitiendo a la corrección de lo cobrado; si no tiene pagos, el total se recalcula.
- **FR-012**: La edición DEBE exigir motivo, el permiso de corregir cobros si el pedido ya tiene pagos (el de capturar pedidos si no), y dejar el antes y el después en la bitácora.

**Folio de plataforma (Historia 3)**

- **FR-013**: El MCP DEBE ofrecer cambiar el folio de plataforma de un pedido con el mismo permiso y las mismas reglas que la pantalla; un folio que ya tiene otro pedido se rechaza nombrando a ese pedido.

**Reglas comunes del MCP**

- **FR-014**: Las tres herramientas DEBEN responder con vista previa por omisión (`dry_run` verdadero), exigir `idempotency_key` al aplicar, y aplicar exactamente lo que mostró la vista previa o rechazar si el pedido cambió entre una y otra.

**Captura que cuadra con el portal (Historia 4)**

- **FR-015**: Una cuenta de plataforma en captura DEBE aceptar el total del portal y mostrar en todo momento la diferencia contra el total de la cuenta.
- **FR-016**: Desde un renglón de una cuenta de plataforma, quien tenga el permiso de precios por plataforma DEBE poder corregir el precio por plataforma del producto o de una opción, y la cuenta se recalcula. Si la plataforma está conectada por API, el precio se muestra como puesto por la plataforma y no se ofrece corregirlo.
- **FR-017**: Una cuenta de plataforma DEBE ofrecer registrar una diferencia como «promoción de la plataforma» con quién la absorbe, distinta del descuento de mostrador, sin bloquear el descuento de mostrador.
- **FR-018**: Una opción llamada como la de «no aplica» de un grupo DEBE ser excluyente con el resto de ese grupo al capturar.
- **FR-019**: El buscador de la captura DEBE encontrar un producto aunque las palabras del portal vengan en otro orden o con otra puntuación («Cheese Ottogi» encuentra «Ramen Cheese - Ottogi»), por sus otros nombres ya capturados, y por el nombre de una de sus opciones («Nutella» encuentra el producto que la ofrece como sabor), dejando esa opción elegida al abrirlo.

**Defectos que encontró la medición del flujo actual (cada uno con su test de regresión)**

- **FR-020**: El aviso «se cobró en otra tableta» DEBE salir solo cuando lo cobrado de la cuenta sube. Hoy sale cuando lo que falta por cobrar baja sin que baje ningún renglón, y eso es justo lo que pasa al corregir un precio a la baja desde esta misma tableta: el aviso dice que se cobró algo que nadie cobró.
- **FR-021**: Cuando dos grupos de un renglón tienen opciones con el mismo nombre (incluido y extra), el renglón y la comanda DEBEN distinguirlas (p. ej. «Extra: …»), para que no se lea el mismo nombre dos veces.
- **FR-022**: El cobro con un método de plataforma NO DEBE ofrecer propina: la propina de un pedido de plataforma no pasa por la caja.
- **FR-023**: Corregir el precio por plataforma desde la captura DEBE decir, antes de guardar, que el cambio aplica a los pedidos siguientes de esa plataforma (no solo a éste) y mostrar el precio anterior.

- **FR-024**: Con más renglones de los que caben, la cuenta DEBE desplazarse; ningún renglón se encoge por debajo de su contenido (hoy se aplastan a 44 px y el texto se encima).

- **FR-025**: Con el total del portal tecleado y una diferencia distinta de cero, «Enviar y cobrar» DEBE mostrar primero la diferencia y su causa, con la opción de cobrar así; cuadrando, cobra directo. Con diferencia de menos, no se ofrece «Es promoción».
- **FR-026**: Una promoción registrada en la captura DEBE poder cambiar de absorbente o quitarse desde la misma hoja; cambiar el total del portal después no la recalcula.
- **FR-027**: La edición de modificadores y la cancelación de un renglón DEBEN reponer el NETO de lo que el renglón descontó menos lo ya repuesto: ninguna secuencia de quitar, agregar o cancelar repone más de lo que salió.

### Key Entities

- **Pedido de plataforma**: pedido con plataforma de reparto; tiene renglones con opciones, descuento (ahora con quién lo absorbe), total, pagos y, opcionalmente, folio y liquidación.
- **Corrección de cobro**: el hecho de que alguien cambió precios o descuento de un pedido ya cobrado; guarda antes, después, motivo, quién, cuándo y la fecha de negocio del pedido.
- **Foto del corte**: lo esperado y lo declarado por método en un turno cerrado; se mueve solo para métodos de plataforma que no afectan el cajón.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Finanzas corrige los cinco pedidos de noviembre y los dos del 28-nov sin escribir por SQL, cada uno con evento en la bitácora.
- **SC-002**: Después de una corrección en un turno cerrado, la suma de pagos por método del turno coincide con la foto del corte en el 100% de los métodos.
- **SC-003**: Ningún pedido corregido queda con saldo distinto de cero.
- **SC-004**: Un usuario nuevo captura el pedido de Uber del 28-nov a 1280×854 y lo deja cuadrado con el total del portal sin descuento, en menos toques que el flujo actual medido.
- **SC-005**: Ninguna corrección de un pedido toca un pago que afecta el cajón de un turno cerrado.

## Assumptions

- El permiso nuevo de corregir cobros llega por herencia solo al rol de administración; las empresas pueden dárselo a otros roles.
- «Quién absorbe» tiene dos valores (tienda, plataforma); modelar promociones completas (2x1, regalos) queda fuera y la puerta del principio VIII sigue abierta.
- La pantalla de corrección de cobros para personas no entra: hoy la usa finanzas por el MCP. Se puede agregar después al mismo costo.
- El inventario de pedidos viejos no se recalcula: lo heredado se ajusta con conteo. La edición de modificadores sí mueve inventario de aquí en adelante, para el pedido que se edita.
- El agente de finanzas usa una credencial de un usuario con el permiso necesario.
- Fuera de alcance: bloquear descuentos, tocar efectivo de turnos cerrados, promociones completas.
