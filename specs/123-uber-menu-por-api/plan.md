# Implementation Plan: Menú de Uber Eats desde el POS

**Branch**: `123-uber-menu-por-api` | **Date**: 2026-12-31 | **Spec**: [spec.md](spec.md)

## Summary

Cada tienda de Uber Eats dice quién maneja su menú. Con el POS a cargo se preparan cambios guardados en
la base, se revisan contra el menú publicado en ese momento y se suben **editando el menú vigente**, no
armando uno desde cero: así se conserva todo lo que el POS no conoce. Antes de enviar, el menú vigente
queda guardado. El agotado lo calcula un barrido de fondo a partir del «Se acabó» que ya existe y manda
solo el artículo que cambió.

## Technical Context

**Language/Version**: Go 1.27.5 · TypeScript, React 19

**Primary Dependencies**: las del repo (chi, pgx, sqlc, goose; Chakra v3, TanStack Query). Ninguna nueva.

**Storage**: PostgreSQL; migración 0150 (una columna y tres tablas, aditiva)

**Testing**: unitarios en `domain` y `uber`; integración contra Postgres con el rol `gatobobah_app`;
Vitest; Playwright a 1280×854 contra la API local con Uber simulado; al final, la tienda de prueba

**Target Platform**: API en la VM; POS en el equipo de mostrador (1280×854 mínimo)

**Project Type**: web (server + web)

**Performance Goals**: agotado en Uber en menos de 30 s (barrido cada 10 s); revisión en menos de 5 s

**Constraints**: el PUT reemplaza el menú completo y no se deshace; solo la tienda de prueba

**Scale/Scope**: menús de ~250 artículos y ~210 KB; pocas tiendas por empresa

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Capas | Handlers en `httpapi/handlers_platform_menu.go`; orquestación en `app/platform_menu.go` y `app/platform_availability.go`; reglas puras en `domain/platform_menu.go`; la forma JSON de Uber solo en `uber/menu_edit.go` y `uber/menu_write.go` (puras las primeras, HTTP las segundas); SQL por sqlc |
| II. Errores | Centinelas en `domain`, mapeo en `httpapi.Error`; el texto de Uber nunca se devuelve ni se registra, solo su clase |
| III. Dinero | `decimal` con dos decimales y `domain.ValidMoney`; a Uber van centavos enteros; el servidor calcula la revisión |
| IV. Pruebas | Primero la prueba. `inTheThreeCases` para cada consulta; 0150 con su prueba y su limpieza de Down; aditiva, la API anterior sigue funcionando |
| V. Seguridad | Permiso `platforms.configure` en todo lo del menú; el candado «el POS a cargo» se revisa en el servicio antes de llamar a Uber; lista blanca con formas exactas y método; límites a cuerpo y cantidad de cambios |
| VI. YAGNI | Solo Uber; sin programación, sin nombres por plataforma, sin permiso nuevo |
| VII. Idioma | Identificadores en inglés; textos en español |
| VIII. Puertas | «Una lista de productos por plataforma»: los cambios y agotados cuelgan de (tienda, artículo publicado), no del producto, así que uno a varios sigue abierto. «Precio por canal»: sigue por (producto, tienda). El menú anterior y el enviado se guardan desde la primera subida: es el hecho irrecuperable |
| Restricciones | Regla «cada tienda dice quién maneja su menú» (1.34.0). Quien opera no decide dos veces |

Sin violaciones. Se revisó otra vez después del diseño: sin cambios.

## Pantallas y maquetas

Tres pantallas cambian. Elegidas por el dueño el 2026-12-31.

1. **Menú y precios** de una tienda a cargo del POS. Arriba, «Quién maneja el menú: Uber Eats / El POS».
   Dos columnas: a la izquierda lo publicado por categoría, con el precio como botón (abre la hoja con
   teclado numérico) y quitar en cada renglón; a la derecha, el panel fijo «Por subir (n)» con cada cambio,
   su botón de descartar y «Revisar y subir» al pie. Junto al buscador, «Subidas» y «Agregar producto».
   Con Uber Eats a cargo la pantalla queda como hoy.
