# Caja y cobro

Notas de mecánica de esta área: lo que no se ve en el código ni en la pantalla y ya costó un defecto. Se leen **antes** de tocar dividir la cuenta, terminales de tarjeta, fondo fijo y retiro, abrir y cerrar caja con asistencia. Vienen de `AGENTS.md` (se movieron el 2026-11-07 porque las instrucciones que carga cada sesión pasaron de 150 mil caracteres); los principios siguen en la constitución.

- **Dividir la cuenta** (spec 027). Cinco cosas que cuestan caro si se olvidan:
  - **Un pago devuelto SALE de `order_payments`** a la bitácora `order_payment_voids`, con su
    cobertura en `covered` y el número que lleva su ticket. Por eso las ~32 consultas que suman pagos
    no filtran devueltos: no hay devueltos ahí. Una consulta nueva que lea la bitácora como si fueran
    pagos cuenta el dinero dos veces.
  - **Qué cubrió cada pago vive en `order_payment_lines`**, y toda lectura que decide si una pieza
    está pagada va bajo el `FOR UPDATE` del pedido (`GetOrderForCharge`, `GetOrderForUpdate`): es lo
    que impide que dos tabletas cobren la misma pieza. Quitar un producto o lo que falta pasa por
    **una sola** validación (`paymentGuard` en `devolucion.go`); un camino nuevo que quite
    renglones la llama, no la copia.
  - **El monto lo calcula el servidor**: `/quote` y `/pay` usan la misma función (`chargeAmount` →
    `domain.SelectionAmount` / `SplitPartAmount`). La hoja no suma ni reparte; pide la cotización.
  - **Pasar productos mueve el renglón y sus movimientos por `order_line_id`**, nunca por
    `order_id`, y partir un renglón inserta pares de movimientos «renglón partido» (el trigger de
    existencias es solo de insert) y reparte `order_line_components`. Pasar todo a otro pedido deja
    el origen `cancelada` con `merged_into_order_id`: lista, conteo y resumen de Ventas y las ventas
    del turno lo excluyen con la misma línea, y no es una cancelación.
  - **Los controles nuevos preguntan por permiso** (`domain.Permission`, `RequirePermission`,
    `can()` en el front), no por nombre de rol: los roles serán de cada empresa (constitución,
    principio VIII). La migración 0079 se niega a bajar en cuanto hay un cobro nuevo; tras
    desplegarla, el rollback es restaurar el respaldo.
- **Terminales de tarjeta** (spec 032, corrección en la 036). Tres cosas que no se ven:
  - **Con dos o más terminales activas, la terminal se elige en CADA cobro; nada llega marcado.**
    Antes llegaba puesta la última con la que cobró el usuario, y así un débito quedó registrado en
    una terminal cuando se pasó en otra. Es una excepción decidida por el dueño a la
    regla de la constitución «quien opera no decide en el momento»: la terminal es un hecho físico
    (dónde se pasó la tarjeta), no algo que la configuración pueda saber. Con una sola activa, va
    sola. En cuenta dividida se limpia tras cada cobro. No la vuelvas a recordar por usuario, en el
    servidor (`resolveTerminal`) ni en la hoja (`terminalEfectiva`).
  - **Corregir la terminal de un pago ya cobrado** es `POST /orders/{id}/payments/{paymentId}/terminal`
    (permiso `payments.change_terminal`) y deja `payment.terminal_changed` en la bitácora en la misma
    transacción. Manda `fromTerminalId`, la terminal que vio la pantalla: si ya no es la del pago,
    responde 409 en vez de pisar otro cambio.
  - **El arqueo de un turno cerrado no se reescribe.** El corte compara al pintarse lo firmado contra
    lo esperado hoy (`expectedNow`), sobre la unión de los renglones guardados y lo cobrado por
    terminal, y avisa por terminal. Solo hay aviso donde hubo arqueo por terminal: con arqueo
    automático no se firmó nada por terminal. Límite que ya existía: una devolución con tarjeta se
    atribuye a la terminal del último pago con tarjeta de su pedido, así que cambiar ese pago mueve
    también la devolución (que puede ser de otro turno), y si la terminal nueva no cobró nada en el
    turno de la devolución, la devolución no aparece en la lista por terminal de ese turno.
