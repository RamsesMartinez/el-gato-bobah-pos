# Feature Specification: Conectar, consultar, cambiar y desconectar la tienda de Uber Eats desde el POS

**Feature Branch**: `116-uber-integracion`

**Created**: 2026-12-11

**Status**: Draft

**Input**: Encargo del dueño (2026-12-10/11): pasar la integración de Uber Eats a producción. Uber
exige como requisito obligatorio «Support integration management endpoints, including Activate
Integration, Retrieve Integration Config, Update Integration, and Remove Integration». Hoy el POS no
los tiene: la tienda de prueba la conectó Uber por soporte y la configuración se cambió a mano desde
una terminal. Los pedidos completos (cancelar, alergias, pedido fallido) y el estado de la tienda
(pausar, reabrir, tiempo de preparación) ya están en develop.

## Contexto

Lo que dice la documentación de Uber (leída el 2026-12-11) y condiciona esta feature:

- **Conectar** una tienda la autoriza **la persona dueña de la tienda en Uber**: el sistema la manda
  a iniciar sesión en Uber, Uber pide su consentimiento y la regresa a una dirección que el sistema
  registró de antemano en el portal de Uber, con un código de un solo uso. Con ese código el sistema
  obtiene un acceso **temporal y de esa persona** que solo sirve para tres cosas: ver las tiendas de
  su cuenta, conectar una y desconectarla.
- Uber pide elegir la tienda por su **ubicación** y no por el número que la tienda le dio a Uber, que
  es arbitrario.
- Una vez conectada, el sistema opera la tienda con **su propio acceso** de aplicación (el que hoy se
  captura en Plataformas › Conexión). El acceso de la persona ya no hace falta.
- La configuración de cada tienda conectada se **lee** y se **cambia**: si la integración recibe
  pedidos (se puede apagar sin desconectar), qué avisos manda Uber (los de entrega, entre otros) y su
  versión, si el sistema es quien acepta los pedidos, y si la tienda tiene que aceptarlos primero en
  la tableta de Uber.
- **Desconectar** quita al sistema de la tienda y le retira el acceso; no se deshace sin volver a
  conectar.
- Cambiar los avisos **reemplaza el bloque completo de avisos**: mandar solo el que cambió apaga los
  demás.

## Decisiones tomadas en este spec (recomendación, sin preguntar)

