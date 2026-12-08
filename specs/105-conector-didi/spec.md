# Feature Specification: Conector de DiDi Food

**Feature Branch**: `105-conector-didi`

**Created**: 2026-12-08

**Status**: Draft

**Input**: User description: "Conector de DiDi Food por API: recibir pedidos de DiDi igual que los de Uber por el mismo camino, aceptarlos solos, cancelarlos cuando DiDi cancela, credenciales por empresa y tienda ligada desde la pantalla de Plataformas."

## Contexto

El dueño quiere que los pedidos de DiDi Food entren solos al POS, como ya entran los de Uber Eats
(spec 021/093), y es prioridad. La calificación del portal de desarrolladores de DiDi está en
revisión: hoy no hay app de DiDi, ni secreto, ni tienda de prueba. Se construye contra la
documentación pública de DiDi (citada por nombre de sección; su texto no se copia al repositorio) y
se prueba en local con avisos simulados y firmados. Lo que solo se puede comprobar con el sandbox de
DiDi queda nombrado al final de este documento.

Diferencias de DiDi frente a Uber que deciden la forma (documentación de DiDi, secciones
*Webhooks*, *Order Webhooks*, *Get Order Details*, *Confirm Order*, *Get Authtoken*,
*Get Authorization Web Page*):

- El aviso **trae el pedido completo**; no hay un segundo viaje por el detalle.
- Todos los avisos llegan a **una sola dirección**, distinguidos por su tipo.
- La firma es `MD5(cuerpo crudo + secreto de la app)` en la cabecera `didi-header-sign`, sin
  sello de tiempo: la defensa contra reenvío es la idempotencia del lado del POS.
- DiDi exige una respuesta JSON con `errno 0` en menos de 6 segundos; cualquier otra cosa la
  reintenta.
- El pedido se confirma en menos de **5 minutos** o DiDi lo cancela sola.
- Los identificadores (app, tienda, pedido) son enteros de 64 bits: un lector que los pase por
  punto flotante los corrompe.
- Los precios llegan en centavos enteros.
- Cada tienda tiene su propio token de acceso con vigencia de 30 días; el identificador de tienda
  del lado del POS (`app_shop_id`) lo elige el POS y la tienda se liga con una página de
  autorización de DiDi que abre el gerente de la tienda.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Un pedido de DiDi entra solo y sale a cocina (Priority: P1)

Un cliente pide por DiDi Food. Sin que nadie toque la tableta, el pedido aparece en el POS con el
folio de DiDi, ya aceptado ante DiDi, pagado, con sus platillos y opciones, y sale a cocina como
cualquier pedido de Uber aceptado.

**Why this priority**: es la feature. Sin esto DiDi sigue capturándose a mano.

**Independent Test**: con DiDi conectado en local, mandar un aviso `orderNew` firmado con el
secreto de la app; el pedido aparece en el tablero de cocina, cobrado, con el folio de DiDi, y la
llamada de confirmación a DiDi se hizo una vez.

**Acceptance Scenarios**:

1. **Given** una tienda de DiDi ligada y credenciales válidas, **When** llega un `orderNew`
   firmado, **Then** el POS responde `errno 0` en menos de 6 segundos, confirma el pedido ante DiDi
   y crea el pedido del POS con el folio de DiDi, sus renglones y su pago.
2. **Given** el mismo aviso llega dos veces, **When** se procesa el segundo, **Then** responde
   `errno 0` y no crea un segundo pedido ni confirma dos veces.
3. **Given** un platillo de DiDi sin pareja en el catálogo, **When** entra el pedido, **Then** el
   renglón entra con el producto genérico de plataforma y el nombre que mandó DiDi; no impide nada.
4. **Given** DiDi rechaza la confirmación o no responde, **When** falla, **Then** el POS reintenta
   dentro de la ventana de 5 minutos y, mientras tanto, el pedido se ve en «pedidos por aceptar» de
   las tabletas; nadie tiene que decidir nada para que se reintente.
