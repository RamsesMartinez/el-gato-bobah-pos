# Feature Specification: Referencia de pedido

**Feature Branch**: `104-referencia-de-pedido`

**Created**: 2026-12-05

**Status**: Draft

**Input**: Pedido del dueño (5-dic). Hoy el ticket dice #1, #2… y se reinicia por turno: el cliente
ve cuántos pedidos van. Se quiere una referencia que no lo revele, única e identificable, pensada
para varias empresas y sucursales.

## Decisiones del dueño (no se re-litigan)

1. **Referencia del pedido: 18 caracteres fijos**, en mayúsculas y sin separadores: código de
   sucursal (6) + fecha AAMMDD (6) + 6 caracteres al azar. Ejemplo: `CEN000261205K7M3PX`.
2. **Código de sucursal**: alfanumérico, de 3 a 6 caracteres, único dentro de la empresa, editable
   en la configuración; si tiene menos de 6 se completa con ceros a la derecha (`CEN` → `CEN000`).
   Las sucursales existentes reciben uno inicial derivado de su nombre, sin chocar dentro de la
   empresa.
3. **Los 6 al azar** salen de un alfabeto sin caracteres que se confunden (sin 0/O, 1/I/L), con un
   generador criptográfico; la referencia es única por empresa y si choca se genera otra.
4. **La referencia sustituye al #N en todo lo que se ve**: ticket, comanda, pantalla de pedidos,
   cobro, Ventas, búsqueda, corte, bitácora y MCP. El nombre del cliente (el animal) y el folio de
   plataforma se quedan como están. El id interno no se muestra.
5. **La fecha es la fecha de negocio del pedido** (zona horaria del negocio; un turno que cruza
   medianoche usa la regla que ya rige la fecha de la venta).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - El ticket ya no dice cuántos pedidos van (Priority: P1)

Quien cobra en mostrador crea un pedido y entrega el ticket. El ticket muestra el nombre del
pedido (si el negocio usa nombres) y la referencia de 18 caracteres en lugar de «Pedido #14». Un
cliente que pide dos veces en el día no puede deducir cuántas ventas hubo entre sus dos tickets.

**Why this priority**: es el pedido del dueño; lo demás es consecuencia.

**Independent Test**: crear dos pedidos seguidos en el mismo turno; los dos tickets muestran
referencias de 18 caracteres con el mismo prefijo de sucursal y fecha, y sufijos que no siguen un
orden; ninguno muestra «#».

**Acceptance Scenarios**:

1. **Given** una sucursal con código `CEN` y la fecha de negocio 5-dic-2026, **When** se crea un
   pedido, **Then** su referencia empieza por `CEN000261205` y termina en 6 caracteres del alfabeto
   sin confundibles.
2. **Given** un pedido creado, **When** se imprime ticket o comanda, **Then** aparece la
   referencia y no aparece ningún «#N».
3. **Given** un turno abierto antes de medianoche, **When** se crea un pedido a la 1:00, **Then** la
   fecha de la referencia es la fecha de negocio que ya registra la venta (la misma que muestra
   Ventas).

---

### User Story 2 - Encontrar un pedido por su referencia (Priority: P1)

El cliente regresa con su ticket (o la dicta por teléfono). Quien opera escribe la referencia
—en minúsculas, con espacios al principio o al final— en Ventas, en «Todas las cuentas» o en
«Pasar a otro pedido», y el pedido aparece.

**Why this priority**: una referencia que no se puede buscar no identifica nada.

**Independent Test**: buscar en Ventas `cen000261205k7m3px` devuelve el pedido `CEN000261205K7M3PX`.

**Acceptance Scenarios**:

1. **Given** un pedido con referencia `CEN000261205K7M3PX`, **When** se busca `cen000261205k7m3px`
   en Ventas, **Then** aparece ese pedido y solo ese.
2. **Given** un pedido anterior a esta feature con número 12, **When** se busca `12` o `#12` en
   Ventas dentro del periodo elegido, **Then** aparecen los pedidos con ese número del periodo.
3. **Given** el buscador de Ventas, **When** se pega un folio de plataforma, **Then** sigue
   encontrándolo como hoy.