| Duda | Decisión | Por qué |
| --- | --- | --- |
| ¿Convive con lo de hoy? | Sí. La captura del acceso a la app (Client ID y secreto), el alta de una tienda **ya conectada a la app** desde la lista de tiendas de la app, y DiDi siguen igual. Conectar con Uber es un camino **nuevo** en la misma pantalla | Quien ya está conectado (la tienda de prueba, conectada por soporte) no tiene que volver a conectar; DiDi tiene su propio enlace |
| ¿Qué hace falta antes de conectar? | El acceso a la app de Uber capturado | Conectar usa la app del negocio; sin ella no hay a qué app conectar la tienda |
| ¿A qué sucursal se liga? | A la sucursal del POS, resuelta igual que el alta de hoy (con una sola sucursal, ésa). La pantalla la muestra | El selector de sucursal es una puerta abierta de la constitución, no de esta feature; la conexión ya guarda su sucursal |
| ¿Quién conecta, cambia y desconecta? | Quien tiene el permiso de **credenciales de plataforma** (hoy, administrador). Ver la configuración, quien tiene **configurar plataformas** | Conectar y desconectar deciden si los pedidos de Uber entran al negocio, igual que el acceso a la app. Sin permiso nuevo |
| ¿Qué se manda al conectar? | Que el sistema maneja los pedidos, que no hace falta aceptarlos antes en la tableta de Uber, avisos con la versión que el POS entiende (1.0.0) y avisos de entrega encendidos, y los identificadores propios de la tienda y del negocio (sin datos personales) | Es la configuración con la que el POS ya opera la tienda de prueba |
| ¿Recibir pedidos queda encendido al conectar? | Se deja como Uber lo ponga, y la pantalla muestra el estado con su interruptor | La guía de Uber enciende los pedidos «el día del lanzamiento», cuando el menú ya está; encenderlos solos al conectar haría entrar pedidos antes de tiempo |
| ¿Qué pasa con la tienda en el POS al desconectar? | La tienda queda **inactiva** en el POS, no se borra: su emparejamiento, precios e historial se conservan, deja de recibir avisos y de aparecer en el estado de tienda. Volver a conectarla la reactiva | Borrarla perdería el emparejamiento, que cuesta una sesión de trabajo manual |
| ¿Y con pedidos vivos de esa tienda? | **No se desconecta** mientras haya pedidos de esa tienda **por aceptar**: se dice cuántos y que se acepten o rechacen primero. Los pedidos ya aceptados siguen su curso normal en el POS (cocina, cobro, entrega); el aviso de «listo» a Uber de esos pedidos puede ya no llegar y se rinde como cualquier aviso que falla | Un pedido por aceptar de una tienda desconectada ya no se puede aceptar ni rechazar desde el POS y el cliente se queda esperando; uno aceptado es dinero y comida que ya está en curso |
| ¿Cómo se confirma desconectar? | Hoja de confirmación destructiva que dice qué pasa y exige **escribir el nombre de la tienda** | No se deshace sin repetir el inicio de sesión de la persona dueña en Uber |
| ¿Se guarda el acceso de la persona? | **No.** Se usa para listar las tiendas y conectar la elegida, y se descarta; si no se termina en 10 minutos hay que volver a iniciar sesión en Uber | Es un acceso de una persona a todas sus tiendas; guardarlo sería un secreto más sin uso posterior |
| ¿Página de política de privacidad? | El producto **no tiene una**. No se inventa en el repositorio con datos del negocio: el dueño la publica en un sitio propio y registra su dirección en Uber | Una política de privacidad nombra al responsable legal y sus datos; eso es del negocio, no del código |
| ¿Desconectar pide volver a iniciar sesión en Uber? | No: se hace con el acceso de la app. Si Uber lo rechaza, la pantalla lo dice y queda como no verificado en la tienda de prueba | La referencia de Uber no pide el acceso de la persona para desconectar; pedir un inicio de sesión más para una acción rara no compra seguridad (ya exige permiso y confirmación) |
| ¿El aviso de Uber «tienda desconectada» desactiva la tienda en el POS? | **Fuera de alcance**: sigue solo registrándose | Se agrega después al mismo costo |

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Conectar una tienda de Uber Eats desde el POS (Priority: P1)

El administrador, en Plataformas › Conexión de Uber Eats, toca «Conectar con Uber Eats». La persona
dueña de la tienda inicia sesión en Uber y autoriza. Al regresar al POS ve la lista de tiendas de su
cuenta (nombre y dirección), elige la suya, confirma, y la tienda queda conectada a la app del
negocio y dada de alta en el POS, lista para emparejar el menú.

**Why this priority**: Es el primer requisito de Uber para producción y el único camino para que un
negocio nuevo conecte su tienda sin pedirle nada a soporte de Uber ni a quien programa.

**Independent Test**: Con Uber simulado, conectar una tienda de punta a punta y verla en «Tus
tiendas» con su sucursal, con un renglón en la bitácora.

**Acceptance Scenarios**:

1. **Given** el acceso a la app de Uber capturado y una tienda sin conectar, **When** el administrador
   conecta, autoriza en Uber y elige la tienda, **Then** la tienda queda conectada en Uber, aparece
   en «Tus tiendas» con su sucursal, y la bitácora dice quién la conectó y cuándo.
2. **Given** una tienda que el POS ya tenía y que se había desconectado, **When** se vuelve a
   conectar, **Then** reaparece con su emparejamiento de antes, sin duplicarse.
3. **Given** una tienda que ya está conectada y activa en el POS, **When** aparece en la lista,
   **Then** se ve marcada «Ya conectada» y no se puede volver a conectar.
4. **Given** la persona cancela o niega el permiso en Uber, **When** regresa al POS, **Then** ve
   «No se dio permiso en Uber» y un botón para intentar de nuevo; no se conectó nada.
5. **Given** un regreso al POS con un código válido pero iniciado por otra persona, otra empresa,
   ya usado o de hace más de 10 minutos, **When** el POS lo recibe, **Then** lo rechaza sin hablar
   con Uber y pide empezar de nuevo.
6. **Given** el sistema no tiene el acceso a la app capturado, **When** se abre Conexión, **Then** no
   se ofrece conectar y se dice que primero va el acceso a la app.
