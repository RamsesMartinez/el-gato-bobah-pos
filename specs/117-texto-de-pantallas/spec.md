# Feature Specification: Quitar el exceso de texto de las pantallas

**Feature Branch**: `117-texto-de-pantallas`

**Created**: 2026-12-11

**Status**: Draft

**Input**: Issue #466. El dueño, el 2026-12-11, sobre la hoja «En Uber Eats» de Plataformas ›
Conexión: «no parece app, parece una revista, exceso de texto»; «si el primer mensaje no logra
expresar qué acción hace, a lo mucho un ícono de info». Dice que ve muchas partes así.

## Contexto

La regla ya quedó escrita en la constitución (1.33.0, *Restricciones del producto*, texto de la
interfaz) y en el revisor de tableta:

- Cada control lleva su nombre y nada más. Si el nombre no dice la acción, se corrige el nombre.
- Lo que aun así falte va detrás del ícono de info que ya usa el producto, nunca como subtítulo.
- Un aviso aparece solo si cambia lo que la persona puede hacer, y ocupa una línea.

Esta feature aplica esa regla a las pantallas que ya existen. No cambia lo que hace ninguna
pantalla: solo qué texto muestra y dónde.

El caso que la disparó, la hoja «En Uber Eats»:

- Cada interruptor lleva un subtítulo que repite su nombre o su estado («Los pedidos de Uber entran
  al POS», «Apagados: el POS le pregunta a Uber cada minuto»).
- Dos avisos de colores apilados: el de aceptar primero en la tableta de Uber y «Los pedidos de esta
  tienda los recibe otro sistema».
- La hora de consulta va como segundo renglón del título.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Plataformas se lee como app, no como revista (Priority: P1)

Quien configura las plataformas abre Plataformas (resumen, menú y precios, liquidaciones,
conexión, la hoja «En Uber Eats», el regreso de Uber, la hoja de una tienda y los pedidos de
plataforma por aceptar) y ve cada control con su nombre, sin subtítulos que expliquen lo obvio, y
como mucho un aviso de una línea cuando algo le impide actuar.

**Why this priority**: es la pantalla que el dueño señaló, y Plataformas es lo que se está
preparando para producción con Uber.

**Independent Test**: abrir cada pantalla y hoja de Plataformas a 1024×600 y contar los renglones
de texto que no son nombre de control, dato o aviso accionable: cero.

**Acceptance Scenarios**:

1. **Given** una tienda conectada a Uber, **When** se abre la hoja «En Uber Eats», **Then** cada
   interruptor muestra solo su nombre, sin subtítulo, y lo que explicaba el subtítulo está detrás de
   un ícono de info si hace falta.
2. **Given** una tienda con aceptación manual y que además recibe pedidos otro sistema, **When** se
   abre la hoja, **Then** no hay dos avisos apilados: aparece a lo más uno, de una línea, el que
   cambia lo que la persona puede hacer.
3. **Given** cualquier pantalla de Plataformas, **When** se abre, **Then** ningún párrafo explica
   bajo el título cómo funciona la pantalla; si la explicación sirve, está detrás de un ícono de info.

---

### User Story 2 - Las demás pantallas, empezando por las de más texto (Priority: P2)

Quien opera abre cualquier otra pantalla del POS y encuentra la misma regla aplicada, empezando por
las que más texto sobrante tenían según el recorrido.

**Why this priority**: el dueño dice que ve muchas partes así; un solo estilo en todo el producto.

**Independent Test**: comparar la lista del recorrido contra las pantallas corregidas: cada renglón
marcado como sobrante quitado o movido al ícono de info.

**Acceptance Scenarios**:

1. **Given** una pantalla incluida en este lote, **When** se abre a 1024×600, **Then** ningún control
   lleva subtítulo y cada aviso visible cabe en una línea.
2. **Given** una pantalla que no entra en este lote, **When** se revisa el issue #466, **Then** está
   listada con su texto sobrante y la propuesta.

---

### User Story 3 - La regla se vigila sola (Priority: P3)

Quien revisa una pantalla nueva tiene la regla escrita y el revisor de tableta la marca.

**Why this priority**: sin esto el texto vuelve en la siguiente feature.

