# Feature Specification: Pago rebotado

**Feature Branch**: `102-pago-rebotado`

**Created**: 2026-12-05

**Status**: Draft

**Input**: Solicitud de finanzas (buzón, 2-dic): una venta de mostrador entregada se cobró por transferencia; días después el banco devolvió la transferencia. El producto salió, el turno ya cerró y el sistema la cuenta como cobrada. Decisiones del dueño del 3-dic.

## Contexto

Hoy no hay camino para registrar que un pago nunca llegó:

- **Dar por perdido** exige que el pedido deba algo y tenga al menos un pago: con el pago completo responde «ya está pagado».
- **Devolver un pago** solo se permite con su turno abierto: el de un turno cerrado ya se arqueó.
- **Cancelar** regresa el inventario de una comida que sí salió, y con pagos tampoco se permite.

Decisiones del dueño (3-dic, no se re-litigan):

1. Caso nuevo «pago rebotado»: se marca un pago ya registrado como rebotado porque el dinero nunca llegó, con motivo obligatorio, aunque su turno esté cerrado. Solo métodos que no tocan el cajón (transferencia y parecidos); efectivo nunca. No mueve el arqueo del turno cerrado.
2. En la misma operación se da por perdido lo que quede por cobrar, aunque el pedido quede sin un solo pago vivo. El inventario no se regresa.
3. La pérdida cuenta en la fecha de negocio del día en que se registra. La venta original y su turno no se reescriben.
4. Queda en la bitácora del pedido: el rebote (método, monto, propina, motivo, quién) y el dar por perdido.
5. Se hace con una herramienta del agente con vista previa, ensayo, llave de idempotencia, motivo y bitácora, como las de la spec 100. Sin pantalla nueva.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Registrar un pago rebotado de una venta ya entregada (Priority: P1)

Finanzas se entera de que una transferencia con la que se cobró una venta entregada fue devuelta por el banco. Desde el agente pide la vista previa: ve el pago, su turno (cerrado), cuánto se dará por perdido y en qué fecha de negocio cae. Aplica con su motivo. La venta sigue entregada, el inventario no se mueve, el pedido ya no debe nada, la pérdida aparece en el día de hoy y el corte de aquel turno queda como se firmó.

**Why this priority**: Es la solicitud real: hoy no hay forma de registrarlo y el sistema cuenta como cobrado un dinero que no existe.

**Independent Test**: Con un pedido entregado y cobrado completo por transferencia en un turno cerrado, se registra el rebote y se verifica pedido, bitácora, Ventas de los dos días y el corte del turno.

**Acceptance Scenarios**:

1. **Given** un pedido de mostrador entregado, cobrado completo con transferencia en un turno cerrado, **When** se pide la vista previa del rebote, **Then** se ve el pago, que su turno está cerrado, el monto que se dará por perdido (el del pago) y la fecha de negocio de hoy, y nada cambia.
2. **Given** lo mismo, **When** se aplica con motivo, **Then** el pago queda marcado como rebotado, el pedido sigue entregado, no debe nada, y lo perdido es el monto del pago con fecha de negocio de hoy.
3. **Given** el rebote aplicado, **When** se consulta Ventas del día de la venta, **Then** dice lo mismo que antes del rebote (cobrado, por método, perdido).
4. **Given** el rebote aplicado, **When** se consulta Ventas de hoy, **Then** el cobrado de ese método y el total bajan lo rebotado, y «Perdido» sube el monto dado por perdido.
5. **Given** el rebote aplicado, **When** se consulta el corte de aquel turno, **Then** su lista de pagos, su esperado y declarado por método y su diferencia no cambian.
6. **Given** el rebote aplicado, **When** se consulta la bitácora del pedido, **Then** hay un evento del rebote (método, monto, propina, motivo, quién) y uno de dar por perdido.
7. **Given** el rebote aplicado, **Then** las existencias no tienen un solo movimiento nuevo.

---