5. **Given** no hay turno de caja abierto, **When** entra el pedido, **Then** se acepta igual y el
   turno que se abra lo reclama, como un pedido de Uber.

---

### User Story 2 - Conectar DiDi desde Plataformas (Priority: P1)

Quien administra pega el App ID y el App Secret de la app de DiDi; el POS los comprueba con DiDi y
solo los guarda si DiDi los acepta. Da de alta la tienda, abre el enlace de autorización de DiDi,
entra con la cuenta de gerente de la tienda, autoriza, y vuelve al POS a ver la tienda ligada y
cuándo vence su acceso.

**Why this priority**: sin conexión no entra ningún pedido; es parte del mínimo.

**Independent Test**: en local con el modo simulado de desarrollo, capturar credenciales, dar de
alta la tienda, generar el enlace y comprobar la autorización; la pantalla muestra «Ligada» con la
fecha de vencimiento.

**Acceptance Scenarios**:

1. **Given** la pantalla de Plataformas, **When** se pegan un App ID y un App Secret que DiDi no
   reconoce, **Then** no se guarda nada y se dice qué corregir.
2. **Given** credenciales aceptadas, **When** se da de alta una tienda de DiDi, **Then** el POS le
   asigna su identificador propio (nadie lo teclea) y ofrece «Autorizar en DiDi».
3. **Given** el enlace abierto y la tienda autorizada en DiDi, **When** se toca «Ya autoricé»,
   **Then** la tienda sale ligada con la fecha en que vence el acceso; si todavía no se autorizó,
   lo dice sin error técnico.
4. **Given** se cambia el App Secret, **When** se guarda el nuevo, **Then** los avisos firmados con
   el anterior siguen entrando hasta que alguien retire el anterior.

---

### User Story 3 - DiDi cancela y el POS lo refleja (Priority: P2)

DiDi avisa que el pedido se canceló (lo canceló el cliente, el repartidor, soporte o DiDi por
tiempo). Si el pedido todavía no se había aceptado, deja de pedir decisión; si ya estaba en el POS,
se cancela con el motivo de DiDi y se devuelve lo cobrado.

**Why this priority**: sin esto la cocina prepara comida que nadie recoge y el corte cuenta una
venta que no ocurrió.

**Independent Test**: mandar `orderNew` y luego `orderCancel` del mismo pedido; el pedido del POS
queda cancelado con motivo «Cancelado en DiDi».

**Acceptance Scenarios**:

1. **Given** un pedido ya aceptado, **When** llega `orderCancel`, **Then** el pedido del POS queda
   cancelado con el motivo de DiDi y el corte ya no lo cuenta como ingreso.
2. **Given** `orderCancel` llega ANTES que su `orderNew`, **When** después llega el `orderNew`,
   **Then** el pedido no se confirma ni entra a cocina.
3. **Given** un pedido que ya se entregó o tiene renglones entregados, **When** llega
   `orderCancel`, **Then** no se cancela solo: queda registrado el aviso y el motivo en el log
   para que lo revise quien administra.

---

### User Story 4 - Avisos que hoy no se procesan quedan guardados (Priority: P3)

Solicitudes de cancelación o reembolso del cliente, pedidos terminados, cambios de reparto y tipos
que DiDi agregue después: se guardan crudos con su tipo y se responden `errno 0`, para que DiDi no
los reintente para siempre y para poder construir sobre ellos después.

**Independent Test**: mandar un aviso con tipo inventado; queda guardado y la respuesta es `errno 0`.

**Acceptance Scenarios**:

1. **Given** un aviso `orderRefundApply` firmado, **When** llega, **Then** se guarda crudo, se
   responde `errno 0` y no cambia ningún pedido.

### Edge Cases

- **Firma ausente, mal formada o incorrecta**: no se procesa, queda un evento de seguridad (sin el
  cuerpo ni el secreto) y la respuesta no es `errno 0`; la misma respuesta para «tienda que no es de
  nadie» que para «firma mala».
