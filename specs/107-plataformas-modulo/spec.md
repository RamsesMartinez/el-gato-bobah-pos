# Feature Specification: Plataformas como módulo propio, con precio por tienda y liquidaciones

**Feature Branch**: `107-plataformas-modulo`

**Created**: 2026-12-09

**Status**: Draft

**Input**: User description: "La pantalla de Plataformas es poco intuitiva y no deja ver bien varias
tiendas por plataforma. Plataformas pasa a ser módulo propio con Resumen, Menú y precios,
Liquidaciones y Conexión; pestañas por plataforma con su logo y chips por tienda; precio de
plataforma por tienda; liquidaciones de todos los pedidos de plataforma; timbre de pedido entrante
siempre alto; la interfaz del cliente nunca distingue tiendas de prueba."

## Contexto

Al conectar una segunda tienda de Uber Eats el dueño encontró tres cosas (2026-12-09):

- La pantalla de Plataformas es una sola lista larga dentro del módulo Menú, donde la conexión, las
  tiendas, el menú leído y el emparejamiento se mezclan. Con dos tiendas de la misma plataforma no
  se distingue cuál es cuál.
- Con dos tiendas de la misma plataforma **los precios dejan de copiarse**: el precio guardado es
  uno por plataforma y una tienda pisaría a la otra, así que el sistema no copia ninguno. El caso
  es real y común: un local con dos tiendas de Uber Eats, una por marca virtual (por ejemplo, una
  de alitas y otra de crepas), cada una con sus propios precios.
- Las liquidaciones de las plataformas (lo que se quedó la plataforma y lo que llegó al banco) solo
  se ven como tres cifras en Ventas, y para capturarlas hay que buscar cada pedido.

Decisiones del dueño, ya tomadas y que no se vuelven a preguntar:

1. Plataformas es un **módulo propio** del menú lateral, debajo de Menú, con cuatro secciones:
   **Resumen, Menú y precios, Liquidaciones y Conexión** (opción B de la maqueta del módulo).
   Dentro, **pestañas por plataforma** (Uber Eats, DiDi Food, Rappi) con su logo y, si una
   plataforma tiene varias tiendas, **chips por tienda** y el **conteo en la pestaña** (opción A de
   la maqueta de pestañas).
2. Se permiten **varias tiendas por plataforma**, y se ven fácil.
3. El precio de plataforma es **por tienda**. Los pedidos que llegan solos por la API siguen
   cobrándose con lo que manda la plataforma.
4. **Liquidaciones** es una sección nueva con todos los pedidos de plataforma; la captura desde el
   detalle de la venta en Ventas se conserva.
5. **Logos oficiales** en las pestañas solo si la guía de marca de cada plataforma lo permite a
   socios; si no, nombre y color.
6. El **timbre** de pedido entrante suena siempre al máximo sin distorsión.
7. La interfaz del cliente **nunca dice «Pruebas»** ni distingue tiendas de prueba; las fallas de
   avisos (webhooks) no se le muestran.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Cada tienda tiene sus precios y la captura manual usa los correctos (Priority: P1)

Un local tiene dos tiendas de Uber Eats (dos marcas). Cada vez que se lee el menú de una tienda,
sus precios se copian al sistema **para esa tienda**, sin pisar los de la otra. Cuando quien cobra
captura a mano un pedido de Uber Eats en el POS (por ejemplo, porque la tableta de Uber lo recibió
y no entró solo), el sistema propone el precio que esa tienda tiene publicado, sin preguntarle de
qué tienda es.

**Why this priority**: hoy, con dos tiendas, los precios no se copian de ninguna y el ticket del
POS deja de cuadrar con lo que la plataforma cobró. Es el defecto de dinero de la feature.

**Independent Test**: con dos tiendas de la misma plataforma en la misma sucursal, leer el menú de
cada una con precios distintos para productos distintos; ambas copias quedan guardadas, y al
capturar a mano un pedido de esa plataforma cada producto toma el precio de la tienda que lo vende.

**Acceptance Scenarios**:

