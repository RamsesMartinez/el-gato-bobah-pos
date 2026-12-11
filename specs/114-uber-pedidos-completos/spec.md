# Feature Specification: Pedidos de Uber Eats completos

**Feature Branch**: `114-uber-pedidos-completos`

**Created**: 2026-12-10

**Status**: Draft

**Input**: Encargo del dueño (2026-12-10): pasar la integración de Uber Eats a producción. Antes de
verificarla, Uber exige en sus «Quality & Performance Standards» (requisitos obligatorios de las
integraciones de pedidos) cosas que el POS no hace. El dueño decidió llegar con todo implementado.
Esta feature cubre la parte de **pedidos**; el estado de la tienda va en otra.

## Contexto

Requisitos obligatorios de Uber que tocan pedidos, y dónde está el POS hoy:

| Requisito de Uber | Hoy |
| --- | --- |
| Aceptar, rechazar y **cancelar** explícitamente, con motivos soportados | Acepta y rechaza. Cancelar un pedido de Uber en el POS lo cancela solo aquí: Uber sigue esperando la comida y manda repartidor |
| Avisos de pedido nuevo **y de pedido fallido** | Recibe el nuevo y la cancelación de la versión vieja de avisos; el de pedido fallido se clasifica, pero no hay prueba de punta a punta, y encender la versión nueva de avisos cambia la liga del detalle del pedido a una forma que el POS no lee |
| Rechazar el pedido si trae alergias o instrucciones especiales que no se pueden pasar al POS | Las alergias no se leen. Las instrucciones de cada platillo sí; las de la orden completa se ignoran |

Lo que dice la documentación de Uber (descargada el 2026-12-10, fuera del repo):

- **Cancelar** un pedido vivo admite seis motivos: se acabó un producto, la cocina cerró, el
  cliente llamó para cancelar, demasiado ocupado, no se puede cumplir la nota del cliente, y otro
  (con detalle). Un pedido que allá ya está en estado final responde «no encontrado».
- **Las alergias vienen por platillo**: una lista de alérgenos a evitar (lácteos, huevo, pescado,
  mariscos, nueces de árbol, cacahuate, gluten, soya, u «otro» con texto libre) y unas
  instrucciones en texto. Uber las trae **apagadas** en tiendas con POS integrado y solo las
  enciende cuando el POS ya las lee. Aun apagadas, el cliente puede escribirlas en las
  instrucciones del platillo o de la orden.
- **La versión 1.0.0 de avisos** cambia tres cosas: la cancelación llega como «pedido fallido» en
  vez de «cancelación»; llegan los pedidos programados con su propio tipo de aviso; y la liga al
  detalle del pedido apunta a la versión nueva de la API de pedidos. El aviso de pedido fallido se
  manda en cuanto falla el pedido, y leer el detalle en ese instante puede dar error.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Cancelar en Uber un pedido de Uber ya aceptado (Priority: P1)

Quien atiende acepta un pedido de Uber y después descubre que no lo puede preparar (se acabó un
ingrediente, se descompuso la máquina). Lo cancela desde el POS, elige por qué de una lista corta en
palabras del negocio, y el POS le avisa a Uber. Uber deja de mandar repartidor y le avisa al
cliente; el pedido sale del tablero y deja de contar como venta.

**Why this priority**: es el requisito que hoy falla de forma más cara. Cancelar solo en el POS deja
a Uber esperando la comida: el repartidor llega por nada y el cliente no se entera, y eso cuenta
contra la tienda. Uber no verifica la integración sin esto.

**Independent Test**: con un pedido de Uber aceptado en local (plataforma simulada) se cancela desde
el tablero eligiendo un motivo; se comprueba que se mandó a Uber el motivo correspondiente y que el
pedido quedó cancelado. Con Uber simulado fallando, el pedido sigue igual que antes.

**Acceptance Scenarios**:

1. **Given** un pedido de Uber aceptado y en preparación, **When** quien tiene permiso de cancelar
   pedidos elige «Cancelar pedido» y el motivo «Se acabó un producto», **Then** Uber recibe la
   cancelación con ese motivo, el pedido queda cancelado en el POS con devolución por el método de
   Uber y sale del tablero.
2. **Given** el mismo pedido, **When** Uber rechaza la cancelación o no responde a tiempo, **Then** el
   pedido sigue en preparación, sin devolución ni cambio de estado, y quien opera lee que Uber no
   confirmó la cancelación y que el pedido sigue vivo.
