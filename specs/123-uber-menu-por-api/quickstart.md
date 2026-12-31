# Quickstart: comprobar la función

## Local, con Uber simulado

`UBER_EATS_ENV=sandbox` y `PLATFORM_ORDERS_SIMULATED=true` en `deploy/.env`, `make start`.

1. Plataformas › Menú y precios: la tienda dice Uber Eats a cargo y no hay acciones de menú.
2. Pasarla al POS. Cambiar un precio, agregar un producto con opciones, quitar un platillo. Recargar:
   siguen los tres.
3. Revisar: salen los tres. Subir. Releer: los tres aplicados, lo demás igual; el producto agregado
   sale emparejado y el precio de la tienda es el nuevo.
4. Revisar en dos pestañas y confirmar en las dos: la segunda pide revisar otra vez.
5. «Se acabó» de un producto emparejado: en menos de 30 s su platillo queda agotado; deshacer lo
   reactiva. Un platillo sin existencia: agotar y reactivar desde la misma pantalla.
6. Restaurar la subida del paso 3: el menú vuelve a ser el del paso 1.
7. Regresar la tienda a Uber Eats: sin cambios pendientes y sin agotados del POS.

## Automático

`make api-build && make api-test`, `make test-integration`, `bun run vitest run`, `bun run e2e`.

## Tienda de prueba (solo b876513b, ambiente de pruebas)

1. Guardar su menú en `~/gatobobah-datos`.
2. Subir un cambio de precio desde el POS, releer y comparar: solo ese cambio.
3. Agotar y reactivar un platillo; leer el artículo después de cada paso.
4. Restaurar y comparar contra el archivo del paso 1. Dejar la tienda a cargo de Uber Eats.