**Independent Test**: la constitución y el revisor de tableta nombran la regla.

**Acceptance Scenarios**:

1. **Given** el revisor de tableta, **When** revisa una hoja con un subtítulo bajo un interruptor,
   **Then** lo reporta como hallazgo.

### Edge Cases

- **El texto que sí cambia lo que se puede hacer**: un error al guardar, «no tienes permiso para
  cambiar esto», «hay pedidos por aceptar antes de desconectar». Se queda, en una línea.
- **El texto movido al ícono de info que nadie abre**: solo se mueve lo que es instrucción o
  explicación; nada que la persona necesite para no perder dinero o datos se esconde.
- **El texto de un diálogo de confirmación destructivo** («¿Desconectar…?»): la consecuencia que
  no se ve (qué se pierde, qué se conserva) es justo lo que decide; se queda, acortada si se puede.
- **Los tests que buscan un texto por su contenido**: se actualizan al texto nuevo; un test que
  dependía del subtítulo para encontrar un control pasa a buscarlo por su nombre.
- **El otro trabajo sobre la hoja «En Uber Eats»** (#467, feature 118): esa feature cambia la lógica
  de estado de la hoja; esta solo su texto. Al juntarlas se conserva la lógica de una y el texto de
  la otra.
- **Pantalla angosta**: un aviso de una línea que a 1024 px se parte en dos se acorta.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Se recorren todas las pantallas del POS a 1024×600 con capturas guardadas fuera del
  repositorio, empezando por Plataformas, y se lista cada subtítulo, ayuda o aviso que sobra, con
  pantalla, texto y propuesta.
- **FR-002**: En Plataformas (resumen, menú y precios, liquidaciones, conexión, hoja «En Uber Eats»,
  regreso de Uber, hojas de tienda y pedidos de plataforma por aceptar) ningún control lleva
  subtítulo.
- **FR-003**: En Plataformas ninguna pantalla lleva un párrafo explicativo bajo el título; lo que
  sirva se mueve al ícono de info existente o se quita.
- **FR-004**: En la hoja «En Uber Eats» aparece a lo más un aviso a la vez, en una línea, y la hora
  de consulta deja de ocupar un renglón propio bajo el título.
- **FR-005**: Fuera de Plataformas se corrigen, en este lote, las pantallas con más texto sobrante
  según el recorrido, en orden; las que no entren quedan listadas en el issue #466 con pantalla,
  texto y propuesta.
- **FR-006**: Donde quitar el subtítulo deja un control cuyo nombre no dice la acción, se corrige
  el nombre.
- **FR-007**: Ningún cambio altera lo que hace una pantalla: mismos controles, mismos permisos,
  mismas confirmaciones, mismos datos.
- **FR-008**: Los avisos que cambian lo que la persona puede hacer (errores, falta de permiso,
  bloqueos) se conservan, en una línea.
- **FR-009**: La regla queda en la constitución (1.33.0) y en el revisor de tableta de los dos
  harness.
- **FR-010**: Una pantalla cuya disposición cambia (no solo pierde texto) pasa por maqueta elegida
  antes de implementarse.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: En las pantallas corregidas, cero controles con subtítulo, medido sobre el recorrido a
  1024×600.
- **SC-002**: En la hoja «En Uber Eats», el alto ocupado por texto que no es nombre ni aviso
  accionable baja a cero renglones, medido contra la captura de antes.
- **SC-003**: 100 % de los renglones marcados como sobrantes en el recorrido están corregidos en
  este lote o listados en el issue #466.
- **SC-004**: Una persona sin contexto completa las tareas de Plataformas (encender o apagar
  pedidos, desconectar una tienda, revisar una tienda) sin atorarse por falta de explicación.

## Assumptions

- El ícono de info es el que el producto ya usa; no se crea otro componente.
- El recorrido y las pruebas corren en local, con datos restaurados; las respuestas de Uber se
  simulan en las capturas: no se habla con Uber.
- Si el lote completo no cabe en un PR razonable, entra Plataformas más lo más grave, y el resto se
  lista en #466.
- Lo que solo cambia o borra texto no lleva maqueta; solo lo que reacomoda controles.