- **Cuerpo re-serializado**: la firma se comprueba sobre los bytes crudos; un cuerpo que cambia un
  espacio no valida.
- **`order_id` que no cabe en punto flotante** (19 dígitos): se guarda exacto, como número o como
  texto, y es el folio del pedido del POS.
- **Aviso duplicado** (mismo `order_id` y tipo): no duplica nada.
- **Aviso fuera de orden** (cancelación antes que el pedido): el pedido nunca se confirma.
- **Procesamiento que falló a medias**: el reintento de DiDi se vuelve a procesar; un aviso que
  falló no se da por procesado.
- **Secreto rotado**: los avisos firmados con el secreto anterior siguen validando hasta retirarlo.
- **Token vencido a media confirmación**: se renueva y se reintenta la confirmación sin intervención.
- **Límite de DiDi al pedir o renovar token** (1 llamada cada 30 s): no se pide más seguido.
- **Tienda de otra empresa**: la empresa se resuelve por la firma con el secreto de la empresa dueña
  del `app_shop_id`; el `app_id` del aviso tiene que ser el de esa empresa. Nada del cuerpo decide
  la empresa antes de validar la firma.
- **Dos empresas que validarían el mismo aviso**: se rechaza como firma inválida con su evento de
  seguridad (mismo criterio que Uber).
- **Pedido en efectivo**: lo que entra al cajón se registra con el método «DiDi efectivo» y el resto
  con «DiDi en línea»; nunca el mismo peso en los dos.
- **Promociones**: el descuento que vio el cliente se registra como descuento del pedido y se dice
  quién lo paga cuando es uno solo (tienda o DiDi).
- **Pedido sin renglones o ilegible**: no se acepta a ciegas; el aviso queda como fallido.
- **Aviso sin `app_shop_id`** (avisos de imágenes de menú, que este POS no usa): se rechaza como
  solicitud inválida.
- **Uber sigue igual**: ningún cambio de comportamiento en los pedidos de Uber.

## Requirements *(mandatory)*

### Functional Requirements

**Recepción**

- **FR-001**: El sistema DEBE recibir todos los avisos de DiDi en una sola dirección pública, sin
  sesión de usuario, con el mismo límite por IP que el aviso de Uber.
- **FR-002**: El sistema DEBE comprobar la firma `didi-header-sign` como MD5 del cuerpo crudo seguido
  del secreto de la app, en comparación de tiempo constante, antes de creer cualquier dato del
  cuerpo; con firma ausente o incorrecta NO procesa y registra un evento de seguridad sin el cuerpo.
- **FR-003**: El sistema DEBE responder a todo aviso aceptado (procesado, repetido o de tipo que no
  procesa) con JSON `{"errno":0,"errmsg":"ok"}` y dentro de 6 segundos; la confirmación ante DiDi
  NO cabe en ese tiempo y corre después de responder.
- **FR-004**: El sistema DEBE leer los identificadores de DiDi (app, tienda, pedido, solicitud) como
  número exacto o texto, nunca por punto flotante.
- **FR-005**: El sistema DEBE guardar crudo cada aviso aceptado con su tipo, y deduplicarlo por tipo
  y pedido (más la solicitud o el estado de reparto cuando el tipo los trae); un aviso cuyo
  procesamiento falló DEBE poder procesarse otra vez cuando DiDi lo reintenta.
- **FR-006**: El sistema DEBE resolver la empresa del aviso por la tienda (`app_shop_id`) y la firma,
  y exigir que el `app_id` del aviso sea el de la app capturada por esa empresa.

**Pedido**

- **FR-007**: El sistema DEBE traducir el pedido de DiDi en UNA sola regla del dominio: folio
  (`order_id` completo), folio corto (`order_index`), tipo de servicio (`fulfillment_mode`),
  nombre del cliente, renglones con opciones (los sub-renglones son por unidad del platillo), precios
  en centavos convertidos a pesos con redondeo a 2 decimales una sola vez.
