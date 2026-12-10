# Feature Specification: Avisos de plataformas auditados

**Feature Branch**: `106-webhooks-auditados`

**Created**: 2026-12-09

**Status**: Draft

**Input**: Pedido del dueño, 2026-12-09. El primer pedido de prueba de Uber (sandbox) se perdió: Uber
mandó un solo aviso al ambiente de pruebas, la API respondió 400 «aviso de otro ambiente» porque el
encabezado de ambiente no decía `sandbox`, y Uber no reintenta ante un 4xx. El valor que llegó no
quedó registrado en ningún lado, y hoy ningún aviso rechazado deja rastro de su cuerpo ni de sus
encabezados.

## Contexto

- **Uber reintenta solo ante 5xx o tiempo agotado.** Un 4xx es un aviso que no vuelve: si era un
  pedido, el pedido no entra. DiDi reintenta ante cualquier respuesta con `errno` distinto de 0.
- **La referencia pública de Uber** dice que el encabezado de ambiente vale `production` o `sandbox` y
  que la firma es HMAC-SHA256 en hexadecimal del cuerpo crudo. Lo observado el 2026-12-09 no cuadra con
  eso, y el valor real es desconocido: esta feature lo deja registrado la próxima vez.
- **Hoy el chequeo de ambiente va ANTES que la firma.** Un aviso auténtico se rechaza por un encabezado
  antes de saber si es auténtico, y un aviso falso recibe una respuesta distinta según el encabezado que
  traiga.
- **Lo crudo de plataformas no se poda** (decidido el 2026-10-22, `docs/mecanica/plataformas.md`).

## User Scenarios & Testing *(mandatory)*

Los actores son dos: la **plataforma** (Uber, DiDi), que entrega avisos a una puerta pública sin
sesión, y **nosotros, quienes desarrollamos y operamos el producto**, que auditamos esos avisos desde la
consola de plataforma. **El cliente final (el restaurante) no ve nada de esta feature.**

### User Story 1 - Un aviso auténtico no se pierde por el encabezado de ambiente (Priority: P1)

Uber manda un aviso de pedido firmado correctamente. Su encabezado de ambiente trae un valor que no es
exactamente el de este sistema. El sistema primero comprueba la firma y, si es auténtica, decide por el
ambiente con una regla que nunca pierde un pedido de este ambiente y que en producción nunca acepta un
aviso de sandbox.

**Why this priority**: es el defecto que perdió un pedido. Cada aviso rechazado por error es un pedido
que el restaurante no prepara y una mala reseña en la plataforma.

**Independent Test**: en un sistema de pruebas, mandar un aviso firmado con encabezado de ambiente
distinto de `sandbox` (con espacios o con un valor desconocido) y ver
que el pedido entra. En un sistema de producción, mandar uno firmado que dice `sandbox` y ver que se
rechaza.

**Acceptance Scenarios**:

1. **Given** un sistema de pruebas, **When** llega un aviso firmado con un encabezado de ambiente
   desconocido, **Then** el aviso se procesa como cualquier otro, el valor recibido queda registrado y
   nos llega un correo de «ambiente desconocido».
2. **Given** un sistema de producción, **When** llega un aviso firmado cuyo ambiente dice `sandbox`
   (sin importar mayúsculas ni espacios), **Then** se rechaza, el pedido no se crea, queda registrado con
   la razón «ambiente de pruebas» y nos llega un correo.
3. **Given** un sistema de producción, **When** llega un aviso firmado con un ambiente desconocido,
   **Then** se procesa, el valor queda registrado y nos llega un correo de «ambiente desconocido».
4. **Given** cualquier sistema, **When** llega un aviso con firma inválida, **Then** la respuesta es la
   misma «no autorizado» diga lo que diga el encabezado de ambiente.
5. **Given** cualquier sistema, **When** llega un aviso firmado con el ambiente de este sistema o sin
   encabezado, **Then** se procesa como hoy y no sale correo.

---

### User Story 2 - Todo aviso que llega queda guardado (Priority: P1)

Cada aviso que llega de Uber o de DiDi —aceptado, rechazado o fallido— queda guardado con la hora, la
plataforma, el tipo de evento, la empresa, sucursal y tienda cuando se pudieron resolver, el resultado y
la razón, los encabezados útiles, el tamaño y el cuerpo.

