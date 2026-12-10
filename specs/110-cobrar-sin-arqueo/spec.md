# Feature Specification: Cobrar sin abrir caja, como ajuste del negocio

**Feature Branch**: `110-cobrar-sin-arqueo`

**Created**: 2026-12-10

**Status**: Draft

**Input**: Decisión del dueño, 2026-12-10: «las tiendas que nos usen deberían tener la libertad de
configurar su negocio, si así lo desean, de que puedan cobrar sin necesidad de usar los arqueos de
caja, para que eso también sea una configuración de negocios». Es la «feature siguiente» que dejó
escrita la spec 108 (tomar pedidos con la caja cerrada).

## Contexto

Hoy todo cobro exige la caja principal abierta: alguien cuenta el fondo al abrir, el turno junta lo
que se cobra y al cerrar se cuenta el cajón (el arqueo). La spec 108 permitió tomar pedidos con la
caja cerrada, pero cobrar sigue pidiendo turno.

Hay negocios de comida que no trabajan así: una fonda donde la dueña cobra y guarda el dinero, una
taquería sin cajón. Para ellos abrir y cerrar caja es un trámite que no controla nada. Este ajuste
les deja cobrar sin turno. Lo que pierden a cambio, y lo saben al encenderlo: no hay corte de caja
ni diferencia contra lo contado. Las ventas, los cobros y los gastos siguen registrándose con su día.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Encender «Cobrar sin abrir caja» (Priority: P1)

Quien configura la caja del negocio entra a Ajustes del negocio, sección Caja, y enciende «Cobrar
sin abrir caja». Antes de confirmar ve qué cambia: no habrá cortes ni arqueos, y se cobra sin abrir
caja. Si hay una caja abierta, el sistema le pide cerrarla primero.

**Why this priority**: sin el ajuste no hay feature, y encenderlo es la decisión que el negocio toma
una vez.

**Independent Test**: con todas las cajas cerradas, encender el ajuste; el ajuste queda guardado y
se ve encendido al volver a la pantalla. Con una caja abierta, intentar encenderlo: no se guarda y la
pantalla dice que hay que cerrar la caja.

**Acceptance Scenarios**:

1. **Given** una empresa con el ajuste apagado y todas sus cajas cerradas, **When** alguien con
   permiso de configurar la caja lo enciende y confirma, **Then** el ajuste queda encendido.
2. **Given** una caja con turno abierto, **When** se intenta encender el ajuste, **Then** no cambia y
   la pantalla dice qué caja está abierta y que hay que cerrarla (con su corte) antes.
3. **Given** un usuario sin permiso de configurar la caja, **When** entra a Ajustes, **Then** no ve el
   interruptor, y si intenta cambiarlo por otro camino el servidor lo rechaza.
4. **Given** una empresa nueva o existente, **When** no se ha tocado el ajuste, **Then** está apagado
   y todo funciona como hoy.

---

### User Story 2 - Cobrar sin caja con el ajuste encendido (Priority: P1)

Con el ajuste encendido, quien atiende el mostrador toma el pedido, lo manda a cocina y lo cobra,
sin abrir caja. No ve la franja «La caja está cerrada» ni el aviso al cobrar.

**Why this priority**: es lo que el dueño pidió.

**Independent Test**: con el ajuste encendido y sin turno, crear un pedido y cobrarlo en efectivo,
con tarjeta y en dos partes; los tres cobros quedan registrados y el pedido saldado.

**Acceptance Scenarios**:

1. **Given** el ajuste encendido, **When** se entra a Vender o a Pedidos, **Then** no aparece la
   franja «La caja está cerrada».
2. **Given** el ajuste encendido y un pedido por cobrar, **When** se toca «Cobrar», **Then** se abre la
   hoja de cobro directamente y el cobro se registra.
3. **Given** el ajuste encendido, **When** se cobra con tarjeta, **Then** se elige la terminal igual que
   hoy y queda en el pago.
4. **Given** el ajuste encendido, **When** se divide la cuenta y se cobra por partes, **Then** funciona
   igual que con caja abierta.
5. **Given** el ajuste encendido, **When** se devuelve dinero de un pedido (también en efectivo),
   **Then** la devolución se registra con su día, sin pedir caja abierta.
6. **Given** el ajuste encendido y un pago cobrado hoy con el método equivocado, **When** se devuelve
   ese pago para cobrarlo bien, **Then** se puede, igual que dentro de un turno abierto; un pago de un
   día anterior ya no se devuelve así (va por la devolución de siempre).

---

### User Story 3 - Las ventas y los reportes no pierden ni duplican nada (Priority: P1)

El dueño revisa Ventas y Reportes al final del día. Cada venta cobrada sin caja aparece con su día,
su método y su propina, una vez.

**Why this priority**: constitución III: cada peso se clasifica una vez. Sin corte, Ventas es la única
cuenta del día.

**Independent Test**: cobrar tres pedidos sin caja (efectivo, tarjeta, con propina) y revisar Ventas
del día: total, por método y propinas cuadran con lo cobrado, una vez cada uno.

