# Feature Specification: El cierre de caja avisa (o bloquea) si quien abrió no marcó su salida

**Feature Branch**: `101-cierre-avisa-asistencia`

**Created**: 2026-12-02

**Status**: Draft

**Input**: Solicitud de finanzas del 2-dic («quien abre no limita quien cierra», buzón pos-finanzas) y decisión del dueño del 2-dic. Ajuste por empresa: al cerrar la caja, si quien la abrió no ha marcado su salida, **avisar** (nuevo, por omisión) o **bloquear** (regla de la spec 046).

## Contexto

- **Hoy** (spec 046 y el arreglo del 2-dic): cerrar la caja exige que quien la abrió no tenga ninguna entrada abierta. La salida es que esa persona marque su salida con su PIN, o un **cierre autorizado** (permiso «cerrar sin la salida de quien abrió», con motivo) que deja su entrada «sin salida».
- **Lo que pasó el 1-dic**: una cuenta de servicio con «Lleva asistencia» abrió el turno; nadie tenía su PIN y esa noche no hubo corte. Un dato de la apertura bloqueó el cierre.
- **Lo que decidió el dueño el 2-dic** (no se re-litiga):
  1. Ajuste por empresa con dos valores: **bloquear** (la regla de hoy) o **avisar**. Por omisión **avisar** para todas las empresas, las que ya existen y las nuevas. Quien quiera la regla de hoy la enciende en los ajustes de caja, con el permiso de configurar la caja.
  2. En **avisar**, la hoja de cierre y la consulta de asistencia de la caja (pantalla y agente) siguen diciendo «X abrió esta caja y no ha marcado su salida», pero el cierre procede sin pedir motivo ni permiso. El aviso queda en la bitácora del cierre, con un evento propio cuyo sujeto es quien abrió.
  3. La entrada de quien abrió **no se toca** al cerrar: sigue abierta, la persona marca su salida después con su hora real, y si no, checar la trata como «sin salida» a las 16 h, como hoy.
  4. En **bloquear** todo sigue igual, cierre autorizado incluido.
  5. Abrir caja no cambia: sigue pidiendo la entrada de quien abre.
- La propuesta de finanzas decía que la entrada quedara «sin salida» al cerrar; la decisión 3 la sustituye.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Cerrar la caja aunque quien abrió no haya marcado su salida (Priority: P1)

En una empresa con el ajuste en «avisar» (el valor de todas por omisión), quien cierra el turno ve en la hoja de cierre que la persona que abrió no ha marcado su salida, pero puede contar y cerrar sin pedirle nada a nadie. La entrada de esa persona sigue abierta para que marque su salida con su hora real. La bitácora guarda que se cerró con ese aviso.

**Why this priority**: Es el defecto que dejó un turno sin corte el 1-dic y lo que pide finanzas. Sin esto, un dato de la apertura sigue pudiendo bloquear el cierre.

**Independent Test**: Con la asistencia del negocio encendida, una persona con «Lleva asistencia» abre la caja; otra persona, sin el permiso de cerrar sin la salida, cuenta y cierra. El cierre pasa, la hoja mostró el aviso, la entrada de quien abrió sigue abierta y la bitácora tiene el evento del aviso con sujeto = quien abrió.

**Acceptance Scenarios**:

1. **Given** ajuste en «avisar» y quien abrió con su entrada abierta, **When** otra persona abre la hoja de cierre, **Then** ve «X abrió esta caja y no ha marcado su salida» como aviso, sin bloquear el conteo ni el botón de cerrar, y sin pedir motivo.
2. **Given** lo anterior, **When** cierra, **Then** el corte queda cerrado, la entrada de quien abrió sigue abierta (sin hora de salida y sin «sin salida»), y la bitácora registra un evento de cierre con aviso con sujeto = quien abrió y actor = quien cerró.
3. **Given** el turno cerrado así, **When** quien abrió marca su salida con su PIN, **Then** su salida queda con la hora real en que la marcó.
4. **Given** el turno cerrado así y quien abrió nunca marca su salida, **When** pasan más de 16 h y checa, **Then** su entrada queda «sin salida» y se abre una nueva, igual que hoy.
5. **Given** ajuste en «avisar», **When** el agente consulta la asistencia de la caja, **Then** la respuesta dice que se puede cerrar, trae el motivo del aviso y los pasos, y el cierre por el agente pasa sin `authorized_close_reason`.
6. **Given** ajuste en «avisar» y quien abrió **ya** marcó su salida (o no lleva asistencia, o la asistencia del negocio está apagada), **When** se cierra, **Then** no hay aviso ni evento de aviso.

---

### User Story 2 - La empresa que quiere la regla estricta la enciende (Priority: P2)

Quien configura la caja abre los ajustes de caja y cambia «Al cerrar, si quien abrió no marcó su salida» entre «Avisar» y «Bloquear». En «Bloquear», el cierre se comporta exactamente como hoy: hace falta la salida de quien abrió o el cierre autorizado con motivo.