7. **Given** Uber rechaza conectar la tienda elegida, **When** se confirma, **Then** la pantalla lo
   dice en palabras de quien opera, la tienda no se da de alta en el POS y no queda bitácora.

---

### User Story 2 - Ver cómo está configurada la integración de cada tienda (Priority: P1)

Quien configura plataformas abre una tienda conectada de Uber y ve, en palabras del negocio: si
recibe pedidos en el POS, si los avisos de entrega están encendidos, si la tienda tiene que aceptar
primero en la tableta de Uber (aviso), y si el POS es quien maneja los pedidos (aviso si no).

**Why this priority**: Segundo requisito de Uber; y es lo que hoy solo se ve desde una terminal.

**Independent Test**: Con Uber simulado, abrir la configuración de una tienda y ver los valores que
Uber devolvió.

**Acceptance Scenarios**:

1. **Given** una tienda conectada, **When** se abre su configuración, **Then** se ve «Recibe pedidos
   en el POS: sí/no» y «Avisos de entrega: encendidos/apagados» con la hora de la consulta.
2. **Given** Uber no responde, **When** se abre, **Then** se ve «No se pudo consultar a Uber Eats» y
   «Reintentar», sin valores inventados.
3. **Given** Uber dice que la tienda ya no está conectada a la app, **When** se abre, **Then** se
   dice «Esta tienda ya no está conectada en Uber Eats» y se ofrece conectarla de nuevo.

---

### User Story 3 - Encender o apagar los pedidos y los avisos de entrega (Priority: P2)

El administrador apaga «Recibir pedidos en el POS» (por ejemplo, para volver a la tableta de Uber
mientras resuelve algo) o los avisos de entrega, y vuelve a encenderlos, sin desconectar la tienda.

**Why this priority**: Tercer requisito de Uber. Es la salida segura antes que desconectar.

**Independent Test**: Con Uber simulado, apagar y encender cada interruptor y ver el valor nuevo
leído de vuelta y el renglón en la bitácora.

**Acceptance Scenarios**:

1. **Given** la tienda recibe pedidos, **When** el administrador apaga «Recibir pedidos en el POS» y
   confirma, **Then** Uber deja de mandar pedidos al POS, la pantalla muestra el valor nuevo leído
   de Uber y la bitácora dice quién y el antes y después.
2. **Given** otros avisos configurados en Uber, **When** se cambia el de entrega, **Then** los demás
   avisos y su versión siguen como estaban.
3. **Given** Uber no confirma el cambio, **When** se intenta, **Then** el interruptor vuelve a su
   valor, se dice que no se pudo y no queda bitácora.
4. **Given** quien opera no tiene el permiso, **When** abre la configuración, **Then** ve los valores
   sin interruptores.

---

### User Story 4 - Desconectar una tienda (Priority: P2)

El administrador desconecta una tienda de Uber del POS. Una confirmación fuerte le dice qué pasa:
los pedidos de Uber dejan de entrar al POS, la tienda queda inactiva aquí con su emparejamiento, y
para volver hay que conectar de nuevo con la sesión de Uber de la persona dueña.

**Why this priority**: Cuarto requisito de Uber; uso raro y destructivo.

**Independent Test**: Con Uber simulado, desconectar una tienda sin pedidos por aceptar, verla
inactiva y la bitácora; intentar con un pedido por aceptar y ver el rechazo.

**Acceptance Scenarios**:

1. **Given** una tienda sin pedidos por aceptar, **When** el administrador escribe el nombre de la
   tienda y confirma, **Then** Uber la desconecta, el POS la marca inactiva y la bitácora lo dice.
2. **Given** la tienda tiene pedidos por aceptar, **When** se intenta desconectar, **Then** se dice
   cuántos y que primero se acepten o rechacen; no se habla con Uber.
3. **Given** Uber no confirma, **When** se desconecta, **Then** la tienda sigue activa en el POS y no
   queda bitácora.
4. **Given** pedidos ya aceptados de esa tienda, **When** se desconecta, **Then** siguen en el
   tablero y se cobran y entregan como siempre.

---

### Edge Cases

- **Regreso sin `state`, con `state` alterado, repetido o vencido**: se rechaza antes de hablar con
  Uber; nunca se canjea un código cuyo inicio no hizo esta misma persona en esta empresa.
