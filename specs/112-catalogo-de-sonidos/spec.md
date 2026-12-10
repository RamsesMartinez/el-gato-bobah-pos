# Feature Specification: Catálogo de sonidos para el aviso de pedido entrante

**Feature Branch**: `112-catalogo-de-sonidos`

**Created**: 2026-12-10

**Status**: Draft

**Input**: Issue #450. Pedido del dueño (2026-12-10): «un catálogo de varios sonidos para las
plataformas, uno base y otro por plataforma, así podrán elegir las tiendas el tipo de notificación y
el tiempo de diferencia entre repeticiones y volumen».

## Contexto: lo que ya existe

La spec 093 dejó la alarma de pedido entrante: mientras haya al menos un pedido por aceptar, la
tableta repite un timbre (dos pitidos agudos y una pausa, en un ciclo de 2 segundos) en cualquier
pantalla, sin tiempo límite, y varios pendientes suenan como una sola alarma. La spec 107 lo fijó al
volumen máximo, sin control. Su FR-013 ya pedía que el tono pudiera cambiarse sin tocar la lógica de
la alarma; esta feature es ese cambio, y agrega lo que el dueño pidió: elegir el sonido, uno por
plataforma, cada cuánto se repite y a qué volumen.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Elegir el sonido del aviso, escuchándolo antes (Priority: P1)

Quien configura el negocio entra a Ajustes, ve el sonido con que hoy avisa un pedido entrante y una
lista de varios sonidos. Toca «Escuchar» en cualquiera para oírlo antes de decidir, elige uno y queda
guardado para todas las tabletas de la empresa. El siguiente pedido que entra suena con el elegido.

**Why this priority**: es el pedido central. Un timbre que molesta o que se confunde con otro aparato
de la cocina es un timbre que se ignora.

**Independent Test**: con permiso de configurar el negocio, escuchar dos sonidos, elegir uno distinto
al de hoy y dejar un pedido pendiente: la tableta suena con el elegido.

**Acceptance Scenarios**:

1. **Given** una empresa que nunca configuró nada, **When** se abre la sección de sonidos, **Then**
   el sonido base es el timbre de hoy, cada plataforma dice «Igual que el base», se repite cada 2 s y
   el volumen está al máximo.
2. **Given** la sección abierta, **When** se toca «Escuchar» en un sonido, **Then** suena una vez a
   ese volumen, sin cambiar lo guardado.
3. **Given** un sonido elegido y guardado, **When** entra un pedido por aceptar, **Then** la tableta
   repite ese sonido en vez del timbre.
4. **Given** una persona sin permiso de configurar el negocio, **When** navega, **Then** no ve la
   sección, y si la pide al servidor, éste la rechaza.

---

### User Story 2 - Un sonido distinto por plataforma (Priority: P1)

Quien configura el negocio asigna a Uber Eats, DiDi Food y Rappi un sonido cada una, o deja alguna
«Igual que el base». En el mostrador, quien oye el aviso sabe de qué aplicación es el pedido sin ver
la pantalla.

**Why this priority**: es la otra mitad del pedido del dueño («uno base y otro por plataforma»).

**Independent Test**: asignar un sonido a una plataforma y dejar un pedido pendiente de ella: suena
el suyo; dejar uno de otra plataforma «Igual que el base»: suena el base.

**Acceptance Scenarios**:

1. **Given** Uber Eats con sonido propio, **When** solo hay pendientes de Uber Eats, **Then** suena el
   de Uber Eats.
2. **Given** Rappi «Igual que el base», **When** solo hay pendientes de Rappi, **Then** suena el base.
3. **Given** pendientes de dos plataformas cuyos sonidos son distintos, **When** suena la alarma,
   **Then** suena el sonido base, una sola vez por ciclo (nunca dos sonidos encimados).
4. **Given** pendientes de dos plataformas que tienen el mismo sonido, **When** suena la alarma,
   **Then** suena ese sonido.
5. **Given** sonaba el de Uber Eats y llega uno de DiDi con otro sonido, **When** la tableta se entera,
   **Then** cambia al base sin dejar de sonar; al aceptar el de DiDi, vuelve al de Uber Eats.

---

### User Story 3 - Cada cuánto se repite y a qué volumen (Priority: P2)