**Why this priority**: Conserva la regla para el negocio que la prefiera; sin este ajuste, la historia 1 quitaría un control a todos.

**Independent Test**: Con el permiso de configurar la caja, cambiar a «Bloquear», guardar, y repetir el caso de la historia 1: el cierre se rechaza con el porqué y los pasos de hoy; el cierre autorizado funciona como hoy. La bitácora tiene el cambio de ajuste con el valor anterior y el nuevo.

**Acceptance Scenarios**:

1. **Given** una persona con el permiso de configurar la caja, **When** abre los ajustes de caja, **Then** ve el ajuste con su valor vigente (por omisión «Avisar») y puede cambiarlo y guardarlo.
2. **Given** una persona sin ese permiso, **When** intenta cambiar el ajuste (pantalla o petición directa), **Then** no puede: la pantalla no lo ofrece y el servidor lo rechaza.
3. **Given** el ajuste cambiado, **Then** la bitácora registra el cambio con el valor anterior y el nuevo, y quién lo hizo.
4. **Given** ajuste en «Bloquear», **Then** cerrar con la entrada de quien abrió abierta se rechaza, la hoja y la consulta dicen el porqué y los pasos de hoy, y el cierre autorizado deja la entrada «sin salida» y su evento, como hoy.
5. **Given** un valor que no es «avisar» ni «bloquear», o ausente, **When** se manda a guardar, **Then** se rechaza como entrada inválida; nada cambia.

---

### User Story 3 - El texto de la hoja dice lo que de verdad pasa en cada modo (Priority: P3)

En «avisar», los pasos ya no dicen que hay que esperar la salida ni nombran a quién pedirle el cierre autorizado: dicen que se puede cerrar y que quien abrió marca su salida después con su PIN. En «bloquear», siguen los pasos de hoy.

**Why this priority**: Un aviso que repite los pasos del bloqueo le hace creer a quien opera que no puede cerrar.

**Independent Test**: Comparar `reason` y los pasos de la consulta de asistencia en cada modo para: quien abrió es otra persona activa, quien abrió es quien cierra, quien abrió fue dada de baja, entrada de más de 16 h.

**Acceptance Scenarios**:

1. **Given** «avisar» y quien abrió es otra persona activa, **Then** el aviso la nombra y el paso dice que puede marcar su salida después con su PIN; no se listan autorizadores.
2. **Given** «avisar» y quien cierra es quien abrió, **Then** el aviso dice «Abriste esta caja y no has marcado tu salida» y ofrece marcarla con su PIN, sin exigirlo para cerrar.
3. **Given** «avisar» y quien abrió fue dada de baja, **Then** el aviso dice que ya no está en el personal activo y que su entrada se corrige en Asistencia.
4. **Given** «avisar» y la entrada tiene más de 16 h, **Then** el aviso lo dice y no ofrece el PIN (checar no cerraría esa entrada).

### Edge Cases

