# Tasks: Menú de Uber Eats desde el POS

**Input**: `specs/123-uber-menu-por-api/` (plan, spec, research, data-model, contracts, quickstart)

**Tests**: obligatorios (constitución IV): cada prueba se escribe y se ve fallar antes de su código.

**Formato**: `[ID] [P?] [Story] Descripción`. [P] = archivos distintos, sin dependencias pendientes.

## Phase 1: Setup

- [X] T001 Confirmar `UBER_EATS_ENV=sandbox` y `PLATFORM_ORDERS_SIMULATED=true` en `deploy/.env` y que la 0150 sigue libre en `origin/develop`

## Phase 2: Foundational (bloquea todas las historias)

- [X] T002 [P] Prueba de la migración sobre un respaldo restaurado y dos empresas: tiendas existentes en `platform`, llaves compuestas, únicos parciales, checks, Down que se niega; más `inTheThreeCases` de las tres tablas, en `server/internal/integration/migration_0150_test.go`
- [X] T003 Migración `server/migrations/0150_platform_menu_publishing.sql` según data-model.md; renglón en `guardedDownCleanup` (`server/internal/integration/harness_restaurado_test.go`) y columnas en `noPersonalData` (`server/internal/integration/respaldo_anonimo_test.go`)
- [X] T004 [P] Pruebas del guardia (FR-031) en `server/internal/uber/solo_lectura_test.go` y `server/internal/uber/sin_escrituras_test.go`: pasan solo `PUT …/menus` y `POST …/menus/items/{id}`; siguen cerrados los otros verbos, sub-rutas, `.`/`..` y rutas vecinas
- [X] T005 Abrir las dos rutas exactas en `server/internal/uber/solo_lectura.go`
- [X] T006 [P] Pruebas puras de edición del menú en `server/internal/uber/menu_edit_test.go`: precio, agregar (categoría existente por nombre, categoría nueva, menú vacío, grupos y opciones, id repetido), quitar (retira solo lo que esa eliminación dejó sin uso), campos desconocidos y números grandes intactos, `modifier_groups` nulo, precios por contexto, agotados del POS encima, diferencias, huella que ignora `suspension_info`
- [X] T007 Edición, diferencias y huella en `server/internal/uber/menu_edit.go`
- [X] T008 [P] Pruebas del cliente contra un servidor HTTP falso en `server/internal/uber/menu_write_test.go`: ruta, método y cuerpo exactos; 204, 4xx, 404, 429, 5xx y sin respuesta, cada uno con su clase; el texto de Uber no sale en el error
- [X] T009 Leer crudo, subir y suspender en `server/internal/uber/menu_write.go`
- [X] T010 [P] Pruebas de `server/internal/domain/platform_menu_test.go`: validación de cambios (FR-009), qué debe estar agotado, qué se manda, reintentos y rendición
- [X] T011 Reglas en `server/internal/domain/platform_menu.go` y centinelas en `server/internal/httpapi/respond.go`
- [X] T012 Consultas en `server/queries/platform_menu.sql` y `make sqlc`
- [X] T013 Uber simulado con menú en memoria y adaptador del cliente en `server/cmd/api/main.go`; capacidad opcional en `server/internal/app/platform_credentials.go`

**Checkpoint**: esquema, cliente y reglas listos; nada visible todavía.

## Phase 3: User Story 1 — Elegir quién maneja el menú (P1)

**Goal**: el candado por tienda. **Independent Test**: escenarios 1 a 3 de la historia 1.

- [X] T014 [P] [US1] Pruebas de integración en `server/internal/integration/platform_menu_test.go`: por omisión Uber Eats; sin permiso 403; con Uber Eats a cargo toda escritura da `MENU_NOT_MANAGED_HERE` y Uber recibe cero llamadas; regresar descarta cambios, apaga lo manual y deja por reactivar lo enviado; bitácora; desconectar y quitar tienda se niegan según el contrato; reconectar vuelve a Uber Eats; otra empresa no la ve
- [X] T015 [US1] Cambio de responsable en `server/internal/app/platform_menu.go`; candados al desconectar y quitar en `server/internal/app/menus_de_plataforma.go` y el servicio de integración
- [X] T016 [US1] Rutas y manejador en `server/internal/httpapi/router.go` y `server/internal/httpapi/handlers_platform_menu.go`
- [X] T017 [P] [US1] Prueba y llamadas de `web/src/api/platformMenu.ts`
- [X] T018 [US1] Selector «Quién maneja el menú», quién pone el precio y de cuándo es (FR-005), y confirmación de regreso con sus conteos en `web/src/features/plataformas/MenuYPreciosPage.tsx`, con su prueba en `MenuYPreciosPage.test.tsx` (fila «Menú y precios» de Maquetas)

## Phase 4: User Story 2 — Preparar cambios y subirlos (P1)

**Goal**: cambiar, agregar, quitar, revisar y subir. **Independent Test**: los tres cambios llegan y ninguno más.

