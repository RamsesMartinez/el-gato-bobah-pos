# Feature Specification: Seguimiento de los pedidos de plataforma

**Feature Branch**: `109-seguimiento-de-plataformas`

**Created**: 2026-12-10

**Status**: Draft

**Input**: Encargo del dueño (2026-12-10): «le falta mucho amor para ver toda la información
necesaria y diferenciar de mejor manera visual los pedidos internos vs los de plataformas», y
avisarle a la plataforma que el pedido está listo («hay que hacerlo también»).

## Contexto

El dueño hizo un pedido de prueba en Uber Eats, lo entregó y lo cobró en el POS, y en la app del
cliente el pedido siguió diciendo «Preparando tu pedido…». El POS le confirma a la plataforma que
acepta un pedido y después ya no le dice nada: la plataforma no sabe cuándo la comida está lista, y
quien opera no sabe si ya hay repartidor, si ya llegó o si ya se lo llevó.

Además, en el tablero de Pedidos un pedido de plataforma se ve casi igual que uno del local: el
número que el cliente dice por teléfono o que el repartidor enseña (p. ej. «AC537») queda en un
renglón gris pequeño, y la plataforma solo como texto.

Lo medido en el ambiente de prueba de Uber (2026-12-10), que condiciona lo que se puede verificar:

- La plataforma acepta el aviso de «listo» con una respuesta de éxito, pero en el ambiente de
  prueba el pedido siguió en «aceptado» y la entrega en «programada»: **no asigna repartidor**, así
  que el efecto visible en la app del cliente **no se puede verificar en pruebas**. La ruta del aviso
  no está en la referencia pública de la plataforma (aparece en su guía de surtido de pedidos).
- La consulta del pedido ya trae el estado de la entrega (sin repartidor, va por el pedido, llegó,
  va con el cliente, entregado, falló), la hora estimada de recogida y, solo con repartidor
  asignado, su nombre y vehículo.
- La plataforma **no avisa** los cambios del repartidor: el seguimiento es consultando.
- «Liberado» en la plataforma no significa «recogido»: no se usa como señal.

## Decisiones del dueño

1. Avisar «listo» a Uber desde el POS, sin preguntarle nada a quien opera en el momento.
2. Seguimiento del repartidor en la tarjeta del pedido de plataforma.
3. Diferencia visual clara entre pedidos del local y de plataforma, en «En curso» y en «Cerrados»:
   marca de la plataforma (nombre, iniciales y color, como el módulo Plataformas; **sin logos
   oficiales**), el número corto de la plataforma arriba y el nombre del cliente si viene.
4. En «Cerrados», distinguir «entregado al repartidor» de «entregado al cliente» cuando se sepa.
5. DiDi se conecta después sin rehacer esto, pero **no** se implementa aquí.

Fuera de alcance: escribir menús o precios en la plataforma, cambiar el tiempo de preparación (no
hay ruta documentada) y DiDi.

## Decisiones tomadas en este spec (recomendación, sin preguntar)

| Duda | Decisión | Por qué |
| --- | --- | --- |
| ¿Qué acción dispara «listo»? | Que el pedido de plataforma quede **sin nada por entregar** («Entregar todo» o el último producto entregado). No se agrega un botón «Listo» | Es el toque que quien opera ya da cuando la bolsa sale de cocina; un paso extra solo para la plataforma es un toque más por pedido y el que se olvida |
| ¿Y si la plataforma falla? | El POS no se traba ni muestra error: el pedido se entrega igual y el aviso se reintenta solo. Si después de varios intentos no entra, nos llega un aviso por correo a nosotros (no a quien opera) | Quien opera no puede hacer nada para arreglar una plataforma caída |
| ¿Dos tabletas o doble toque? | El aviso sale **una sola vez** por pedido | Aunque la plataforma lo tolere, repetirlo no aporta y ensucia el diagnóstico |
| ¿Cada cuánto se consulta el seguimiento? | Cada minuto, solo pedidos de plataforma aceptados cuyo seguimiento no ha terminado, y como máximo tres horas después de recibidos | La plataforma no documenta su límite de consultas; un minuto da información útil (el repartidor tarda minutos en moverse de estado) con pocas consultas |
| ¿Pedido que recoge el cliente o que reparte la tienda? | No hay seguimiento de repartidor: la tarjeta no dice nada de repartidor | No existe repartidor de la plataforma |
| ¿El número corto o el folio largo? | Arriba, el número corto de la plataforma; la referencia del POS sigue disponible donde ya estaba | Es lo que el cliente y el repartidor dicen |