1. **Given** dos tiendas de Uber Eats en la misma sucursal, la tienda A con el producto X emparejado
   a $100 y la tienda B con el producto Y emparejado a $80, **When** se lee el menú de las dos,
   **Then** el sistema guarda X a $100 para A y Y a $80 para B, y ninguna lectura borra ni cambia
   el precio de la otra tienda.
2. **Given** esas dos tiendas con precios guardados, **When** quien cobra captura a mano un pedido
   de Uber Eats con X y Y, **Then** el ticket cobra X a $100 y Y a $80 sin preguntar nada, y el
   servidor cobra exactamente lo mismo que la pantalla mostró.
3. **Given** el mismo producto emparejado en las dos tiendas con precios distintos, **When** se
   captura a mano, **Then** el precio sale de una regla fija y documentada (la tienda conectada
   dada de alta primero en esa sucursal), siempre la misma, y en Menú y precios cada tienda muestra su propio
   precio, así que quien administra ve la diferencia cambiando de chip.
4. **Given** Rappi, que no tiene conexión, **When** se captura a mano un precio de Rappi desde el
   POS o desde Menú y precios, **Then** se guarda por plataforma como hoy y se usa en la captura
   manual de pedidos de Rappi.
5. **Given** un producto con precio copiado de una tienda conectada, **When** alguien intenta
   capturarlo a mano para esa plataforma, **Then** el sistema lo rechaza diciendo que ese precio lo
   pone la plataforma.
6. **Given** un pedido que llega solo por la API de la plataforma, **When** entra, **Then** se
   cobra con lo que mandó la plataforma, como hoy; los precios guardados no lo cambian.
7. **Given** una subida de versión en curso (la versión anterior y la nueva corriendo a la vez),
   **When** la anterior lee o escribe precios de plataforma, **Then** sigue funcionando sin errores.

---

### User Story 2 - Plataformas como módulo propio, con pestañas y chips por tienda (Priority: P1)

Quien administra abre «Plataformas» en el menú lateral y encuentra cuatro secciones: Resumen, Menú
y precios, Liquidaciones y Conexión. En cada una, una pestaña por plataforma con su logo (o su
nombre y color) y, si la plataforma tiene más de una tienda, el número de tiendas en la pestaña y
una fila de chips con el nombre de cada tienda para elegir cuál ver.

**Why this priority**: es la queja original; sin esto, varias tiendas siguen sin verse.

**Independent Test**: con dos tiendas de Uber Eats y DiDi sin conectar, abrir cada sección a
1280×854 y a 1024×600; la pestaña de Uber Eats dice «2», los chips nombran las dos tiendas, y
cambiar de chip cambia lo que se muestra.

**Acceptance Scenarios**:

1. **Given** quien tiene permiso de configurar plataformas, **When** abre el menú lateral, **Then**
   ve el módulo Plataformas debajo de Menú con sus cuatro secciones, y Menú abre directo su única
   pantalla.
2. **Given** quien no tiene ese permiso pero sí puede ver ventas, **When** abre el menú lateral,
   **Then** ve el módulo solo con Liquidaciones; sin ninguno de los dos, no ve el módulo.
3. **Given** Uber Eats con dos tiendas, **When** se abre Resumen, **Then** la pestaña de Uber Eats
   muestra «2», aparecen dos chips con los nombres de las tiendas y la tarjeta muestra el estado de
   la tienda elegida (si recibe pedidos, su sucursal, platillos sin pareja, pedidos sin liquidar).
4. **Given** una plataforma con una sola tienda, **When** se abre cualquier sección, **Then** no
   aparece la fila de chips ni el conteo.
5. **Given** DiDi Food sin conectar, **When** se abre su pestaña, **Then** se ve un aviso con el
   botón que lleva a Conexión.
6. **Given** Rappi (sin conexión por API), **When** se abre Menú y precios, **Then** se ve la lista
   de precios de Rappi capturados a mano, con lápiz para cambiar cada uno.