3. **Given** un pedido de Uber que el POS ya canceló hacia Uber, **When** llega después el aviso de
   Uber de que el pedido se canceló o falló, **Then** no pasa nada más: no hay segunda devolución, ni
   segundo registro en la bitácora, ni aviso en la tableta.
4. **Given** el motivo «Otro», **When** quien opera no escribe el detalle, **Then** no se puede
   confirmar.
5. **Given** un pedido del mostrador o de una plataforma capturado a mano, **When** se cancela,
   **Then** la cancelación funciona como hoy y no pregunta motivo de Uber.

---

### User Story 2 - Ver las alergias del cliente sin posibilidad de pasarlas por alto (Priority: P1)

Un cliente pide un bubble tea y marca en Uber «sin lácteos» y escribe «soy alérgico a la leche».
Quien decide si acepta el pedido lo ve en la tarjeta del pedido por aceptar, quien prepara lo ve en
la comanda y en el detalle del pedido, y en los tres lugares se distingue de cualquier otra nota.

**Why this priority**: es un riesgo de salud del cliente y un requisito de Uber para encender las
alergias en la tienda. Un pedido con alergia preparado como uno normal es el peor fallo posible de
esta integración.

**Independent Test**: se recibe en local un aviso firmado de un pedido de ejemplo con alergias en un
platillo e instrucciones en la orden; la tarjeta, el detalle y la comanda las muestran marcadas como
alergia.

**Acceptance Scenarios**:

1. **Given** un pedido de Uber con alérgenos a evitar e instrucciones de alergia en un platillo,
   **When** llega, **Then** la tarjeta por aceptar muestra en ese platillo los alérgenos en español y
   las instrucciones, marcados como alergia y distinguibles de las opciones y de la nota normal.
2. **Given** ese pedido aceptado, **When** se imprime la comanda o se abre el detalle, **Then** la
   alergia aparece en el renglón del platillo, marcada como alergia.
3. **Given** un pedido con instrucciones para la orden completa («tocar el timbre», «sin cubiertos»),
   **When** llega y se acepta, **Then** esas instrucciones se ven en la tarjeta, el detalle y la
   comanda.
4. **Given** un alérgeno de tipo «otro», **When** llega, **Then** se muestra el texto que escribió el
   cliente.
5. **Given** un pedido con información de alergias que el POS no puede interpretar completa, **When**
   llega, **Then** el POS lo rechaza solo ante Uber con el motivo de instrucciones especiales, no lo
   pone a sonar en la tableta y lo deja en «Cerrados» como rechazado.

---

### User Story 3 - Que el aviso de pedido fallido haga lo mismo que la cancelación (Priority: P2)

Cuando Uber cambie la tienda a la versión 1.0.0 de avisos, la cancelación de un pedido llegará como
«pedido fallido». El POS hace exactamente lo que hoy hace con la cancelación, y los pedidos nuevos
se siguen leyendo aunque su liga cambie de forma.

**Why this priority**: es obligatorio para la verificación, pero hoy la tienda de prueba usa la
versión vieja y el aviso de cancelación funciona. Se vuelve crítico el día que se encienda 1.0.0.

**Independent Test**: se mandan en local avisos firmados de pedido fallido (pendiente, aceptado,
desconocido, repetido) y un aviso de pedido nuevo con la liga de la versión 1.0.0; se comprueba el
mismo resultado que con la cancelación y que el pedido nuevo entra completo.

**Acceptance Scenarios**:

1. **Given** un pedido de Uber por aceptar, **When** llega el aviso de pedido fallido, **Then** deja
   de sonar y aparece en «Cerrados» como cancelado, igual que con el aviso de cancelación.
2. **Given** un pedido de Uber aceptado, **When** llega el aviso de pedido fallido, **Then** se
   cancela en el POS con devolución y motivo «Cancelado en Uber Eats», y la tableta avisa.
3. **Given** un aviso de pedido fallido de un pedido que el POS nunca vio, **When** llega, **Then** se
   confirma y, si después llega el aviso del pedido nuevo, no entra a sonar.
4. **Given** un aviso de pedido nuevo con la liga de la versión 1.0.0, **When** llega, **Then** el
   pedido entra con sus platillos, opciones, alergias y total, igual que con la liga de hoy.
5. **Given** un aviso de pedido programado, **When** llega, **Then** entra como un pedido nuevo.

---

### User Story 4 - Rechazar con un motivo que Uber reconoce (Priority: P3)

Quien opera rechaza un pedido y elige por qué; Uber recibe un motivo de su lista documentada.

**Why this priority**: ya funciona; solo se deja comprobado contra la documentación para que nadie
lo rompa.

**Independent Test**: prueba automática del cuerpo que se le manda a Uber al rechazar.