---

### User Story 3 - Configurar el código de cada sucursal (Priority: P2)

Quien administra el negocio abre Ajustes del negocio, ve sus sucursales con su código y lo cambia
(por ejemplo, de `MATRIZ` a `CEN`). Los pedidos nuevos usan el código nuevo; los ya hechos
conservan la referencia que se imprimió.

**Why this priority**: sin esto el código inicial derivado del nombre no se puede corregir; pero la
feature funciona con el inicial.

**Independent Test**: cambiar el código y crear un pedido: el nuevo empieza con el código nuevo y
uno anterior conserva el viejo.

**Acceptance Scenarios**:

1. **Given** una sucursal con código `MATRIZ` y un pedido hecho con él, **When** se cambia a `CEN`,
   **Then** el pedido viejo sigue con su referencia `MATRIZ…` y el siguiente empieza por `CEN000`.
2. **Given** el formulario de código, **When** se escribe `ce-n`, `AB`, `ABCDEFG` o un código que
   ya tiene otra sucursal de la empresa, **Then** se rechaza con un mensaje que dice qué está mal y
   el código no cambia.
3. **Given** el formulario, **When** se escribe `cen`, **Then** se guarda como `CEN`.
4. **Given** dos empresas, **When** las dos usan el código `CEN`, **Then** se permite (la unicidad es
   por empresa).

---

### User Story 4 - El asistente (MCP) y los reportes hablan de referencias (Priority: P3)

El asistente conectado por MCP, la bitácora, el corte y sus correcciones, los reportes de caja y
los correos nombran los pedidos por su referencia (o por su número si son anteriores).

**Independent Test**: pedir al MCP el detalle de un pedido nuevo devuelve su referencia; la bitácora
de una cancelación muestra la referencia.

**Acceptance Scenarios**:

1. **Given** un pedido nuevo cancelado, **When** se abre la bitácora, **Then** el evento nombra la
   referencia y no un «#N».
2. **Given** un corte con pedidos por cobrar, **When** se ve el reporte del corte, **Then** cada
   pedido aparece con su referencia.

### Edge Cases

- **Cambiar el código de una sucursal con pedidos**: las referencias ya generadas no cambian; se
  guardan como un hecho del pedido, no se recalculan.
- **Código inválido o repetido**: se rechaza en el servidor (no solo en pantalla) con un mensaje de
  validación; un código repetido dentro de la empresa responde conflicto.
- **Pedidos anteriores**: conservan su número y no reciben referencia (el ticket que se imprimió
  decía su número, y ese sigue siendo su folio — mismo criterio que con el nombre del pedido). Se
  muestran como «#N» y se encuentran por él.
- **Pedido creado por la versión anterior durante la subida** (unos segundos de traslape): queda sin
  referencia y se muestra como pedido anterior, con su número.
- **Pedido de plataforma o de webhook**: recibe referencia al crearse, con la sucursal de su tienda;
  cuando se le asigna turno al aceptarlo no cambia.
- **Pasar renglones a un pedido nuevo**: el pedido nuevo recibe su propia referencia.
- **Dos tabletas creando a la vez**: cada pedido recibe la suya; si dos sufijos chocaran, el segundo
  se genera de nuevo sin que el operador lo note. El nombre del pedido (animal) sigue sin repetirse
  dentro del turno.
- **Búsqueda tolerante**: minúsculas, espacios alrededor y la referencia pegada con espacios en medio
  se aceptan; los caracteres confundibles no se corrigen solos (una `O` en el sufijo no existe, y
  buscarla no encuentra nada).
- **Nombre de sucursal sin letras ni números** o muy corto al derivar el código inicial: se completa
  hasta 3 caracteres y, si choca con otra sucursal, se cambia el final por un dígito.
- **Empresa nueva**: su matriz nace con un código válido derivado de su nombre.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Todo pedido nuevo MUST recibir al crearse una referencia de 18 caracteres: código de
  sucursal completado a 6 con ceros a la derecha + fecha de negocio AAMMDD + 6 caracteres al azar
  del alfabeto `23456789ABCDEFGHJKMNPQRSTUVWXYZ` (sin 0/O, 1/I/L).