7. **Given** las direcciones de hoy (`/plataformas` y el emparejamiento de una tienda), **When**
   alguien las abre desde un enlace guardado, **Then** llegan a la sección equivalente del módulo.
8. **Given** cualquier sección a 1024×600, **When** se mira la pantalla, **Then** ningún control
   tocable mide menos de 44 px, no hay selectores nativos y no hay desbordes horizontales.

---

### User Story 3 - Liquidaciones de todos los pedidos de plataforma (Priority: P2)

Quien administra abre Plataformas → Liquidaciones, elige un periodo y una plataforma, y ve las
cifras (vendido por la plataforma, lo que se quedó la plataforma, lo que llegó al banco, pedidos sin
liquidar y sin folio) y la lista de pedidos de esa plataforma con su estado de liquidación. Desde un
renglón captura o revisa la liquidación con la misma hoja que hoy se usa en Ventas.

**Why this priority**: hoy capturar liquidaciones obliga a buscar cada pedido en Ventas; tenerlas
juntas por plataforma es lo que hace posible conciliar.

**Independent Test**: con pedidos de plataforma liquidados y sin liquidar en el periodo, abrir
Liquidaciones; las cifras cuadran con la lista, y capturar una liquidación desde un renglón la
marca como liquidada y mueve las cifras.

**Acceptance Scenarios**:

1. **Given** pedidos de Uber Eats y de Rappi en la semana, **When** se abre Liquidaciones en la
   pestaña de Uber Eats, **Then** las cifras y la lista incluyen solo pedidos de Uber Eats del
   periodo, y los cancelados o reembolsados no cuentan como vendido.
2. **Given** dos tiendas de Uber Eats, **When** se elige un chip de tienda, **Then** la lista y las
   cifras se acotan a los pedidos que entraron por esa tienda; los pedidos capturados a mano (sin
   tienda) solo se ven con «Todas».
3. **Given** un pedido sin liquidar, **When** se toca «Capturar» en su renglón, **Then** se abre la
   hoja de liquidación de hoy, y al guardar el renglón pasa a «Liquidado» y las cifras se
   actualizan.
4. **Given** quien puede ver ventas pero no capturar liquidaciones, **When** abre Liquidaciones,
   **Then** ve cifras y lista, y el botón de captura no se le ofrece.
5. **Given** la misma liquidación, **When** se mira desde el detalle de la venta en Ventas, **Then**
   sigue pudiéndose capturar ahí, y lo capturado en un lado se ve en el otro.
6. **Given** un periodo con muchos pedidos, **When** se recorre la lista, **Then** viene paginada y
   la cifra de «sin liquidar» coincide con el número de renglones sin liquidar del periodo.
7. **Given** un periodo mal formado en la dirección (fecha inválida), **When** se pide la lista,
   **Then** el servidor lo rechaza en vez de responder con otro periodo.

---

### User Story 4 - Conexión por plataforma, con varias tiendas (Priority: P2)

En Conexión, quien administra ve por plataforma el acceso a la app, la llave para recibir pedidos y
la lista de sus tiendas con su sucursal y su estado, y puede agregar o quitar tiendas. Todo lo que
hoy se hace en la pantalla larga se puede seguir haciendo aquí.

**Why this priority**: sin perder nada de lo que hoy funciona, la conexión deja de mezclarse con el
menú y los precios.

**Independent Test**: agregar una segunda tienda de Uber Eats desde Conexión eligiéndola de la
lista que da la plataforma; aparece en la lista, en el conteo de la pestaña y en los chips de las
otras secciones.

**Acceptance Scenarios**:

1. **Given** Uber Eats conectado con una tienda, **When** se agrega otra eligiéndola de la lista de
   la plataforma, **Then** ambas aparecen en Conexión y la pestaña muestra «2».
2. **Given** una tienda conectada, **When** se quita confirmando, **Then** deja de aparecer y sus
   pedidos anteriores conservan su historial.
3. **Given** DiDi Food, **When** se conecta, **Then** siguen disponibles los pasos de hoy
   (credenciales, alta de tienda y autorización en DiDi).

---

