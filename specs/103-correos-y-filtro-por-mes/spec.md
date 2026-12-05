# Feature Specification: Correos profesionales, reenvío de reportes y filtro por mes

**Feature Branch**: `103-correos-y-filtro-por-mes`

**Created**: 2026-12-05

**Status**: Draft

**Input**: Pedido del dueño del 2026-12-05. Tres partes con decisiones ya tomadas (no se re-litigan):
A) todos los correos del sistema rediseñados sobre una sola plantilla base; B) reenviar el resumen
del cierre, el resumen de la mañana y los avisos de inventario desde la pantalla donde se ven,
también de días pasados; C) las pantallas con periodo abren en el mes en curso y suman un chip
«Mes» con selector de mes y año.

## Inventario de correos (estado al 2026-12-05)

| # | Correo | Quién lo recibe | Hoy |
|---|---|---|---|
| 1 | Resumen del cierre del día | Correos configurados en Ajustes del negocio | Tabla HTML sin estilo armada a mano |
| 2 | Avisos de inventario (bloque de 5 min) | Destinatarios de avisos | Plantilla MJML (spec 084) con el logo del POS, no el de la empresa |
| 3 | Resumen de la mañana | Destinatarios de avisos | Misma plantilla que el 2 |
| 4 | Lista de compra («Enviarme por correo») | Quien la pide | Misma plantilla que el 2 |
| 5 | Recuperar contraseña | La persona que la pide | HTML a mano; el asunto dice el nombre de un negocio fijo para todas las empresas y el nombre de la persona entra sin escapar |
| 6 | Aviso de error del servidor | Quien programa | Tabla HTML sin estilo |

`app/drafts.go` no manda correo: «enviar» un borrador es mandarlo a cocina. Queda fuera del
inventario.

Defectos que este trabajo cierra y que hoy nadie sabía:

- El correo de contraseña de cualquier empresa dice el nombre de un negocio que no es el suyo, y el
  nombre de la persona entra al correo sin escapar.
- Los avisos de inventario muestran el logo del producto en vez del de la empresa que los manda.
- Los avisos de inventario llegan sin los ajustes para Outlook de escritorio: la plantilla los
  trae, pero el llenado los borra (research R10), y en Outlook el cuerpo se estira a todo el ancho.
- El panel de avisos tapa parte del menú lateral (plan, «Pantallas y maquetas», punto 4).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Correos que se leen de un vistazo (Priority: P1)

Quien administra el negocio abre en su teléfono el resumen del cierre de anoche y, sin desplazarse,
ve el nombre y el logo de su negocio, el día, lo cobrado y si el cajón cuadró. Debajo, en tablas
claras, el resto. Un botón lo lleva a la pantalla del POS donde está ese día. Lo mismo para los
avisos de inventario, el resumen de la mañana, la lista de compra y la recuperación de contraseña:
todos se ven como del mismo producto, con la identidad de la empresa que los manda.

**Why this priority**: es lo que el dueño ve todos los días; hoy el resumen del cierre es una tabla
sin formato que no se lee en un teléfono.

**Independent Test**: se dispara cada correo contra el buzón local de pruebas y se revisa a 600 px
y a 375 px, en claro y en oscuro; los archivos de referencia por correo no cambian sin querer.

**Acceptance Scenarios**:

1. **Given** una empresa con logo, **When** se manda el resumen del cierre, **Then** el correo trae
   el logo y el nombre de esa empresa arriba, la cifra principal antes que cualquier tabla y un
   botón a la pantalla del día en el POS.
2. **Given** una empresa sin logo, **When** se manda cualquier correo, **Then** la cabecera muestra
   solo el nombre, sin imagen rota ni hueco.
3. **Given** cualquier correo del negocio, **When** el cliente de correo no muestra HTML, **Then**
   la versión de texto plano trae la misma información en el mismo orden.
4. **Given** el aviso de error del servidor, **When** se manda, **Then** usa el diseño simple para
   quien programa (sin identidad de empresa), con la traza legible.
5. **Given** un correo nuevo que alguien agregue sin la plantilla base, **When** corren las
   pruebas, **Then** fallan nombrando el correo.