### User Story 2 - Pedido con más de un pago, solo uno rebota (Priority: P2)

Una venta se pagó mitad en efectivo y mitad por transferencia; solo la transferencia rebota. Se pierde solo lo rebotado; el efectivo sigue cobrado.

**Why this priority**: Es la forma parcial del caso principal y define que la pérdida es exactamente lo que quedó sin cubrir.

**Independent Test**: Pedido con dos pagos, se registra el rebote de uno y se verifica que lo perdido es su monto y que el otro pago sigue contado.

**Acceptance Scenarios**:

1. **Given** un pedido entregado con un pago en efectivo y otro por transferencia, **When** rebota la transferencia, **Then** lo perdido es el monto de la transferencia y el efectivo sigue cobrado.
2. **Given** el mismo pedido, **When** se pide el rebote del pago en efectivo, **Then** se rechaza diciendo que el efectivo no rebota.

---

### User Story 3 - Ver el rebote donde ya se ven los pagos (Priority: P3)

Quien abre la venta en Ventas ve el pago marcado como rebotado y no lo cuenta como cobrado; en el resumen de Ventas del día del rebote, el medio de pago dice cuánto se le restó por rebotes.

**Why this priority**: Sin esto, la pantalla muestra un pago que no existe y un total que baja sin explicación.

**Independent Test**: Tras un rebote, abrir el detalle de la venta y el resumen de Ventas del día.

**Acceptance Scenarios**:

1. **Given** un pago rebotado, **When** se abre el detalle de la venta, **Then** el pago aparece marcado «rebotado» y lo cobrado no lo incluye.
2. **Given** un rebote registrado hoy, **When** se ve el resumen de Ventas de hoy, **Then** el medio de pago dice el monto ya restado por rebotes.

---

### Edge Cases

