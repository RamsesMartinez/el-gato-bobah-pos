# Feature Specification: Estado de la tienda de Uber Eats desde el POS

**Feature Branch**: `115-uber-estado-de-tienda`

**Created**: 2026-12-10

**Status**: Draft

**Input**: Encargo del dueño (2026-12-10): pasar la integración de Uber Eats a producción. Uber
exige, antes de verificarla, soporte de los endpoints de manejo de tienda («Quality & Performance
Standards», obligatorios para integraciones de pedidos y tienda: *Retrieve Store Status*, *Set Store
Status* y *Update Store Prep Time*). El dueño decidió llegar con todo implementado. Esta feature
cubre la parte de **tienda**; los pedidos van en otra.

## Contexto

Hoy el POS recibe, acepta y rechaza pedidos de Uber Eats y le avisa cuando están listos, pero no
sabe si la tienda está abierta o pausada en Uber, no puede pausarla cuando la cocina se satura, ni
puede cambiar cuánto tarda en preparar. Para eso quien opera tiene que ir a la tableta de Uber.

Lo que dice la documentación de Uber (leída el 2026-12-10) y condiciona esta feature:

- La tienda está **abierta** o **cerrada**; cerrada trae un motivo (fuera de horario, pausada por la
  tienda, pausada por Uber, pausada desde el sistema integrado, oculta por soporte de Uber, o sin
  motivo conocido) y, cuando aplica, **hasta cuándo**.
- Pausar **siempre lleva hora de regreso**: Uber pide mandarla en cada pausa. No existe «pausar
  indefinidamente» por la integración.
- Uber puede **negarse a reabrir** una tienda cuando detecta una falla en el sistema que recibe los
  pedidos; lo dice con un mensaje propio.
- El **tiempo de preparación por omisión** se cambia en segundos, con máximo de 3 horas. Es distinto
  de pausar: la tienda sigue recibiendo pedidos, con tiempos estimados más largos.
- Cuando el estado de la tienda cambia (por la tableta de Uber, por Uber o por el POS), Uber manda un
  aviso que **no dice** el estado nuevo: solo dice «cambió, vuelve a preguntar».
- El modo «ocupado» temporal (retraso de hasta 30 minutos sobre el tiempo de preparación) existe en
  la misma ruta, pero no es obligatorio.

## Decisiones tomadas en este spec (recomendación, sin preguntar)

| Duda | Decisión | Por qué |
| --- | --- | --- |
| ¿Cuánto dura una pausa? | Quien opera elige entre **15 min, 30 min, 1 h, 2 h o «Resto del día»** (hasta las 23:59 de la hora del negocio). No se teclea una hora | Uber exige hora de regreso; opciones fijas son un toque y no dejan pausar hasta una fecha equivocada |
| ¿Se pide motivo al pausar? | No. Se manda a Uber un motivo fijo («pausada desde el POS») | Un paso más en hora pico; el motivo libre de Uber solo sirve para su soporte |
| ¿Quién puede pausar y reabrir? | Un **permiso nuevo** («Pausar y reabrir tiendas de plataforma»), que reciben por herencia admin, gerente y cajero; mesero no | Pausar es una acción de operación en turno (la cocina saturada), no de configuración |
| ¿Quién cambia el tiempo de preparación? | Quien tiene el permiso de **configurar plataformas** (el que ya existe) | Es un ajuste de la tienda que cambia lo que el cliente ve en cada pedido; no se cambia a media hora pico |
| ¿Se puede reabrir cualquier cierre? | Solo una pausa de la tienda o del POS. Fuera de horario, pausada por Uber u oculta por soporte se muestran con su motivo y **sin** botón de reabrir, con el texto de qué hacer | Esos los decide el horario del menú o Uber; un botón que siempre falla enseña a ignorar el estado |
| ¿Cada cuánto se refresca? | Al abrir la pantalla, cuando llega el aviso de Uber y cada 45 s mientras está a la vista (con un caché de 15 s en el servidor) | El aviso puede no llegar (sin suscripción o con falla); depender solo de él dejaría un estado viejo sin decirlo |
| ¿Se guarda un historial del estado? | No se guarda el estado en la base. Sí queda en la **bitácora** quién pausó, reabrió o cambió el tiempo, cuándo y con qué valor | El estado vive en Uber y se le pregunta; la responsabilidad de una pausa sí es un hecho que después no se recupera (principio VIII) |
| ¿Modo «ocupado» temporal? | **Fuera de alcance** | No es obligatorio para la verificación; se agrega después al mismo costo |
| ¿DiDi? | **Fuera de alcance**; la pantalla muestra solo tiendas de Uber | DiDi tiene otra API; agregarla después no cambia esta pantalla |
| ¿Dónde vive el control? | Lo decide la elección de maquetas; el requisito es que quien opera llegue a pausar **en dos toques o menos** desde la pantalla de pedidos, y que también esté en el módulo Plataformas | Pausar se usa en hora pico, cuando no hay tiempo de navegar menús |

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Ver si la tienda de Uber está recibiendo pedidos (Priority: P1)

