# Feature Specification: Tomar pedidos con la caja cerrada

**Feature Branch**: `108-vender-sin-caja`

**Created**: 2026-12-10

**Status**: Draft

**Input**: User description: "Vender sin caja abierta: «tomar pedidos sí, cobrar no». Sin caja
abierta se puede tomar un pedido y mandarlo a cocina, también la captura manual de un pedido de
plataforma. Sin caja abierta no se cobra. Franja «La caja está cerrada» en las pantallas de venta,
con botón «Abrir caja» solo para quien tiene el permiso. Al intentar cobrar sin caja, mensaje claro
y el mismo camino para abrirla. El pedido tomado sin caja entra al turno que se abra después,
reusando el mecanismo de los pedidos de plataforma que llegan con la caja cerrada. El pedido de
plataforma por API no cambia."

## Contexto

Hoy, con la caja principal cerrada, la pantalla de Vender no se muestra: dice «No hay caja
abierta» y nada más. Si llega un cliente antes de que alguien abra caja, o quien abre está
ocupado, la cocina no recibe el pedido. Los pedidos de Uber Eats y DiDi que llegan por la API ya
se aceptan con la caja cerrada y entran al turno que se abre después.

El dueño revisó cómo lo resuelven otros sistemas (2026-12-10): unos muestran un aviso con botón
para abrir caja, otros bloquean la venta sin turno. Su decisión, tomada y que no se vuelve a
preguntar: **tomar pedidos sí, cobrar no**.

- Tomar el pedido y mandarlo a cocina no mueve dinero: no hace falta un corte que lo reciba.
- Cobrar sí: un cobro sin turno no cae en ningún corte, y el siguiente no cuadra con el fondo que
  se contó al abrir.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Tomar un pedido con la caja cerrada (Priority: P1)

Quien atiende el mostrador llega antes de que se abra la caja. Entra a Vender, ve una franja que
dice que la caja está cerrada, captura el pedido del cliente y lo manda a cocina. La comanda sale
y el pedido aparece en el tablero de Pedidos y en las cuentas en curso, igual que cualquier otro.

**Why this priority**: es lo que hoy detiene la operación. Sin esto, el cliente espera a que alguien
abra caja.

**Independent Test**: con la caja principal cerrada, capturar un pedido en Vender y mandarlo a
cocina; el pedido existe, tiene nombre para cantarlo, sale la comanda y se ve en Pedidos.

**Acceptance Scenarios**:

1. **Given** la caja principal cerrada, **When** quien atiende entra a Vender, **Then** ve el
   catálogo y la cuenta como siempre, con una franja arriba que dice «La caja está cerrada».
2. **Given** la caja cerrada y una cuenta con productos, **When** la manda a cocina, **Then** el
   pedido se crea, recibe su nombre y sale la comanda.
3. **Given** la caja cerrada, **When** captura a mano un pedido de una plataforma (con su folio),
   **Then** el pedido se crea igual que con caja abierta.
4. **Given** un pedido tomado sin caja, **When** se mira el tablero de Pedidos o «Pedidos por
   cobrar», **Then** el pedido aparece con lo que le falta.
5. **Given** un pedido tomado sin caja, **When** se cancela, se le quita un producto, se le cambian
   opciones o se entrega, **Then** funciona igual que en un pedido del turno abierto.

---

### User Story 2 - No se cobra sin caja, y el camino para abrirla está a la mano (Priority: P1)

Con la caja cerrada, quien intenta cobrar recibe un mensaje claro: hay que abrir la caja para
cobrar. Si tiene permiso de abrir caja, ahí mismo tiene el botón «Abrir caja»; si no, el mensaje
le dice que se lo pida a quien pueda.

**Why this priority**: es la otra mitad de la decisión. Un cobro sin turno descuadra el corte.

**Independent Test**: con la caja cerrada, intentar cobrar un pedido; el cobro no se registra y la
pantalla dice qué hacer, con el botón solo si el usuario tiene el permiso.