### User Story 5 - El timbre de pedido entrante se oye siempre (Priority: P2)

Cuando hay pedidos de plataforma por aceptar, el timbre suena al máximo volumen que permite el
sonido sin distorsionar, en ciclo, hasta que no quede ninguno por aceptar.

**Why this priority**: en una cocina ruidosa un timbre bajo es un pedido que se atrasa.

**Independent Test**: generar el sonido del timbre y medir que su pico llega casi al máximo sin
rebasarlo; con un pedido por aceptar suena en ciclo y al aceptarlo calla.

**Acceptance Scenarios**:

1. **Given** el timbre, **When** se genera su sonido, **Then** su pico está entre 95% y 100% del
   máximo y ninguna muestra lo rebasa.
2. **Given** un pedido por aceptar, **When** pasa el tiempo, **Then** el timbre sigue sonando en
   ciclo hasta que se acepta o rechaza.

---

### User Story 6 - La interfaz del cliente no habla de pruebas ni de fallas de avisos (Priority: P3)

Nada en las pantallas del cliente dice «Pruebas» ni marca una tienda como de prueba, y las fallas
al recibir avisos de la plataforma no aparecen en la campana ni en la franja del cliente; esa
franja queda solo para pedidos nuevos.

**Why this priority**: el producto se vende; lo de prueba es asunto de quien lo construye.

**Independent Test**: revisar textos de las pantallas de Plataformas y de la campana con un
ambiente de pruebas; ninguno dice «Pruebas» ni muestra una falla de aviso.

**Acceptance Scenarios**:

1. **Given** una tienda que en la plataforma es de prueba, **When** se ve en cualquier sección,
   **Then** se ve con su nombre, sin etiqueta de prueba.
2. **Given** un aviso de la plataforma que falló al procesarse, **When** se mira la campana o la
   franja del cliente, **Then** no aparece nada de esa falla.

### Edge Cases

- **Dos tiendas de la misma plataforma en la misma sucursal con el mismo producto emparejado a
  precios distintos**: la captura manual toma el de la tienda dada de alta primero; Menú y precios
  muestra la diferencia. No se pregunta al operador.
- **Una tienda conectada que todavía no tiene menú leído**: el producto usa el precio capturado a
  mano para la plataforma si existe; si no, el precio calculado con el margen de la plataforma.
- **Una tienda desactivada o quitada**: sus precios guardados dejan de usarse en la captura manual.
- **Tienda de otra sucursal**: sus precios no se usan para capturar en esta sucursal.
- **Plataforma sin conexión (Rappi)**: todo sigue por plataforma, capturado a mano.
- **Subida con dos versiones corriendo**: la anterior sigue leyendo y escribiendo el precio por
  plataforma sin errores; los precios guardados antes de la subida no se pierden.
- **Liquidación de un pedido cancelado**: no cuenta como vendido ni como liquidado en las cifras.
- **Pedido capturado a mano sin tienda**: aparece en Liquidaciones con «Todas» y no bajo un chip.
- **Periodo sin pedidos**: Liquidaciones muestra cifras en cero y una lista vacía con su mensaje,
  nunca una pantalla rota.
- **Navegador que bloquea el sonido hasta el primer toque**: el timbre sigue avisando que está
  bloqueado, como hoy.
- **Logo sin permiso**: se muestra nombre y color, nunca un archivo de logo (hoy, las tres).

## Requirements *(mandatory)*

### Functional Requirements

**Precio por tienda**

- **FR-001**: El sistema MUST guardar el precio de plataforma de un producto o de una opción **por
  tienda conectada** cuando lo copia de la lectura del menú de esa tienda.
- **FR-002**: La lectura del menú de una tienda MUST copiar sus precios aunque la plataforma tenga
  otras tiendas, y MUST NOT cambiar los precios guardados de otra tienda.
- **FR-003**: La captura manual de un pedido de plataforma MUST proponer, sin preguntar, el precio
  de la tienda de esa plataforma en la sucursal donde se captura que tenga precio para el producto;
  si varias lo tienen, el de la tienda dada de alta primero; si ninguna, el precio capturado a mano
  para la plataforma; si tampoco, el calculado con el margen de la plataforma.