Quien opera mira el POS y sabe, para cada tienda de Uber conectada, si está abierta o cerrada, por
qué está cerrada (en palabras del negocio), hasta cuándo, y a qué hora se consultó ese estado.

**Why this priority**: Es la base de las demás y la primera de las tres cosas que Uber exige. Hoy
quien opera no sabe si una tienda se quedó pausada en la tableta de Uber y está perdiendo pedidos.

**Independent Test**: Con una tienda conectada y la plataforma respondiendo «cerrada, pausada por la
tienda, hasta las 15:30», la pantalla dice «Pausada · vuelve a las 15:30» y «Actualizado 14:52».

**Acceptance Scenarios**:

1. **Given** una tienda de Uber abierta, **When** quien opera abre el control de la tienda, **Then**
   ve «Abierta» con la hora a la que se consultó.
2. **Given** una tienda cerrada por estar fuera de horario, **When** se consulta, **Then** ve
   «Cerrada · fuera de horario» y ningún botón de reabrir.
3. **Given** que Uber no responde, **When** se consulta, **Then** ve «No se pudo consultar a Uber
   Eats» con la hora del último intento y un botón para reintentar; nunca un estado inventado.
4. **Given** dos tiendas de Uber conectadas, **When** se abre el control, **Then** ve el estado de
   cada una por su nombre.

---

### User Story 2 - Pausar la tienda y reabrirla (Priority: P1)

En hora pico la cocina se satura: quien opera pausa la tienda de Uber por un rato y la reabre cuando
la cocina se libera, sin tocar la tableta de Uber.

**Why this priority**: Es la acción operativa que Uber exige y la que el negocio usa cuando no da
abasto; sin ella los pedidos se atrasan y llegan malas reseñas.

**Independent Test**: Con la tienda abierta, pausar «30 min» deja la tienda «Pausada · vuelve a las
HH:MM» y en la bitácora queda quién lo hizo; «Reabrir» la deja «Abierta».

**Acceptance Scenarios**:

1. **Given** una tienda abierta y quien opera con el permiso, **When** elige «Pausar» y «30 min»,
   **Then** el POS le pide a Uber cerrarla hasta dentro de 30 minutos y muestra el estado nuevo.
2. **Given** una tienda pausada desde el POS o desde la tableta de Uber, **When** quien opera toca
   «Reabrir», **Then** la tienda queda abierta.
3. **Given** que Uber rechaza reabrir porque detectó una falla en el sistema de pedidos, **When**
   quien opera toca «Reabrir», **Then** ve «Uber Eats no permite reabrir por ahora porque detectó
   una falla al recibir pedidos. Intenta en unos minutos» y el estado sigue como estaba.
4. **Given** quien opera sin el permiso, **When** abre el control, **Then** ve el estado pero no los
   botones de pausar ni reabrir, y el servidor rechaza la acción si la intenta por otro camino.
5. **Given** dos tabletas, **When** una pausa la tienda, **Then** la otra muestra el estado nuevo a
   más tardar en un minuto (antes si llega el aviso de Uber).

---

### User Story 3 - Cambiar el tiempo de preparación (Priority: P2)

Quien configura las plataformas ve cuánto tiempo de preparación tiene la tienda en Uber y lo cambia
(por ejemplo de 15 a 20 minutos) cuando el menú o la cocina cambian.

