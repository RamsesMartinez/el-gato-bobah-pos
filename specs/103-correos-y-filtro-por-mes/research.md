# Investigación — 103

## R1. La base de los correos: MJML que ya existe, ampliado

- **Decisión**: se queda el pipeline de la spec 084 (`emails/*.mjml` → `bun run compilar-correos` →
  `server/internal/mailtpl/templates/*.html.tmpl`, llenado con `html/template`). La base son las
  piezas `_head`, `_brand` (cabecera de empresa), `_hero` (cifra principal), `_button` y `_foot`;
  cada correo es un `.mjml` que las incluye. El aviso de error tiene su propia base `_dev_head` /
  `_dev_foot`, simple y sin identidad de empresa.
- **Por qué**: MJML ya resuelve lo que Outlook de escritorio no hace solo (columnas con
  condicionales `mso`, botón con tabla, ancho fijo de 600 px con media queries para el teléfono), y
  CI ya compara la salida versionada contra la fuente. El servidor no gana dependencias.
- **Alternativa descartada**: escribir la base a mano en `html/template`. Menos piezas, pero cada
  truco de Outlook se reescribe y se prueba a mano; la spec 084 ya pagó ese aprendizaje.
- **Ciclos y condicionales**: MJML no los conoce. Los renglones variables van dentro de `mj-table`
  o `mj-raw`, cuyo contenido MJML copia tal cual, con `{{range}}` / `{{if}}` de Go (ya así en
  `stock.mjml`).

## R2. Texto plano

- **Decisión**: cada correo tiene su `templates/<correo>.txt.tmpl` (`text/template`), con una base
  de texto común (`{{template "brand_txt"}}` / `{{template "foot_txt"}}`). El mensaje sale
  `multipart/alternative` (texto primero, HTML después, RFC 2046: el último es el preferido).
- **Por qué**: lo pidió el dueño (5-dic) y reemplaza el «solo HTML» de la 084. Además sube la
  entregabilidad: los filtros de spam castigan el correo solo-HTML.
- **Descartada**: derivar el texto quitando etiquetas al HTML. Sale ilegible con tablas (columnas
  pegadas) y no hay forma de alinear montos.

## R3. Logo de la empresa: imagen en línea por CID

- **Decisión**: el logo del ticket (`business_settings.logo_bytes`, PNG o JPEG) va como parte
  `multipart/related` con `Content-ID: <logo>` y el HTML lo pide con `src="cid:logo"`. WebP no se
  manda (Outlook de escritorio no lo pinta): cabecera solo con nombre. Sin logo, igual.
- **Por qué**: Gmail bloquea `data:` en `<img>`, y una URL pública del logo obligaría a abrir un
  endpoint sin sesión que diga qué logo tiene cada empresa (y marca cuándo se abre el correo). CID
  funciona en Gmail, Outlook e iOS Mail sin red.
- **Descartada**: seguir con `/logo192.png` del POS: es el logo del producto, no el de la empresa
  que manda — es el defecto que la spec nombra.
- **Peso**: la imagen no cuenta para el recorte de 102 KB de Gmail, que mide solo el HTML; el logo
  ya está topado a 256 KB por la 0033.

## R4. Que ningún correo pueda saltarse la base

- **Decisión**: `mailtpl.Message` con campos sin exportar; `mailer.Send(to string, m
  mailtpl.Message)`. Las únicas funciones que lo construyen son los `Render…` de `mailtpl`, que
  ejecutan una plantilla compilada desde la base. Un correo nuevo armado con `fmt.Sprintf` no
  compila. Además, `TestEveryTemplateUsesTheBase` recorre `templates/*.html.tmpl` y exige la marca
  `data-egb-base` que pone `_head` (o `data-egb-dev-base` para el de error) y un golden HTML y uno
  de texto por correo; `TestEveryMJMLHasACompiledTemplate` cruza `emails/*.mjml` con `templates/`.
- **Por qué**: el dueño pidió «un test que falle si un correo nuevo no usa la base». El tipo lo
  impide en compilación, que es más fuerte; el test cubre lo que el tipo no ve (una plantilla
  compilada sin la base, o sin golden).

## R5. Encabezados del mensaje

- **Decisión**: `Subject` codificado con `mime.QEncoding` (RFC 2047). Hoy va en UTF-8 crudo:
  «Recupera tu contraseña» con `ñ` sin codificar; la mayoría de los servidores lo tolera, uno
  estricto lo rechaza o lo muestra roto. Se agrega `Date` y `Message-ID` (hoy faltan; algunos
  filtros de spam los exigen).
- El asunto del correo de contraseña deja de decir un negocio fijo: «Recupera tu contraseña ·
  {empresa}».