- **Fondo fijo y retiro al cierre** (spec 035). Dos cosas que no se ven:
  - **El retiro (`register_cash_movements.kind = 'retiro'`) no es una salida ni entra al neto del
    cajón**: se registra DESPUÉS de contar. Toda suma de movimientos nombra cada tipo con su signo
    (`NetCashMovements`, `corteBreakdown`); una suma «todo lo que no es entrada resta» lo cuenta y
    el corte cerrado reporta ventas infladas por el monto del retiro.
  - **El rollback de la API es solo hacia adelante** en cuanto existe un retiro: la API anterior lo
    resta como salida. El fondo fijo no viaja en `GET /cash-registers` (la apertura es a ciegas).
- **Caja y asistencia** (spec 046, spec 101). Abrir caja pide una entrada de 16 h o menos de quien
  abre. Al cerrar, si quien la abrió sigue con una entrada abierta, manda el ajuste de cada empresa
  `business_settings.close_opener_clock_out_mode` (Caja › Administrar, permiso `cash.configure`):
  - **`warn` («Avisar», el default de toda empresa desde la 0132, decisión del dueño del
    2026-12-02).** La hoja, el `GET /cash-sessions/attendance` (`mode`, `warning: true`, `ready:
    true`) y el MCP dicen «X abrió esta caja y no ha marcado su salida», pero el cierre pasa sin
    motivo ni permiso. **La entrada de quien abrió no se toca**: marca su salida después con su hora
    real, o checar la deja «sin salida» a las 16 h. Queda `cash.closed_with_opener_clocked_in` (sujeto
    = quien abrió; `after` con `entryId`, `openSince`, `stale`, `openerClockOutMode` y el `reason` si un
    cliente anterior mandó el cierre autorizado) en la transacción del cierre. Sin la regla aplicando
    (asistencia apagada, no lleva asistencia, ya marcó) no hay aviso ni evento.
  - **`block` («Bloquear», la regla de la spec 046).** Hace falta su salida o el cierre autorizado
    (permiso `cash.close_without_clock_out`, con motivo), que la deja «sin salida».

  Lo que no se ve del modo:
  - **Una sola regla**: `domain.CashCloseGate` recibe el modo (`CashCloseInput.Mode`); todo lo que no
    sea `warn`, el valor cero incluido, se comporta como `block`: un camino nuevo que olvide pasarlo
    falla del lado estricto. El «avisar por omisión» lo pone la base (default y `coalesce`).
  - **El modo se lee al cerrar, sin candado**, con el mismo `q` del cierre: cambiarlo con el turno
    abierto rige para ese cierre; un cambio que confirma a media transacción no lo mueve, y el evento
    guarda con qué modo se decidió.
  - **En `warn` el motivo de un cliente anterior no autoriza nada**: no se revisa el permiso ni el
    largo mínimo, no se marca «sin salida»; el texto (recortado a 200) va al evento del aviso.
  - **En pantalla, el paso «Pendientes» dice «Con aviso», no «Listo»**, y la ayuda de Ajustes ›
    Asistencia dice dónde se elige el modo: en la prueba con usuario nuevo, «Listo» junto al aviso
    naranja se leía como contradicción y el ajuste se buscó primero en Asistencia.
  - **En la bitácora la llave es `openerClockOutMode`, no `mode`**: `mode` ya nombra qué resta un
    producto y la pantalla lo traduciría como tal.
  - **Rollback**: primero la API anterior, después el Down de la 0132; al revés, cada cierre y cada
    consulta de asistencia de la caja responden 500.

  Seis cosas que no se ven de la regla en sí:
  - **El bloqueo trae su porqué y su salida** (buzón de finanzas, 2026-12-01: una cuenta de servicio
    con «Lleva asistencia» abrió el turno, nadie tenía su PIN y esa noche no hubo corte). El
    `GET /cash-sessions/attendance` responde `reason`, `nextSteps` y `authorizers` (quiénes pueden
    cerrar sin la salida, cuando quien consulta no puede), y los arma `domain.ExplainCashGate` leyendo
    la `CashGate` ya calculada: no decide nada. `authorizers` sale de `UsersWithPermission` con el
    mismo `q` (RLS de la sesión, solo activos) cruzada con `cash.operate`, que exige toda la ruta del
    cierre; sin quien abrió si su entrada es de hoy. Lista vacía = nadie tiene el permiso. En el MCP,
    `cash_session_attendance` agrega `with_this_connection` (`domain.CashAttendanceAgentStep`, que en
    «avisar» dice que se cierra sin `authorized_close_reason`) y un
    rechazo de `cash_session_open`/`cash_session_close` por asistencia (o el 403 de pedir el cierre
    autorizado sin permiso) vuelve a leer esa consulta y responde porqué + pasos
    (`explainCashAttendanceRejection`). Por el MCP no se marca entrada ni salida: quien tuviera el
    token marcaría horas de otros.
  - **Una sola regla para tres puertas**: `domain.CashOpenAttendance` / `CashCloseGate` /
    `CashCloseAttendance` (las dos últimas con el modo). El `GET /cash-sessions/attendance` que pinta la hoja, abrir y cerrar las
    usan; una pantalla que deduzca «ya marcó» por su cuenta dirá un día otra cosa que el servidor.
  - **La persona se toma `for share` (`LockUserAttendanceForCash`) dentro de la transacción**, y todas
    las lecturas de asistencia van con ese mismo `q`, nunca con `s.store.QC`. Choca con el `for update`
    de checar, así que una entrada o salida en otra tableta espera; `for update` frenaría además las
    ventas de esa persona (el `for key share` de `orders.opened_by`). Orden: turno → persona.
  - **El cierre autorizado deja la entrada `missing_out`** con `MarkAttendanceMissingOut`, que tiene
    que afectar exactamente una fila (con 0, 409 sin evento), y escribe
    `cash.closed_without_opener_clock_out` con sujeto = quien abrió, en la misma transacción: si el
    cierre falla después, ni la marca ni el evento quedan. No inventa una hora de salida.
  - **Marcar desde la caja reusa `POST /attendance/clock`** (`ClockPinSheet`): mismo límite, mismo
    bloqueo por PIN y mismos textos (`clockErrors.ts`). No hay un endpoint de checar propio de la caja.
  - **Una cuenta de servicio o compartida necesita «Lleva asistencia» apagado**, o no abre caja sin marcar
    entrada y su entrada queda abierta (en «Bloquear», además, la caja que abra espera su salida, y la
    de servicio no tiene quién la marque). Lo dice la ayuda del horario. El 2026-12-02 el dueño decidió
    que el cierre avise en vez de bloquear (spec 101); conservar la regla anterior fue una
    recomendación del arreglo de ese día, no una decisión suya. El grupo `/cash-sessions` sigue
    con `RequireRole` por exención firmada (plan de la 046): la siguiente feature que lo toque lo
    migra completo a permisos.