**Acceptance Scenarios**:

1. **Given** un rechazo con cualquiera de los motivos que ofrece la pantalla, **When** se manda a
   Uber, **Then** el código es uno de la lista documentada y va con su explicación.
2. **Given** un código fuera de la lista, **When** se intenta rechazar, **Then** no sale nada hacia
   Uber.

---

### Edge Cases

- **Uber confirma la cancelación, pero el POS no la puede guardar** (se cayó la base justo después):
  Uber ya canceló, así que su aviso de cancelación o de pedido fallido llega después y cancela el
  pedido en el POS con el camino que ya existe. El pedido no queda vivo para siempre.
- **El pedido ya se entregó o tiene entregas parciales**: el POS lo rechaza como hoy, antes de
  hablar con Uber; no se le pide a Uber cancelar algo que el POS no va a cancelar.
- **Dos tabletas cancelan el mismo pedido a la vez**: una gana; la otra recibe «ya está cancelado» y
  Uber recibe una sola cancelación.
- **Uber responde «no encontrado»** (el pedido ya terminó allá): el pedido del POS no se cancela y
  quien opera lee que Uber ya no permite cancelarlo.
- **La cancelación llega por aviso mientras quien opera cancela a mano**: lo que llegue primero
  cancela; lo segundo no hace nada.
- **Un pedido de DiDi que entró por su API** se cancela como hoy (solo en el POS): la cancelación
  hacia DiDi no es parte de esta feature.
- **Alergia en una opción** (no en el platillo): se muestra en la opción, igual de marcada.
- **Alergia sin alérgenos y sin texto** (objeto vacío): no es alergia; no se muestra ni se rechaza.
- **Texto de alergia o instrucción de la orden excesivamente largo**: una alergia no se recorta,
  porque un recorte puede cortar justo lo importante; el pedido se rechaza por instrucciones
  especiales. La instrucción normal de un platillo se recorta como hoy.
- **El aviso de pedido fallido llega antes que el de pedido nuevo**: se registra como cancelado
  adelantado, igual que la cancelación de hoy.
- **El rechazo automático por alergias no se pudo mandar a Uber**: el aviso no se confirma y Uber lo
  reintenta; nada queda sonando en la tableta mientras tanto.

## Requirements *(mandatory)*

### Functional Requirements

**Cancelar hacia Uber**

- **FR-001**: Al cancelar un pedido aceptado que entró por la API de Uber, el sistema MUST pedir un
  motivo de una lista de seis, en español y sin códigos: «Se acabó un producto», «La cocina ya
  cerró», «El cliente pidió cancelar», «Hay demasiados pedidos», «No se puede cumplir lo que pidió
  el cliente» y «Otro motivo» (este último con detalle escrito obligatorio).
- **FR-002**: El sistema MUST mandar la cancelación a Uber con el motivo correspondiente de su lista
  y solo dar el pedido por cancelado en el POS si Uber la confirma. Si Uber la rechaza o no responde,
  el pedido MUST quedar exactamente como estaba.
- **FR-003**: El pedido cancelado hacia Uber MUST cancelarse en el POS como cancela hoy un pedido
  que Uber cancela: devolución por el método de Uber, fuera del tablero, sin reponer lo que ya salió
  a cocina, con el motivo elegido en la bitácora y en el pedido.
- **FR-004**: Cancelar MUST seguir pidiendo el permiso de cancelar pedidos que existe hoy; ningún
  control pregunta por el nombre de un rol.
- **FR-005**: Un aviso de cancelación o de pedido fallido de un pedido que el POS ya canceló MUST NOT
  generar una segunda devolución, un segundo registro ni un aviso en la tableta.
- **FR-006**: La única escritura nueva hacia Uber MUST ser la cancelación de un pedido, con su forma
  exacta de ruta; cualquier otra escritura sigue bloqueada antes de salir del servidor, y una prueba
  lo comprueba.
- **FR-007**: Quien opera MUST leer un mensaje distinto para «Uber no confirmó» y para «Uber ya no
  permite cancelarlo», y ninguno nombra códigos ni rutas.

**Rechazar**

- **FR-008**: Todo rechazo MUST mandar a Uber un código de su lista documentada con una
  explicación; un código fuera de la lista no sale.

**Alergias e instrucciones**

- **FR-009**: El sistema MUST leer de cada platillo y de cada opción de un pedido de Uber los
  alérgenos a evitar y las instrucciones de alergia, y de la orden completa sus instrucciones.