- **FR-004**: El servidor MUST cobrar en la captura manual exactamente el precio que la pantalla
  propone (la misma regla en los dos lados).
- **FR-005**: El precio capturado a mano por plataforma MUST seguir existiendo para plataformas sin
  conexión (Rappi) y como respaldo de las conectadas.
- **FR-006**: La captura a mano del precio de un producto u opción MUST rechazarse cuando una tienda
  activa de esa plataforma ya tiene su precio copiado de la plataforma.
- **FR-007**: Los pedidos que entran solos por la API MUST seguir cobrándose con lo que manda la
  plataforma.
- **FR-008**: Los precios copiados antes de la subida MUST conservarse para la tienda que tenía
  emparejado el producto, y la versión anterior MUST seguir funcionando durante la subida.
- **FR-009**: Cada cambio de precio copiado MUST seguir dejando su rastro (historial de cambios y
  bitácora) indicando la tienda.

**Módulo**

- **FR-010**: El menú lateral MUST mostrar Plataformas como módulo propio debajo de Menú, con las
  secciones Resumen, Menú y precios, Liquidaciones y Conexión; Menú MUST quedar con su único
  destino.
- **FR-011**: Cada sección MUST mostrarse solo a quien tiene el permiso correspondiente: Resumen,
  Menú y precios y Conexión con el permiso de configurar plataformas; Liquidaciones con el de ver
  ventas; capturar una liquidación con el de capturar liquidaciones. Quien tiene solo uno de los dos
  permisos ve el módulo con las secciones que puede abrir.
- **FR-012**: Cada sección MUST tener pestañas por plataforma (Uber Eats, DiDi Food, Rappi) con su
  nombre y un distintivo de su color. Revisadas el 2026-12-09, ninguna de las tres publica una guía
  que permita a un software integrador mostrar su logo (Uber Eats lo condiciona a aprobación previa
  de su equipo de marca; DiDi Food y Rappi no tienen guía pública), así que no se usa ningún archivo
  de logo; el distintivo cambia por el logo en cuanto haya permiso escrito.
- **FR-013**: Con más de una tienda en una plataforma, su pestaña MUST mostrar el número de tiendas
  y la sección MUST mostrar un chip por tienda para elegir cuál ver; con una sola, ninguno de los
  dos.
- **FR-014**: Resumen MUST mostrar, por tienda, si recibe pedidos, su sucursal, cuántos platillos
  están sin pareja, cuándo se leyó su menú y cuántos pedidos están sin liquidar en la semana, con
  accesos a Menú y precios y a Liquidaciones.
- **FR-015**: Menú y precios MUST mostrar, por tienda conectada, la lectura del menú, los platillos
  sin pareja, las diferencias de precio y disponibilidad, y el emparejamiento; y para una
  plataforma sin conexión, la lista de sus precios capturados a mano con la posibilidad de
  cambiarlos.
- **FR-016**: Conexión MUST conservar todo lo que hoy se hace en la pantalla de Plataformas:
  acceso a la app, llave para recibir pedidos, agregar y quitar tiendas, y la autorización de DiDi.
- **FR-017**: Las direcciones actuales de Plataformas y del emparejamiento MUST seguir llevando a
  la pantalla equivalente.

**Liquidaciones**

- **FR-018**: Liquidaciones MUST listar, para un periodo y una plataforma, los pedidos de esa
  plataforma que cuentan como venta (sin cancelados, reembolsados ni fusionados) con fecha, folio de la plataforma, tienda (si entró por una), total y estado
  (liquidado, sin liquidar, sin folio), paginados.
- **FR-019**: Liquidaciones MUST mostrar las cifras del periodo y la plataforma (vendido, se quedó
  la plataforma, llegó al banco, sin liquidar, sin folio) calculadas con el mismo criterio que la
  lista; cancelados y reembolsados no cuentan.
