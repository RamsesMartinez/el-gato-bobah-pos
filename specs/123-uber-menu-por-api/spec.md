# Feature Specification: Menú de Uber Eats desde el POS

**Feature Branch**: `123-uber-menu-por-api`

**Created**: 2026-12-31

**Status**: Draft

**Input**: Subir y actualizar el menú de una tienda de Uber Eats desde el POS, y agotar o reactivar un
platillo sin resubir el menú. Decidido por el dueño el 2026-12-10 (constitución 1.34.0).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Elegir quién maneja el menú de cada tienda (Priority: P1)

Quien configura las plataformas elige, por tienda de Uber Eats, quién maneja su menú: Uber Eats (como
hoy) o el POS.

**Why this priority**: es el candado de todo lo demás. Sin elegir el POS, nada de lo nuevo puede tocar
la tienda.

**Independent Test**: con una tienda recién actualizada, comprobar que dice Uber Eats y que ninguna
acción del POS cambia su menú; pasarla al POS y ver que aparecen las acciones.

**Acceptance Scenarios**:

1. **Given** una tienda que ya estaba conectada, **When** se instala esta versión, **Then** su menú lo
   sigue manejando Uber Eats y todo funciona igual que antes.
2. **Given** una tienda a cargo del POS con cambios sin subir y platillos agotados por el POS, **When**
   se regresa a Uber Eats y se confirma, **Then** los cambios sin subir se descartan, lo agotado por el
   POS se reactiva y el menú publicado queda igual.
3. **Given** una persona sin permiso de configurar plataformas, **When** intenta cambiarlo, **Then** el
   sistema lo rechaza.

---

### User Story 2 - Preparar cambios y subirlos (Priority: P1)

Quien configura las plataformas cambia precios, agrega productos del catálogo y quita platillos. Nada
llega a Uber Eats hasta que revisa la lista de cambios y confirma.

**Why this priority**: es el pedido principal del dueño.

**Independent Test**: en una tienda a cargo del POS, cambiar un precio, agregar un producto y quitar un
platillo; revisar, confirmar, y comprobar que el menú publicado trae esos tres cambios y ninguno más.

**Acceptance Scenarios**:

1. **Given** una tienda a cargo del POS, **When** se cambia el precio de un platillo, **Then** queda
   como cambio por subir, sigue ahí al recargar o en otra tableta, y Uber Eats todavía no cambia.
2. **Given** cambios por subir, **When** se abre la revisión, **Then** se ve cada precio de antes y
   después, lo que entra y lo que sale, contra el menú publicado en ese momento.
3. **Given** la revisión abierta, **When** se confirma, **Then** se guarda el menú publicado, se sube
   el nuevo, los cambios dejan de estar pendientes y los precios de la tienda en el POS son los
   publicados.
4. **Given** la revisión abierta, **When** el menú de Uber Eats cambió por otro lado antes de
   confirmar, **Then** no se sube nada y se muestra la revisión actualizada.
5. **Given** un menú con horarios, fotos, grupos de opciones y datos que el POS no conoce, **When** se
   sube un cambio de precio, **Then** todo lo demás queda idéntico, incluidos los identificadores.
6. **Given** un producto del catálogo con opciones, **When** se agrega y se sube, **Then** aparece en
   su categoría con su foto, descripción, opciones y precio, y queda emparejado sin hacer nada más.

---

### User Story 3 - Lo que se acabó se agota solo en Uber Eats (Priority: P1)

Cuando alguien reporta «Se acabó», los platillos y extras de las tiendas a cargo del POS que dependen
de eso se agotan solos, y se reactivan solos cuando vuelve a haber. Lo que no lleva existencia se agota
y se reactiva desde la misma pantalla.

**Why this priority**: evita aceptar pedidos que no se pueden preparar, sin pedirle a quien vende una
segunda decisión.

**Independent Test**: reportar «Se acabó» de un producto emparejado y ver el platillo agotado en Uber
Eats; deshacer y verlo disponible, sin que cambie nada más del menú.

**Acceptance Scenarios**:

1. **Given** un producto emparejado en una tienda a cargo del POS, **When** se reporta que se acabó,
   **Then** sus platillos quedan agotados en Uber Eats sin otro toque.
2. **Given** ese platillo agotado, **When** entra existencia, se atiende el aviso o se deshace el
   reporte, **Then** se reactiva solo.
3. **Given** un insumo reportado, **When** la receta base de un producto o de un extra lo usa, **Then**
   se agotan sus platillos y extras emparejados.
4. **Given** un platillo publicado cuyo producto no lleva existencia, **When** quien vende lo busca en
   «Se acabó» y lo toca, **Then** se agota en las tiendas a cargo del POS, y se reactiva desde ahí.
5. **Given** un platillo que alguien agotó directamente en Uber Eats, **When** no hay reporte en el
   POS, **Then** el POS no lo reactiva.
6. **Given** una tienda a cargo de Uber Eats, **When** se reporta «Se acabó», **Then** su menú no cambia.

---

### User Story 4 - Volver al menú anterior (Priority: P2)