**Why this priority**: Uber lo exige, pero se usa poco y no en hora pico.

**Independent Test**: Con la tienda en 15 min, elegir 20 min deja «Preparación: 20 min» y la
bitácora con el valor anterior y el nuevo.

**Acceptance Scenarios**:

1. **Given** la tienda con 15 minutos de preparación, **When** quien configura elige 20 minutos,
   **Then** Uber queda con 20 y la pantalla lo muestra.
2. **Given** quien opera sin el permiso de configurar plataformas, **When** ve la tienda, **Then**
   ve el tiempo de preparación pero no puede cambiarlo.
3. **Given** un valor fuera de 5 a 180 minutos, **When** llega al servidor, **Then** se rechaza sin
   hablar con Uber.

---

### User Story 4 - El estado se mantiene al día solo (Priority: P2)

Cuando alguien pausa o reabre la tienda desde la tableta de Uber, o Uber la pausa, el POS lo refleja
sin que nadie recargue.

**Why this priority**: Un estado viejo en pantalla es peor que no tenerlo: hace creer que la tienda
recibe pedidos.

**Independent Test**: Llega el aviso de cambio de estado de una tienda y las tabletas con el control
a la vista vuelven a consultar y pintan el estado nuevo.

**Acceptance Scenarios**:

1. **Given** el control a la vista, **When** llega el aviso de Uber de que cambió el estado, **Then**
   el control vuelve a consultar en segundos.
2. **Given** que el aviso nunca llega, **When** pasa un minuto, **Then** el control vuelve a
   consultar igual.

### Edge Cases

- **Tienda sin credenciales legibles** (respaldo restaurado de otro ambiente): el control dice que
  hay que volver a capturar el acceso, como ya lo dice Conexión; no un error genérico.
- **La app de Uber sin el permiso de escribir el estado**: Uber responde que no autoriza; la pantalla
  dice «La app de Uber Eats no tiene permiso para pausar la tienda» y el reporte técnico lo nombra
  (el permiso se pide en el panel de Uber).
- **Pausar dos veces seguidas** (doble toque o dos tabletas): la segunda solo mueve la hora de
  regreso; no es un error.
- **«Resto del día» después de las 23:30**: la pausa dura al menos 15 minutos; nunca se manda una
  hora de regreso en el pasado.
- **La pausa venció y Uber la reabrió sola**: la siguiente consulta dice «Abierta»; el POS no guarda
  una pausa propia que pueda contradecirlo.
- **Uber responde un motivo que el POS no conoce**: se muestra «Cerrada» sin motivo, no el código.
- **Tienda dada de baja o desactivada en el POS**: no aparece en el control.
- **El aviso de cambio de estado de una tienda que no es de esta empresa**: no refresca nada en otra
  empresa (se resuelve la tienda igual que los avisos de pedido).
- **Desarrollo local sin Uber**: con la simulación de plataformas encendida, el estado se simula en
  memoria para poder probar la pantalla de punta a punta.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: El sistema DEBE mostrar, por cada tienda de Uber Eats activa de la empresa, si está
  abierta o cerrada, el motivo del cierre en palabras del negocio, la hora de regreso cuando Uber la
  da, el tiempo de preparación por omisión y la hora a la que se consultó.
- **FR-002**: El sistema DEBE consultar ese estado a Uber (no lo guarda como verdad propia); puede
  reusar una respuesta de hasta 15 segundos para que varias tabletas no multipliquen las consultas, y
  la descarta al cambiar el estado desde el POS o al llegar el aviso de Uber. Si Uber no responde, lo
  dice en pantalla sin inventar un estado.
- **FR-003**: Quien tenga el permiso nuevo de pausar tiendas DEBE poder pausar una tienda abierta
  eligiendo una duración de una lista cerrada (15 min, 30 min, 1 h, 2 h, resto del día), y el
  sistema DEBE mandar siempre la hora de regreso.
- **FR-004**: Quien tenga ese permiso DEBE poder reabrir una tienda pausada por la tienda o por el
  POS. Una tienda cerrada por horario, por Uber o por soporte NO ofrece reabrir y dice qué hacer.