Quien configura el negocio elige cada cuánto se repite el sonido (más espaciado en un local
tranquilo, seguido en uno ruidoso) y el volumen. Nunca puede dejarlo mudo, y si lo bajó, la sección
lo dice a la vista.

**Why this priority**: lo pidió el dueño, pero el valor por omisión de hoy ya funciona; ajustarlo es
afinar.

**Independent Test**: elegir «cada 10 s» y un volumen bajo, dejar un pedido pendiente y medir que el
sonido se repite cada 10 s y suena más bajo.

**Acceptance Scenarios**:

1. **Given** «cada 10 s» guardado, **When** hay un pedido pendiente, **Then** el sonido empieza al
   instante y se repite cada 10 s mientras siga pendiente.
2. **Given** la lista de volúmenes, **When** se busca uno más bajo que el mínimo, **Then** no existe:
   el más bajo se oye.
3. **Given** un volumen por debajo del máximo guardado, **When** se abre la sección, **Then** se ve
   que el aviso no está al máximo.
4. **Given** un intervalo o volumen fuera de la lista enviado directo al servidor, **When** se guarda,
   **Then** se rechaza y no cambia nada.

---

### Edge Cases

- **El valor por omisión cambia el sonido de hoy**: ninguna empresa debe notar cambio al subir. Sin
  configurar, el aviso suena igual que antes de esta feature (mismo tono, mismo ciclo, mismo volumen).
- **Cambiar el sonido mientras suena**: la tableta que ya está sonando toma el nuevo ajuste en cuanto
  se entera (a más tardar en el siguiente sondeo de pendientes), sin quedarse callada en el cambio ni
  sonar dos veces encimado.
- **Escuchar mientras suena la alarma**: la prueba suena una vez y la alarma sigue; no se apaga la
  alarma por probar un sonido.
- **El navegador aún no deja sonar** (sin toque desde que cargó): «Escuchar» es un toque, así que
  destraba y suena; si el navegador lo impide de todos modos, no finge que sonó.
- **Una plataforma nueva o inactiva**: una plataforma sin sonido propio suena con el base. Una
  plataforma inactiva o sin tienda conectada no se ofrece para configurar.
- **Un sonido que deja de existir en el catálogo** (se retira en una versión futura): lo guardado que
  ya no existe suena como el timbre de hoy, nunca en silencio.
- **Sin red**: la alarma de un pedido ya conocido sigue sonando con el último ajuste que la tableta
  conoció (FR-021 de la spec 093); un ajuste que no se pudo leer nunca deja la alarma muda: suena el
  timbre por omisión.
- **Dos personas guardan a la vez**: gana la última; no hay estado intermedio mezclado.
- **Peso para la tableta**: los sonidos no agregan descargas que la tableta tenga que hacer antes de
  poder sonar.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: El sistema MUST ofrecer un catálogo de al menos 5 sonidos para el aviso de pedido
  entrante, cada uno con un nombre que entienda quien opera, e incluir el timbre de hoy como uno de
  ellos.
- **FR-002**: Cada empresa MUST poder elegir un sonido base y, para cada plataforma de reparto activa
  de la empresa con al menos una tienda conectada (las únicas que traen pedidos por aceptar), un sonido propio o «Igual que el base».
- **FR-003**: Cada empresa MUST poder elegir cada cuánto se repite el sonido, de una lista cerrada:
  2, 3, 5, 10 y 15 segundos. Nada por debajo de 2 s (los sonidos se encimarían) ni por encima de 15 s
  (un pedido podría pasar inadvertido entre repeticiones).
- **FR-004**: Cada empresa MUST poder elegir el volumen de una lista cerrada: 100 % (máximo), 75 %,
  50 % y 25 %. No existe una opción de silencio; el mínimo es 25 %.
- **FR-005**: Sin configuración, el aviso MUST sonar exactamente como antes de esta feature: el timbre
  de hoy, ciclo de 2 s, volumen máximo, en todas las plataformas.
- **FR-006**: El ajuste MUST guardarse por empresa y aplicar en todas sus tabletas.
- **FR-007**: Con pendientes de una sola plataforma (o de varias con el mismo sonido), MUST sonar el
  de esa plataforma (o el base si dice «Igual que el base»). Con pendientes cuyos sonidos difieren,
  MUST sonar el base. Siempre un solo sonido a la vez (FR-011 de la spec 093).