- [X] T019 [US2] Pruebas de integración de cambios por subir en `server/internal/integration/platform_menu_test.go`: guardar, reemplazar, descartar, precio inválido, producto inactivo o ya publicado, opción sin quitar, precio propuesto (FR-008), `inTheThreeCases`
- [X] T020 [P] [US2] Pruebas de integración de la subida en `server/internal/integration/platform_menu_upload_test.go`: revisión contra lo publicado; huella vieja 409; respaldo confirmado antes del envío y sin respaldo no se envía; dos a la vez pasa una; rechazo deja los cambios; sin respuesta y caída a la mitad quedan sin confirmar y se resuelven leyendo; edición hecha durante la subida no se pierde; menú sin platillos; ya no aplican; parejas y precios por tienda después, y aviso a las tabletas; límites de cuerpo y de frecuencia; agotados del POS conservados (FR-030); bitácora
- [X] T021 [US2] Lista publicada, cambios, revisión, subida y comprobación en `server/internal/app/platform_menu.go`
- [X] T022 [US2] Rutas y manejadores (arreglos nunca nulos, límites de cuerpo y de frecuencia) en `server/internal/httpapi/handlers_platform_menu.go` y `router.go`
- [X] T023 [US2] `web/src/features/plataformas/PublishedMenu.tsx` con su prueba: dos columnas, precio, quitar/deshacer, agregar, panel «Por subir», vacío, leyendo y sin lectura, dos tiendas (fila «Menú y precios» de Maquetas)
- [X] T024 [US2] `web/src/features/plataformas/MenuReview.tsx` con su prueba: grupos, totales, ya no aplican, sin cambios, subiendo, subido, rechazado, sin confirmar con «Comprobar», cambió en Uber Eats (fila «Revisión y subida» de Maquetas)

## Phase 5: User Story 3 — Lo que se acabó se agota solo (P1)

**Goal**: agotar y reactivar sin segunda decisión. **Independent Test**: reportar, ver agotado, deshacer, ver disponible.

- [X] T025 [P] [US3] Pruebas de integración en `server/internal/integration/platform_availability_test.go`: producto con varios platillos; insumo por receta base de producto y de extra; aviso del sistema no cuenta; agotado del mostrador (FR-025); deshacer, llegó y conteo reactivan; ya agotado en Uber no se toca; tienda de Uber Eats a cargo no se toca; dos sucursales activas y dos empresas; reintento, 404 cada hora, un solo aviso al rendirse; tienda regresada se reactiva; cero subidas de menú; a mano (FR-027): sin permiso de «Se acabó» 403, platillo sin pareja, dos tiendas, tienda que maneja Uber Eats, de otra sucursal o de otra empresa rechazada, y reactivar deja agotado lo que sigue sin existencia; `inTheThreeCases`
- [X] T026 [US3] Barrido en `server/internal/app/platform_availability.go` y su arranque cada 10 s en `server/cmd/api/main.go`
- [X] T027 [US3] Buscar, agotar y reactivar a mano: servicio, rutas y permiso de «Se acabó» en `server/internal/app/platform_availability.go`, `server/internal/httpapi/handlers_platform_menu.go` y `router.go`
- [X] T028 [US3] Platillos en la búsqueda y panel «Agotado en Uber Eats» en `web/src/features/se-acabo/SeAcaboPage.tsx`, con su prueba (fila «Se acabó» de Maquetas)

## Phase 6: User Story 4 — Volver al menú anterior (P2)

**Goal**: restaurar con la misma revisión. **Independent Test**: subir, restaurar, comparar.

- [X] T029 [US4] Pruebas de integración en `server/internal/integration/platform_menu_upload_test.go`: restaurar deja el menú guardado salvo lo agotado por el POS, guarda también el que había, no toca los cambios por subir, no acepta un respaldo de otra tienda ni empresa; queda en la bitácora con la persona; la lista no trae los menús
- [X] T030 [US4] Restaurar y lista de subidas en `server/internal/app/platform_menu.go` y su manejador
- [X] T031 [US4] `web/src/features/plataformas/MenuUploads.tsx` con su prueba, abriendo `MenuReview` (fila «Revisión y subida» de Maquetas)

## Phase 7: Polish & Cross-Cutting

- [X] T032 [P] Documentar en `docs/mecanica/plataformas.md`, `docs/README.md`, `docs/menu-en-plataformas.md` y los comentarios de `server/internal/uber/solo_lectura.go` y `router.go` que hoy dicen «nunca escribe»
- [X] T033 e2e de quickstart en `web/e2e/menu-de-uber.spec.ts` contra la API local, capturas en `test-results/`; mide toques (SC-002) y que el agotado llegue en menos de 30 s (SC-004)
- [X] T034 Prueba con alguien sin contexto a 1280×854 y en 2K contra el build local; corregir lo que la atore (SC-006)
- [X] T035 `make ci-local` en verde
- [ ] T036 En la tienda de prueba, desde el ambiente de pruebas: los cuatro pasos de quickstart «Tienda de prueba», con el menú original restaurado y comparado (SC-003, SC-005); anotar hallazgos en `~/gatobobah-datos/uber-hallazgos.md`

## Dependencies

- Fase 2 bloquea todo. US1 bloquea US2, US3 y US4 (el candado). US4 depende de US2 (la revisión).
- US3 es independiente de US2, salvo FR-030, que se prueba en T020 con filas de agotado sembradas.
- T036 corre después del merge a develop y de su despliegue al ambiente de pruebas (lo pidió el dueño).
- Dentro de cada historia: pruebas → servicio → rutas → pantalla.

## Parallel Example

- Fase 2: T002, T004, T006, T008 y T010 a la vez.
- Con US1 lista: US2 (servidor) y US3 (servidor) en paralelo; las pantallas después de sus rutas.

## Implementation Strategy

MVP: US1 + US2 (subir el menú). US3 agrega el agotado y US4 la vuelta atrás; las cuatro van en un solo PR,
porque subir sin poder restaurar no se le entrega a nadie.