**Acceptance Scenarios**:

1. **Given** pedidos cobrados sin caja, **When** se mira Ventas del día, **Then** cada uno aparece una
   vez con su total y el desglose por método suma lo cobrado.
2. **Given** una propina cobrada sin caja, **When** se mira el reporte de propinas por persona y por
   día, **Then** aparece una vez, en quien cobró.
3. **Given** un pedido tomado hoy y cobrado mañana sin caja, **When** se mira Ventas, **Then** la venta
   es de hoy y el cobro cuenta en el método de mañana, como ya pasa con caja.

---

### User Story 4 - Apagar el ajuste y volver a los cortes (Priority: P2)

El negocio decide volver a contar su caja. Apaga el ajuste y, desde ahí, cobrar pide caja abierta
como siempre. Lo que se cobró sin caja se queda con su día, fuera de todo corte.

**Why this priority**: el ajuste tiene que poder apagarse sin dejar dinero en dos lugares.

**Independent Test**: con el ajuste encendido cobrar un pedido y dejar otro sin cobrar; apagar el
ajuste; abrir caja. El pedido sin cobrar entra al turno; el cobrado no entra al corte ni a sus ventas.

**Acceptance Scenarios**:

1. **Given** el ajuste encendido, **When** se apaga, **Then** se guarda sin pedir nada y cobrar vuelve a
   exigir caja abierta.
2. **Given** pedidos ya cobrados mientras estaba encendido, **When** se abre la primera caja después de
   apagarlo, **Then** esos pedidos y sus cobros no entran al turno: siguen en Ventas con su día.
3. **Given** pedidos sin cobrar tomados mientras estaba encendido, **When** se abre la caja, **Then**
   entran al turno como cualquier pedido tomado con la caja cerrada (spec 108).

### Edge Cases

- **Encender con caja abierta**: se niega; primero se cierra la caja con su corte. Cerrarla sola
  perdería el conteo del cajón.
- **Encender con pedidos sin cobrar**: se permite; esos pedidos se cobran sin caja como los nuevos.
- **Abrir caja con el ajuste encendido** (otra tableta, una pantalla vieja, el MCP): se niega con un
  mensaje que dice que el negocio cobra sin abrir caja.
- **Encender y abrir caja a la vez en dos tabletas**: gana una de las dos; nunca quedan el ajuste
  encendido y un turno abierto.
- **Cobrar justo cuando otra tableta apaga el ajuste**: el cobro queda sin turno (era el ajuste al
  cobrar) o espera y pide caja; nunca un cobro sin turno con un turno ya abierto.
- **Pedidos de plataforma por API con el ajuste encendido**: se aceptan igual y su pago queda sin
  turno. Al apagar el ajuste y abrir caja el mismo día, la apertura los reclama con su regla de hoy.
- **Gasto pagado en efectivo**: sale de la caja elegida y no entra a ningún corte ni queda «pendiente
  de corte»; no se pregunta si se incluye en el arqueo.
- **Lista de entregados**: si el negocio la limpiaba «al abrir el turno» o «al cerrar la caja», con el
  ajuste encendido se limpia a medianoche (no hay turno ni cierre).
- **Nombres de los pedidos**: sin turno, no se repiten dentro del mismo día.
- **Resumen diario por correo**: sale al cerrar caja; con el ajuste encendido no hay cierre y no sale.
- **Varias sucursales**: el ajuste es de la empresa y aplica a todas.
- **Pedido a medio cobrar al apagar**: parte se cobró sin caja y el resto se cobra ya con caja. El
  resto entra al corte (ese dinero sí está en el cajón); la venta se queda fuera de las ventas del
  turno, porque parte de su dinero nunca estuvo ahí. En Ventas por día aparece completa, una vez.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Cada empresa DEBE tener el ajuste «Cobrar sin abrir caja», apagado por omisión para toda
  empresa existente y nueva.
- **FR-002**: Solo quien tiene el permiso de configurar la caja DEBE poder cambiarlo, desde Ajustes del
  negocio › Caja; el servidor lo valida por permiso, nunca por nombre de rol.
- **FR-003**: Encender el ajuste DEBE negarse mientras alguna caja de la empresa tenga turno abierto, con
  un mensaje que diga que hay que cerrarla.
- **FR-004**: Con el ajuste encendido, abrir caja DEBE negarse con un mensaje que lo explique.
- **FR-005**: Con el ajuste encendido, el sistema DEBE registrar cobros sin turno (todas las formas de
  cobro de hoy: monto, piezas, partes, con propina y con terminal), con su día de negocio.
- **FR-006**: Con el ajuste encendido, Vender y Pedidos NO DEBEN mostrar la franja «La caja está
  cerrada» ni el aviso al cobrar.
- **FR-007**: Un cobro sin turno DEBE contar una sola vez en Ventas y en los reportes por día (total,
  por método, propinas por persona y por día), y en ningún corte.
