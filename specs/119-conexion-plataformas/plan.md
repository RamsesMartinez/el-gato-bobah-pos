# Implementation Plan: Conexión de plataformas que se entiende sin contexto

**Branch**: `119-conexion-plataformas` | **Date**: 2026-12-11 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/119-conexion-plataformas/spec.md`

## Summary

Rediseño de la pestaña Plataformas › Conexión (Uber Eats, DiDi, Rappi): el acceso a la plataforma
(credenciales de la app, llave de pedidos, secreto anterior de DiDi) en un solo bloque con un
renglón por dato; tiendas con estado y acciones nombradas por lo que hacen; una sola entrada para
agregar tienda. Y #471 en el cliente de Uber: al encender desde apagado se piden los avisos de
entrega encendidos, y se quita el aviso «otro sistema» que depende de un campo que Uber no devuelve.

## Technical Context

**Language/Version**: Go 1.27 (server), TypeScript + React 19 (web)

**Primary Dependencies**: chi, Chakra UI v3, TanStack Query

**Storage**: N/A — sin cambios de esquema ni de queries

**Testing**: `go test` (httptest contra un Uber simulado en `internal/uber`), vitest + Testing Library (web), Playwright a 1280×854 para la prueba con usuario nuevo

**Target Platform**: equipo de mostrador 1280×854 táctil

**Project Type**: web-service + SPA

**Performance Goals**: N/A

**Constraints**: constitución 1.33.0 / #466 — solo nombre del control, detalle detrás de ícono de info, un aviso a la vez; 44 px mínimo; componentes comunes

**Scale/Scope**: una pestaña (3 plataformas), una hoja, una función del cliente de Uber

## Constitution Check

| Principio | Cómo se cumple |
|---|---|
| I. Layering | El arreglo de avisos vive en `internal/uber` (cliente de la plataforma), igual que hoy. Nada en handlers. Front: solo `web/src/features/plataformas`. |
| II. Errores | Sin cambios en el manejo; se conservan los `%w` de `ErrRespuesta`. |
| III. Dinero | No aplica. |
| IV. Test-first | Test de `UpdateIntegration` (apagado→encendido pide `delivery_status_webhooks.is_enabled=true`; encendido con avisos apagados no los toca; pedido explícito gana) antes del cambio, visto en rojo. Test de la hoja: sin aviso «otro sistema». Sin migración, sin test de integración necesario (no hay tabla ni grant nuevo). |
| V. Seguridad | Sin cambio de authz: los controles siguen colgados de `platforms.credentials` en servidor y `can()` en front. |
| VI. YAGNI | No se guarda el valor previo de los avisos (exigiría columna nueva); se pide encendido, lo que el POS soporta. Se reutilizan `PlatformConnection`, `LlaveDePedidos`, `Alta`, `DiDiAuthorization`, `IntegracionDeTienda`; se reordena, no se reescribe. |
| VII. Comentarios | Por qué al encender se piden los avisos (medido en #471). |
| VIII. Puertas | ¿Se puede agregar después al mismo costo? Sí: no hay datos nuevos. Ninguna puerta se toca. |
| Migración tolera versión anterior | No hay migración. |
| Restricciones de producto | 1280×854, 44 px, sin `<select>`, un solo estilo, texto para quien opera (sin «webhook», «Client ID» solo como nombre de campo del portal detrás del ícono). |

Gate: pasa.

## Pantallas y maquetas

Una pantalla con disposición cambiada: **Plataformas › Conexión** (`web/src/features/plataformas/ConexionPage.tsx`), dentro de `PlatformSection` (pestañas por plataforma ya existentes). Presupuesto de alto (1280×854): barra superior y pestañas ~150 px; el resto se reparte entre el bloque de acceso (≤ 3 renglones de 56 px) y la lista de tiendas. La hoja «En Uber Eats» (`IntegracionDeTienda`) cambia solo de nombre y pierde el aviso falso; no cambia su disposición.

**Opción elegida (A · Dos paneles)**, de arriba abajo:

1. **Panel «Acceso a {plataforma}»** (`bg.muted`, `borderRadius="l3"`): encabezado con el nombre y una insignia de estado de conjunto («Listo» / «Falta»). Un renglón por dato: «Credenciales de la app · Guardadas» (DiDi y Uber), «Llave de pedidos · Guardada» (solo Uber, solo con al menos una tienda) y, en DiDi durante una rotación, el secreto anterior. Cada renglón: nombre, estado, `InfoButton` que abre qué es y dónde se consigue debajo del renglón, y «Cambiar» a la derecha (sólido cuando falta). Al cambiar, el formulario se despliega dentro del renglón, como hoy.
2. **Panel «Tiendas»**: encabezado con «Agregar tienda» (único). Un renglón por tienda: nombre, insignia de estado, sucursal; a la derecha «Pedidos y avisos» (Uber conectada) y «Emparejar platillos»; DiDi sin autorizar muestra «Autorizar en DiDi» / «Ya autoricé» (componente de hoy); «Quitar» apartado y solo donde hoy aparece.
3. **«Agregar tienda»** abre una hoja inferior: en Uber, «Conectar desde Uber Eats» (principal) y «Ya la conectó el soporte de Uber» (abre el alta de hoy); en DiDi, el alta de hoy directo.
4. **Rappi y plataformas no conectables**: un renglón, sin panel de acceso.
5. Medido en la maqueta: con 3 tiendas el contenido termina a 591 px de 854.

**Ajustes de la revisión de tableta (2026-12-11)**:
- El (i) de cada renglón es un `IconButton` de 44×44 y abre la ayuda en un diálogo (como hoy), no en línea: no empuja el contenido ni se apilan dos ayudas.
- «Quitar» vive en su propia columna fija a la derecha (vacía en los renglones que no lo tienen), para que el dedo que repite «Emparejar platillos» no caiga en él; sigue con su confirmación.
- La hoja «Agregar tienda» cierra con «Cancelar», no con «Listo».
- «Llave de pedidos» se muestra siempre en Uber (también sin tiendas): sin ella no entra ningún pedido, y la insignia de conjunto la cuenta siempre. Así el panel no pasa de «Listo» a «Falta» al agregar la primera tienda.
- Con muchas tiendas desplaza la página completa, como el resto del POS; con 3 tiendas quedan ~260 px libres (unas 4 tiendas más). No se agrega caja con desplazamiento propio: el caso de 8 o más tiendas de una plataforma no existe hoy.

Componentes existentes: `Button`, `Badge`, `IconButton` + `LuCircleHelp`/`LabelWithInfo` para la ayuda, `ConfirmSheet`, `Drawer` (hoja inferior), `Interruptor`.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Plataformas › Conexión | [maquetas](https://claude.ai/artifact/D8bMS1H1CeNKG7EDsQhmQ8) | A · Dos paneles | El dueño la eligió (2026-12-11): cada dato y cada acción se ven con su nombre sin abrir nada (referencia: Shopify, Apps y canales de venta). |

## Project Structure

### Documentation (this feature)

```text
specs/119-conexion-plataformas/
├── plan.md
├── research.md
├── quickstart.md
└── tasks.md   (speckit-tasks)
```

Sin `data-model.md` ni `contracts/`: no hay datos ni endpoints nuevos (el contrato de `GET/PATCH …/integration` no cambia; el campo `orderManager` deja de leerse en el front y se quita de la respuesta).

### Source Code (repository root)

```text
server/internal/uber/integration.go          # UpdateIntegration: avisos al encender; IntegrationConfig: sin is_order_manager
server/internal/uber/integration_test.go     # tests nuevos primero
server/internal/domain/platform_integration.go  # quitar OrderManager
server/internal/app/uber_integration.go      # el doble de pruebas deja de llenarlo
web/src/api/integracionUber.ts               # tipo sin orderManager
web/src/features/plataformas/ConexionPage.tsx       # nueva disposición
web/src/features/plataformas/conexion.tsx           # PlatformConnection y LlaveDePedidos como renglones del bloque de acceso
web/src/features/plataformas/IntegracionDeTienda.tsx  # sin aviso falso
web/src/features/plataformas/*.test.tsx             # ajustar y agregar
```

**Structure Decision**: monorepo existente; sin paquetes nuevos.

## Complexity Tracking

Sin violaciones.

## Prueba con usuario nuevo (2026-12-11)

Contra la app local (`make start` del worktree) a 1280×854 y 2560×1440, con los datos de plataforma simulados en el navegador (inventados; la base local no tiene Uber ni DiDi conectados). Medido: controles de al menos 44 px, con 3 tiendas la última termina a 536 px de 854 y no hay desplazamiento.

- Acertó sin dudar: si Uber está listo, dónde se apagan los pedidos de una tienda, dónde se emparejan platillos, qué falta en DiDi y qué es Rappi.
- Corregido: en DiDi la insignia «Conectada» contradecía «Falta autorizar en DiDi» (ahora el estado lo dice solo la autorización), y «Ya está conectada en Uber» no se entendía (ahora «Ya la conectó el soporte de Uber»).
- Sin cambio, a propósito: qué son las credenciales solo se entiende con el (i) (#466: el detalle va ahí); la ayuda nombra «webhooks» y «Signing Key» porque son los nombres que muestra el portal donde se copian.