- **Cambiar el ajuste con una caja abierta**: rige el valor al momento de cerrar, no el de la apertura. La hoja lo lee al abrirse; si cambia entre que la hoja se pintó y el cierre, el servidor aplica el valor vigente (a «bloquear»: 409 con el porqué y la hoja se refresca; a «avisar»: el cierre pasa).
- **Asistencia del negocio apagada** o quien abrió sin «Lleva asistencia»: no hay aviso ni bloqueo, en ningún modo; no queda evento.
- **Persona dada de baja**: en «avisar» el cierre pasa y el aviso lo dice; su entrada sigue abierta y se corrige en Asistencia (una persona inactiva no puede checar). En «bloquear», igual que hoy.
- **Entrada de más de 16 h**: en «avisar» el cierre pasa con aviso; la entrada no se toca (checar la dejará «sin salida» cuando la persona cheque).
- **Quien abrió es quien cierra**: en «avisar» se le ofrece marcar su salida, pero puede cerrar sin ella; el evento de aviso queda con actor y sujeto iguales.
- **Dos tabletas cierran a la vez**: solo una cierra; la otra recibe el error de turno ya cerrado. Solo hay un evento de aviso porque el evento se escribe en la misma transacción del cierre.
- **Un cliente viejo o el agente manda motivo de cierre autorizado en «avisar»** (por ejemplo, una tableta con la versión anterior durante la subida): el cierre procede como cierre con aviso; la entrada no se toca; el motivo recibido se guarda en el evento del aviso para no perder lo que escribió quien cierra. No se exige el permiso, porque en este modo no se autoriza nada.
- **Quien abrió marca su salida mientras otra tableta cierra**: la lectura de su asistencia se serializa con el checado (como hoy); si la salida entró antes, no hay aviso; si entró después, hay aviso y la salida queda con su hora real.
- **Empresa sin fila de ajustes**: rige «avisar».
- **Durante la subida** (versión anterior y nueva a la vez): la versión anterior ignora el ajuste y sigue bloqueando; la nueva aplica el ajuste. El ajuste nuevo no rompe a la anterior.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Cada empresa MUST tener un ajuste «al cerrar, si quien abrió no marcó su salida» con dos valores: «avisar» y «bloquear».
- **FR-002**: El valor por omisión MUST ser «avisar», para las empresas existentes al subir y para las nuevas, y para una empresa sin fila de ajustes.
- **FR-003**: Solo quien tiene el permiso de configurar la caja MUST poder cambiar el ajuste; el servidor MUST rechazar el cambio sin ese permiso.
- **FR-004**: Un valor distinto de «avisar» o «bloquear», o ausente, MUST rechazarse como entrada inválida; nunca caer a un valor por omisión.
- **FR-005**: Cada cambio del ajuste MUST quedar en la bitácora con el valor anterior, el nuevo y quién lo cambió.
- **FR-006**: Una sola regla MUST decidir el estado del cierre a partir del modo y la asistencia de quien abrió; la hoja de cierre, la consulta de asistencia de la caja (pantalla y agente) y el cierre MUST usarla.
- **FR-007**: En «avisar», con la regla aplicando (asistencia del negocio encendida, quien abrió con «Lleva asistencia» y con entrada abierta), el cierre MUST proceder sin motivo ni permiso de cierre autorizado.
- **FR-008**: En «avisar», la hoja y la consulta MUST seguir diciendo que quien abrió no ha marcado su salida, como aviso que no bloquea, con pasos propios de ese modo (FR-013).
- **FR-009**: En «avisar», el cierre MUST NOT modificar la entrada de quien abrió (ni hora de salida ni «sin salida»).
- **FR-010**: En «avisar», un cierre con la regla aplicando MUST escribir un evento propio en la bitácora, en la misma transacción del cierre, con actor = quien cerró, sujeto = quien abrió, la entrada abierta, su antigüedad y, si llegó, el motivo que mandó el cliente.
- **FR-011**: En «avisar», un cierre sin la regla aplicando MUST NOT escribir el evento de aviso.
- **FR-012**: En «bloquear», el cierre MUST comportarse como hoy: rechazo con el porqué y los pasos, y cierre autorizado con permiso y motivo que deja la entrada «sin salida» y su evento.
- **FR-013**: Los textos del porqué y de los pasos MUST ajustarse a cada modo; en «avisar» no se nombran autorizadores ni se pide esperar la salida.
- **FR-014**: La consulta de asistencia de la caja MUST decir en qué modo está la empresa y si hay aviso, para que la pantalla y el agente no lo deduzcan.
- **FR-015**: Abrir caja MUST NOT cambiar.
- **FR-016**: El ajuste MUST respetar el aislamiento entre empresas: una empresa no lee ni cambia el de otra.
- **FR-017**: La regla nueva MUST quedar escrita en la documentación de caja y cobro.

### Key Entities

- **Ajuste de cierre por asistencia** (de la empresa): «avisar» o «bloquear»; vive con los demás ajustes de caja de la empresa (junto a la tolerancia de diferencia).
- **Evento de cierre con aviso** (bitácora): quién cerró, quién abrió (sujeto), qué turno, qué entrada seguía abierta y desde cuándo.
- **Evento de cambio de ajuste** (bitácora): valor anterior y nuevo.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: En una empresa en «avisar», el 100% de los cierres en que quien abrió no marcó su salida se completan sin pedir motivo, permiso ni PIN de otra persona.
- **SC-002**: En esos cierres, la entrada de quien abrió queda sin cambio (0 entradas marcadas «sin salida» por el cierre) y hay exactamente un evento de aviso por cierre.
- **SC-003**: En una empresa en «bloquear», el comportamiento del cierre es idéntico al de hoy: las pruebas existentes del cierre con asistencia pasan sin cambiar lo que verifican.
- **SC-004**: Todas las empresas existentes quedan en «avisar» al subir, y el turno que siga abierto esperando la salida de quien abrió se puede cerrar sin motivo.
- **SC-005**: Quien configura la caja cambia el ajuste en un solo paso desde los ajustes de caja.

## Assumptions

- El permiso para cambiar el ajuste es el de configurar la caja que ya existe (el mismo de la tolerancia de diferencia).
- El ajuste vive con la tolerancia de diferencia, en los ajustes de caja de la pantalla de Caja.
- El motivo que un cliente viejo mande en «avisar» se guarda en el evento del aviso; no se valida su largo como en el cierre autorizado, solo se recorta a 200 caracteres.
- Fuera de alcance (otras peticiones del mismo buzón, sin decisión del dueño en este encargo): marcar entrada y salida por el agente con PIN, y corregir asistencia por el agente.