- **Regreso con parámetros de más** (otra tienda, otra empresa, otra dirección de regreso): se
  ignoran; solo cuentan el código y el `state`.
- **Recargar la página de regreso**: el `state` ya se usó; se dice «esta conexión ya se procesó» y
  se ofrece volver a Conexión, sin error genérico.
- **Pasan más de 10 minutos entre el regreso y elegir la tienda**: el acceso de la persona ya se
  descartó; se pide volver a iniciar sesión en Uber.
- **Una subida del sistema entre el inicio y el regreso**: el inicio se pierde y se pide empezar de
  nuevo (aceptado: es raro y no pierde datos).
- **La cuenta de Uber no tiene tiendas**: «Esa cuenta de Uber no tiene tiendas», con opción de
  intentar con otra cuenta.
- **La tienda elegida ya está conectada y activa en otro negocio de este sistema**: una sola app de
  Uber sirve a todos los negocios, y con la misma tienda en dos los avisos de Uber se vuelven
  ambiguos y dejan de entrar en los dos. Se rechaza: «Esa tienda ya está conectada en otro negocio».
- **Doble toque en «Conectar»**: la segunda vez no crea otra tienda ni falla con error genérico.
- **Ráfaga de regresos falsos** (alguien barriendo la dirección de regreso): limitado por usuario y
  por IP.
- **Cambiar la configuración con una lectura vieja**: el cambio se hace sobre lo que Uber tiene en
  ese momento (se lee justo antes de cambiar), no sobre lo que estaba en pantalla.
- **Uber manda un bloque de avisos con claves que el POS no conoce**: se conservan tal cual al
  cambiar.
- **Desconectar con un pedido por aceptar que llega justo al mismo tiempo**: la tienda se apaga en el
  POS ANTES de contar los pedidos por aceptar y de avisarle a Uber; a partir de ahí el POS ya no
  recibe pedidos de esa tienda. Si en ese conteo aparece uno, no se desconecta y la tienda vuelve a
  quedar activa. Si Uber no confirma la desconexión, la tienda vuelve a quedar activa.
- **Una tienda de Uber activa no se «Quita» del POS**: quitarla sin desconectarla dejaría a Uber
  mandando pedidos a nadie. Primero se desconecta; una tienda desconectada sí se puede quitar.
- **Reconectar una tienda desconectada**: conserva su sucursal, su emparejamiento y sus precios por
  tienda; su nombre se actualiza con el de Uber.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Quien tiene el permiso de credenciales de plataforma, con el acceso a la app de Uber
  capturado, MUST poder iniciar la conexión de una tienda desde Plataformas › Conexión de Uber Eats.
- **FR-002**: El sistema MUST mandar a la persona a iniciar sesión en Uber pidiendo solo el permiso
  de conectar tiendas, con un `state` aleatorio de un solo uso, ligado a la empresa y al usuario que
  inició, válido 10 minutos, y con PKCE.
- **FR-003**: La dirección de regreso MUST ser una sola, fija por ambiente, y MUST aceptar solo el
  código y el `state` (o el error que manda Uber); cualquier otro dato que venga en ella se ignora.
- **FR-004**: El sistema MUST rechazar, sin hablar con Uber, un regreso cuyo `state` no exista, ya se
  haya usado, haya vencido o sea de otra empresa u otro usuario.
- **FR-005**: El regreso MUST estar limitado en frecuencia por usuario y por IP.
- **FR-006**: Con un regreso válido, el sistema MUST obtener el acceso temporal de la persona, listar
  las tiendas de su cuenta (nombre y dirección) y marcar las que ya están conectadas en este POS.
- **FR-007**: El acceso temporal de la persona MUST usarse solo para listar y conectar, MUST vivir
  como máximo 10 minutos y MUST NOT guardarse en la base, en logs ni llegar al navegador.
- **FR-008**: Al elegir una tienda, el sistema MUST conectarla en Uber como gestor de pedidos, sin
  aceptación previa en la tableta de Uber, con avisos en la versión que el POS entiende y avisos de
  entrega encendidos, e identificadores propios sin datos personales.
- **FR-009**: Solo si Uber confirma, el sistema MUST dar de alta la tienda en el POS ligada a la
  sucursal, o reactivarla si ya existía inactiva, y registrar en la bitácora quién la conectó.