Si una subida salió mal, quien configura las plataformas vuelve a publicar el menú que había antes.

**Why this priority**: es la red de seguridad de algo que Uber Eats no deshace.

**Independent Test**: subir un cambio, restaurar el menú anterior y comparar con el original.

**Acceptance Scenarios**:

1. **Given** una subida hecha, **When** se elige restaurar el menú anterior, **Then** se ve qué cambia
   y se pide confirmación, igual que en una subida.
2. **Given** una restauración confirmada, **When** termina, **Then** el menú publicado es el guardado
   (salvo lo que hoy esté agotado por el POS, que sigue agotado) y queda guardado también el que había.

### Edge Cases

- **Menú de Uber Eats vacío**: se puede agregar y subir; se crea un menú disponible todo el día.
- **Quitar todo**: una subida que dejaría la tienda sin ningún platillo se rechaza.
- **Producto sin foto o descripción**: se sube sin ella. **Sin precio** (cero): no se puede agregar.
- **Platillo sin pareja**: se le puede cambiar el precio y quitar; no se agota solo porque no se sabe
  de qué producto es, pero sí a mano desde «Se acabó».
- **Un producto con varios platillos**: cada platillo conserva su propio precio; al acabarse el producto
  se agotan todos.
- **Una opción en varios grupos**: es un solo artículo; su precio y su agotado valen en todos.
- **Precios especiales por grupo o por contexto** que ya traía el artículo: se conservan y la revisión
  no los cuenta como cambio.
- **Dos personas suben a la vez**: pasa una; la otra recibe el aviso de que hay una subida en curso.
- **Dos tiendas**: cambios, subidas, respaldos y agotados son de cada una; el «Se acabó» vale para las
  tiendas de la sucursal donde se reportó.
- **Dos empresas**: ninguna ve ni toca lo de la otra.
- **Desconectar una tienda a cargo del POS**: primero se regresa su menú a Uber Eats, para no dejar
  platillos agotados sin quién los reactive. **Desconectada**: no se sube ni se agota; sus respaldos
  siguen, y por eso una tienda con respaldos no se quita del POS.
- **El sistema se cae a media subida**: queda «sin confirmar», con el menú anterior guardado. Al revisar o
  subir otra vez, el sistema la comprueba solo leyendo el menú y sigue.
- **Uber Eats rechaza la subida**: los cambios siguen pendientes y se dice que Uber Eats no la aceptó.
- **Se acabó algo mientras se revisa**: el agotado no cuenta como cambio de menú ni invalida la revisión.
- **Un producto agregado se inactivó antes de subir**: sale de la lista y la revisión lo dice.
- **Un platillo que ya no existe en Uber Eats** con un cambio pendiente: el cambio se descarta y la
  revisión lo dice.

## Requirements *(mandatory)*

### Functional Requirements

**Quién maneja el menú**

- **FR-001**: Cada tienda de Uber Eats MUST tener un responsable de su menú, Uber Eats o el POS, y el
  valor por omisión MUST ser Uber Eats, también para las tiendas ya conectadas.
- **FR-002**: Solo quien tiene permiso de configurar plataformas MUST poder cambiarlo; el cambio queda
  en la bitácora.
- **FR-003**: Con Uber Eats a cargo, el sistema MUST rechazar toda escritura del menú de esa tienda, en
  el servidor y no solo en la pantalla.
- **FR-004**: Al regresar una tienda a Uber Eats, el sistema MUST pedir confirmación diciendo cuántos
  cambios se descartan, descartarlos y reactivar lo que el POS agotó.
- **FR-005**: Donde se ve un precio de la tienda, la pantalla MUST decir quién lo pone y de cuándo es.

**Preparar cambios**

- **FR-006**: Con el POS a cargo, el sistema MUST permitir cambiar el precio de un platillo o extra
  publicado, agregar un producto activo del catálogo y quitar un platillo publicado, como cambios por
  subir que no llegan a Uber Eats.
- **FR-007**: Los cambios por subir MUST guardarse en el servidor, verse en cualquier tableta y poder
  descartarse uno por uno.
- **FR-008**: El precio propuesto al agregar un producto o una opción MUST ser el que el POS ya usa
  para esa plataforma, y el del producto se MUST poder cambiar antes de subir.
- **FR-009**: Un precio inválido (vacío, negativo, con más de dos decimales, fuera de tope, o cero en
  un platillo) MUST rechazarse.

**Subir**

- **FR-010**: Antes de cada subida, el sistema MUST leer el menú publicado en ese momento y mostrar los
  cambios contra él: precios de antes y después, lo que entra y lo que sale.
- **FR-011**: La subida MUST exigir una confirmación de una persona con permiso de configurar
  plataformas.
- **FR-012**: Si el menú publicado o los cambios por subir ya no son los revisados, el sistema MUST NOT
  subir y MUST pedir revisar de nuevo.
- **FR-013**: El menú vigente MUST quedar guardado completo antes de enviar el nuevo; si no se pudo
  guardar, no se envía.
- **FR-014**: Lo que no está en la lista de cambios MUST conservarse idéntico, incluidos los
  identificadores y los datos que el POS no interpreta.