**Why this priority**: sin esto, el siguiente aviso perdido vuelve a ser un misterio. Es lo que habría
dicho, el 2026-12-09, qué valor mandó Uber.

**Independent Test**: mandar un aviso aceptado, uno con firma inválida, uno de otro ambiente, uno
demasiado grande y uno que falla al procesar; los cinco aparecen guardados con su resultado y su razón.

**Acceptance Scenarios**:

1. **Given** un aviso con firma inválida, **When** se rechaza, **Then** queda guardado con plataforma,
   hora, resultado «rechazado», razón «firma o tienda no reconocida», encabezados permitidos, tamaño y
   cuerpo, y sin empresa.
2. **Given** un aviso aceptado, **When** se procesa, **Then** queda guardado con su empresa, sucursal y
   tienda.
3. **Given** un aviso de más de 64 KB, **When** se rechaza por tamaño, **Then** queda guardado con lo
   leído hasta el tope y la marca de que era más grande.
4. **Given** que la base no permite guardar el registro, **When** llega un aviso, **Then** la respuesta a
   la plataforma es la misma que sin el registro: guardar la auditoría nunca hace fallar un pedido.
5. **Given** un aviso guardado, **When** se revisa, **Then** la firma no aparece en ningún lado; solo
   consta si venía o no.

---

### User Story 3 - Auditar los avisos desde la consola de plataforma (Priority: P2)

Quien opera la consola de plataforma abre una lista de todos los avisos, la filtra por plataforma,
empresa, sucursal, resultado y fecha, y abre el detalle de uno para ver sus encabezados y su cuerpo.

**Why this priority**: los avisos guardados sirven en cuanto se pueden leer sin entrar a la base. Pero
el registro (P1) ya vale solo, consultándolo a mano.

**Independent Test**: con avisos guardados de dos empresas y algunos rechazados sin empresa, entrar a
la consola, filtrar por cada criterio y abrir un detalle.

**Acceptance Scenarios**:

1. **Given** avisos de varias empresas, **When** se filtra por empresa, **Then** solo aparecen los de
   esa empresa, y el total de la lista coincide con el filtro.
2. **Given** avisos rechazados sin empresa, **When** se filtra por «rechazado», **Then** aparecen,
   marcados como sin empresa.
3. **Given** un aviso en la lista, **When** se abre, **Then** se ven sus encabezados permitidos, su
   tamaño, su resultado y razón, y su cuerpo legible.
4. **Given** una persona con sesión del POS (no de la consola), **When** intenta leer los avisos,
   **Then** no puede: ni hay pantalla en el POS ni la API se lo entrega.

---

### User Story 4 - Correo cuando se rechaza un aviso (Priority: P2)

Cuando un aviso auténtico se rechaza por ambiente (o llega con un ambiente desconocido), nos llega un correo con la plataforma,
la razón, la hora y la empresa si se resolvió, agrupado igual que los avisos de errores internos: uno
inmediato y luego un resumen de repeticiones por ventana.

**Why this priority**: el registro solo sirve si alguien lo mira; el correo es lo que hace que lo
miremos el mismo día.

**Independent Test**: provocar diez rechazos iguales en menos de quince minutos y recibir un correo
inmediato y un resumen; ninguno trae el cuerpo ni datos del cliente.

**Acceptance Scenarios**:

1. **Given** un aviso auténtico rechazado por ambiente, **When** ocurre, **Then** llega un correo que dice plataforma,
   razón, valor recibido del encabezado (acotado) y hora, sin el cuerpo.
2. **Given** veinte rechazos iguales en una ventana, **When** cierra la ventana, **Then** llega un solo
   resumen con el número de repeticiones.
3. **Given** cien avisos con firma inválida, **When** llegan, **Then** no sale ningún correo.

### Edge Cases

- **El valor vacío que significa algo**: un encabezado de ambiente ausente o vacío se trata como hoy
  (se procesa); un valor de solo espacios cuenta como ausente.
- **Valor del encabezado controlado por quien llama**: puede traer saltos de línea, texto enorme o algo
  que parezca un secreto. Se guarda acotado y se sanea antes de ir a un correo.
- **Cuerpo con datos del cliente** (DiDi trae el nombre de quien pide): va a la tabla, nunca al journal
  ni al correo.