- **FR-010**: Quien tiene el permiso de configurar plataformas MUST poder ver, por tienda conectada:
  si recibe pedidos en el POS, si los avisos de entrega están encendidos, si la tienda tiene que
  aceptar en la tableta de Uber, si el POS maneja los pedidos, y la hora de la consulta.
- **FR-011**: Quien tiene el permiso de credenciales MUST poder encender y apagar «recibir pedidos en
  el POS» y «avisos de entrega»; el cambio MUST partir de lo que Uber tiene en ese momento y MUST
  conservar intactos los demás avisos, su versión y cualquier dato que el POS no conozca.
- **FR-012**: Quien tiene el permiso de credenciales MUST poder desconectar una tienda con una
  confirmación que exige escribir su nombre; solo si Uber confirma, la tienda queda inactiva en el
  POS (sin borrar emparejamiento, precios ni historial) y queda en la bitácora.
- **FR-013**: El sistema MUST rechazar desconectar una tienda con pedidos por aceptar, diciendo
  cuántos.
- **FR-014**: Toda escritura nueva hacia Uber MUST pasar por la lista blanca del transporte con forma
  exacta (método y ruta), y lo demás MUST seguir bloqueado; cada forma nueva lleva su prueba.
- **FR-015**: Ninguna respuesta ni mensaje de Uber MUST llegar a la pantalla ni a los logs; la
  pantalla dice en palabras de quien opera qué pasó y qué hacer.
- **FR-016**: La bitácora de cambiar configuración MUST guardar el antes y el después de cada
  interruptor; ninguna acción guarda el acceso de la persona ni datos personales.
- **FR-017**: En desarrollo, con la simulación de plataformas encendida, todo el flujo MUST poder
  probarse sin hablar con Uber.
- **FR-018**: La captura del acceso a la app, el alta de una tienda desde la lista de la app y DiDi
  MUST seguir funcionando igual.
- **FR-019**: El sistema MUST rechazar conectar una tienda que ya está activa en otro negocio de
  este sistema.
- **FR-020**: Una tienda de Uber activa MUST NOT poder quitarse del POS sin desconectarla antes; una
  desconectada sí.

### Key Entities

- **Inicio de conexión**: un intento de conectar, de una empresa y un usuario, con su `state` y su
  verificador PKCE; vive 10 minutos y se consume al regresar. No se guarda en la base.
- **Autorización de la persona en Uber**: el acceso temporal obtenido al regresar, con la lista de
  sus tiendas; vive 10 minutos y se consume al conectar. No se guarda en la base.
- **Tienda conectada** (ya existe): la conexión del POS con una tienda de Uber, con su sucursal y si
  está activa.
- **Configuración de la integración**: vive en Uber; el POS la lee y la cambia, no la guarda.
- **Renglón de bitácora** (ya existe): conectar, cambiar configuración y desconectar una tienda.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un administrador sin ayuda conecta una tienda de Uber, desde tocar «Conectar» hasta
  verla en «Tus tiendas», en menos de 3 minutos (sin contar el inicio de sesión en Uber).
- **SC-002**: El 100 % de los regresos con `state` inválido, vencido, repetido o ajeno se rechazan
  sin una sola llamada a Uber (prueba automática).
- **SC-003**: Las cuatro operaciones que Uber revisa (conectar, consultar, cambiar, desconectar) se
  hacen desde el POS sin terminal.
- **SC-004**: Cero escrituras hacia Uber fuera de las formas exactas de la lista blanca (prueba
  automática).
- **SC-005**: Cada conexión, cambio y desconexión deja exactamente un renglón de bitácora, y ninguno
  cuando Uber no confirma.

## Assumptions

- Una sola app de Uber por ambiente sirve a todas las empresas del sistema (como hoy); por eso la
  dirección de regreso es una por ambiente.
- La dirección de regreso es una pantalla del POS (el navegador ya tiene la sesión); la registra el
  dueño en el portal de Uber, exacta, una vez por app (prueba y producción).
- Uber acepta PKCE en su inicio de sesión; si no, lo ignora. Se verifica en la tienda de prueba.
- Leer y cambiar la configuración y desconectar se hacen con el acceso de la app; conectar y listar
  las tiendas de la persona, con el acceso temporal de la persona (como dice Uber).
- La prueba contra la tienda de prueba de Uber la hace la sesión que orquesta, después; aquí todo se
  prueba con Uber simulado.
