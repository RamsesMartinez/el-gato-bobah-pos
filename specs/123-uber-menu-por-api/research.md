# Research: Menú de Uber Eats desde el POS

Contrato leído en developer.uber.com el 2026-12-31 (referencias v2 de menú y guía de integración de
menú). **[D]** documentado, **[M]** medido en la tienda de prueba, **[S]** suposición a comprobar ahí.

## R1. Editar el menú vigente, no armar uno nuevo

- **Decisión**: leer el menú crudo, aplicarle los cambios sobre el JSON genérico (sin pasarlo por
  estructuras) y enviar eso.
- **Por qué**: el PUT reemplaza todo [D]. Lo que una estructura de Go no declara se perdería en
  silencio: horarios, impuestos, precios por contexto, información de alérgenos. Los números se leen
  con `UseNumber` para no alterar enteros grandes.
- **Descartado**: generar el menú completo del catálogo. Cambiaría los ids ya publicados, que son la
  llave del emparejamiento, y borraría lo que solo existe en Uber.
- **Ida y vuelta**: la documentación no dice que lo que da el GET se acepte tal cual [S]. La respuesta
  trae campos con `null`; la prueba en la tienda de prueba empieza por subir el mismo menú sin cambios.

## R2. Revisión y huella

- **Decisión**: la revisión devuelve una huella: SHA-256 del menú vigente en JSON canónico **sin
  `suspension_info`**, más los cambios por subir. Confirmar la manda de vuelta; el servidor vuelve a
  leer y compara. Distinta = 409 y se revisa otra vez.
- **Por qué sin la suspensión**: un «Se acabó» entre revisar y confirmar no cambia lo revisado.
- Los cambios se muestran comparando el menú vigente contra el que se va a enviar, con la misma función
  para subir y para restaurar: la pantalla no puede decir algo distinto de lo que se manda.
- **Hueco aceptado**: entre la segunda lectura y el PUT pasa menos de un segundo; Uber no ofrece
  escritura condicional [D]. El menú guardado es el de esa segunda lectura.

## R3. Orden de una subida

1. Reclamar: insertar la subida `in_progress` con el menú vigente y el que se envía. Un índice único
   parcial por tienda impide dos a la vez. Esta transacción se confirma **antes** del PUT.
2. PUT.
3. Cerrar: `uploaded` (borra los cambios aplicados, crea las parejas de lo agregado, bitácora), o
   `rejected` (Uber dijo 4xx), o `unconfirmed` (sin respuesta, 5xx, caída).
4. Disparar la lectura normal del menú, que ya copia precios por tienda y avisa a las tabletas.

Una `unconfirmed`, o una `in_progress` con más de 5 minutos, se resuelve al revisar o subir otra vez:
se lee el menú y se compara con el enviado, sin contar `suspension_info` (como la huella) y
con la función de diferencias de la revisión, no por igualdad del JSON: Uber puede devolver nulos u orden
distintos. Igual = `uploaded`; distinto = `rejected`.

## R4. Identificadores de lo agregado

`egb-p-<producto>`, `egb-o-<opción>`, `egb-g-<asignación del grupo al producto>` y
`egb-c-<categoría>`. El grupo va por asignación y no por grupo porque el mínimo y el máximo se pueden
cambiar por producto. Uber pide ids únicos y sin `/` ni `;` [D]. Si la categoría ya existe con el mismo
nombre (sin acentos ni mayúsculas), se usa esa. El idioma de los textos es la llave que ya usa el menú.
Un producto cuyo id ya está publicado no se puede agregar otra
vez. `tax_info` es el de los demás artículos si todos traen el mismo; si no, vacío.

## R5. Quitar

Se quita la referencia del platillo en las categorías y, si ningún grupo lo usa como opción, el
artículo. Luego se retiran los grupos y artículos que **esa** eliminación dejó sin uso. Lo que ya
estaba huérfano antes se queda: no es parte del cambio.

## R6. Agotado

- **Ruta**: `POST /v2/eats/stores/{id}/menus/items/{item}` es parcial y responde 204 [D]. Agotar manda
  `suspension_info.suspension.suspend_until` en segundos; reactivar, `null` o una fecha pasada [D]. Se
  usa una fecha a un año. La opción de un grupo es un artículo y usa la misma ruta [S].
- **404 si el menú nunca se subió por API** [D]. Al quedar a cargo del POS, los agotados pueden fallar
  hasta la primera subida; se reintentan cada hora y soporte recibe un solo correo.
- **Barrido y no gancho**: hay ocho caminos que cierran un «Se acabó» (deshacer, llegó, conteo, compra,
  traspaso, unir, archivar, trigger). Un barrido cada 10 s compara lo que debería estar agotado con lo
  último confirmado y manda la diferencia; ningún camino nuevo se puede olvidar. Es el patrón de la 109.
- **Qué cuenta**: el aviso `stock_out` abierto **a nombre de una persona** en el almacén de venta de la
  sucursal de la tienda, más lo que el mostrador ya da por agotado (`domain.SoldOut`). El aviso que
  abre solo el sistema no cuenta: depende de existencias que pueden estar mal cargadas.
- **Insumo**: agota productos y extras cuya receta base lo consume, con el mismo grafo de la venta.
- **Sucursal**: la existencia se lee del almacén de venta de la sucursal **de la tienda**
  (`sales_warehouse_of`), no de la sesión: con dos sucursales, `current_sales_warehouse_id()` truena. El
  grafo de recetas solo se carga si la empresa tiene tiendas a cargo del POS.
- **Lo agotado directamente en Uber**: antes de agotar se lee el menú; si el artículo ya estaba
  suspendido y no fue el POS, se anota y no se toca ni al agotar ni al reactivar.

## R7. Pruebas sin Uber

En local, `PLATFORM_ORDERS_SIMULATED` pone un Uber con el menú en memoria que usa las mismas funciones
puras. El cliente HTTP se prueba contra un servidor de prueba que valida ruta, método y cuerpo.