- **Barrido de una puerta pública**: alguien manda miles de avisos falsos. El límite por IP ya corta la
  ráfaga; lo que pasa el límite se guarda, lo que el límite corta no. El correo se agrupa.
- **Aviso repetido** (reintento de algo ya procesado): se guarda también, con resultado «repetido».
- **Aviso que falla al procesar** (5xx, la plataforma reintenta): se guarda con resultado «fallido» y
  su clase de fallo; cada reintento es un renglón más.
- **DiDi apagado** en este ambiente: el aviso se guarda como rechazado con razón «plataforma apagada».
- **Plataforma desconocida en la URL**: no es un aviso de Uber ni de DiDi; no se guarda.
- **El registro falla** (base caída a medias): el aviso sigue su camino y el fallo va al log.
- **Más de una empresa valida el mismo aviso**: se guarda sin empresa, con la razón de firma.

## Requirements *(mandatory)*

### Functional Requirements

**Ambiente y firma**

- **FR-001**: El sistema MUST comprobar la autenticidad del aviso (firma y tienda) antes de considerar
  el encabezado de ambiente. Un aviso no auténtico recibe la misma respuesta sin importar ese
  encabezado.
- **FR-002**: El valor recibido del encabezado de ambiente MUST quedar registrado con cada aviso, tal
  como llegó, acotado en largo y con los caracteres de control reemplazados.
- **FR-003**: Con el aviso auténtico, el sistema MUST decidir por ambiente así:

  | Este sistema | Encabezado recibido (sin mayúsculas ni espacios a los lados) | Decisión |
  |---|---|---|
  | cualquiera | ausente o vacío | procesa |
  | cualquiera | igual al de este sistema | procesa |
  | producción | `sandbox` | rechaza, sin reintento |
  | producción | cualquier otro valor | procesa y avisa por correo |
  | pruebas | cualquier otro valor (incluido `production`) | procesa y avisa por correo |
  | integración de Uber apagada | — | la puerta de Uber responde «no existe», como DiDi apagado |

  Producción nunca acepta un aviso que se declara de sandbox. Un valor desconocido no se pierde: la
  firma y la tienda ya lo atan a una tienda conectada en ESTE sistema.
- **FR-004**: Un test de regresión MUST reproducir el defecto: un aviso firmado con un encabezado
  distinto de `sandbox` en un sistema de pruebas se rechazaba; con el arreglo se procesa.

**Registro de avisos**

- **FR-005**: Todo aviso que llegue a la puerta de Uber o de DiDi y pase el límite por IP MUST quedar
  guardado (los no autenticados, dentro de los topes de FR-019), con: hora de llegada, plataforma, tipo de evento (si se pudo leer), empresa, sucursal,
  conexión y tienda de la plataforma cuando se resolvieron, resultado (aceptado, repetido, rechazado,
  fallido), razón (para rechazados y fallidos), el código de respuesta, encabezados de una lista
  permitida, tamaño en bytes, si excedió el tope, y el cuerpo hasta 64 KB.
- **FR-006**: La lista permitida de encabezados es: ambiente (`X-Environment`), `Content-Type`,
  `User-Agent` y si el aviso traía firma (sí/no). La firma, las llaves y cualquier otro encabezado
  MUST NOT guardarse.
- **FR-007**: Un aviso rechazado sin empresa MUST NOT quedar visible para ninguna empresa del POS. Los
  avisos guardados MUST ser legibles solo desde la consola de plataforma.
- **FR-008**: Guardar el registro MUST NOT cambiar la respuesta a la plataforma ni retrasarla de forma
  apreciable; un fallo al guardar va al log del servidor sin el cuerpo.
- **FR-009**: Los datos personales del cuerpo (nombre del cliente en avisos de DiDi) MUST quedar solo en
  tablas de la base; MUST NOT ir al log del servidor ni al correo.
- **FR-010**: Las columnas nuevas de texto MUST quedar cubiertas por el respaldo anónimo.

**Consola de plataforma**

- **FR-011**: La consola MUST mostrar la lista de avisos, del más reciente al más antiguo, paginada, con
  filtros por plataforma, empresa, sucursal, resultado y rango de fechas, y el total que coincide con
  el filtro.