---

### User Story 2 - Reenviar un reporte de otro día (Priority: P2)

El dueño perdió el resumen del cierre del martes. Desde la pantalla de caja, en el día o el corte
del martes, toca «Reenviar por correo», elige «a los destinatarios de siempre» o escribe un correo,
y lo recibe con las cifras de ese martes. Igual con el resumen de la mañana y los avisos de
inventario de un día, desde la pantalla de avisos.

**Why this priority**: hoy un correo perdido no se recupera; la información existe pero solo se
manda una vez.

**Independent Test**: con un día pasado cerrado, se reenvía a un correo escrito y se comprueba en
el buzón local que las cifras son las de ese día y que la bitácora dice quién, qué y a quién.

**Acceptance Scenarios**:

1. **Given** un día ya cerrado, **When** alguien con permiso reenvía su resumen a los destinatarios
   configurados, **Then** cada uno recibe el correo con las cifras de ese día, no las de hoy.
2. **Given** un correo mal escrito en el campo, **When** se intenta reenviar, **Then** el sistema lo
   rechaza antes de mandar y dice qué corregir.
3. **Given** alguien sin el permiso, **When** abre la pantalla, **Then** no ve la acción, y si llama
   al servidor directo recibe un rechazo.
4. **Given** dos toques seguidos o demasiados reenvíos en poco tiempo, **When** se reenvía,
   **Then** no sale más de un correo por toque doble y, pasado el límite, el sistema pide esperar.
5. **Given** un reenvío hecho, **When** se abre la bitácora, **Then** aparece quién lo hizo, qué
   reporte, de qué día y a qué correos.
6. **Given** un día sin cierre (o sin avisos), **When** se intenta reenviar, **Then** la acción no
   está disponible o el sistema dice que no hay nada que mandar; no sale un correo vacío.

---

### User Story 3 - Ver el mes sin elegir días (Priority: P2)

Quien revisa Ventas, Reportes, Gastos, Merma, Bitácora, Asistencia, Salud del inventario o el
reporte de caja entra y ya ve el mes en curso. Toca el chip «Mes», elige «octubre 2026» en una sola
pantalla de meses, y la vista cambia a ese mes completo.

**Why this priority**: el periodo más pedido es el mes; hoy cada pantalla abre en un periodo
distinto y para ver un mes hay que elegir dos días.

**Independent Test**: en cada pantalla, abrir sin parámetros muestra del día 1 del mes al día de
hoy del negocio; elegir un mes pasado muestra del 1 al último día de ese mes.

**Acceptance Scenarios**:

1. **Given** hoy es 5 de diciembre en la zona del negocio, **When** se abre una pantalla con
   periodo, **Then** el periodo es del 1 al 5 de diciembre.
2. **Given** el selector de mes abierto, **When** se mira diciembre de este año, **Then** enero de
   2027 en adelante no se puede tocar.
3. **Given** el selector en 2026, **When** se cambia a 2025 y se toca febrero, **Then** el periodo
   es del 1 al 28 de febrero de 2025.
4. **Given** las 23:30 del 30 de noviembre en la zona del negocio y un navegador con otra zona,
   **When** se abre la pantalla, **Then** el mes en curso es noviembre.
5. **Given** un periodo elegido con el chip «Mes», **When** el servidor lo recibe, **Then** lo
   valida con las mismas reglas de hoy (sin días futuros, máximo de días).

### Edge Cases

- Empresa sin logo: cabecera solo con nombre.
- Nombre de negocio, de artículo o de concepto muy largo: parte en renglones, no rompe el ancho.
- Monto de siete cifras: cabe en su columna, alineado a la derecha.
- Correo con cero renglones (día sin salidas, mañana sin avisos): la sección dice que no hubo nada,
  con una frase, en lugar de una tabla vacía. Un correo automático de avisos sin avisos no se manda
  (como hoy).
- Destinatario mal escrito o con espacios: se rechaza o se limpia con la misma regla que ya usan
  los correos del resumen.