- **FR-008**: El sistema DEBE clasificar cada peso una vez: subtotal = suma de renglones sin
  promoción; descuento = promoción de platillos que vio el cliente; total = subtotal − descuento
  (+ envío si lo cobra la tienda); el envío de DiDi, propinas y cargos de servicio NO entran al total.
- **FR-009**: El sistema DEBE registrar quién paga la promoción cuando es uno solo (tienda o DiDi) y
  dejarlo «sin registrar» cuando es mixta; el desglose completo queda en el pedido crudo.
- **FR-010**: El sistema DEBE registrar el pago de un pedido en efectivo con el método de efectivo de
  DiDi por lo que llega al cajón (lo que paga el repartidor o el cliente según quién entrega) y el
  resto con el método en línea; un pedido pagado en línea va completo al método en línea.
- **FR-011**: El sistema DEBE emparejar los renglones con el mismo emparejamiento de platillos que
  Uber (por el identificador del platillo de la plataforma) y mandar lo que no tenga pareja al
  producto genérico de plataforma.

**Aceptación**

- **FR-012**: El sistema DEBE aceptar solo cada pedido nuevo de DiDi: confirmarlo ante DiDi con el
  token de la tienda y, confirmado, crearlo en el POS ya pagado, con el folio de DiDi, en la sucursal
  de la tienda y en el turno abierto si hay (si no, lo reclama la apertura siguiente).
- **FR-013**: Si la confirmación falla, el sistema DEBE reintentarla sola dentro de la ventana de
  DiDi (5 minutos) y mantener el pedido visible en «pedidos por aceptar» mientras siga pendiente;
  quien opera PUEDE aceptarlo o rechazarlo desde ahí con el flujo de siempre.
- **FR-014**: El pedido aceptado solo DEBE quedar atribuido a quien configuró la conexión de DiDi (la
  persona que capturó las credenciales) y la bitácora DEBE nombrar a DiDi como autor del pedido y su
  cobro.
- **FR-015**: Rechazar un pedido de DiDi desde la tableta DEBE cancelarlo ante DiDi con el motivo de
  DiDi equivalente al que eligió quien opera.

**Cancelación**

- **FR-016**: Al llegar `orderCancel`, el sistema DEBE: sacar de «por aceptar» un pedido pendiente;
  registrar como cancelado un pedido que todavía no conocía (para que su `orderNew` tardío no se
  confirme); y cancelar en el POS, con motivo «Cancelado en DiDi» y devolución de lo cobrado, un
  pedido ya aceptado.
- **FR-017**: Si el pedido del POS no se puede cancelar solo (ya entregado, entregas parciales,
  efectivo sin turno abierto), el sistema DEBE dejarlo como está, guardar el aviso y escribir el
  motivo en el log con clave estable.

**Token y tienda**

- **FR-018**: El sistema DEBE guardar por empresa el App ID y el App Secret de DiDi cifrados como las
  credenciales de Uber, comprobándolos con DiDi antes de guardar; el App Secret es también la llave
  con la que se verifica la firma de los avisos, con la rotación de dos llaves que ya existe.
- **FR-019**: El sistema DEBE asignar a cada tienda de DiDi un identificador propio no adivinable y
  generar con él el enlace de autorización de DiDi.
- **FR-020**: El sistema DEBE obtener el token de cada tienda de DiDi cuando hace falta, renovarlo
  cuando venció, no llamar a DiDi por token más de una vez cada 30 segundos por tienda, y reintentar
  una vez la confirmación con token renovado si DiDi dice que venció.
- **FR-021**: La pantalla DEBE mostrar por tienda de DiDi si está ligada y cuándo vence su acceso.

**Pantalla**

- **FR-022**: El bloque de DiDi en Plataformas DEBE usar el mismo componente y disposición que la
  conexión de Uber; solo cambian los nombres de los campos (App ID, App Secret), la ayuda y el paso
  de autorización de la tienda. Sin `<select>` nativo y con controles de 44 px.