- **FR-012**: La consola MUST mostrar el detalle de un aviso: los campos de FR-005, los encabezados
  permitidos y el cuerpo, con formato legible si es JSON.
- **FR-013**: Un filtro inválido (fecha mal escrita, resultado desconocido) MUST rechazarse, no caer a
  un valor por omisión.
- **FR-014**: El POS MUST NOT ganar ninguna pantalla, menú ni endpoint para esto.
- **FR-015**: Los controles de la consola MUST seguir la vara del producto: sin selectores nativos,
  controles tocables de al menos 44 px, el mismo estilo que el resto de la consola.

**Correo**

- **FR-016**: Cada aviso auténtico rechazado por ambiente, y cada aviso procesado con ambiente
  desconocido, MUST generar un aviso por correo a quienes desarrollamos, usando el mismo mecanismo y la misma ventana de agrupamiento que
  los errores internos de la API.
- **FR-017**: El correo MUST decir plataforma, razón, hora, empresa si se resolvió y el valor recibido
  del encabezado de ambiente (acotado y saneado), y MUST NOT traer el cuerpo ni datos del cliente.
- **FR-018**: Los avisos se agrupan por plataforma y razón: veinte rechazos iguales en una ventana son
  un correo inmediato y un resumen. Un rechazo NO autenticado no manda correo: cualquiera lo fabrica, y
  el buzón comparte cuota con los restablecimientos de contraseña; queda en el registro y en el evento
  de seguridad de siempre.

**Topes contra abuso**

- **FR-019**: Lo que no se autenticó (firma o tienda no reconocida, cuerpo inválido, demasiado grande,
  plataforma apagada) MUST quedar acotado: cuerpo de a lo más 8 KB, solo para un número limitado de
  avisos por minuto (prioridad a los que nombran una tienda conectada), y un número limitado de
  renglones por minuto; lo que exceda se cuenta en el log del servidor. Los avisos auténticos se guardan
  siempre completos.
- **FR-020**: Ningún texto del aviso (encabezados, identificadores) MUST impedir que el renglón se guarde:
  bytes inválidos, `\0` o caracteres de control se reemplazan antes de guardar.

### Key Entities

- **Aviso recibido (registro de auditoría)**: un renglón por petición que llegó a la puerta de una
  plataforma. Lleva la hora, la plataforma, el tipo de evento, lo resuelto (empresa, sucursal, conexión,
  tienda de la plataforma), el resultado y su razón, el código de respuesta, los encabezados permitidos,
  el tamaño, si excedió el tope y el cuerpo. No pertenece a una empresa hasta que la firma la
  identifica; los rechazados sin empresa son de la instalación.
- **Aviso procesado (existente)**: el registro que ya guarda el cuerpo de cada aviso aceptado, por
  empresa. No cambia.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: El 100% de los avisos auténticos de una tienda conectada en este sistema que traen un
  ambiente distinto al de este sistema, salvo `sandbox` en producción, se procesan.
- **SC-002**: El 100% de los avisos auténticos quedan guardados con su resultado, razón y cuerpo; los no
  autenticados, dentro de sus topes, y el excedente queda contado.
- **SC-003**: Ante el siguiente aviso con un ambiente inesperado, se sabe el valor exacto que mandó la
  plataforma en menos de 15 minutos, por correo, sin entrar al servidor.
- **SC-004**: Quien opera la consola encuentra un aviso por plataforma, empresa, resultado y fecha en
  menos de un minuto.
- **SC-005**: Cero datos de cliente en el log del servidor o en un correo por esta feature.

## Assumptions

- La consola de plataforma la usan dos o tres personas (nosotros), en una computadora; aun así sigue la
  vara de controles de 44 px y sin selectores nativos.
- La sucursal de un aviso es la de la conexión de la tienda que lo resolvió.
- El valor `production`/`sandbox` es el del ambiente de Uber que ya configura cada sistema.
- Retención: lo crudo de plataformas no se poda (regla vigente). Si conviene otra cosa para los
  rechazados sin empresa, se deja como pregunta al dueño en el plan.
- Las peticiones que el límite por IP corta no se guardan: es lo que acota el crecimiento ante un
  barrido.
- Fuera: rediseño de la pantalla de Plataformas del POS, el timbre, y todo lo de pedidos de DiDi más allá
  de guardar su aviso.