- **FR-008**: Con el ajuste encendido, una devolución (también en efectivo) DEBE registrarse sin turno,
  con su día de negocio.
- **FR-009**: Con el ajuste encendido, un pago sin turno DEBE poder devolverse como pago mal cobrado el
  mismo día de negocio en que se cobró; después, no.
- **FR-010**: Con el ajuste encendido, un pago de gasto en efectivo DEBE registrarse con su caja de
  origen, fuera de todo corte, sin preguntar si se incluye en el arqueo y sin quedar pendiente.
- **FR-011**: Apagar el ajuste DEBE permitirse siempre. Desde ese momento cobrar vuelve a exigir caja.
- **FR-012**: Lo hecho mientras el ajuste estuvo encendido (pedidos tomados o cobrados sin caja y
  devoluciones sin caja) NO DEBE entrar nunca a un turno: ni al abrir caja ni al cobrar después; lo
  tomado sin turno antes de encender el ajuste y sin cobrar entra como en la spec 108.
- **FR-013**: Los pedidos tomados sin turno con el ajuste encendido DEBEN recibir nombres que no se
  repitan dentro del mismo día de negocio y sucursal.
- **FR-014**: Con el ajuste encendido, la lista de entregados DEBE limpiarse a medianoche aunque el
  negocio haya elegido «al abrir el turno» o «al cerrar la caja».
- **FR-015**: Encender o apagar el ajuste DEBE quedar en la bitácora con quién y cuándo.
- **FR-016**: La pantalla de Caja, con el ajuste encendido, DEBE decir que el negocio cobra sin abrir
  caja y cómo cambiarlo, en lugar de ofrecer abrir una caja; el histórico de cortes sigue visible.
- **FR-017**: Lo que la API anterior hace durante la subida NO DEBE romperse: el ajuste nace apagado y
  la regla de que la caja principal lleva arqueo se queda como está.

### Key Entities

- **Ajuste «Cobrar sin abrir caja»**: un sí/no por empresa. Encendido, ninguna caja abre turno y todo
  cobro, devolución y gasto en efectivo queda sin corte.
- **Cobro sin turno**: pago con su día de negocio, método, propina, terminal y quien cobró; sin turno.
  Cuenta en Ventas por su día.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Con el ajuste encendido, cobrar un pedido toma los mismos toques que hoy con la caja
  abierta (ningún aviso ni paso de más).
- **SC-002**: 0 empresas cambian de comportamiento sin encender el ajuste.
- **SC-003**: Todo cobro sin turno aparece exactamente una vez en Ventas del día y en ningún corte,
  verificado con una prueba que falla si aparece cero o dos veces.
- **SC-004**: Nunca coexisten el ajuste encendido y un turno abierto en la misma empresa, verificado con
  una prueba de las dos operaciones a la vez.
- **SC-005**: Un usuario nuevo encuentra y entiende el ajuste, y lo que deja de existir al encenderlo,
  en su primer intento.

## Decisiones (qué pasa con cada pieza de la caja)

| Pieza | Con el ajuste encendido |
|---|---|
| Corte de caja y arqueo | No existen: no se abre ni se cierra turno. Ventas por día es la cuenta del negocio. |
| Resumen diario por correo | No sale (sale al cerrar caja). Se puede agregar después al mismo costo. |
| Gastos pagados en efectivo | Salen de su caja, fuera de corte, sin pregunta ni pendiente. |
| Propinas | Se cobran con el pago y salen en los reportes de propinas por persona y por día; el reparto desde la caja (que es por turno) no aplica, se reparte con ese reporte. |
| Fondo fijo y retiro | No aplican (son del cierre). Se conservan configurados para cuando se apague. |
| Terminales | Se eligen igual en cada cobro y quedan en el pago; no hay arqueo por terminal. |
| Asistencia | Checar entrada y salida sigue igual; la regla que la liga a abrir y cerrar caja no aplica. |
| Pedidos de plataforma por API | Se aceptan igual y su cobro queda sin turno. |
| Devoluciones y pagos mal cobrados | Sin turno; el pago mal cobrado se devuelve el mismo día. |
| «Lleva arqueo» de cada caja | No se toca: la caja principal sigue «llevando arqueo» en su configuración; el ajuste de la empresa manda sobre él mientras esté encendido. |

## Fuera de alcance

- Un resumen o «cierre del día» sin caja (correo o pantalla). Ventas ya da el día.
- Ajuste por sucursal: es de la empresa.
- Cambiar de modo a media operación con turno abierto (se cierra primero).

## Assumptions

- «Configurar la caja» es el permiso existente con que hoy se administra la caja (terminales, fondo
  fijo, modo del cierre).
- Un negocio que enciende el ajuste acepta no tener diferencia de caja; el texto de la confirmación
  lo dice.
- Ventas y los reportes ya se calculan por día de negocio y no por turno; esta feature no los cambia,
  solo se asegura con pruebas de que un cobro sin turno entra una vez.
