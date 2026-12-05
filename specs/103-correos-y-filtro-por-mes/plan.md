# Implementation Plan: Correos profesionales, reenvío de reportes y filtro por mes

**Branch**: `103-correos-y-filtro-por-mes` | **Date**: 2026-12-05 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/103-correos-y-filtro-por-mes/spec.md`

## Summary

Tres partes en una spec. **A**: los seis correos del sistema pasan a una base MJML común (cabecera
con la empresa que envía y su logo en línea, cifra principal, tablas, botón, pie) con versión de
texto plano; el mensaje se vuelve un tipo (`mailtpl.Message`) que solo la base construye, así que un
correo sin base no compila. **B**: `POST /reports/resend` regenera el resumen del cierre, el de la
mañana o los avisos de un día con los datos guardados de ese día y los manda a los destinatarios
configurados o a un correo escrito; permiso nuevo `reports.resend` (migración 0134), límite por
usuario y por empresa, candado de 30 s contra el toque doble y evento en la bitácora. **C**: el
componente `RangoDeFechas` gana un chip «Mes» con hoja de 12 meses; las 8 pantallas con periodo
abren en el mes en curso del negocio, y Gastos gana su filtro de fechas.

## Technical Context

**Language/Version**: Go 1.27.4 (server) · TypeScript / React 19 (web)

**Primary Dependencies**: chi, pgx + sqlc, goose, `html/template` + `text/template` (stdlib), MJML
solo en el build (`web/scripts/compilar-correos.ts`), Chakra UI v3, TanStack Query

**Storage**: PostgreSQL con RLS. Una migración: `0134_reports_resend_permission.sql` (solo filas de
catálogo; ver [data-model.md](data-model.md))

**Testing**: `go test` (unitarios en `domain` y `mailtpl` con golden files; integración bajo
`appRoleStore` con `inTheThreeCases`), vitest, Playwright contra el `make start` del worktree,
mailpit del worktree (`:8204`) para ver los correos

**Target Platform**: API en Linux (VM e2-micro), POS en el equipo de mostrador 1280×854; correos en
Gmail (web y app), Outlook (escritorio y web) e iOS Mail

**Project Type**: web (server + web)

**Performance Goals**: un reenvío responde en < 3 s con el SMTP respondiendo; el HTML de cada
correo < 102 KB

**Constraints**: sin dependencias nuevas en el servidor; el reenvío nunca ve otra empresa; los
envíos automáticos no cambian su contabilidad de «enviado»; controles ≥ 44 px, sin selectores del
sistema

**Scale/Scope**: 6 correos, 1 endpoint nuevo + 1 parámetro nuevo en Gastos, 8 pantallas con
periodo, 1 componente común

## Constitution Check

| Principio | Cómo cumple |
|---|---|
| I. Layering | Plantillas y `Message` en `mailtpl` (sin I/O); envío en `mailer`; reglas puras (validar reporte, día, destino; candado) en `domain/report_resend.go`; orquestación en `app/report_resend.go` (lee en `WithTx`, audita en la misma tx, manda fuera); handler fino en `httpapi/handlers_report_resend.go`. Consultas nuevas en `queries/*.sql` + `make sqlc`. Reglas del mes en `web/src/domain/rangoDeFechas.ts` |
| II. Errores | Sentinels de `domain` (`ErrValidation`, `ErrNothingToResend` → 422, `ErrResendTooSoon` → 409); mapeo solo en `httpapi.Error` |
| III. Dinero | El correo muestra las cifras ya redondeadas que da la consulta (`numeric(12,2)`), formateadas con el mismo formato de moneda en HTML y en texto; la clasificación de cada peso no cambia (propinas aparte, «no son ventas ni gastos») |
| IV. Test-first | Golden HTML + texto por correo; tests de `domain` table-driven para reporte/día/destino y para `rangoDelMes`; integración del reenvío con `inTheThreeCases`; migración con su test (`migracion-con-test.sh`) |
| V. Seguridad | `RequirePermission(reports.resend)`; rate limit por usuario y por empresa; destino validado con `NormalizeSummaryEmails`; todo texto escapado por `html/template` (cierra la inyección en el correo de contraseña); asunto codificado RFC 2047; nada de PII en logs (solo el tipo del error de SMTP, como hoy); bitácora |
| VI. YAGNI | Sin tabla de reenvíos (la bitácora basta), sin guardar copia de correos, sin persistir el periodo de las pantallas, sin reenviar la lista de compra |
| VII. Comentarios / idioma | Identificadores en inglés (`reports.resend`, `report.resent`, `RenderDailyClose`); textos en español |
| VIII. Puertas | El permiso se puede agregar después al mismo costo; no cierra ninguna puerta de la tabla |
| Restricciones de producto | Chip y hoja de meses de 44 px, hoja inferior (no `<select>`); un solo estilo (amplía `RangoDeFechas`, reusa el patrón de `ExpiryPickerButton`); textos para quien opera |
| Traslape de versiones | La migración solo agrega filas; la API vieja ignora el permiso. El endpoint es nuevo |

Sin violaciones. **Excepción declarada**: la spec 084 decidió «solo HTML» (issue #291); el dueño la
revirtió el 2026-12-05 al pedir versión de texto plano. Se actualiza `emails/README.md`.

## Pantallas y maquetas

1. **Plantilla de correo** (opción B elegida, según el resumen diario de ventas de Square para
   restaurantes, formato 2024; fuentes en [research.md](research.md) R9). Sin tarjeta, fondo blanco;
   logo arriba a la izquierda y el nombre de la empresa en su propio renglón; titular «Cierre del
   jueves 3 de diciembre de 2026»; caja con borde fino y dos cifras (Cobrado · Cajón) como
   `mj-section` con 2 `mj-column` que se apilan en el teléfono sin depender de media queries; botón
   enseguida (`mj-button`, sin VML); secciones con `h2` y tablas de datos «Concepto / Monto» con
   `th scope="col"` y renglones hijos sangrados; notas debajo de su tabla. Letra del sistema; azul
   solo en el botón; rojo/verde solo en el texto del estado. El aviso de error sigue la alerta de
   Sentry (título con el error, etiquetas, traza en caja gris). Ajustes del revisor en contra que
   entran en la implementación:
   - El cajón sin signo, igual en HTML, preheader y texto: «Faltan $120.00», «Sobran $40.00» o
     «Cuadró».
   - Año en el titular (el reenvío manda días pasados).
   - Logo aplanado sobre blanco en el servidor (un PNG transparente desaparece en el oscuro de
     Gmail) y con `width` calculado para 48 px de alto (Outlook usa el atributo).
   - `[data-ogsb]` para fondos oscuros de Outlook.com; contraste AA medido en cada gris.
   - «3 salidas» no va en la columna «Monto»; «Por concepto» es encabezado de grupo.
   - `<mjml lang="es-MX">`.
2. **Selector de mes** (opción B elegida): en `RangoDeFechas`, después de los chips de la pantalla,
   `‹` · chip con el mes elegido («Diciembre 2026») · `›` · «Rango», todo en el mismo renglón de
   44 px. `‹`/`›` saltan al mes anterior/siguiente en un toque; `›` se apaga si el siguiente es
   futuro. El chip abre la hoja inferior de 12 meses (4×3, patrón de `ExpiryPickerButton`) con ‹ ›
   de año; los meses futuros apagados. El periodo se lee «1 al 5 dic 2026» (hoy la pantalla escribe
   `2026-12-01 al 2026-12-05`; cambia con esto). Medido en Ventas: la cabecera sigue en 44 px y se
   ven 9 renglones a 1280 y 20 en 2K, igual que hoy.
3. **Reenviar por correo** (opción A elegida): hoja inferior `ReenviarPorCorreo` (patrón del
   `Drawer` de `DatePickerButton`; botón «Mandar» `colorPalette="brand"` de 48 px como en
   `Destinatarios`). Se abre desde:
   - el renglón del título del detalle del corte en Caja › Histórico: «Reenviar resumen del día»
     (el día es el del corte; 2 toques: Reenviar, Mandar; el renglón pasa de 24 a 44 px);
   - el encabezado del panel de avisos de la campana (`PanelDeAvisos`), en el renglón de
     «Cerrar»: «Reenviar por correo», con la elección «Resumen de la mañana / Avisos del día» y el
     día (Hoy, Ayer, otro con `DatePickerButton`); 3 toques con el panel abierto.
   - Destino: «A los de siempre» (muestra la lista: correos del resumen para el cierre;
     destinatarios de avisos para los otros dos) o «A otro correo» (campo). Estados: correo mal
     escrito junto al campo, «Mandando…», «Se mandó a …», «Ya se mandó hace un momento».
   - Solo con `reports.resend`.
4. **Defecto encontrado al maquetar**: `PanelDeAvisos` abre con `ml="76px"` fijo, pero el riel mide
   96 px a 1280 (`RAIL_WIDTH`, `MenuRail.tsx`) y 260 px expandido en 2K: el panel tapa 20 px del
   riel a 1280 y casi todo el menú en 2K. Se corrige con el ancho real del riel, con su test.

5. **Ajustes de la revisión de arquitectura (tablet-ui-reviewer, 2026-12-05)**:
   - **Arranque en mes en las 8 pantallas** (decisión del dueño, no se re-litiga). Reportes y Salud
     del inventario conservan su chip «30 días» a un toque: los primeros días del mes el periodo trae
     poca venta. Asistencia: el «Semana» apagado dice el motivo en pantalla («Elige una semana para
     verla así»), no en un `title` que la tableta no muestra.
   - **Caja › Histórico**: el selector ocupa solo el renglón de arriba; la paginación baja junto a
     «N cortes», como en Ventas. Lleva chip «Todos» (lo que hoy es «Quitar fechas»).
   - **Gastos**: fila nueva de 44 px (≈ un renglón de tabla menos, declarado). Chip «Todos». Tocar
     «Pendientes» o «Con pendientes de llegar» pone el periodo en «Todos» (si no, un gasto sin pagar
     del mes pasado no aparecería el día 1). Los controles de esa cabecera que se tocan pasan a
     `minH 44px` y `colorPalette="brand"`.
   - **Salud del inventario** deja su hoja de periodo y usa `RangoDeFechas` (`fechas` → `rango`).
   - **Un solo formato del periodo** («1 al 5 dic 2026») en `domain/rangoDeFechas.ts`
     (`textoDelPeriodo`), usado por todas las pantallas que lo escriben.
   - **Liga del correo** `/caja/historico?desde=D&hasta=D` abre con «Rango» y ese día.
   - **Reenvío**: el botón del corte dice el día («Reenviar resumen del 3 dic»): con dos cajas, el
     mismo correo sale desde cualquiera de sus cortes. Toques desde el panel abierto: hoy 2, ayer 3,
     otro día 5. «Otro día» muestra la fecha elegida y marca solo ese chip.
   - **Panel de avisos**: `ml` = `RAIL_WIDTH` o el ancho expandido, leyendo el mismo estado `wide`
     de `AppShell`, sin duplicar el 260.

| Pantalla | Maquetas | Elegida | Por qué |
|----------|----------|---------|---------|
| Plantilla de correo | [Plantilla de correos](https://claude.ai/artifact/VG7wZ918nw2TULo6a7dKss) | B | El mismo correo del mismo giro (Square); cobrado, cajón y botón en la primera pantalla del teléfono |
| Selector de mes | [Selector de mes](https://claude.ai/artifact/PYGV8CSWwpBsLqYM9yhNas) | B | El mes que acaba de cerrar en 1 toque, sin renglón extra |
| Reenviar por correo | [Reenviar por correo](https://claude.ai/artifact/3ZVb6X4jCtuX3WesiYNLBy) | A | La acción donde se ve el dato, ≤ 3 toques, sin empujar contenido |

## Project Structure

### Documentation (this feature)

```text
specs/103-correos-y-filtro-por-mes/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/report-resend.md
└── tasks.md
```

### Source Code (repository root)

```text
emails/                                   # MJML: base común + un archivo por correo
├── _head.mjml  _brand.mjml  _hero.mjml  _button.mjml  _foot.mjml      # base de negocio
├── _dev_head.mjml                                                       # base del aviso de error
├── daily_close.mjml  stock.mjml  password_reset.mjml  server_alert.mjml
└── README.md                             # «solo HTML» → HTML + texto
server/internal/mailtpl/
├── mailtpl.go            # Message, Brand, Render* (únicos constructores)
├── templates/*.html.tmpl # compilados por bun run compilar-correos
├── templates/*.txt.tmpl  # texto plano, a mano
├── testdata/*.golden.{html,txt}
└── mailtpl_test.go       # golden por correo + TestEveryTemplateUsesTheBase
server/internal/mailer/mailer.go          # Send(to, mailtpl.Message): multipart, CID, RFC 2047
server/internal/domain/
├── report_resend.go(+_test)              # ReportKind, ValidateResend, ResendLockKey
├── server_alert.go                       # AlertEmail deja de armar HTML: devuelve filas
└── permission.go                         # PermReportsResend
server/internal/app/
├── report_resend.go(+_test)              # ReportResendService
├── daily_summary.go · notification_mailer.go · reset.go   # pasan a mailtpl.Render*
server/internal/alerts/notifier.go        # Send con Message
server/internal/httpapi/handlers_report_resend.go · router.go · handlers.go (limitadores)
server/internal/httpapi/handlers_backoffice.go          # ListExpenses con from/to
server/queries/notifications.sql · expenses.sql · settings.sql (logo para correo)
server/migrations/0134_reports_resend_permission.sql
server/internal/integration/report_resend_test.go · migration_0134_test.go · expenses_range_test.go
web/src/domain/rangoDeFechas.ts(+test)    # inicioDeMes, rangoDelMes, mesBloqueado
web/src/components/RangoDeFechas.tsx · SelectorDeMes.tsx(+test)
web/src/shared/ReenviarPorCorreo.tsx(+test)   # la hoja de reenvío
web/src/api/reportes.ts                   # resend()
web/src/features/{sales,backoffice,attendance,caja}/…   # arranque en mes y chip común
web/src/shared/audit/labels.ts            # report.resent
docs/mecanica/correos.md                  # nuevo: la mecánica de correos y reenvío
```

**Structure Decision**: la estructura existente de `server/` y `web/`; la única carpeta nueva de
docs es `docs/mecanica/correos.md`, con su renglón en la tabla de `AGENTS.md` §2.

## Complexity Tracking

Sin violaciones que justificar.
