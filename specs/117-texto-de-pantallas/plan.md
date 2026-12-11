# Implementation Plan: Quitar el exceso de texto de las pantallas

**Branch**: `117-texto-de-pantallas` | **Date**: 2026-12-11 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/117-texto-de-pantallas/spec.md`

## Summary

Aplicar la regla nueva de la constitución (1.33.0, *Cada control lleva su nombre y nada más*) a
las pantallas existentes. El recorrido a 1024×600 ya se hizo (capturas en
`web/test-results/recorrido-117/`, fuera del repo) y su resultado está abajo, por pantalla. Este
PR corrige **Plataformas completa** y las dos pantallas con más texto sobrante del resto,
**Impresión** y **Negocio**. Todo lo demás del recorrido queda listado en el issue #466 con
pantalla, texto y propuesta.

Enfoque: solo texto y su presentación. Se quita, se acorta o se mueve detrás del ícono de info.
Ningún control cambia de lugar ni de comportamiento.

## Technical Context

**Language/Version**: TypeScript 5 · React 19

**Primary Dependencies**: Chakra UI v3 (componentes del tema), `InfoButton` existente

**Storage**: N/A — no toca el esquema ni el servidor

**Testing**: vitest + Testing Library (unitarios de cada pantalla); recorrido con Playwright a 1024×600 contra el `make start` del worktree

**Target Platform**: navegador del equipo de mostrador (presupuesto de la constitución 1280×854; el recorrido se hizo a 1024×600, más estricto)

**Project Type**: web (solo `web/`)

**Performance Goals**: N/A

**Constraints**: controles de 44 px; un solo estilo; texto para quien opera; identificadores nuevos en inglés

**Scale/Scope**: ~12 pantallas y hojas de Plataformas, Impresión y 9 secciones de Negocio

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | Solo `web/`. Ningún cambio en `httpapi`, `app`, `domain` ni `store`. |
| III. Dinero | No se toca ninguna cifra ni cómo se calcula. |
| IV. Test-first | Cada pantalla cambiada lleva un test que falla antes: «el control no tiene subtítulo», «a lo más un aviso», «la ayuda está detrás del (i)». Los tests que buscan textos viejos se actualizan. |
| V. Seguridad | Sin cambios de permisos: «Solo quien administra…» se conserva cuando es el aviso que aplica. |
| VI. YAGNI | Un solo componente nuevo, `LabelWithInfo` (título + `InfoButton` + texto desplegable), porque el mismo patrón se repite en ~17 renglones; sin variantes ni opciones. |
| VII. Idioma | `LabelWithInfo` en inglés; los textos en español. |
| VIII. Puertas | No toca el esquema: no aplica la pregunta de reversibilidad. |
| Restricciones · precio de plataforma | «Lo pone {plataforma} · fecha» en los precios de tienda **se conserva**: la constitución exige que sea explícito donde se ve el precio. |
| Restricciones · texto de la interfaz | Es la regla que esta feature aplica. |
| Un solo estilo | `LabelWithInfo` usa `InfoButton` y los tokens del tema; no inventa estilo. |
| Toda migración tolera la versión anterior | No hay migración. |

Sin violaciones.

## Pantallas y maquetas

Sin pantallas nuevas ni cambio de disposición: en cada pantalla solo desaparece texto o pasa detrás
del (i), y los controles se quedan donde están. Lo único que crece es el renglón del título donde
entra un (i): de ~24 a 44 px, a cambio del subtítulo de uno a tres renglones que se va. Por la regla del encargo («maquetas solo donde cambia
la disposición») no hay maquetas.

Quedan **fuera** de este PR, a propósito, las propuestas del recorrido que sí reacomodan controles
(poner «Pausar 15 min»… en cada botón en vez del rótulo «Pausar por»; juntar en una fila los dos
botones de Conteo; quitar la descripción del mosaico de producto en Vender). Van a #466 marcadas
«cambia la disposición: lleva maqueta».

## Qué cambia, por pantalla

Leyenda: **Q** quitar · **A** acortar · **I** mover detrás del (i).

### Plataformas

| Pantalla | Archivo | Texto | Acción |
|---|---|---|---|
| Hoja «En Uber Eats» | `features/plataformas/IntegracionDeTienda.tsx` | «Consultado a Uber a las …» bajo el título | Q |
| | | «Los pedidos de Uber entran al POS» / «Apagado: los pedidos llegan solo a la tableta de Uber» | Q (el interruptor ya dice encendido o apagado) |
| | | «Uber avisa al POS dónde va el repartidor» / «Apagados: el POS le pregunta a Uber cada minuto» | I («Avisos de entrega» con (i): «Uber avisa al POS dónde va el repartidor.») |
| | | Avisos apilados: aceptar primero en la tableta de Uber · lo recibe otro sistema · solo quien administra | A lo más uno, en una línea, por prioridad: sin permiso › otro sistema › aceptar primero (un interruptor deshabilitado no dice por qué) |
| | | Confirmar apagar: «¿Dejar de recibir pedidos de Uber en el POS?» + dos frases | A título «¿Dejar de recibir pedidos en el POS?», descripción «Llegan solo a la tableta de Uber. La tienda sigue conectada.» |
| Bloque de tienda (hoja de Pedidos y tarjeta de Resumen) | `shared/tienda-plataforma/BloqueDeTienda.tsx`, `textos.ts` | «Abierta: recibe pedidos» | A «Abierta» |
| | | «Uber Eats no permite reabrir por ahora porque detectó una falla al recibir pedidos. Intenta en unos minutos.» | A «Uber Eats no deja reabrir por ahora. Intenta en unos minutos.» |
| Resumen | `features/plataformas/ResumenPage.tsx` | Título «En Uber Eats» del recuadro de estado | Q (la pestaña ya es Uber Eats) |
| | | «{X} se lleva a mano. Sus precios se capturan en Menú y precios.» | A «{X} se lleva a mano» (el botón «Menú y precios» dice la acción) |
| Conexión | `features/plataformas/ConexionPage.tsx` | «{X} se lleva a mano: sus precios se capturan en Menú y precios.» | A «{X} se lleva a mano» |
| | `features/plataformas/conexion.tsx` | «Después de conectarla, autoriza la tienda en DiDi desde «Tus tiendas».» | Q (la fila ya dice «Falta autorizar en DiDi») |
| | | «La llave actual sigue sirviendo hasta que retires la anterior.» (al editar) | I |
| Menú y precios › Diferencias | `features/plataformas/MenuDePlataformaPage.tsx` | «La mayoría de estos no son errores: …» al abrir «Solo en un lado» | I junto a «Solo en un lado» |
| Menú y precios › Precios | `features/plataformas/MenuYPreciosPage.tsx` | Título «Precios de {tienda}» bajo el selector «Precios de la tienda» | Q |
| | | «Se copian al leer el menú de la tienda.» tras «Todavía no hay precios copiados…» | Q |
| Liquidaciones | `shared/LiquidacionSheet.tsx` | «Copia los importes tal como vienen en el documento de pago.» bajo el título | Q |
| Regreso de Uber | `features/plataformas/RegresoDeUberPage.tsx` | Párrafo de dos frases al quedar conectada | A «Falta emparejar su menú y encender «Recibir pedidos en el POS» en Conexión › En Uber Eats.» |
| | | Confirmar: «Se liga a la sucursal {x}. Los pedidos … cuando enciendas …» | A «Se liga a la sucursal {x}.» |
| Emparejar | `features/admin/EmparejarPage.tsx` | «Al confirmar pasa sola a la siguiente.» | Q |
| Pedidos por aceptar | `shared/entrantes/ColumnaPorAceptar.tsx` | Aviso «Pedido … aceptado» + «Ya está en cocina.» | Q la segunda línea |

Se conservan, aunque son texto, porque cambian lo que se puede hacer: errores de Uber y de
conexión, «hay N pedidos por aceptar antes de desconectar», «solo quien administra…», «Abre sola en
su horario» / «Solo Uber Eats puede reabrirla» (dicen por qué no hay botón de reabrir), «Actualizado
{hora}» en el estado de la tienda (con la red caída es la única pista de que el dato es viejo), «Lo pone
{plataforma}» en los precios, y la descripción de las confirmaciones destructivas.

### Impresión — `features/admin/PrintSettingsPage.tsx`

| Texto | Acción |
|---|---|
| «Qué sale en el ticket de venta y cuándo se imprime.» bajo el título | Q |
| Logo: «PNG o JPEG, hasta 256 KB. La impresora es en blanco y negro…» | I |
| Encabezado y pie: «Cada renglón del ticket cabe en unos 32 caracteres…» | I |
| Imprimir al cerrar la venta: «El ticket sale solo al cobrar. Requiere…» | Q (el (?) de «cómo configurarlo» se queda, a 44 px: hoy mide ~20) |
| Imprimir adicionales sin costo: «Los que sí cuestan siempre salen…» | I |
| Imprimir comanda para cocina: «Al mandar un pedido sale un papel sin precios…» | I |
| Bloqueo de la pantalla: «La tableta se bloquea sola tras un rato…» | I |
| Bloqueo apagado: «La sesión sigue caducando por su cuenta; abajo se elige cada cuánto.» | Q |
| «Después pide usuario y contraseña» bajo «La sesión dura» | Q |
| Desbloquear solo con el PIN: «Ahorra tocar el nombre… todos vuelven a capturar su PIN…» | I (la confirmación al encenderlo lo dice antes de que pase) |

Se conserva el aviso «Los renglones … se van a partir en dos» (cambia lo que se escribe). Los cinco
`Switch` de la página pasan a `Interruptor` (44 px de toque) y se centran con su renglón: con el (i)
el título mide 44 px y un interruptor de 24 alineado arriba quedaría chueco.

### Negocio — `features/admin/BusinessSettingsPage.tsx` y sus secciones

| Sección | Archivo | Texto | Acción |
|---|---|---|---|
| Identidad de la empresa | `BusinessSettingsPage.tsx` | «Lo que va después de la @ al iniciar sesión… (2 a 40 letras…)» | I; y cuando el código difiere del guardado, aviso de una línea «Al guardar, todo el equipo entra como usuario@{nuevo}.» (Guardar no pide confirmación) |
| Zona horaria | | «Define a qué día pertenece cada venta…» | I (el aviso naranja al cambiarla se queda) |
| Nombres de los pedidos | | «Con qué se nombra cada pedido para cantarlo en cocina…» | I |
| Pedidos entregados en pantalla | | «Hasta cuándo se siguen viendo…» | I |
| Costo de envío | | «Se agrega automáticamente al cobrar…» | I |
| Contar sin ver lo esperado | | «Quien cuenta el cajón no ve cuánto debería haber…» | I; «No aplica mientras se cobre sin abrir caja.» se queda como aviso de una línea cuando aplica |
| Caja (enlace) | | «Conceptos de salida, terminales, fondo fijo, modo de arqueo, resumen diario y qué hace el cierre…» | A «Fondo fijo, arqueo, terminales y cierre: en Caja → Administrar.» (es la pista de dónde vive cada ajuste) |
| Instalar en esta tablet | `shared/pwa/InstallAppSection.tsx` | Descripción bajo el título | Q («Si no aparece el botón: menú ⋮…» se queda: sin botón es lo único que se puede hacer) |
| Cobrar sin abrir caja | `shared/CobrarSinAbrirCaja.tsx` | «Para negocios que no cuentan su cajón…» | I |
| Sucursales | `features/admin/settings/BranchCodesSection.tsx` | «Con él empieza la referencia de cada pedido nuevo.» | I |
| Costos | `features/admin/CostSettingsSection.tsx` | «Sube el costo de lo que preparas…» | I |
| Inventario | `features/admin/InventorySettingsSection.tsx` | Párrafo «Cada venta resta su receta más la merma…» | I |
| | | Pista bajo el método de costo («El costo de cada insumo es el de su compra más reciente.») | Q (los botones ya lo dicen) |
| Almacenes | `features/admin/WarehousesSettings.tsx` | «Dónde guardas mercancía: …» | Q |
| Límites de conteo | `features/admin/CountLimitsSettings.tsx` | «Lo más que se puede registrar de un artículo en un conteo.» y la pista bajo cada columna | Q |

Se conservan: «Métodos de cobro» (esconder «apágalo si el repartidor se lleva el dinero» deja un
faltante falso en el cierre; corregirlo pide renombrar columnas: va a #466), «Si quien abrió la caja
no marcó su salida…» en Personal (la prueba con usuario nuevo de la spec 101 buscó ahí primero), el
aviso de zona horaria al cambiarla, «Quedará: …» y «Se ve en la captura de
compras: «Agregar …»» (son vista previa de lo que se escribe), y el texto de Aviso de pedidos sin
plataformas (dice cómo se habilita la sección).

## Revisión de arquitectura (2026-12-11)

`tablet-ui-reviewer` sobre este plan; `db-architect` no aplica (sin esquema). Se incorporó todo lo
de arriba: aviso del código de empresa, «Actualizado» y Métodos de cobro conservados, pista de Caja
y de Personal conservadas, «Instalar» con su instrucción, prioridad del aviso de permisos, (?) de
impresión a 44 px, `Interruptor` en Impresión, `aria-label` en pregunta, y las pistas de Inventario,
Límites de conteo y precios de tienda. Descartado: quitar los placeholders del ticket (son el nombre
del campo) y «Nace vacío…» de Almacenes (está en el alta, no bajo un control).

## Componente nuevo

`web/src/components/LabelWithInfo.tsx`: pinta el título que recibe, a su lado el `InfoButton` con
su `aria-label` en forma de pregunta («Qué es …», nunca el nombre del control, para que no haya dos
controles con el mismo nombre), y debajo el texto de ayuda solo cuando está abierto. Mismo comportamiento que los
14 usos actuales de `InfoButton` (el texto se pinta debajo y el botón no se mueve), sin repetir el
`useState` en cada renglón.

## Riesgos y bordes

- **Feature 118 (#467)** toca la lógica de `IntegracionDeTienda.tsx` (`cambiar`). Este PR toca solo
  el render. Si al traer develop hay conflicto: lógica de 118, texto de 117.
- **Tests que buscan textos**: se actualizan al texto nuevo; ninguno se borra sin reemplazo.
- **Ayuda que nadie abre**: lo movido al (i) es instrucción o explicación; nada que evite perder
  dinero o datos se esconde (las confirmaciones destructivas conservan su consecuencia).
- **Un aviso oculto por otro** en la hoja «En Uber Eats»: el orden deja visible el que más limita a
  quien mira: sin permiso no puede hacer nada; luego, que otro sistema reciba los pedidos.

## Project Structure

### Documentation (this feature)

```text
specs/117-texto-de-pantallas/
├── spec.md
├── plan.md
├── research.md
├── quickstart.md
└── tasks.md
```

Sin `data-model.md` ni `contracts/`: no hay entidades ni interfaces nuevas.

### Source Code (repository root)

```text
web/src/
├── components/LabelWithInfo.tsx (+ test)
├── features/plataformas/   IntegracionDeTienda, ResumenPage, ConexionPage, conexion, MenuDePlataformaPage,
│                           MenuYPreciosPage, RegresoDeUberPage
├── features/admin/         EmparejarPage, PrintSettingsPage, BusinessSettingsPage, CostSettingsSection,
│                           InventorySettingsSection, WarehousesSettings, CountLimitsSettings,
│                           AttendanceSettingsSection, settings/BranchCodesSection
└── shared/                 tienda-plataforma/BloqueDeTienda + textos, entrantes/ColumnaPorAceptar,
                            LiquidacionSheet, pwa/InstallAppSection, CobrarSinAbrirCaja
```

## Complexity Tracking

Sin violaciones que justificar.