- **FR-015**: Lo agregado MUST llevar un identificador estable derivado del registro del POS, y quedar
  emparejado al subirse.
- **FR-016**: Al quitar un platillo, sus opciones y grupos que nadie más usa MUST salir también; su
  emparejamiento MUST conservarse.
- **FR-017**: Tras una subida confirmada, los precios por producto y tienda en el POS MUST ser los
  publicados y las tabletas MUST enterarse.
- **FR-018**: El sistema MUST impedir dos subidas simultáneas a la misma tienda.
- **FR-019**: Si Uber Eats no contesta o el sistema se cae, la subida MUST quedar «sin confirmar» y el
  sistema MUST comprobarla leyendo el menú antes de permitir otra.
- **FR-020**: Una subida que deje la tienda sin platillos MUST rechazarse.

**Restaurar**

- **FR-021**: El sistema MUST conservar el menú anterior de cada subida y mostrar la lista con fecha,
  persona y resultado.
- **FR-022**: Restaurar MUST seguir los mismos pasos que subir: leer, mostrar qué cambia, confirmar,
  guardar el vigente y enviar.

**Agotado**

- **FR-023**: En las tiendas a cargo del POS y activas, un «Se acabó» reportado por una persona sobre un
  producto MUST agotar todos sus platillos y extras emparejados de las tiendas de esa sucursal, sin otra
  acción.
- **FR-024**: Un «Se acabó» de un insumo MUST agotar los platillos y extras emparejados cuya receta base
  lo consume.
- **FR-025**: Un producto agotado en el mostrador por la regla de no vender sin existencia MUST quedar
  agotado también en esas tiendas.
- **FR-026**: Cuando deja de cumplirse la causa, el sistema MUST reactivar lo que él mismo agotó, y
  MUST NOT reactivar lo que se agotó directamente en Uber Eats.
- **FR-027**: Quien puede reportar «Se acabó» MUST poder agotar y reactivar, desde esa pantalla, un
  platillo publicado en las tiendas a cargo del POS de la sucursal donde está, aunque su producto no
  lleve existencia.
- **FR-028**: Agotar y reactivar MUST NOT resubir el menú ni cambiar ningún otro dato del artículo.
- **FR-029**: Un agotado o reactivado que Uber Eats no confirma MUST reintentarse, y si se rinde MUST
  avisarse a soporte por el canal de avisos de error que ya existe; quien opera no recibe la falla.
- **FR-030**: Una subida o restauración MUST conservar lo agotado por el POS en ese momento.

**Seguridad**

- **FR-031**: El cliente de Uber Eats MUST abrir solo las dos rutas exactas de esta función, cada una
  con su método, y cada una con su prueba de lo que sigue cerrado.
- **FR-032**: Cambiar responsable, subir y restaurar MUST quedar en la bitácora con la persona.
- **FR-033**: Todo dato nuevo MUST estar aislado por empresa.

### Key Entities

- **Responsable del menú**: atributo de la tienda conectada: Uber Eats o el POS.
- **Cambio por subir**: de una tienda; precio nuevo de un artículo publicado, producto que entra o
  platillo que sale; quién lo preparó y cuándo.
- **Subida**: de una tienda; el menú que había, el que se envió, persona, fecha, resultado (en curso,
  subida, rechazada, sin confirmar) y, si es restauración, de cuál.
- **Agotado en plataforma**: de un artículo publicado en una tienda; si alguien lo agotó a mano, lo
  último que Uber Eats confirmó y los reintentos.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Al instalar, el 100 % de las tiendas sigue igual: cero escrituras de menú sin que alguien
  haya puesto la tienda a cargo del POS.
- **SC-002**: Cambiar un precio y subirlo toma 6 toques o menos sin contar los números, y menos de un
  minuto.
- **SC-003**: Tras subir un cambio, comparar el menú de antes y después muestra solo lo revisado: cero
  diferencias inesperadas.
- **SC-004**: Un «Se acabó» se refleja en Uber Eats en menos de 30 segundos con cero toques extra, y su
  reactivación igual.
- **SC-005**: Restaurar deja el menú idéntico al guardado.
- **SC-006**: Una persona sin contexto cambia un precio y lo sube, y agota un platillo, sin ayuda.

## Assumptions

- «Volver a haber» es lo que ya cierra el aviso de «Se acabó» hoy (entrada de existencia, atenderlo o
  deshacerlo); esta función no cambia esas reglas.
- El producto que se agrega toma nombre, foto y descripción del catálogo en ese momento. Actualizar
  después esos datos queda fuera: se quita y se vuelve a agregar, o se edita en Uber Eats.
- Se sube el menú de entrega a domicilio, que es el único que hoy lee el POS.
- Fuera de alcance: DiDi y Rappi, horarios, nombres por plataforma, promociones, subidas automáticas o
  programadas, y editar grupos de opciones de platillos creados en Uber Eats.
- La función se comprueba contra un Uber Eats simulado y contra la tienda de prueba; nunca contra la
  tienda real.