## User Scenarios & Testing *(mandatory)*

### User Story 1 - La plataforma se entera de que el pedido está listo (Priority: P1)

Quien opera entrega todos los productos de un pedido que entró por la API de Uber Eats («Entregar
todo» o el último producto). El POS cierra el pedido como siempre y, por su cuenta, le avisa a la
plataforma que el pedido está listo para recoger. Nadie toca nada más.

**Why this priority**: es el defecto que vio el dueño: el cliente sigue viendo «Preparando» con la
comida ya hecha.

**Independent Test**: con la plataforma simulada, entregar un pedido de plataforma y comprobar que
se registra un aviso de «listo» enviado una vez; con la plataforma fallando, que el pedido se
entrega igual, que el aviso queda pendiente de reintento y que tras varios fallos sale un aviso por
correo.

**Acceptance Scenarios**:

1. **Given** un pedido de Uber Eats aceptado por la API con dos productos, **When** quien opera
   toca «Entregar todo», **Then** el pedido se cierra y la plataforma recibe un aviso de «listo».
2. **Given** el mismo pedido, **When** se entrega el primer producto y después el segundo, **Then**
   el aviso sale al entregar el segundo, no antes.
3. **Given** la plataforma no responde, **When** quien opera entrega el pedido, **Then** el pedido
   se cierra sin mensaje de error, y el aviso se reintenta hasta lograrlo o hasta el límite, momento
   en que nos llega un aviso por correo.
4. **Given** dos tabletas entregan el mismo pedido casi a la vez, **When** las dos peticiones
   terminan, **Then** la plataforma recibe un solo aviso.
5. **Given** un pedido de plataforma capturado a mano o un pedido del local, **When** se entrega,
   **Then** no se avisa nada a ninguna plataforma.
6. **Given** un pedido que la plataforma ya canceló, **When** algo intenta avisar «listo»,
   **Then** no se avisa.

---

### User Story 2 - Quien opera ve dónde va el repartidor (Priority: P2)

En la tarjeta del pedido de Uber Eats, quien opera lee en sus palabras el estado de la entrega:
«Sin repartidor todavía», «El repartidor va por el pedido», «El repartidor llegó», «Recogido, va
con el cliente», «Entregado al cliente» o «La entrega falló»; con repartidor asignado, su nombre y
vehículo; y la hora estimada en que pasa a recoger.

**Why this priority**: es lo que le dice a quien opera si apurar la bolsa o a quién dársela.

**Independent Test**: con respuestas grabadas de la plataforma (sin llamarla), la tarjeta muestra
cada estado con su texto, y sin repartidor solo dice eso.

**Acceptance Scenarios**:

1. **Given** un pedido aceptado sin repartidor asignado, **When** se ve la tarjeta, **Then** dice
   «Sin repartidor todavía» y, si la plataforma la dio, la hora estimada de recogida; nada más.
2. **Given** la plataforma reporta repartidor en camino al local, **When** se ve la tarjeta,
   **Then** dice «El repartidor va por el pedido» con su nombre y vehículo.
3. **Given** un pedido que recoge el cliente o que reparte la tienda, **When** se ve la tarjeta,
   **Then** no dice nada de repartidor.
4. **Given** la plataforma no responde a la consulta, **When** se ve la tarjeta, **Then** se queda
   con el último estado conocido, sin error en pantalla.

---

### User Story 3 - Un pedido de plataforma se reconoce de un vistazo (Priority: P2)

En «En curso» y en «Cerrados», un pedido de plataforma lleva la marca de la plataforma (iniciales y
color) y su número corto como título; el nombre del cliente, si viene, a la vista. Un pedido del
local se ve como hoy.