- **FR-005**: Quien tenga el permiso de configurar plataformas DEBE poder cambiar el tiempo de
  preparación por omisión entre 5 y 180 minutos, en pasos de 5 minutos.
- **FR-006**: El servidor DEBE rechazar como dato inválido una duración, un estado o un tiempo de
  preparación fuera de lo permitido, antes de hablar con Uber.
- **FR-007**: El sistema DEBE dejar en la bitácora cada pausa, reapertura y cambio de tiempo de
  preparación con quién, cuándo, qué tienda y el valor (duración u hora de regreso; minutos antes y
  después).
- **FR-008**: Al llegar el aviso de Uber de cambio de estado de una tienda, el sistema DEBE avisar a
  las tabletas de esa empresa para que vuelvan a consultar; además las tabletas DEBEN volver a
  consultar cada 45 segundos mientras el control está a la vista (con el caché de 15 s, un cambio
  sin aviso se ve en un minuto o menos).
- **FR-009**: El sistema DEBE traducir los fallos de Uber a mensajes para quien opera: Uber no
  responde; la app de Uber no tiene permiso; Uber no permite reabrir por una falla detectada; acceso
  por volver a capturar. Ningún mensaje lleva códigos, rutas ni texto de Uber en inglés.
- **FR-010**: El cliente de Uber DEBE poder escribir solo en las rutas exactas de cambiar estado y
  cambiar tiempo de preparación de una tienda, además de las que ya tenía; cualquier otra escritura
  sigue bloqueada antes de salir, incluidas rutas parecidas, con sufijos o con segmentos `.`/`..`.
- **FR-011**: Quien opera DEBE llegar a pausar o reabrir en dos toques o menos desde la pantalla
  donde atiende pedidos, y el control DEBE estar también en el módulo Plataformas.
- **FR-012**: Quien no tiene el permiso de pausar DEBE ver el estado (si puede ver el lugar donde
  vive el control) pero no las acciones; el servidor DEBE rechazar la acción aunque se llame directo.
- **FR-013**: El permiso nuevo DEBE llegar por herencia a los roles sugeridos admin, gerente y cajero
  de todas las empresas; los roles propios no lo reciben solos.

### Key Entities

- **Estado de la tienda** (no se guarda): abierta/cerrada, motivo, hora de regreso, tiempo de
  preparación, hora de consulta. Vive en Uber.
- **Tienda de plataforma** (ya existe): la conexión de la empresa con una tienda de Uber, con su
  nombre e identificador de la plataforma.
- **Registro de bitácora** (ya existe): quién pausó, reabrió o cambió el tiempo de preparación.
- **Permiso** «Pausar y reabrir tiendas de plataforma» (nuevo).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Quien opera pausa una tienda de Uber en dos toques o menos desde la pantalla de
  pedidos, medido a 1024×600.
- **SC-002**: Un cambio de estado hecho desde otra tableta o desde Uber se ve en el POS en un minuto
  o menos sin recargar.
- **SC-003**: Ningún intento de escritura a Uber fuera de las rutas permitidas sale del servidor (lo
  comprueban las pruebas del transporte).
- **SC-004**: Un usuario nuevo, sin explicación, identifica si la tienda recibe pedidos y la pausa
  30 minutos al primer intento.
- **SC-005**: Las tres capacidades que Uber revisa (consultar estado, cambiar estado, cambiar tiempo
  de preparación) quedan disponibles para la verificación de la integración.

## Assumptions

- Las rutas son las de la Store API vigente (`/v1/delivery/store/{id}/…`). Su referencia dice que
  cambiar el estado pide el permiso de lectura de tienda que el POS ya usa; la guía de autenticación
  nombra uno específico para escribir el estado. Se usa el que pide la referencia y, si Uber
  contesta que no autoriza, la pantalla lo dice y queda anotado qué permiso pedir en el panel de
  Uber.
- La hora del negocio para «resto del día» es la zona horaria de la empresa ya configurada.
- No se toca Uber durante el desarrollo: todo se prueba con respuestas de ejemplo de la
  documentación y con la simulación local. La prueba contra la tienda de prueba de Uber la hace el
  dueño después.
