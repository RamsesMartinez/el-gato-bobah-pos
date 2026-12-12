# Feature Specification: Conexión de plataformas que se entiende sin contexto

**Feature Branch**: `119-conexion-plataformas`

**Created**: 2026-12-11

**Status**: Draft

**Input**: Issues #473 (rediseño de Plataformas › Conexión) y #471 (avisos de entrega que se pierden; «otro sistema» que sale siempre).

## Contexto

El dueño abrió Plataformas › Conexión de Uber Eats como alguien sin contexto y no la entendió:

- Arriba hay dos renglones: «Uber Eats · Conectada · Client ID termina en …» con «Cambiar
  credenciales» (el acceso del POS a la app de la plataforma) y «Pedidos de Uber Eats · Recibe
  pedidos» con «Cambiar la llave» (la llave con que la plataforma firma los pedidos que manda). No se
  sabe qué es cada uno ni por qué son dos.
- Cada tienda tiene «En Uber Eats» y «Emparejar» sin decir qué hacen.
- «Conectar una tienda desde Uber Eats» y «Agregar una tienda que Uber ya conectó» compiten: dos
  botones para lo que parece lo mismo.
- La hoja «En Uber Eats» de una tienda dice siempre «Los pedidos de esta tienda los recibe otro
  sistema», aunque los reciba este POS (#471).
- Apagar y volver a encender «Recibir pedidos» deja los avisos de entrega apagados (#471): Uber los
  apaga al apagar la integración y el POS no los vuelve a pedir.

La pantalla es la misma para Uber Eats, DiDi y Rappi (una pestaña por plataforma); el rediseño cubre
las tres.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Entender de un vistazo si la plataforma está lista (Priority: P1)

Quien administra abre la pestaña de una plataforma y sabe, sin leer instrucciones, si el POS ya
tiene acceso a esa plataforma, si ya recibe sus pedidos y qué tiendas están conectadas.

**Why this priority**: es lo que el dueño no pudo hacer; sin eso todo lo demás se toca a ciegas.

**Independent Test**: una persona sin contexto, a 1280×854, responde «¿esta plataforma está lista
para recibir pedidos?» y «¿qué falta?» solo mirando la pantalla.

**Acceptance Scenarios**:

1. **Given** Uber Eats con acceso a la app y llave de pedidos guardados, **When** abre la pestaña,
   **Then** ve un solo bloque «Acceso a Uber Eats» con su estado y los dos datos guardados como
   renglones de ese bloque, cada uno con el nombre del dato, su estado y su control de cambiarlo.
2. **Given** falta la llave de pedidos, **When** abre la pestaña, **Then** ese renglón dice que
   falta y su control es el principal; el resto no se ve como error.
3. **Given** quien mira no tiene el permiso de conexiones, **When** abre la pestaña, **Then** ve el
   estado pero ningún control de cambiar, y un solo aviso de que lo cambia quien administra.
4. **Given** cualquier renglón, **When** quiere saber qué es ese dato o dónde se consigue, **Then**
   lo encuentra detrás de un ícono de información; en pantalla solo va el nombre del control.

---

### User Story 2 - Saber qué hace cada acción de una tienda (Priority: P1)

En la lista de tiendas, cada acción dice lo que hace con su nombre, sin subtítulos.

**Why this priority**: «En Uber Eats» y «Emparejar» fueron lo segundo que el dueño no entendió.

**Independent Test**: una persona sin contexto acierta a la primera dónde se apagan los pedidos de
una tienda y dónde se ligan los platillos de la plataforma con los del POS.

**Acceptance Scenarios**:

1. **Given** una tienda de Uber Eats conectada, **When** mira su renglón, **Then** ve su estado
   de conexión (conectada / desconectada; en DiDi, falta autorizar) y acciones con nombre de lo que
   hacen («Pedidos y avisos», «Emparejar platillos»). Si recibe pedidos se ve al abrir «Pedidos y
   avisos»: saberlo en la lista exigiría consultar a la plataforma por cada tienda al abrir la pantalla.
2. **Given** una tienda de DiDi sin autorizar, **When** mira su renglón, **Then** la acción
   principal es autorizarla, igual que hoy, con el mismo estilo que las de Uber.
3. **Given** Rappi (se lleva a mano), **When** abre la pestaña, **Then** ve que se lleva a mano y el
   acceso a «Menú y precios», sin bloques de acceso que no aplican.

---

### User Story 3 - Un solo camino para agregar una tienda (Priority: P2)

Agregar una tienda tiene una sola entrada visible. Con Uber Eats, el camino principal es iniciar
sesión en Uber; el alta de una tienda que el soporte de Uber ya conectó queda dentro de esa misma
entrada como opción secundaria, no como un botón hermano.

**Why this priority**: dos botones que compiten hacen dudar, pero ninguno se usa a diario.

**Independent Test**: una persona sin contexto, con la indicación «agrega una tienda», toca una sola
entrada y no pregunta cuál de dos.

**Acceptance Scenarios**:

1. **Given** Uber Eats con acceso a la app, **When** quiere agregar una tienda, **Then** hay un solo
   botón «Agregar tienda»; al tocarlo, conectar desde Uber es la opción principal y «Ya está
   conectada en Uber» la secundaria.
2. **Given** DiDi, **When** quiere agregar una tienda, **Then** el mismo botón «Agregar tienda» abre
   el alta de siempre.
3. **Given** ninguna tienda todavía, **When** abre la pestaña, **Then** la lista vacía ofrece esa
   misma entrada, sin un formulario desplegado que ocupe la pantalla.

---

### User Story 4 - Los avisos de entrega sobreviven a apagar y encender (Priority: P1)

Quien apaga «Recibir pedidos» de una tienda de Uber y luego lo vuelve a encender, sigue recibiendo
los avisos de entrega como antes de apagarlo.

**Why this priority**: es un defecto medido (#471) que deja al POS sin saber dónde va el
repartidor, sin que nada avise.

**Independent Test**: con una prueba que simula a Uber, apagar (Uber deja los avisos en falso) y
encender: el cambio que se manda a Uber pide los avisos encendidos.

**Acceptance Scenarios**:

1. **Given** una tienda con pedidos apagados y avisos en falso (como los deja Uber al apagar),
   **When** se encienden los pedidos, **Then** lo que se manda a Uber pide los avisos de entrega
   encendidos.
2. **Given** una tienda que ya recibe pedidos y avisos apagados a propósito, **When** se cambia
   cualquier otra cosa, **Then** los avisos siguen apagados (no se pisa una decisión vigente).
3. **Given** se encienden los pedidos y en el mismo cambio se pide avisos apagados, **When** se
   manda a Uber, **Then** gana lo pedido.

---

### User Story 5 - Nada de «otro sistema» falso (Priority: P1)

La hoja de una tienda de Uber no dice que los pedidos los recibe otro sistema cuando no hay forma de
saberlo.

**Why this priority**: un aviso falso que sale siempre enseña a ignorar los avisos.

**Independent Test**: con una lectura de Uber que no trae el dato de quién recibe los pedidos, la
hoja no muestra ese aviso.

**Acceptance Scenarios**:

1. **Given** Uber no devuelve quién recibe los pedidos, **When** se abre la hoja, **Then** no hay
   aviso de «otro sistema».
2. **Given** la integración está apagada, **When** se abre la hoja, **Then** el interruptor de
   pedidos dice apagado; no hay un segundo aviso que repita lo mismo.

### Edge Cases

- **Acceso a la app guardado pero inservible** (credenciales de otro ambiente): el renglón lo dice y
  su control es «Volver a capturar»; hoy ya existe ese estado y no debe perderse.
- **Plataforma que este sistema no sabe conectar**: la pestaña lo dice en un renglón, sin bloque de
  acceso vacío.
- **DiDi en rotación de secreto**: el renglón del secreto anterior sigue apareciendo mientras dure
  la rotación, dentro del bloque de acceso, no como bloque propio.
- **Sin tiendas y con acceso**: la llave de pedidos aparece igual (en Uber): sin ella no entra ningún
  pedido, y así el estado de conjunto no cambia de «Listo» a «Falta» al agregar la primera tienda.
- **Quitar una tienda** sigue apartado de las demás acciones y con su confirmación de cuántos
  platillos emparejados se pierden; una tienda de Uber conectada no se quita, se desconecta en su hoja.
- **Uber responde 200 y no aplica**: la hoja sigue mostrando lo que Uber guardó, no lo pedido.
- **Uber no trae la sección de avisos** al encender: se manda creada y encendida.
- **Equipo de 1280×854**: con tres tiendas, la pantalla completa cabe sin desplazarse.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: La pestaña de cada plataforma MUST agrupar el acceso del POS a la plataforma (credenciales de la app y llave de pedidos, y en DiDi el secreto anterior en rotación) en un solo bloque, con un estado de conjunto y un renglón por dato.
- **FR-002**: Cada renglón del bloque de acceso MUST mostrar solo el nombre del dato, su estado y su control; la explicación de qué es y dónde se consigue MUST vivir detrás de un ícono de información.
- **FR-003**: El bloque MUST distinguir visualmente lo que falta (control principal) de lo que está listo (control secundario).
- **FR-004**: Cada tienda MUST mostrar su estado y acciones nombradas por lo que hacen; la hoja de pedidos y avisos de Uber y el emparejamiento de platillos MUST conservar lo que hacen hoy.
- **FR-005**: Agregar una tienda MUST tener una sola entrada visible por plataforma; en Uber Eats, conectar desde Uber MUST ser la opción principal y el alta de una tienda ya conectada por Uber la secundaria, dentro de esa entrada.
- **FR-006**: Rappi (llevada a mano) y las plataformas que no se pueden conectar MUST decirlo en un renglón, sin bloques de acceso vacíos.
- **FR-007**: Quien no tiene el permiso de conexiones MUST ver estados sin controles de cambio, con un solo aviso.
- **FR-008**: Al encender «Recibir pedidos» de una tienda de Uber que estaba apagada, el POS MUST pedir a Uber los avisos de entrega encendidos, salvo que el mismo cambio pida otra cosa.
- **FR-009**: Un cambio sobre una tienda que ya recibe pedidos MUST NOT modificar los avisos de entrega que no se pidió cambiar.
- **FR-010**: La hoja de la tienda de Uber MUST NOT mostrar el aviso de «otro sistema» basado en un dato que Uber no devuelve.
- **FR-011**: Ninguna pantalla nueva MUST llevar subtítulos ni avisos apilados (constitución 1.33.0, #466); a lo más un aviso visible a la vez por bloque.
- **FR-012**: Todo control tappable MUST medir al menos 44 px y la pantalla MUST usar los componentes comunes (sin `<select>` nativo).

### Key Entities

- **Acceso a la plataforma**: lo que el POS guarda para hablar con una plataforma — credenciales de la app, llave de firma de pedidos y, en DiDi, el secreto anterior durante una rotación. Sin cambios de datos.
- **Tienda conectada**: una tienda de la plataforma ligada a una sucursal. Sin cambios de datos.
- **Configuración de integración de una tienda de Uber**: recibir pedidos, avisos de entrega, aceptación manual. Se lee y escribe en Uber; el POS no la guarda.

## Success Criteria *(mandatory)*

- **SC-001**: Una persona sin contexto, a 1280×854, dice correctamente en menos de 30 s si la plataforma está lista para recibir pedidos y qué falta, en las tres pestañas.
- **SC-002**: La misma persona acierta a la primera la acción para apagar los pedidos de una tienda y la de emparejar platillos.
- **SC-003**: Hay exactamente una entrada visible para agregar tienda por pestaña.
- **SC-004**: Tras apagar y encender los pedidos de una tienda de Uber, lo que el POS pide a Uber lleva los avisos de entrega encendidos (prueba automática).
- **SC-005**: La hoja de una tienda de Uber nunca muestra «otro sistema» con una lectura que no trae ese dato (prueba automática).
- **SC-006**: Con tres tiendas, la pestaña cabe en 1280×854 sin desplazarse.

## Assumptions

- No hay cambios de esquema: todo es pantalla y el cliente de Uber.
- Al encender se piden los avisos encendidos (lo que el POS soporta) en vez de recordar el valor previo: recordarlo exigiría guardar un dato nuevo y Uber ya lo borró al apagar.
- El aviso de «otro sistema» se quita; no se deriva de otro campo: el interruptor de pedidos ya dice si el POS los recibe, y derivarlo repetiría lo mismo (FR-011).
- Los textos de ayuda detrás del ícono reutilizan los pasos que ya existen (dónde se consiguen las credenciales y la llave).
- Fuera de alcance: cambiar cómo se conecta cada plataforma, el emparejamiento en sí y la hoja de «Menú y precios».