- **FR-008**: La pantalla de configuración MUST permitir escuchar cada sonido, una vez, al volumen
  elegido en pantalla, antes de guardar.
- **FR-009**: Configurar MUST exigir el permiso de configurar el negocio, en el servidor; la pantalla
  solo lo refleja. Leer el ajuste para hacer sonar la alarma MUST estar disponible a quien puede
  aceptar pedidos entrantes.
- **FR-010**: El servidor MUST rechazar un sonido, intervalo o volumen fuera del catálogo, y una
  plataforma que no sea de la empresa, sin guardar nada.
- **FR-011**: Cuando el volumen guardado está por debajo del máximo, la sección MUST decirlo a la
  vista.
- **FR-012**: Una tableta que ya está sonando MUST tomar un ajuste nuevo sin recargar, a más tardar en
  el siguiente sondeo de pendientes (15 s).
- **FR-013**: Los sonidos MUST ser propios del producto o de licencia libre, nunca tomados de una
  plataforma; su origen y licencia quedan escritos en el repositorio junto a ellos.
- **FR-014**: Los sonidos MUST NOT agregar descargas que la tableta tenga que hacer para poder sonar.
- **FR-015**: Cambiar el ajuste MUST quedar en la bitácora de auditoría (quién, cuándo, qué cambió),
  como el resto de los ajustes del negocio.

### Decisiones tomadas (pedidas por el encargo)

- **Por empresa, no por sucursal ni por tableta.** El dueño dijo «podrán elegir las tiendas»: la
  decisión es del negocio, y un pedido de plataforma suena en todas sus tabletas. Por tableta se
  perdería al limpiar el navegador y cada tableta sonaría distinto sin que nadie lo decidiera. Por
  sucursal se puede agregar después **al mismo costo** (principio VIII): un ajuste por sucursal que,
  vacío, cae al de la empresa; no hay un hecho que hoy se deje de registrar ni un dato que después
  haya que partir. Por eso no se construye hoy.
- **Dos plataformas a la vez → el base.** El sonido por plataforma sirve para saber de qué aplicación
  es el pedido sin mirar; con dos distintas pendientes, cualquiera de los dos mentiría a medias.
  El base dice «hay pedidos» y la franja dice cuáles. Alternar los dos sonidos se descartó: suena a
  dos alarmas y rompe «una sola alarma» de la spec 093.
- **Límites**: intervalo de 2 a 15 s y volumen de 25 % a 100 %, en listas cerradas. No hay silencio
  ni «apagar el aviso»: callar la alarma sin atender el pedido es justo lo que la spec 093 quiso
  impedir. El volumen del aparato sigue siendo cosa del aparato; este ajuste es relativo a él.

### Key Entities

- **Sonido**: elemento del catálogo; un identificador estable y un nombre para quien opera. Vive en
  el producto, no en la base: la empresa solo guarda cuál eligió.
- **Ajuste de aviso de la empresa**: sonido base, intervalo de repetición y volumen.
- **Sonido de la plataforma**: por cada plataforma de reparto de la empresa, un sonido o ninguno
  (= el base).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Una empresa que no configura nada oye el mismo aviso que antes: mismo tono, mismo ciclo
  de 2 s, mismo volumen (comparado muestra por muestra con el de hoy).
- **SC-002**: Quien configura elige y escucha un sonido para el base y para cada plataforma en menos
  de 1 minuto, a 1024×600, sin ayuda.
- **SC-003**: Con pendientes de una sola plataforma con sonido propio, el 100 % de los ciclos suena
  con el sonido de esa plataforma.
- **SC-004**: Ningún ajuste posible deja el aviso inaudible: el volumen mínimo es 25 % y el intervalo
  máximo 15 s.
- **SC-005**: Los sonidos agregan 0 descargas de audio a la tableta.

## Assumptions

- Las plataformas configurables son las plataformas de reparto activas de la empresa con al menos una
  tienda conectada (hoy Uber Eats, DiDi Food, Rappi; «Propio» no trae pedidos por aceptar); una que
  la empresa conecte después aparece sola con «Igual que el base».
- El pedido del menú público (#328) aún no existe; cuando llegue, suena con el base.
- Leer el ajuste no es un dato sensible; lo puede leer cualquier sesión que oiga la alarma.
- No se agrega un permiso nuevo: configurar el aviso es configurar el negocio.