**Why this priority**: el dueño lo pidió explícitamente; con varios pedidos a la vez, confundir uno
de Uber con uno del mostrador es entregarle la bolsa a quien no es.

**Independent Test**: con un pedido del local y uno de Uber Eats en el tablero, el de Uber muestra
la marca y «AC537» arriba; el del local, su nombre o referencia como hoy.

**Acceptance Scenarios**:

1. **Given** un pedido de Uber Eats con número «AC537» y cliente «Ana», **When** se ve en «En
   curso», **Then** el título es «AC537», junto a la marca de Uber Eats, y se lee «Ana».
2. **Given** el mismo pedido ya cerrado, **When** se ve en «Cerrados», **Then** se ve igual de
   distinguible.
3. **Given** un pedido de plataforma capturado a mano (sin número de la plataforma), **When** se ve,
   **Then** lleva la marca de la plataforma y su nombre o referencia como título.

---

### User Story 4 - En «Cerrados», entregado al repartidor o al cliente (Priority: P3)

Un pedido de plataforma ya cerrado en el POS dice si la plataforma lo reporta entregado al cliente
o solo entregado al repartidor (en camino), cuando se sabe.

**Why this priority**: responde «¿ya le llegó?» sin abrir la app de la plataforma.

**Independent Test**: con estados grabados, el renglón de «Cerrados» dice «Entregado al cliente» o
«Con el repartidor» según el último estado conocido.

**Acceptance Scenarios**:

1. **Given** un pedido cerrado cuya entrega la plataforma reporta terminada, **When** se ve en
   «Cerrados», **Then** dice «Entregado al cliente».
2. **Given** uno cuyo repartidor ya lo recogió y va en camino, **Then** dice «Con el repartidor».
3. **Given** uno sin información de la plataforma, **Then** no dice ninguna de las dos.

### Edge Cases

- Pedido de plataforma con un solo producto que se entrega parcialmente (3 de 5 piezas): el aviso
  sale solo cuando ya no falta nada.
- Pedido cancelado por la plataforma después de aceptado: no se avisa «listo» y deja de
  consultarse.
- Aviso de «listo» pendiente cuando la API se reinicia o se sube una versión nueva: se retoma, no se
  pierde ni se duplica.
- La plataforma responde que el pedido no existe o que no admite el aviso (respuesta de rechazo
  definitiva): se deja de reintentar y se nos avisa.
- Credenciales de la plataforma ilegibles o ausentes: el aviso queda pendiente y se nos avisa; quien
  opera no ve nada.
- Pedido viejo: su seguimiento deja de consultarse a las tres horas de recibido, y su aviso de
  «listo» deja de reintentarse a las dos horas de pedido (y entonces se nos avisa).
- El nombre del repartidor y del cliente son datos personales: no salen en bitácoras ni en el
  respaldo anónimo.
- **Aceptado en el POS y cancelado o rechazado en la plataforma sin aviso** (medido el 2026-12-10 en
  la tienda de prueba: 28 de 35 pedidos aceptados aparecen después DENIED en Uber sin que llegara un
  aviso, y uno CANCELED con el pedido ya entregado en el POS). La consulta del seguimiento lo
  detecta: el POS **no** reescribe el pedido (cobro e inventario se quedan como están, principio
  III), deja constancia con la hora en que lo vio, nos avisa por correo una vez y deja de consultar.
  La tarjeta lo dice en rojo («Uber Eats lo marca como cancelado») para que quien opera no lo entregue
  a ciegas; en «Cerrados», la etiqueta roja «Cancelado en Uber Eats». Que sea un comportamiento propio
  del ambiente de prueba es una **hipótesis no verificada**.
- Respuesta de la plataforma con un estado de entrega nuevo que no conocemos: se trata como
  desconocido y no se muestra nada inventado.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Cuando un pedido que entró por la API de una plataforma queda sin nada por entregar,
  el sistema MUST avisarle a la plataforma que está listo, sin pedirle nada a quien opera.
- **FR-002**: El aviso de «listo» MUST salir como máximo una vez por pedido, aunque dos tabletas
  entreguen a la vez o se repita el toque.