- **FR-020**: Con varias tiendas, elegir un chip MUST acotar lista y cifras a los pedidos de esa
  tienda.
- **FR-021**: Desde un renglón MUST poder capturarse o revisarse la liquidación con la misma hoja de
  Ventas; la captura desde Ventas MUST conservarse.
- **FR-022**: Un periodo, plataforma o tienda inválidos MUST rechazarse, nunca reemplazarse por un
  valor por omisión.

**Timbre y textos**

- **FR-023**: El timbre de pedido entrante MUST sonar con su pico entre 95% y 100% del máximo, sin
  rebasarlo, en ciclo mientras haya pedidos por aceptar.
- **FR-024**: Ninguna pantalla del cliente MUST decir «Pruebas» ni distinguir tiendas de prueba.
- **FR-025**: La campana y la franja del cliente MUST mostrar solo pedidos nuevos; las fallas de
  avisos de la plataforma MUST NOT mostrarse al cliente.

**Aislamiento**

- **FR-026**: Los precios por tienda y las liquidaciones MUST verse solo dentro de la empresa que
  los registró, incluso con conexiones recicladas y sin empresa en la sesión.

### Key Entities

- **Tienda conectada**: una tienda de una plataforma ligada a una sucursal de la empresa. Ya existe;
  una plataforma puede tener varias.
- **Precio por tienda**: el precio de un producto, o el sobreprecio de una opción, en una tienda
  conectada, copiado de la lectura de su menú, con cuándo se copió. Nuevo.
- **Precio por plataforma**: el capturado a mano para una plataforma. Ya existe; queda para
  plataformas sin conexión y como respaldo.
- **Liquidación**: lo que dice el documento de pago de la plataforma sobre un pedido. Ya existe.
- **Pedido de plataforma**: un pedido con plataforma; si entró solo, sabe por qué tienda entró.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Con dos tiendas de la misma plataforma, el 100% de los productos emparejados en cada
  tienda tiene su precio copiado después de leer los dos menús (hoy, 0%).
- **SC-002**: En la captura manual de un pedido de plataforma, el total que muestra la pantalla y
  el que cobra el servidor son iguales en todos los casos de la regla de precio (por tienda, por
  plataforma, por margen).
- **SC-003**: Quien administra encuentra cuántas tiendas tiene cada plataforma y cambia entre ellas
  en un toque desde cualquier sección.
- **SC-004**: Capturar la liquidación de un pedido sin liquidar desde Liquidaciones toma 2 toques
  hasta abrir la hoja (hoy: buscar el pedido en Ventas).
- **SC-005**: Las cifras de Liquidaciones coinciden con la lista del mismo periodo y plataforma.
- **SC-006**: A 1280×854 y a 1024×600, todas las secciones caben sin desplazamiento horizontal y
  todos los controles tocables miden al menos 44 px.
- **SC-007**: Durante una subida con las dos versiones, cero errores al leer o escribir precios de
  plataforma con la versión anterior.

## Assumptions

- Hoy cada empresa opera con una sola sucursal efectiva; «la sucursal donde se captura» es la que
  el sistema ya resuelve para un pedido. Cuando haya selector de sucursal, la regla aplica igual.
- «La tienda dada de alta primero» es la de menor número de alta entre las tiendas activas de esa
  plataforma en la sucursal; es estable y no depende de quien opera.
- Los precios capturados a mano por plataforma que hoy existen para plataformas conectadas siguen
  sirviendo de respaldo; los que copió la plataforma se mueven a la tienda que tenía emparejado el
  producto. Quitar lo viejo de la tabla por plataforma queda para una subida posterior.
- Liquidaciones usa el mismo periodo por fechas de negocio que Ventas.
- Los logos se usan solo con licencia clara; si una guía no es pública o lo condiciona a un
  contrato, se usa nombre y color.
- Conectar por OAuth (issue #442), guardar o auditar avisos (feature 106) y escribir menús o precios
  en la plataforma quedan fuera.
- La pantalla se diseña para 1280×854 (constitución) y se revisa también a 1024×600 porque el
  encargo lo pide.