- **FR-002**: Los 6 caracteres MUST salir de un generador criptográfico.
- **FR-003**: La referencia MUST ser única por empresa; un choque MUST resolverse generando otra sin
  error para quien opera.
- **FR-004**: La referencia MUST guardarse con el pedido y no cambiar nunca, aunque cambie el código
  de la sucursal o la fecha.
- **FR-005**: Una sola regla MUST generar y validar la referencia, y la misma regla normaliza lo que
  se escribe para buscar (mayúsculas, sin espacios).
- **FR-006**: Ticket, comanda, tablero de pedidos, cobro, pasar renglones, cancelar,
  devolución, por aceptar de plataforma, POS, Ventas y su detalle, corte, correcciones del corte,
  reportes de caja, bitácora, correos y MCP MUST mostrar la referencia donde hoy muestran «#N».
  El nombre del pedido y el folio de plataforma MUST seguir donde están.
- **FR-006b**: En las tarjetas del tablero de pedidos se muestran solo los 6 caracteres del final de
  la referencia (decisión del dueño sobre la maqueta); la completa va en todo lo demás.
- **FR-006c**: La pre-cuenta de una cuenta que todavía no es pedido no lleva referencia (no existe aún).
- **FR-007**: Un pedido sin referencia (anterior a la feature) MUST mostrarse con su «#N».
- **FR-008**: Ningún pedido nuevo MUST recibir número consecutivo visible; el contador por turno deja
  de escribirse en esta subida y se quita en una posterior.
- **FR-009**: Ventas MUST encontrar un pedido por su referencia (sin distinguir mayúsculas), por el
  número de un pedido anterior dentro del periodo, por los 6 caracteres del final dentro del periodo,
  y por folio de plataforma como hoy.
- **FR-010**: «Todas las cuentas» y «Pasar a otro pedido» MUST filtrar por referencia sin distinguir
  mayúsculas.
- **FR-011**: Cada sucursal MUST tener un código alfanumérico de 3 a 6 caracteres, guardado en
  mayúsculas, único dentro de la empresa.
- **FR-012**: Quien tiene el permiso de configurar el negocio MUST poder ver y cambiar el código de
  cada sucursal desde Ajustes del negocio; el servidor MUST validar forma y unicidad.
- **FR-013**: Las sucursales existentes MUST recibir un código inicial derivado de su nombre, sin
  chocar dentro de la empresa; la matriz de una empresa nueva también.
- **FR-014**: Una prueba automática MUST fallar si una pantalla, plantilla impresa o texto del
  servidor vuelve a mostrar el número de un pedido fuera del único lugar que lo permite para
  pedidos anteriores.
- **FR-015**: El cambio MUST convivir con la versión anterior corriendo durante la subida sin errores
  de la versión anterior.

### Key Entities

- **Referencia de pedido**: identificador de 18 caracteres, propio del pedido, inmutable, único por
  empresa.
- **Código de sucursal**: 3 a 6 caracteres, único por empresa, editable; solo afecta a los pedidos
  creados después de cambiarlo.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 0 textos visibles con «#N» para pedidos creados después de la subida (lo verifica la
  prueba de FR-014 y la vuelta e2e).
- **SC-002**: Un pedido se encuentra pegando o tecleando su referencia en Ventas al primer intento,
  con cualquier combinación de mayúsculas.
- **SC-003**: Dos tickets consecutivos no permiten deducir cuántas ventas hubo entre ellos.
- **SC-004**: La referencia cabe en una sola línea en el ticket de 58 mm y de 80 mm y en las
  tarjetas del tablero a 1280×854.

## Assumptions

- Los pedidos anteriores no reciben referencia retroactiva (ver Edge Cases).
- Los códigos de sucursal existentes no se muestran hoy en ninguna pantalla ni ticket; reemplazarlos
  por uno derivado del nombre no rompe nada impreso.
- El permiso para editar el código es el de configurar el negocio (`business.configure`).
- Los correos que hoy existen no nombran pedidos por número; si alguno lo hace, entra en FR-006.