- **FR-023**: En producción DiDi queda apagado mientras ninguna empresa capture credenciales: subir
  esta feature no conecta nada.
- **FR-024**: La app de prueba de DiDi y la de producción DEBEN quedar separadas: cada despliegue
  habla con una sola (el ambiente de pruebas con la de prueba y sus tiendas de prueba; producción con
  la «en directo» y la tienda real) y la pantalla dice de cuál copiar. DiDi solo liga una tienda a
  una app de su mismo entorno.

### Key Entities

- **Credenciales de DiDi de la empresa**: App ID (no secreto) y App Secret (cifrado); la persona que
  las capturó.
- **Tienda de DiDi**: conexión de plataforma con el identificador propio del POS, su sucursal y su
  etiqueta; token de acceso obtenido de DiDi con su vencimiento.
- **Aviso de DiDi**: cuerpo crudo, tipo, llave de deduplicación, desenlace y clase de fallo.
- **Pedido entrante de DiDi**: folio, folio corto, renglones, total, detalle crudo; estado
  pendiente / aceptado / rechazado / cancelado.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un pedido de DiDi aparece en cocina sin que nadie toque la tableta, en menos de 10
  segundos desde que llega el aviso (medido en local con DiDi simulado).
- **SC-002**: El 100% de los avisos aceptados se responden con `errno 0` en menos de 6 segundos.
- **SC-003**: Cero pedidos duplicados al reenviar el mismo aviso 5 veces.
- **SC-004**: El total del pedido del POS y sus pagos suman exactamente lo que dice la regla de
  clasificación para pedidos en línea, en efectivo y con promoción (pruebas con los ejemplos de la
  documentación de DiDi).
- **SC-005**: Una persona sin contexto conecta DiDi y liga la tienda desde Plataformas a 1024×600 sin
  ayuda externa.
- **SC-006**: Las pruebas de pedidos de Uber existentes siguen verdes sin cambios de comportamiento.

## Assumptions

- La app de DiDi es una por empresa (como la de Uber); varias tiendas de una empresa comparten App ID
  y App Secret.
- La tienda está configurada en DiDi para confirmar por OpenAPI (se hace en el portal de DiDi; ver
  *Set Store Order Confirmation Method*). El POS no lo cambia por API (fuera de alcance).
- La tienda NO activa en DiDi recibir solicitudes de cancelación o reembolso (*Set Store
  Cancellation/Refund*); así DiDi resuelve esas solicitudes y avisa la cancelación con `orderCancel`.
  Las solicitudes que lleguen se guardan crudas sin responder.
- `shop_paid_money` puede llegar en cero en `orderNew` porque DiDi lo llena al asignar repartidor;
  en ese caso el efectivo del pedido se toma igual al total del pedido, que es como se captura hoy a
  mano. Se verifica con el sandbox.
- Confirmar el cobro en efectivo ante DiDi (*Confirm Cash Payment*) queda fuera: se hace en la app de
  DiDi Store mientras tanto.
- El token no se guarda en la base: se obtiene de DiDi con las credenciales guardadas (lectura sin
  efectos) y vive en memoria del proceso (decisión del plan).

## Fuera de alcance

Subir o editar el menú hacia DiDi, zona de entrega, estado de la tienda por API, conciliación de
pagos (reporte de DiDi), Confirm Cash Payment, responder solicitudes de cancelación/reembolso,
cancelación parcial, ajuste de renglones, «pedido listo» y «entregado» hacia DiDi.

## Lo que solo se prueba con el sandbox de DiDi

- Un pedido real de prueba (forma real del cuerpo: JSON o formulario, `data` como objeto o texto).
- Que la confirmación responda `errno 0` y el pedido pase a estado 200 en DiDi.
- Una cancelación real (`orderCancel`) y su efecto en el POS.
- El enlace de autorización real y el token de una tienda de prueba.
- `shop_paid_money` y `customer_need_paying_money` reales en un pedido en efectivo.