- **Pago con propina**: el rebote registra la propina; la propina rebotada se resta de las propinas de ese método el día del rebote. Lo dado por perdido es solo el dinero de la venta, no la propina.
- **Pedido de plataforma**: no aplica (lo paga la plataforma); se rechaza.
- **Pago que toca el cajón** (efectivo, también el «efectivo» de una plataforma): se rechaza.
- **Pedido no entregado, cancelado o reembolsado**: se rechaza.
- **Pedido que ya se dio por perdido** (incluido un segundo rebote en el mismo pedido): se rechaza diciéndolo; hoy cabe una pérdida por pedido y la fecha de la primera no se reescribe.
- **Propina ya entregada al personal**: el rebote procede; la vista previa y la bitácora dicen cuánto de la propina ya se entregó. La propina no entregada deja de ofrecerse por entregar.
- **Pago con devoluciones de su método que quedarían sin cubrir**: se rechaza.
- **Dos rebotes del mismo pago**: el segundo se rechaza como conflicto; el reintento con la misma llave de idempotencia devuelve el mismo resultado sin aplicar dos veces.
- **El pedido cambió entre la vista previa y aplicar**: se rechaza y se pide otra vista previa.
- **Después del rebote**: ese pago no se puede devolver ni anular, y el pedido no se puede cancelar ni volver a dar por perdido.
- **Turno del pago abierto**: también se permite; el pago sigue contado en ese turno (no mueve su arqueo) y el rebote cuenta en Ventas del día.
- **Sin turno abierto hoy**: se permite; el rebote no pertenece a ningún turno.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: El sistema DEBE permitir marcar como rebotado un pago ya registrado de un pedido de mostrador entregado, con motivo obligatorio (1 a 200 letras), aunque el turno del pago esté cerrado.
- **FR-002**: Solo DEBE aceptarse un pago cuyo método no toca el cajón; un pago que toca el cajón DEBE rechazarse.
- **FR-003**: En la misma operación, el sistema DEBE dar por perdido lo que el pedido quede debiendo sin ese pago, aunque no le quede un solo pago vivo, con la fecha de negocio del día en que se registra.
- **FR-004**: El rebote NO DEBE mover inventario, ni cambiar el estado del pedido, ni reescribir la lista de pagos, el esperado, el declarado o la diferencia de ningún turno.
- **FR-005**: Ventas de un día anterior al rebote NO DEBE cambiar. Ventas del día del rebote DEBE restar lo rebotado del cobrado de su método (y la propina rebotada de sus propinas) y sumar lo dado por perdido a «Perdido».
- **FR-006**: Un peso rebotado DEBE contarse una sola vez en un periodo que incluya el día de la venta y el del rebote: no como cobrado y como perdido a la vez.
- **FR-007**: El sistema DEBE rechazar: pedido de plataforma, pedido no entregado, pedido ya dado por perdido, pago ya rebotado, pago que no es del pedido y pago cuyo método quedaría con devoluciones sin cubrir.
- **FR-008**: El sistema DEBE dejar en la bitácora del pedido, en la misma transacción, un evento del rebote (pago, método, monto, propina, motivo, quién) y uno de dar por perdido (monto, motivo).
- **FR-009**: Un pago rebotado NO DEBE poder devolverse ni anularse, ni contar como cobrado para devolver dinero; un pedido con lo perdido NO DEBE poder cancelarse.
- **FR-010**: La operación DEBE exigir el permiso existente de corregir lo cobrado; sin él, se rechaza también la vista previa.
- **FR-011**: El agente DEBE tener una herramienta con vista previa por omisión, ensayo, llave de idempotencia, motivo y versión esperada (la que da la vista previa); aplicar con una versión distinta se rechaza.
- **FR-012**: El detalle de la venta DEBE marcar el pago como rebotado y no contarlo en lo cobrado; el medio de pago en el resumen de Ventas DEBE decir lo ya restado por rebotes.
- **FR-013**: Lo que el pedido debe («por cobrar») NO DEBE cambiar por el rebote: al terminar, el pedido no debe nada y no bloquea el cierre de caja.
- **FR-014**: Lo que un pedido pagó y lo que debe DEBEN calcularse con los pagos no rebotados en todas las pantallas y consultas por pedido; los reportes por día y por turno cuentan el pago donde ocurrió.
- **FR-015**: La propina de un pago rebotado NO DEBE ofrecerse como «por entregar»; lo ya entregado no se reescribe.

### Key Entities

- **Pago rebotado**: un pago existente que además guarda cuándo, quién, por qué y en qué fecha de negocio se supo que el dinero nunca llegó. Sigue siendo parte de su turno.
- **Lo perdido del pedido**: lo que ya existe para «cancelar lo que falta» (monto, motivo, quién, cuándo, fecha de negocio); el rebote lo llena con lo que quedó sin cubrir.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Finanzas registra un pago rebotado de un turno cerrado en una sola operación (vista previa y aplicar), sin intervención técnica.
- **SC-002**: En el 100% de los rebotes, Ventas de los días anteriores y el corte del turno del pago dicen lo mismo antes y después.
- **SC-003**: En un periodo que incluye la venta y el rebote, cobrado + perdido de ese pedido suma exactamente su total: ningún peso aparece dos veces.
- **SC-004**: Ningún rebote genera un movimiento de inventario.
- **SC-005**: Cero rebotes aceptados sobre pagos en efectivo o pedidos de plataforma.

## Assumptions

- El permiso de corregir lo cobrado (hoy solo del rol sugerido de administración) es el adecuado: es la misma familia de «corregir dinero de un pedido ya cobrado con su turno cerrado».
- La propina rebotada se registra y se resta de las propinas por método del día del rebote; el reporte de reparto de propinas por empleado no se reescribe (la propina ya se entregó a quien cobró).
- El rebote no se asigna a ningún turno: no es una operación de caja.
- No hay deshacer de un rebote: si se registró por error, es una corrección futura (fuera de alcance).
- El correo del resumen diario ya enviado no se reenvía.