- **La diferencia de un corte** (#290, spec 082). Tres cosas que no se ven:
  - **Una sola regla, en `domain.CutDifference`**: la usan la lista del Histórico, el detalle y la
    respuesta del cierre. `ListSessions` ya no suma: trae las piezas (diferencia de los métodos
    fuera y dentro del cajón, esperado y contado del conteo de cierre) y Go las junta. Una pantalla o
    un reporte nuevo que sume diferencias por su cuenta vuelve a dar dos cifras del mismo corte.
  - **Con arqueo, los métodos del cajón no suman a la conciliación**: desde la 0067 su renglón guarda
    contado = esperado y su diferencia vive en `session_cash_counts`. La conciliación los pinta con
    «ver arqueo». Sin arqueo con esperado (cortes anteriores a la 0067) el efectivo declarado sí
    cuenta ahí.
  - **El motivo de apertura explica el corte ANTERIOR de su caja** (`explainedByNext`). Se busca con
    un `left join lateral` por `register_id` y no con una ventana `lead`: la ventana corre después
    del filtro y del `limit`, y la última fila de cada página perdía su explicación. La nota viaja
    como `reasonNote`: el MCP borra las llaves `note`/`notes` por ser texto de terceros.
- **Correcciones de un corte cerrado** (#290, spec 082, 0113). Cuatro cosas que no se ven:
  - **Lo firmado no se escribe nunca.** `session_cash_counts`, `register_session_totals` y
    `register_sessions.float_left` se quedan como al cerrar; la corrección vive en
    `cash_session_adjustments` y la diferencia corregida se calcula al leer (`withCorrectedCount`,
    `historyRowDifference`). Un reporte nuevo que lea el conteo directo reporta lo firmado, no lo
    corregido: que pase por la misma función.
  - **Un reverso solo revierte una corrección de SU corte y una vez**: la llave del reverso es
    `(company_id, session_id, reverses_id)` y hay un índice único sobre `reverses_id`; dos tabletas
    que revierten a la vez reciben 409 `ALREADY_REVERSED` la segunda. Revertir un reverso lo impide el
    servicio (`domain.CanReverseAdjustment`), no la base.
  - **Corregir el corte anterior no mueve el turno abierto de esa caja**: su esperado lo fijó su conteo
    de apertura. Corregir el fondo es un dato del corte, no un cambio de lo que se abrió.
  - **El correo del resumen diario sale al cerrar** y es una foto de lo firmado: no se reenvía al
    corregir. Tras desplegar la 0113, el rollback es hacia adelante en cuanto hay correcciones (su
    Down se niega).
- **Cierre por pasos, tolerancia y «Por explicar»** (#290, spec 082 fase 4, 0114). Cuatro cosas que
  no se ven:
  - **Lo que impide cerrar es una sola lista**: `pendientesDelCierre` (en
    `web/src/features/caja/cierreDeCaja.ts`). El botón final, el estado de cada paso y la lista «Para
    cerrar falta» salen de ella. Una condición nueva que apague el botón sin entrar a esa lista vuelve
    al defecto de #251 (nueve condiciones, cuatro nombradas). El servidor sigue siendo la barrera.
  - **El borrador del cierre vive en el aparato** (`localStorage`, `egb:cierre:<caja>:<sesión>`): una
    recarga no pierde lo capturado; si otra tableta cerró ese turno, el borrador se descarta y se
    avisa. No viaja a otra tableta.
  - **«Por explicar» se calcula con la tolerancia de HOY** (`domain.CutNeedsExplanation`): subir o
    bajar la tolerancia reclasifica cortes pasados. Un corte deja de estarlo con una nota vigente o
    con el motivo de la apertura siguiente. Solo lo ve quien configura la caja; con arqueo ciego no
    se pide explicación al cerrar (explicar una diferencia que no se ve es adivinarla), y el
    servidor responde 403 si se manda sin el permiso.
  - **La explicación del cierre se guarda como nota** (`cash_session_adjustments`, tipo `note`) en
    la misma transacción del cierre: si el cierre falla, no queda nota huérfana.

## Cuentas en curso en Vender: lo que le falta a cada una (spec 089)

- **«Lo que le falta» es nombre, no regla.** `missingFor` (en `web/src/domain/cuentas.ts`) traduce
  el estado que decide el servidor (`domain.AccountState`): «Falta cobrar $X y entregar», «Falta
  entregar», «Falta cobrar $X», «Sin enviar». El monto es `outstanding` del servidor. Vender, la hoja
  «Todas las cuentas», el ticket y el cierre de caja leen esa misma función; una pantalla que
  recalcule el estado vuelve a decir cosas distintas de la misma cuenta.
- **Entregar desde Vender** es el mismo `POST /orders/:id/deliver` que «Entregar todo» en Pedidos,
  sin permiso propio (igual que cobrar). Sin estado optimista: la cuenta sale de la fila cuando el
  servidor lo confirma; un segundo toque en la misma cuenta mientras va no manda otra entrega, y
  entregar otra cuenta a la vez sí se manda (`useDeliverAccount`, candado por cuenta).
- **Cobrar desde la columna no pisa una hoja abierta**: solo cuenta la respuesta del último toque y
  nunca reemplaza un cobro en curso. Y solo el cobro de la cuenta abierta vuelve «propios» sus
  cambios (`isOwnCharge`): cobrar otra no calla el aviso de que otra tableta cobró la abierta.
- **Columna en modo ancho, fila en angosto.** Con el contenedor de Vender ≥ 900 px las cuentas van
  en una columna de 248 px a la izquierda del catálogo, en orden de antigüedad que NO cambia al
  elegir (en una lista vertical, subir la elegida movía la cuenta bajo el dedo). El renglón, y el de
  la hoja «Todas las cuentas», trae su botón solo si le falta UNA cosa: «Entregar» junto a «Cobrar»
  invitaba a entregar sin cobrar. Debajo de 900 px queda la fila de fichas con «+N».
- **La hoja «Todas las cuentas» es la única que mira las deudas de más de 90 días** (pide
  `olderDebts`). En modo ancho se abre desde el encabezado «Cuentas (N)» de la columna.
- **Los canales no crecen con plataforma**: el folio va en el mismo renglón y cómo corregir un
  precio queda detrás de la ayuda.

## Corregir lo cobrado en un pedido de plataforma (spec 100)

- **Es el único camino que cambia un corte cerrado.** `POST /orders/{id}/charge-correction` (y la
  herramienta `order_charge_correct` del MCP) corrige el precio de renglones y el descuento de un
  pedido de plataforma ya cobrado, también con su turno cerrado. Ajusta **un** pago: el «en línea» de
  la plataforma del pedido, el de mayor monto. El efectivo (también el «efectivo» de una plataforma)
  y la tarjeta no se tocan nunca: si la corrección no cabe en el pago en línea, se rechaza.
- **La foto del corte se mueve con el pago.** En un turno cerrado, `register_session_totals` del
  método sube o baja `expected` **y** `declared` por la misma diferencia en la misma transacción:
  la lista de pagos del turno y su resumen siguen diciendo lo mismo y la diferencia del método no
  cambia. Se decide con la foto, no con el catálogo de hoy: solo si la fila existe, `declared =
  expected` y no toca el cajón. Un pago con terminal se rechaza (`session_terminal_counts`).
- **Candados**: el pedido (`for update`) y luego el turno del pago (`for share`), el orden de
  `VoidPayment`. Un cierre que corre a la vez termina antes o espera; nunca deja la foto vieja.
- **La huella es la bitácora** (`order.charge_corrected`, con la fecha de negocio del pedido): el
  corte cerrado no muestra un renglón de «corrección». El resumen diario ya enviado no se reenvía.
- Un pago que queda en cero se anula con su registro en `order_payment_voids`, no queda en $0.

## Cambiar las opciones de un renglón ya guardado (spec 100)

- **Reposición neta.** Quitar una opción repone el neto de lo que salió por ella (venta + merma
  esperada − lo ya repuesto), y `RestockCancelledLine` también es neto desde la 100: cancelar un
  renglón al que ya se le quitó una opción no la repone dos veces.
- **Se repone aunque ya haya salido a cocina**, a diferencia de cancelar: la edición corrige lo que
  se capturó contra lo que se sirvió. Un renglón sin movimientos ligados (anterior a la 0060) no mueve
  inventario.
- Con pagos, el cambio no puede mover el precio (`MODIFIERS_CHANGE_PRICE_WITH_PAYMENTS`): eso va por
  la corrección de lo cobrado. Con pagos pide `orders.correct_charges`; sin pagos, nada (es captura).

## Pago rebotado (spec 102)

El banco devolvió una transferencia con la que se cobró una venta entregada: el dinero nunca llegó.
`POST /orders/{id}/payments/{paymentId}/bounce` (y `/preview`; herramienta `order_payment_bounce` del
MCP; permiso `orders.correct_charges`) marca el pago y, en la misma transacción, da por perdido lo que
el pedido queda debiendo con la fecha de negocio de hoy (las columnas `written_off_*` de la 0085).
Decisión del dueño del 2026-12-03. Lo que no se ve:

- **El pago no sale de `order_payments`: se marca** (`bounced_at`, `bounced_by`, `bounced_reason`,
  `bounced_business_date`, 0133). Así su día y su turno no se reescriben: el corte, el arqueo, las
  terminales y Ventas del día de la venta siguen diciendo lo que se firmó. Es lo contrario de
  `VoidPayment`, que sí lo saca a `order_payment_voids` porque su turno sigue abierto.
- **Dos nociones de suma, y cada consulta usa una.** Lo que un pedido **pagó o debe** (tablero,
  cuentas, cierre de caja, «cobrado» y «por cobrar» de Ventas, devolver, anular, cobrar) suma solo
  `bounced_at is null`. Lo que entró en un **día o un turno** (corte, esperado por método, terminales,
  propinas por empleado, resumen diario) suma en bruto. Una consulta nueva por pedido que olvide el
  filtro esconde deuda en cuanto otro pago del pedido se anula (`TestAVoidAfterABounceLeavesTheOrderOwing`).
- **Cada peso una vez** (constitución III): el día del rebote, `SalesTotalsByMethod` y `SalesByMethod`
  restan lo rebotado (y su propina) del método, como una devolución, y «Perdido» suma lo dado por
  perdido. En un periodo que cubre la venta y el rebote, el cobrado neto es 0 y lo perdido el monto
  (`TestUnPagoRebotadoSeCuentaUnaSolaVez`).
- **Una regla**: `domain.PaymentBounce`. Rechaza plataforma (la paga la plataforma), no entregado,
  ya rebotado, método con `affects_cash_drawer` (el efectivo nunca, tampoco el de una plataforma), pedido
  que ya tiene algo dado por perdido y devoluciones del método que quedarían sin cobro detrás. La
  tarjeta sí entra (contracargo): el pago no sale de su turno, así que el arqueo por terminal no cambia.
- **Una pérdida por pedido**: un segundo rebote en el mismo pedido, o uno en un pedido que ya dio por
  perdido lo que faltaba, se rechaza diciéndolo. Subir eso es una tabla de pérdidas rellenada desde
  `written_off_*`, al mismo costo.
- **Después del rebote**: el pago no se anula (`ErrPaymentBounced`) ni se devuelve (no cuenta como
  cobrado), y el pedido no se cancela (`CanCancelDelivered` rechaza con algo perdido: repondría
  inventario y borraría la pérdida).
- **Propina**: la de un pago rebotado deja de ofrecerse por entregar y sale de los reportes de reparto
  (`TipsByEmployee`, `TipsByDay`) y de la propina del renglón de Ventas; lo ya entregado no se
  reescribe y la vista previa y la bitácora lo dicen (`tipPaidOut`). El tile «Propinas» de Ventas es
  por día del pedido y no cambia. Límite aceptado: el reparto bloquea el turno y el rebote el pedido,
  así que una entrega que corre a la vez puede entregar esa propina; queda en `tipPaidOut`.
- **Un pago rebotado no cambia de terminal** (`ChangePaymentTerminal` responde `ErrPaymentBounced`):
  movería en el corte un cobro que nunca llegó.
- **Bitácora**: `payment.bounced` (pago, método, monto, propina, día del cobro; motivo, día del
  rebote) y `stock.written_off` (monto, motivo, `bouncedPaymentId`), en la misma transacción.
- **Rollback**: primero la API anterior, después el Down de la 0133, que se niega con rebotes. Con la
  API anterior y rebotes ya registrados, Ventas cuenta ese peso dos veces (cobrado en bruto y perdido):
  son reportes, no datos; se corrige subiendo de nuevo.
- **Histórico por periodo y reenvío** (spec 103): abre en el mes en curso (chip «Todos» = sin
  fechas) y lee `?desde=AAAA-MM-DD&hasta=AAAA-MM-DD`, que es a donde lleva el botón del correo del
  cierre. El detalle del corte trae `businessDate`, y «Reenviar resumen del 3 dic» manda el resumen
  de ESE día de negocio: con dos cajas, el mismo correo sale desde cualquiera de sus cortes.

## Pedidos tomados con la caja cerrada (spec 108)

Decisión del dueño del 2026-12-10: «tomar pedidos sí, cobrar no». Con la caja principal cerrada se
crea el pedido y se manda a cocina (también la captura manual de plataforma); el cobro sigue
exigiendo la caja (`ErrNoOpenRegister` dentro de la transacción del cobro). Lo que no se ve:

- **El pedido nace con `register_session_id` nulo** y lo reclama, en la misma transacción que abre
  la caja principal de su sucursal, `ReclaimOrphanOrders`: primero los de plataforma por API con su
  regla de siempre (mismo día), después los de mostrador (sin fila en `platform_incoming_orders`)
  abiertos desde el último cierre de la caja principal de la sucursal (sin cierre: 24 h). Sin filtro
  de día: un pedido de mostrador sin turno nunca se cobró.
- **Red en el cobro**: si la apertura no lo alcanzó (más viejo que el último cierre, la caja
  principal cambió, un turno que abrió y cerró la API anterior), el cobro lo reclama al turno de su
  pago antes de insertar el pago (`ClaimCounterOrder`). Sin eso el dinero cae en un corte y la venta
  en ninguno. Un pedido de plataforma por API nunca se reclama por aquí.
- **El turno se decide DENTRO de la transacción del pedido** (`saleSessionInTx`): turno `for share`
  como el cobro; sin turno, la caja principal `for share` y se vuelve a leer. La apertura toma esa
  caja `for update`, así que un pedido que se escribe mientras otra tableta abre termina en ese turno
  o lo reclama la apertura. Si la principal cambia a media espera, 409 en vez de crear sin candado.
- **Nombres**: el índice único de nombres es por turno y no ve los nulos. Entre pedidos sin turno la
  unicidad la da un candado de transacción por empresa y sucursal (`LockShiftlessFolioNames`) contra
  los nombres del mismo periodo del reclamo (`FolioNamesUsedWithoutShift`, el MISMO `where` que
  `ListOrphanCounterOrders`: se editan juntos). Al reclamar, un repetido (la API anterior, pasar
  productos, plataforma) cambia de número; la apertura nunca truena por un 23505.
- **Fecha**: el reclamado conserva su `business_date` (la venta es del día en que se tomó) y su
  cobro cuenta en el día y el turno del pago, como el pedido de antes de medianoche en un turno que
  cruza la medianoche.
- **Mientras espera** se atiende como del turno abierto (`domain.OrderShiftLive`): quitar un renglón,
  cambiar opciones, pasar productos entre dos pedidos sin turno (no hacia uno del turno abierto).
  Un pedido sin turno ya entregado o cancelado sigue contando como de turno cerrado: es de antes de
  la 0007.
- **Pantalla**: franja «La caja está cerrada» (`AvisoDeCajaCerrada`, sobre `FranjaDeAviso`) en Vender
  y en la pestaña «En curso» de Pedidos, con «Abrir caja» solo con `cash.operate`. Todo «Cobrar» pasa
  por `useCobrarConCaja`, que pregunta al servidor al tocar y abre el aviso en vez de la hoja.
- **Índice 0142** (`orders_shiftless_by_branch`, parcial sobre el turno nulo) sirve a las dos
  consultas del periodo.
- **Rollback**: la API anterior no reclama los de mostrador al abrir; al volver a subir la nueva los
  reclama la apertura siguiente o el cobro. Lo que la anterior cobre de esos pedidos queda con el pago
  en su turno y la venta sin turno: el rollback se hace con la caja abierta.
- **«Cobrar sin arqueos» por empresa** ya existe: ver *Cobrar sin abrir caja (spec 110)*.

## Cobrar sin abrir caja (spec 110)

Ajuste de la empresa (`business_settings.charge_without_register`, apagado por omisión), en Ajustes
del negocio › Caja y en Caja › Administrar, permiso `cash.configure`. Encendido, se cobra sin turno y
ninguna caja abre turno. Lo que no se ve:

- **El pago sin turno lleva `register_session_id` nulo y su `business_date`.** Ventas y Reportes ya
  son por día y lo cuentan una vez (`TestUnCobroSinCajaSeCuentaUnaSolaVez`); ningún corte lo ve.
- **Un turno nulo ya significaba «espera al turno que se abra»** (plataforma con la caja cerrada,
  mostrador de la 108, devoluciones sin cajón). Por eso lo hecho sin caja lleva la marca
  `without_register` (pedidos y devoluciones): la ponen el pedido creado sin turno con el ajuste, todo
  pedido cobrado sin turno (`MarkOrderWithoutRegister`), lo que sale de él al pasar productos y la
  devolución sin turno con el ajuste. La filtran `ListOrphanCounterOrders`, `ClaimCounterOrder`,
  `ListOrphanPlatformOrders`, `FolioNamesUsedWithoutShift` y `ClaimOrphanRefunds`. **Un reclamo nuevo
  de turnos nulos filtra la marca**, o al apagar el ajuste la primera apertura se llevaría semanas de
  ventas y devoluciones a su corte (`TestApagarElAjusteNoMeteAlTurnoLoYaCobrado`).
- **La regla de la 0099 (la principal lleva arqueo) no se tocó.** El ajuste manda al leer:
  `domain.EffectiveCountsCash`. `GET /cash-registers` responde `countsCash` efectivo, y por eso las
  pantallas que ya distinguen cajas sin arqueo (gastos, turnos) se comportan solas;
  `GET /cash-registers/all` (Administrar) sigue mostrando la columna.
- **Candados**: encender toma la fila de ajustes `for update` y luego mira los turnos abiertos; abrir
  caja toma la caja `for update` y luego el ajuste `for share`; el cobro sin turno toma el ajuste
  `for share`. Nunca quedan el ajuste encendido y un turno abierto. Un cobro sin turno espera un
  instante detrás de cualquier guardado de ajustes.
- **Encender se niega con una caja abierta** (409 `CASH_SESSION_OPEN`, el mensaje nombra la caja);
  apagar siempre se permite. **Abrir caja con el ajuste**: 409 `CHARGES_WITHOUT_REGISTER`.
- **Devoluciones**: también en efectivo, sin salida de caja. **Devolver un pago mal cobrado** sin
  turno: solo el mismo día de negocio (`domain.PaymentVoidableWithoutShift`); por eso
  `order_payment_voids.register_session_id` admite nulo desde la 0144.
- **Nombres**: con el ajuste, únicos por día de negocio y sucursal (`FolioNamesUsedOnBusinessDay`).
- **Entregados**: con el ajuste, la lista se limpia a medianoche aunque el negocio eligiera «al abrir
  el turno» o «al cerrar la caja».
- **Lo que no existe con el ajuste**: corte, resumen diario por correo (sale al cerrar), reparto de
  propinas desde la caja (se reparte con Reportes › Propinas por persona), fondo fijo, movimientos de
  caja y la regla de asistencia al abrir y cerrar.
- **Pedido a medio cobrar al apagar**: lo que se cobra con caja entra al corte; la venta se queda fuera
  de las ventas del turno.
- **Rollback**: primero apagar el ajuste en toda empresa; después la imagen anterior. El Down de la
  0144 se niega con pagos devueltos sin turno o con algo marcado.