- Reenvío doble (toque doble, dos tabletas): cada reenvío lleva su propia confirmación; el toque
  doble no manda dos veces.
- Reenvío de un día de otra empresa: imposible; el día y sus cifras se resuelven solo dentro de la
  empresa de la sesión, incluso con una conexión reciclada o sin empresa.
- Correo apagado en el servidor: el reenvío dice que el correo no está configurado, no un error
  genérico.
- Resumen de la mañana de un día pasado: se arma con los avisos que estaban abiertos a la hora de
  ese resumen y con lo que se vio en ellos; la sugerencia de compra, que depende de existencias de
  hoy, no se incluye en un día pasado.
- Mes en curso: termina en hoy, no en el último día del mes.
- Mes de 28, 29, 30 y 31 días; cambio de año en el selector.
- Zona horaria: «hoy» y «este mes» son los del negocio, no los del navegador.

## Requirements *(mandatory)*

### Functional Requirements

**Parte A — Correos**

- **FR-001**: Los seis correos del inventario MUST armarse sobre una sola plantilla base: cabecera
  con identidad, cifra principal, cuerpo en secciones o tablas, botón opcional, pie.
- **FR-002**: Los correos de una empresa (1 a 5) MUST mostrar el nombre de la empresa que envía y
  su logo cuando lo tiene; sin logo, solo el nombre. El diseño de fondo es neutro y común.
- **FR-003**: El aviso de error (6) MUST usar un diseño simple aparte, sin identidad de empresa.
- **FR-004**: Cada correo MUST poner la información más importante antes que cualquier tabla:
  cierre → lo cobrado y la diferencia del cajón; avisos → cuántos y de qué tipo; mañana → cuántos
  avisos abiertos; lista de compra → cuántos artículos; contraseña → el botón.
- **FR-005**: Cuando el correo trata de algo que se ve en el POS, MUST traer un botón a esa
  pantalla (cierre → Caja › Histórico en ese día; avisos, mañana y lista → la lista de compra de
  Almacén, donde se actúa sobre el aviso; contraseña → elegir contraseña).
- **FR-006**: Los correos MUST verse correctos a ~600 px de ancho y en un teléfono (375 px), en
  modo claro y oscuro, en Gmail, Outlook e iOS Mail: maquetación con tablas, estilos en línea, sin
  depender de hojas de estilo ni de scripts. Se verifica en el buzón de pruebas (vista móvil y
  oscura); los clientes reales quedan como «no verificado» en el reporte.
- **FR-007**: Cada correo MUST llevar versión de texto plano con la misma información. (Reemplaza la
  decisión «solo HTML» de la spec 084.)
- **FR-008**: Todo texto escrito por personas (nombres, conceptos, artículos) MUST entrar escapado.
- **FR-009**: El asunto del correo de contraseña MUST nombrar a la empresa de la cuenta, no un
  negocio fijo.
- **FR-010**: Cada correo MUST tener un archivo de referencia con datos inventados, y una prueba
  MUST fallar si un correo cambia sin actualizar su referencia o si se agrega un correo que no usa
  la base.
- **FR-011**: El peso de cada correo MUST quedar por debajo de 102 KB (Gmail recorta lo que pasa).
- **FR-011b**: Los ajustes para Outlook de escritorio que trae la plantilla MUST llegar en el correo enviado.

**Parte B — Reenvío**

- **FR-012**: Desde el día o el corte en la pantalla de caja, quien tenga permiso MUST poder
  reenviar el resumen del cierre de ese día de negocio; desde la pantalla de avisos de inventario,
  desde el panel de avisos (la campana), el resumen de la mañana y los avisos de inventario de un
  día elegido, incluidos días pasados.
- **FR-013**: El reenvío MUST ofrecer dos destinos: los configurados para ese reporte, o un correo
  escrito ahí (uno solo).
- **FR-014**: El reenvío MUST armarse con los datos guardados de ese día: las cifras del cierre de
  ese día de negocio; los avisos de ese día con lo que se vio en ellos.
- **FR-015**: El reenvío MUST exigir un permiso. Se crea uno nuevo, «reenviar reportes por correo»,
  que llega por herencia a los roles sugeridos de administración y gerencia.