- **FR-003**: Si la plataforma no confirma el aviso, la entrega en el POS MUST completarse igual y
  el aviso MUST reintentarse solo, sobreviviendo a un reinicio de la API.
- **FR-004**: Tras varios intentos fallidos o un rechazo definitivo, el sistema MUST mandarnos un
  aviso por correo (al buzón de errores existente) y dejar de reintentar; quien opera no ve ningún
  error.
- **FR-005**: No se avisa «listo» de pedidos del local, de pedidos de plataforma capturados a mano
  ni de pedidos cancelados.
- **FR-006**: El sistema MUST consultar a la plataforma el estado de la entrega de cada pedido de
  plataforma aceptado mientras su seguimiento no termine, cada minuto y hasta tres horas después de
  recibido.
- **FR-007**: La tarjeta del pedido de plataforma MUST mostrar el estado de la entrega en palabras
  de quien opera, el nombre y vehículo del repartidor cuando existan, y la hora estimada de recogida
  cuando exista. Sin repartidor, solo dice eso.
- **FR-008**: Los pedidos sin repartidor de la plataforma (los recoge el cliente o los reparte la
  tienda) MUST no mostrar nada de repartidor.
- **FR-009**: En «En curso» y «Cerrados», un pedido de plataforma MUST llevar la marca de la
  plataforma (nombre, iniciales y color, sin logos oficiales) y, si existe, su número corto como
  título; el nombre del cliente, si viene, visible.
- **FR-010**: En «Cerrados», un pedido de plataforma MUST decir «Entregado al cliente» o «Con el
  repartidor» cuando el último estado conocido lo permita.
- **FR-011**: Los datos del repartidor y del cliente MUST quedar fuera de bitácoras y del respaldo
  anónimo.
- **FR-012**: Conectar otra plataforma (DiDi) después MUST requerir solo implementar su aviso de
  «listo» y su lectura del estado; la pantalla y el registro no cambian.
- **FR-014**: Si la consulta encuentra cancelado o rechazado en la plataforma un pedido que el POS
  tiene aceptado, el sistema MUST dejar constancia (cuándo lo vio), avisarnos por correo una sola vez,
  mostrarlo en la tarjeta y en «Cerrados», y NO cambiar el pedido, su cobro ni el inventario.
- **FR-013**: Las pruebas automáticas MUST no llamar a la plataforma: usan respuestas grabadas y
  anonimizadas.

### Key Entities

- **Aviso de «listo»**: por pedido entrante; cuándo se pidió, cuándo se confirmó, intentos, próximo
  intento y desenlace (pendiente, enviado, falló, no aplica para esa plataforma).
- **Seguimiento de la entrega**: por pedido entrante; estado de la entrega, nombre y vehículo del
  repartidor, hora estimada de recogida, cuándo se consultó por última vez y cuándo terminó.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: El 100% de los pedidos de plataforma por API entregados en el POS generan exactamente
  un aviso de «listo» confirmado o un aviso por correo para nosotros; ninguno queda en silencio.
- **SC-002**: Entregar un pedido de plataforma cuesta los mismos toques que hoy (cero toques nuevos).
- **SC-003**: Una caída de la plataforma no produce ningún mensaje de error para quien opera.
- **SC-004**: En el tablero a 1024×600, una persona sin contexto distingue en menos de 3 segundos
  qué pedidos son de plataforma y lee su número corto.
- **SC-005**: El estado del repartidor en la tarjeta tiene a lo más ~1 minuto de atraso respecto a
  la plataforma (más el refresco del tablero).

## Assumptions

- El efecto del aviso de «listo» en la app del cliente y los estados reales del repartidor **no se
  pueden verificar** en el ambiente de prueba de la plataforma (no asigna repartidor); se verifican
  con respuestas grabadas y quedan como no verificados hasta un pedido real.
- El aviso de «listo» usa la misma credencial que ya acepta pedidos.
- «Entregar» en el POS, para un pedido de plataforma, es el momento en que la bolsa sale de cocina
  hacia el repartidor.
- Los avisos por correo usan el buzón de errores de la API que ya existe.