**Acceptance Scenarios**:

1. **Given** la caja cerrada y un pedido por cobrar, **When** se intenta cobrar, **Then** no se
   registra ningún pago y se ve «Abre la caja para cobrar» (o equivalente) en lugar de un error
   genérico.
2. **Given** un usuario con permiso de abrir caja, **When** ve la franja o el aviso al cobrar,
   **Then** tiene un botón «Abrir caja» que lo lleva a abrirla.
3. **Given** un usuario sin permiso de abrir caja, **When** ve la franja o el aviso al cobrar,
   **Then** ve solo el texto, sin botón.
4. **Given** que otra tableta abre la caja, **When** pasa el siguiente refresco del estado de caja,
   **Then** la franja desaparece sola y se puede cobrar.

---

### User Story 3 - Lo tomado sin caja entra al turno que se abre (Priority: P1)

Al abrir la caja principal de la sucursal, los pedidos que se tomaron mientras estaba cerrada
pasan a ser de ese turno: se cobran ahí, salen en las ventas del turno y en su corte, una sola vez.

**Why this priority**: sin esto, esos pedidos no estarían en ningún corte, y la regla de cerrar
caja sin pedidos pendientes no los vería.

**Independent Test**: tomar un pedido con la caja cerrada, abrir la caja, cobrarlo y cerrar; el
pedido aparece en las ventas de ese turno una vez y el corte cuadra.

**Acceptance Scenarios**:

1. **Given** un pedido tomado sin caja, **When** se abre la caja principal de su sucursal, **Then**
   el pedido pasa a ese turno.
2. **Given** un pedido tomado sin caja ayer (la caja no se abrió en todo el día), **When** se abre
   la caja hoy, **Then** el pedido entra al turno de hoy y conserva su fecha de venta de ayer en los
   reportes por día.
3. **Given** un pedido tomado sin caja en la sucursal A, **When** se abre la caja de la sucursal B,
   **Then** el pedido sigue sin turno hasta que abra la caja de A.
4. **Given** un pedido reclamado por el turno, **When** se cierra la caja con ese pedido sin cobrar,
   **Then** el cierre lo trata como cualquier pedido pendiente del turno.
5. **Given** un pedido de plataforma que llegó por la API con la caja cerrada, **When** se abre la
   caja, **Then** se comporta exactamente como hoy.

### Edge Cases

- **Nombre del pedido**: dos pedidos tomados sin caja no reciben el mismo nombre, y al entrar al
  turno no chocan con otro del mismo turno. Si por alguna razón chocaran, el turno se abre igual y
  el repetido cambia de número, nunca la apertura falla.
- **Dos tabletas**: una abre la caja mientras otra manda un pedido; el pedido queda en el turno que
  se abre, nunca fuera de todo turno.
- **Reenvío del mismo pedido** (misma cuenta, doble toque o red lenta): devuelve el pedido ya creado,
  haya o no caja abierta.
- **Mover productos** entre dos pedidos sin turno funciona; entre uno sin turno y uno del turno
  abierto no (son turnos distintos), con el mismo mensaje de hoy.
- **Dividir la cuenta** de un pedido sin turno: requiere cobrar, así que espera a que se abra la caja.
- **Inventario y costo**: tomar el pedido sin caja descuenta inventario y guarda su costo igual que
  con caja; reclamarlo no vuelve a descontar ni cambia el costo.
- **Cerrar la caja** no espera a los pedidos que se tomen después de cerrarla.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Con la caja principal de la sucursal cerrada, el sistema DEBE permitir crear un
  pedido y mandarlo a cocina desde Vender (cuenta nueva y envío de cuenta), incluida la captura
  manual de un pedido de plataforma.
- **FR-002**: Con la caja principal cerrada, el sistema DEBE seguir rechazando todo cobro, y el
  rechazo DEBE ser accionable en pantalla: texto que dice que hay que abrir caja y, solo con permiso
  de abrir caja, el botón para abrirla.