2. **Revisión y subida**, a pantalla completa: a la izquierda los cambios agrupados (cambian de precio,
   entran, salen); a la derecha el resumen con los totales y el botón de subir. La misma pantalla sirve
   para restaurar desde «Subidas» y para los resultados: subiendo, subido, rechazado, sin confirmar y
   «cambió en Uber Eats».
3. **Se acabó**: los platillos sin existencia salen mezclados al buscar, con el rótulo «Uber Eats» y el
   mismo doble toque; lo agotado queda en el panel derecho, arriba de «Reportado hoy», con «Reactivar».

**Estados que las maquetas no dibujan** (de la revisión de pantalla; se construyen así):

- La revisión y «Subidas» esconden la plataforma, la tienda y el responsable: el título nombra la tienda
  y nada en pantalla abandona una subida en curso.
- Leyendo y «No se pudo leer el menú» con «Reintentar»; sin cambios, «Subir» deshabilitado.
- Sin confirmar: «No sabemos si llegó a Uber Eats» con «Comprobar», en el resultado y en «Subidas», sin
  perder «Restaurar». Con una así o en curso no se ofrece subir.
- «Ya no aplican (n)» arriba de la revisión, con los cambios que no se van a mandar.
- Menú vacío: la lista dice que no hay platillos y ofrece «Agregar producto». Si la subida no deja
  ninguno, «Subir» se deshabilita y lo dice en un renglón.
- Extras: precio editable (admite $0), sin quitar. El precio usa las reglas de dos decimales que ya hay.
- Quitar va a 24 px del precio; en un platillo que se quita, el mismo lugar dice «Deshacer».
- Nombres largos en dos renglones. El precio del mostrador se ve en la hoja de precio.
- Dos tiendas: se escoge en el mismo renglón de fichas que ya usa la pantalla.
- Regresar a Uber Eats: `ConfirmSheet` que nombra la tienda, cuántos cambios se descartan y cuántos
  platillos se reactivan.
- «Se acabó»: el aviso dice «Se está agotando en Uber Eats»: aún no lo confirma Uber. El panel lista solo
  lo agotado a mano, que es lo único que ahí se reactiva; lo que sigue a la existencia no aparece.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Menú y precios (POS a cargo) | [página](https://claude.ai/artifact/1a3QeGtpTrKcLmV2moxCHc) | B · Dos columnas | Lo que está por subir se ve siempre y se descarta en un toque |
| Revisión y subida | [página](https://claude.ai/artifact/7fTqgFg9SkvqM4TvaFGScb) | B · Pantalla completa | Los totales quedan a la vista junto al botón de subir |
| Se acabó con platillos | [página](https://claude.ai/artifact/Xt96NEwZrstm3EqVnF6igG) | A · Mezclados y panel | Una sola lista y reactivar en un toque |

## Project Structure

```text
server/
├── migrations/0150_platform_menu_publishing.sql
├── queries/platform_menu.sql
├── cmd/api/main.go                       # barrido y Uber simulado con menú en memoria
└── internal/
    ├── domain/platform_menu.go           # cambios, validación, reglas de agotado, reintentos
    ├── uber/solo_lectura.go              # dos rutas exactas más
    ├── uber/menu_edit.go                 # editar, comparar y huella del menú (puro)
    ├── uber/menu_write.go                # leer crudo, subir, suspender (HTTP)
    ├── app/platform_menu.go              # responsable, cambios, revisar, subir, restaurar
    ├── app/platform_availability.go      # barrido de agotados
    ├── httpapi/handlers_platform_menu.go
    └── integration/{migration_0150,platform_menu,platform_menu_upload,platform_availability}_test.go
web/src/
├── api/platformMenu.ts
├── features/plataformas/{MenuYPreciosPage,PublishedMenu,MenuReview,MenuUploads}.tsx
└── features/se-acabo/SeAcaboPage.tsx
```

**Structure Decision**: se sigue la estructura del repo; ningún paquete nuevo.