- **FR-016**: El reenvío MUST tener límite de frecuencia por usuario y por empresa; pasado el
  límite, el sistema responde «espera» y no manda.
- **FR-017**: Cada reenvío MUST quedar en la bitácora: quién, qué reporte, de qué día y a qué
  correos.
- **FR-018**: El correo escrito MUST validarse antes de mandar; uno inválido se rechaza con un
  mensaje para quien opera.
- **FR-019**: Un día sin datos para el reporte MUST responder «no hay nada que mandar», sin correo.
- **FR-020**: Un reenvío MUST ver solo datos de la empresa de la sesión.
- **FR-021**: Los envíos automáticos MUST seguir saliendo una sola vez como hoy; el reenvío no
  cambia su marca de «enviado».

**Parte C — Filtro por mes**

- **FR-022**: Ventas, Reportes, Gastos, Merma, Bitácora, Asistencia, Salud del inventario y el
  reporte de caja MUST abrir por omisión en el mes en curso del negocio (del día 1 a hoy).
- **FR-023**: Esas pantallas MUST ofrecer un chip «Mes» que abre un selector de mes y año: un toque
  en un mes aplica el periodo completo de ese mes, sin elegir días.
- **FR-024**: El selector MUST bloquear los meses futuros, permitir cambiar de año y marcar el mes
  elegido; el mes en curso termina en hoy.
- **FR-025**: «Hoy» y «mes en curso» MUST calcularse en la zona horaria del negocio.
- **FR-026**: El chip y el selector MUST vivir en el componente común de periodo y en sus reglas
  compartidas; ninguna pantalla tiene su propia copia.
- **FR-027**: El servidor MUST seguir validando el rango como hoy; el filtro por mes no agrega
  excepciones.
- **FR-028**: Todo control nuevo MUST medir al menos 44 px y no usar selectores del sistema.

### Key Entities

- **Plantilla base de correo**: la estructura común (cabecera de empresa, cifra principal,
  secciones, botón, pie) y su variante simple para quien programa.
- **Reenvío de reporte**: un evento de la bitácora con quien lo pidió, el reporte (cierre, mañana,
  avisos), el día de negocio y los destinatarios.
- **Permiso «reenviar reportes por correo»**: capacidad nueva, heredada por los roles sugeridos de
  administración y gerencia.
- **Periodo de mes**: mes y año; se traduce a un rango de días (del 1 al último, o a hoy si es el
  mes en curso).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Los seis correos pasan la revisión a 600 px y 375 px, en claro y en oscuro, sin
  desbordes ni texto ilegible.
- **SC-002**: En cada correo de negocio la cifra principal se ve sin desplazarse en un teléfono de
  375 × 667.
- **SC-003**: Reenviar el resumen del cierre desde su corte toma 2 toques; el resumen de la mañana o
  los avisos de hoy o de ayer, 3 o menos con el panel de avisos abierto; los de otro día, 5 o menos.
- **SC-004**: Ver un mes completo en cualquiera de las 8 pantallas toma 2 toques (chip, mes).
- **SC-005**: El 100 % de los correos del sistema usa la plantilla base y tiene archivo de
  referencia; un correo nuevo sin ella hace fallar las pruebas.
- **SC-006**: Ningún reenvío ve datos de otra empresa en los tres casos de aislamiento (otra
  empresa, conexión reciclada, sin empresa).

## Assumptions

- El logo de la empresa es el que ya se sube para el ticket; no se agrega otro.
- «Destinatarios configurados» son los que ya existen: los correos del resumen del cierre y los
  destinatarios de avisos de inventario por tipo.
- La lista de compra no se reenvía (ya se manda a pedido con «Enviarme por correo»); solo se
  rediseña.
- El reenvío no cambia la regla de enfriamiento de 12 h de los avisos automáticos.
- Las pantallas que hoy tienen presets propios (Merma, Salud del inventario, Gastos, reporte de
  caja) conservan los que sirven y adoptan el componente común.
- Los correos automáticos siguen saliendo desde el servidor de correo que ya está configurado.