- **FR-003**: Las pantallas de venta (Vender y Pedidos) DEBEN mostrar una franja superior «La caja
  está cerrada» mientras la caja principal esté cerrada (en Pedidos, en la vista de pedidos en curso,
  que es donde se cobra); con el permiso de abrir caja la franja
  trae el botón «Abrir caja», sin él solo el texto. El permiso se decide por permiso, nunca por
  nombre de rol.
- **FR-004**: Al abrir la caja principal de una sucursal, el sistema DEBE pasar a ese turno todos los
  pedidos tomados sin caja en esa sucursal desde el cierre anterior de esa caja, en la misma
  operación que abre el turno; si la apertura falla, los pedidos siguen sin turno.
- **FR-005**: Un pedido tomado sin caja DEBE contar en el corte del turno que lo reclama y en
  ningún otro, una sola vez, y conservar su fecha de venta para los reportes por día. Si la apertura
  no lo alcanzó (por ejemplo, es más viejo que el cierre anterior), entra al turno en que se cobra.
- **FR-006**: El nombre con que se canta un pedido tomado sin caja DEBE ser único entre los pedidos
  que entrarán juntos al siguiente turno; reclamar nunca DEBE hacer fallar la apertura por un
  nombre repetido.
- **FR-007**: Un pedido que se crea mientras otra tableta abre la caja DEBE terminar en ese turno
  (o sin turno y reclamado por esa apertura), nunca fuera de todo turno.
- **FR-008**: Mientras no tiene turno, un pedido vivo (abierto o listo) DEBE poder cancelarse,
  editarse, recibir y dar productos con otro pedido sin turno, y entregarse como un pedido del turno
  abierto.
- **FR-009**: El reenvío de un pedido ya creado (misma llave del cliente) DEBE devolver el pedido
  existente sin crear otro, con o sin caja.
- **FR-010**: El flujo de los pedidos de plataforma que llegan por la API (aceptar, entrar al turno
  al abrir) NO DEBE cambiar.
- **FR-011**: Tomar un pedido sin caja DEBE descontar inventario y guardar su costo igual que con
  caja; reclamarlo no DEBE moverlos.

### Key Entities

- **Pedido sin turno**: pedido tomado con la caja principal cerrada. Tiene fecha de venta,
  sucursal, nombre y renglones como cualquier otro; le falta el turno, que recibe al abrirse la
  caja de su sucursal.
- **Turno de caja**: el periodo entre abrir y cerrar la caja principal; al abrirse reclama los
  pedidos sin turno de su sucursal.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Con la caja cerrada, un pedido se captura y llega a cocina en el mismo número de toques
  que con la caja abierta.
- **SC-002**: 0 pagos registrados con la caja cerrada.
- **SC-003**: Todo pedido tomado sin caja aparece en exactamente un corte (el del turno que lo
  reclama), verificado con una prueba que falla si aparece en cero o en dos.
- **SC-004**: Un usuario nuevo, con la caja cerrada, entiende en su primer intento por qué no puede
  cobrar y qué hacer, sin ayuda.

## Fuera de alcance

- **Feature siguiente (decisión del dueño, 2026-12-10)**: que cada empresa configure «cobrar sin usar
  arqueos de caja» como ajuste del negocio. No se construye aquí; esta feature no da por hecho en
  código nuevo que todo pedido o todo pago tenga turno (lo nuevo tolera el turno nulo), para no
  cerrarle la puerta (principio VIII). Que la caja principal deba llevar arqueo (0099) lo resuelve
  esa feature.

## Assumptions

- «Abrir caja» es el permiso existente de operar la caja (el mismo que hoy decide el botón «Abrir
  caja» de Vender).
- La caja que reclama es la principal de la sucursal, como con los pedidos de plataforma.
- Los pedidos de plataforma por API conservan su regla actual de qué día reclaman.
- No se construye abrir caja con fecha anterior (otro sistema lo permite): ya existe la apertura con
  hora movida hacia atrás y no se toca.