- **FR-010**: La tarjeta del pedido por aceptar, el detalle del pedido y la comanda MUST mostrar las
  alergias en el renglón de su platillo, marcadas como alergia y distinguibles de opciones y notas;
  los alérgenos se nombran en español y el tipo «otro» con el texto del cliente.
- **FR-011**: La tarjeta, el detalle y la comanda MUST mostrar las instrucciones de la orden completa.
- **FR-012**: Si el pedido trae información de alergias que el sistema no puede interpretar o pasar
  completa, el sistema MUST rechazarlo ante Uber con el motivo de instrucciones especiales sin
  ponerlo a sonar, y dejarlo visible como rechazado en «Cerrados». Si el rechazo no se puede mandar,
  el aviso MUST NOT confirmarse.
- **FR-013**: Las alergias y las instrucciones MUST guardarse como copia en el pedido: editar el
  catálogo o reinterpretar el detalle después no las cambia.
- **FR-014**: Las alergias son dato de salud del cliente: MUST NOT aparecer en los registros del
  servidor y MUST borrarse en el respaldo anónimo.

**Pedido fallido y versión 1.0.0 de avisos**

- **FR-015**: El aviso de pedido fallido MUST hacer exactamente lo que hace el de cancelación en sus
  tres casos (pendiente, aceptado, desconocido) y en sus reintentos.
- **FR-016**: Un aviso de pedido nuevo cuya liga apunte a la versión nueva de la API de pedidos MUST
  leerse completo, sin pedirle nada distinto a Uber del lado de lectura que hoy funciona, y sin
  aceptar ligas fuera del servidor de Uber.
- **FR-017**: El aviso de pedido programado MUST entrar como pedido nuevo.
- **FR-018**: Nada de esta feature cambia la configuración de la tienda en Uber; encender 1.0.0 y las
  alergias lo hace una persona después, en la tienda de prueba.

### Key Entities

- **Pedido por aceptar de Uber**: suma las instrucciones de la orden completa.
- **Renglón del pedido por aceptar** (platillo u opción): suma su alergia (alérgenos y texto).
- **Renglón del pedido del POS**: suma la alergia copiada del renglón por aceptar al aceptar.
- **Pedido del POS**: sus notas reciben las instrucciones de la orden completa al aceptar.
- **Motivo de cancelación hacia Uber**: lista cerrada de seis, con su texto para quien opera.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: El 100 % de las cancelaciones de pedidos de Uber hechas desde el POS llegan a Uber con
  un motivo de su lista, o el pedido queda sin cancelar en el POS; ninguna queda solo de un lado.
- **SC-002**: Cancelar un pedido de Uber cuesta a lo más dos toques más que cancelar uno del
  mostrador (abrir la lista y elegir el motivo).
- **SC-003**: En el 100 % de los pedidos de ejemplo con alergias, la alergia aparece en la tarjeta,
  en el detalle y en la comanda, en el renglón de su platillo.
- **SC-004**: Un aviso de pedido fallido produce el mismo resultado que el de cancelación en los
  cuatro casos probados (pendiente, aceptado, desconocido, repetido).
- **SC-005**: Un pedido de ejemplo con la liga de la versión 1.0.0 entra con los mismos renglones y
  total que con la liga de hoy.
- **SC-006**: Ninguna prueba ni ensayo de esta feature habla con Uber en vivo.

## Assumptions

- **La cancelación se confirma con Uber dentro de la misma operación que la registra**, como hoy al
  aceptar: si Uber no confirma, no queda nada registrado. Si Uber confirma y el registro falla, el
  aviso de cancelación de Uber termina el trabajo.
- **Se lee la versión de la API de pedidos que hoy funciona**: con 1.0.0 la liga del aviso apunta a
  la versión nueva, y el sistema pide el mismo pedido, al mismo servidor de Uber, por la ruta que hoy
  ya lee (se midió con el seguimiento de entregas). Si Uber retira esa versión, habrá que leer la
  nueva; queda anotado en el código.
- **«No se puede pasar»** significa: información de alergias presente con una forma que el sistema
  no reconoce, o un texto de alergia o de instrucciones de la orden más largo que lo que el sistema
  guarda. No se rechaza por un alérgeno de tipo desconocido con nombre: se muestra tal cual.
- **Del rechazo automático por alergias responde quien capturó el acceso de Uber**, como del
  pedido que DiDi acepta solo; el registro del servidor dice que lo decidió el sistema.
- **El permiso** es el mismo de cancelar pedidos de hoy; no hace falta uno nuevo.
- **DiDi** no cambia: su cancelación desde el POS sigue siendo solo local.
- La lista de motivos de rechazo que ofrece la pantalla no cambia.
