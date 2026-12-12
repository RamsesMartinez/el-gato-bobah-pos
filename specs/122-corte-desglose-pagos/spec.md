# Feature Specification: Desglose por forma de pago en el correo del cierre

**Feature Branch**: `122-corte-desglose-pagos`

**Created**: 2026-12-12

**Status**: Draft

**Input**: User description: "En el correo diario de resumen del cierre, agregar el desglose del total cobrado por forma de pago, para saber cuánto se pagó en efectivo, en tarjeta y por plataforma."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Ver de qué se compone lo cobrado del día (Priority: P1)

El dueño recibe cada día el correo «Cierre del día» con una cifra «Cobrado». Quiere ver, en el mismo correo, cuánto de esa cifra entró en efectivo, cuánto por cada tarjeta (terminal) y cuánto por cada plataforma de reparto, sin abrir el sistema.

**Why this priority**: es todo el encargo; sin esto el correo dice un total que no se puede conciliar con el depósito del banco ni con el de cada plataforma.

**Independent Test**: cerrar un día con cobros en efectivo, tarjeta y una plataforma, generar el correo y comprobar que la sección «Cobrado por forma de pago» trae un renglón por forma y que la suma es igual a «Cobrado».

**Acceptance Scenarios**:

1. **Given** un día con cobros en efectivo, en una terminal de tarjeta y en una plataforma, **When** se arma el correo del cierre, **Then** hay una sección «Cobrado por forma de pago» con un renglón para cada una, con el nombre que les da el sistema (la terminal por su nombre, la plataforma por el suyo, p. ej. Uber Eats, DiDi Food, Rappi).
2. **Given** ese correo, **When** se suman los renglones, **Then** el resultado es exactamente la cifra «Cobrado» del encabezado.
3. **Given** un pedido pagado parte en efectivo y parte con tarjeta, **When** se arma el correo, **Then** cada parte cuenta en su forma de pago por su monto, y el pedido no se cuenta dos veces.
4. **Given** un cobro devuelto o de un pedido cancelado, **When** se arma el correo, **Then** no aparece en el desglose, igual que no aparece en «Cobrado».

### User Story 2 - No confundir lo que no es venta (Priority: P2)

Las propinas y el fondo de caja pasan por la caja pero no son ingreso. El correo no debe sumarlos al desglose.

**Why this priority**: evita reportar dinero que el negocio no tuvo.

**Independent Test**: un día con propinas; el desglose suma «Cobrado» y no incluye propinas; el correo dice que las propinas van aparte y no suman.

**Acceptance Scenarios**:

1. **Given** cobros con propina, **When** se arma el correo, **Then** los renglones del desglose no incluyen propinas, y el correo dice que las propinas (sección existente) no suman al total.
2. **Given** un turno con fondo de caja, **When** se arma el correo, **Then** el fondo no aparece en el desglose.

### Edge Cases

- Día sin cobros: la sección dice «Sin cobros.» en vez de una tabla vacía.
- Dos terminales con tarjeta: un renglón por terminal; un cobro con tarjeta sin terminal registrada (anterior a las terminales) sale como la tarjeta sin nombre de terminal, no se pierde.
- Una forma de pago renombrada o archivada después: se muestra el nombre que tenía el cobro, y el total sigue cuadrando.
- Un día con muchas formas de pago: el correo sigue legible (una tabla de dos columnas).
- Reenvío del reporte de un día pasado: el desglose sale con los datos guardados de ese día, igual que el resto del correo.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: El correo del cierre MUST incluir una sección «Cobrado por forma de pago» con un renglón por forma (efectivo, cada terminal de tarjeta, cada plataforma por su nombre).
- **FR-002**: El desglose MUST salir del mismo conjunto de cobros que la cifra «Cobrado» (turnos cerrados del día de negocio) y su suma MUST ser exactamente esa cifra.
- **FR-003**: Un pago dividido MUST contar en cada forma de pago por el monto de cada parte, sin duplicar el pedido.
- **FR-004**: Los cobros devueltos o de pedidos cancelados MUST quedar fuera del desglose igual que quedan fuera de «Cobrado».
- **FR-005**: Las propinas y el fondo de caja MUST NOT sumarse al desglose; el correo MUST decir que las propinas van aparte y no suman.
- **FR-006**: Con cero cobros la sección MUST decir que no hubo cobros.
- **FR-007**: El desglose MUST ir también en la versión de texto plano del correo y en el reenvío de reportes.
- **FR-008**: Una prueba de integración MUST fallar nombrando la forma de pago o el concepto que se duplicó o se perdió cuando el desglose no suma el total.
- **FR-009**: No hay cambios de esquema ni migración.

### Key Entities

- **Cobro (pago de un pedido)**: monto, propina aparte, forma de pago, terminal de tarjeta si la hubo, turno en que se cobró.
- **Forma de pago**: efectivo, tarjeta (por terminal) o plataforma de reparto, con su nombre.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: En el 100% de los días con cobros, la suma de los renglones del desglose es igual a «Cobrado» (centavo a centavo).
- **SC-002**: El dueño responde «cuánto fue en efectivo, en tarjeta y por cada plataforma» leyendo solo el correo.
- **SC-003**: El correo se ve bien en el cliente de correo a 600 px de ancho y en texto plano.

## Assumptions

- Es solo un correo: no hay pantalla nueva en `web/`, así que `/maquetas` no aplica.
- El estilo y la estructura de secciones son los del correo existente; el criterio de diseño lo toma quien implementa (el dueño lo delegó).
- «Cobrado» sigue siendo sin propinas y antes de devoluciones parciales, como hoy.
- La clasificación de cada peso es una sola vez (constitución III): lo que no es venta va aparte.