- El nombre de la persona en ese correo entraba sin escapar (`fmt.Sprintf` con `%s` en HTML): pasa
  por `html/template` como todo lo demás.

## R6. Reenvío: qué se regenera y con qué

Ver [data-model.md](data-model.md), «Lo que el reenvío lee». Lo que se decidió y por qué:

- **Cierre**: las cifras salen de las mismas consultas del correo automático, por día de negocio.
  Una corrección de conteo hecha después cambia la cifra del reenvío: es la cifra vigente de ese
  día, la misma que muestra el Histórico (#290). No se guarda copia del correo enviado.
- **Mañana de un día pasado**: los avisos abiertos en el instante en que salió (o debió salir) el
  resumen, con lo que se vio en ellos. Sin «qué comprar» (depende de existencias de hoy).
- **Avisos de un día**: todos los abiertos ese día de negocio. Es un correo por día, no uno por
  bloque de 5 minutos: nadie busca «el bloque de las 14:35».
- **Sin migración de datos**: todo lo necesario ya está guardado (`resolved_at`, copias del aviso,
  `sent_at` del envío de la mañana).

## R7. Permiso, límite y doble toque

- **Permiso nuevo `reports.resend`** (id 43), heredado por admin y gerente. Reusar
  `reports.view` lo daría a todo rol que hoy ve reportes; mandar datos del negocio a un correo
  cualquiera es una capacidad distinta de verlos.
- **Límite**: `rateLimiter` existente, como `listEmails`: 10 por usuario por hora y 30 por empresa
  por hora. Redis si está, memoria si no; fail-open como el resto.
- **Doble toque**: un tercer limitador de 1 cada 30 s con llave `empresa:reporte:día:destino`,
  registrado al aceptar la petición. El segundo toque responde 409 «Ya se mandó hace un momento»;
  el botón además se deshabilita mientras la petición viaja.

## R8. Filtro por mes

Barrido de las 8 pantallas (2026-12-05):

| Pantalla | Selector hoy | Arranca en | «Hoy» de | Manda | Tope del servidor |
|---|---|---|---|---|---|
| Ventas | `RangoDeFechas` (hoy, ayer, semana, mes=1→hoy) | hoy | negocio | preset con nombre; `from/to` con `rango` | 366 días, sin futuro |
| Reportes | `RangoDeFechas` (30d, semana, mes) | 30d | negocio | ídem | ídem |
| Bitácora | `RangoDeFechas` (hoy, ayer, 7d) | hoy | negocio | `from/to` siempre | 366 días |
| Asistencia | `RangoDeFechas` (semana, pasada, mes) | semana | negocio | `from/to` | **62 días** |
| Merma | propio (semana=7 días, mes, fechas) | semana | **navegador** | `from/to` | sin tope |
| Salud del inventario | hoja propia (hoy, 7d, 30d, mes, fechas) | 30d | **la respuesta de la primera consulta** | `from/to` o nada | 366 días |
| Caja › Histórico | dos fechas sueltas + «Quitar fechas» | todos los cortes | negocio | `from/to` opcionales | sin tope |
| Gastos | **ninguno** (ni en el servidor) | — | — | — | — |

- **Decisión**: el componente común trae un chip «Mes» propio, que abre una hoja con la cuadrícula
  de 12 meses del año y ‹ › para cambiar de año (la base visual es la de `ExpiryPickerButton`,
  spec 098: 4 columnas, botones de 44 px). Un toque en un mes aplica el periodo y cierra la hoja. El
  chip muestra el mes elegido («Noviembre 2026»).
- Las reglas viven en `domain/rangoDeFechas.ts`: `inicioDeMes(hoy)`, `rangoDelMes(año, mes, hoy)`
  (del 1 al último día, topado en hoy si es el mes en curso), `mesBloqueado(año, mes, hoy)`. Puras,
  con `hoy` como parámetro (la misma razón que `validarRango`).
- **Viaja como rango**: ningún servidor acepta «mes X de Y». El mes elegido se manda como
  `from/to` (en Ventas y Reportes, `preset=rango&from&to`). El preset `mes` del servidor se queda
  (lo usan el MCP y los tokens) pero la pantalla deja de mandarlo. El servidor valida igual que hoy.
- **Arranque**: las 8 pantallas abren con `{ chip: 'mes', desde: inicioDeMes(hoy), hasta: hoy }`.
  El chip «Mes» propio de Ventas, Reportes, Asistencia, Merma y Salud se quita (lo reemplaza el
  común: mismo significado al abrir, y además elegible).
- **Arreglos que salen del barrido** (son defectos que el cambio de arranque destaparía):
  - Merma calcula «hoy» con el reloj del navegador → `useHoraDelNegocio`.
  - Salud del inventario saca «hoy» de la respuesta de la primera consulta: al arrancar en «mes»
    sin esa consulta, mandaría `from='01'` → `useHoraDelNegocio`.
  - Ventas muestra los avisos de caja solo con `preset === 'hoy'`: con «mes» por omisión dejarían
    de verse al entrar → se muestran cuando el periodo **incluye hoy**.
- **Gastos**: filtro por `expense_date` nuevo de punta a punta (`ListExpenses` y `CountExpenses`
  con el mismo `where`, `sqlc.narg('from')`/`sqlc.narg('to')`, `domain` valida con la regla de
  ventas: 366 días y sin futuro). Sin índice nuevo: el volumen es de cientos de gastos al mes por
  empresa y el `expenses_date` existente sirve; si el `db-architect` pide uno, va con `company_id`
  al frente.
- **Asistencia** topa en 62 días: un mes cabe; el «Rango» libre sigue rechazando más, como hoy.
- **Caja › Histórico** pasa a usar `RangoDeFechas` (chips Mes, Rango y «Todos», que es el «Quitar
  fechas» de hoy) para que el selector sea el mismo en todas.
- **Persistencia**: ninguna pantalla guarda el periodo; esta feature no la agrega (YAGNI). El botón
  del correo del cierre lleva a `/caja/historico?desde=D&hasta=D`, y el Histórico lee esas dos
  llaves al abrir — es la única liga profunda nueva.
- **Descartada**: una cuadrícula de meses por pantalla, o un `MonthPicker` aparte que cada pantalla
  monte: el dueño pidió ampliar el componente común.

## R9. Estilo de la plantilla: según referencias reales (2026-12-05)

La primera ronda (tres opciones propias) la rechazó el dueño por verse «genérica, hecha por IA».
La segunda partió de correos reales; el dueño eligió **B**:

| Referencia | Qué se toma |
|---|---|
| [Square, resumen diario de ventas para restaurantes (2024)](https://squareup.com/help/us/en/article/8579-review-daily-sales-for-your-restaurant) | Toda la estructura de B: titular «día, negocio», caja de dos indicadores, tablas «Concepto / Monto» con renglones hijos, color solo en el texto del estado |
| [Sentry, alerta de incidente](https://github.com/getsentry/sentry/tree/master/src/sentry/templates/sentry/emails) | El aviso de error: título con el error, tabla de etiquetas, traza en caja gris, texto plano «clave = valor» |
| [Good Email Code](https://www.goodemailcode.com/email-code/template) | Envoltura `role="article"` con `lang`, `font-size:max(16px,1rem)`, ajustes de Word |
| [Cerberus](https://github.com/emailmonday/Cerberus) | Relleno del preheader, `role="presentation"` en tablas de maquetación |
| [Litmus, modo oscuro](https://www.litmus.com/blog/the-ultimate-guide-to-dark-mode-for-email-marketers) | `color-scheme`, `prefers-color-scheme`, `[data-ogsc]`/`[data-ogsb]`; nada se lee solo gracias al `<style>` |
| [caniemail](https://www.caniemail.com/features/css-at-media-prefers-color-scheme/) | El soporte real de cada técnica: el claro va en línea, el oscuro es mejora |

Descartadas: A (Postmark receipt; botón a 1204 px en el teléfono, gris de encabezado a 3.59:1) y C
(Uber Eats; sin tablas de datos, la cifra pesa lo mismo que su etiqueta).

## R10. Defecto: `html/template` borra los comentarios condicionales de Outlook

`html/template` quita todo comentario HTML del texto de la plantilla, incluidos los
`<!--[if mso]>…<![endif]-->` que MJML genera para Outlook de escritorio (tabla fantasma de 600 px,
ajustes de Word). Medido: `templates/stock.html.tmpl` tiene 23 comentarios y
`testdata/stock.golden.html`, 0. **El correo de avisos que sale hoy llega sin ellos**, y en Outlook
de escritorio el cuerpo se estira a todo el ancho de la ventana; el golden lo dejó congelado así.

- **Decisión**: `mailtpl` reemplaza cada comentario condicional por un marcador de texto plano
  antes de `template.Parse` y lo restaura después de `Execute`. Los comentarios son estáticos (los
  genera MJML; nada dinámico va dentro), así que restaurarlos no abre inyección. El botón va como
  `mj-button` (tabla), sin VML: el `href` dinámico dentro de un comentario tampoco sobreviviría.
- **Test**: `TestOutlookConditionalsSurviveTheTemplate` exige `<!--[if mso` en cada golden HTML.
