# Correos y reenvío de reportes

Notas de mecánica de esta área: lo que no se ve en el código y ya costó un defecto. Se leen **antes**
de tocar cualquier correo del servidor, su plantilla o el reenvío de reportes (spec 103).

## Una sola base, y el tipo la vuelve obligatoria

- **Fuente**: `emails/*.mjml` (piezas `_head`, `_brand`, `_title`, `_hero`, `_button`, `_sections`,
  `_body`, `_after`, `_foot`; correos `report`, `password_reset`, `server_alert`). Se compila con
  `cd web && bun run compilar-correos` a `server/internal/mailtpl/templates/*.html.tmpl`; CI falla si
  la salida versionada no coincide. El texto plano es a mano: `templates/*.txt.tmpl` con
  `base.txt.tmpl`.
- **Estilo**: opción B elegida por el dueño, según el resumen diario de ventas de Square para
  restaurantes (fuentes en `specs/103-…/research.md`, R9). Letra del sistema, sin fuentes web, sin
  degradados, color solo en el botón y en el texto del estado. **No nombres Roboto ni Open Sans en la
  pila de letras**: MJML mete solo el `@import` de Google Fonts; lo vigila una prueba.
- **`mailer.Send` solo acepta un `mailtpl.Message`**, y solo los `Render…` de `mailtpl` lo
  construyen. Un correo armado a mano no compila. Un correo nuevo: su `.mjml` con `_head` (o su propia
  base marcada `egb-dev-base`, como el aviso de error), su `.txt.tmpl`, su `Render…` y su golden.
  `TestEveryTemplateUsesTheBase` falla si falta cualquiera.
- **`html/template` borra los comentarios condicionales de Outlook** (`<!--[if mso]>…`). Sin ellos,
  Outlook de escritorio estira el cuerpo a todo el ancho. `mailtpl` los cambia por marcadores antes de
  parsear y los restaura después; nada dinámico puede ir dentro de uno (truena al arrancar). Antes de
  la 103 el correo de avisos salía sin ellos y el golden lo había congelado así.
- **Estilos con valores dinámicos**: `html/template` sanea el CSS de un `style` a `ZgotmplZ` si el
  valor no es seguro. El color del estado va como `template.CSS` (`Diff.Color`).
- **Logo de la empresa**: el del ticket, en línea por `cid:logo` (`multipart/related`). Se aplana
  sobre blanco (un PNG transparente desaparece en el oscuro de Gmail) y lleva ancho y alto calculados
  a 48 px de alto, tope 200 de ancho (Outlook usa los atributos). WebP no se manda: Outlook de
  escritorio no lo pinta. Sin logo o sin empresa en la sesión, cabecera solo con nombre
  (`app.MailBrand`).
- **Encabezados**: asunto en RFC 2047, `Date` y `Message-ID` con el dominio del remitente.

## Reenvío de reportes (`POST /reports/resend`)

- **Permiso `reports.resend`** (0134), heredado por admin y gerente. El Down de la 0134 se niega con
  cualquier ajuste de empresa sobre el permiso (dado o quitado): el Up no los repone.
- **Se arma con los datos guardados del día, no con los de hoy**:
  - Cierre: las consultas del correo automático, por día de negocio; sin turnos cerrados, 422.
  - Mañana: los avisos abiertos a la hora en que salió el resumen de ese día (`MorningSentAt`, solo
    envíos `sent`/`empty`); si no salió, la hora configurada.
  - Avisos de un día: los abiertos ese día de negocio, en un solo correo.
  - «Qué comprar» sale de las existencias de HOY: solo va si el día pedido es hoy.
- **No toca los envíos automáticos** (`daily_summary_sends`, `notification_email_sends`,
  `notifications.email_state`).
- **Límites**: candado de 5 min por empresa, reporte, día y destino (409), y topes de 10 por persona
  y 30 por empresa por hora (429 con `Retry-After`; la hoja dice cuántos minutos faltan). Los tres son
  INCR atómicos y cierran si Redis falla. Los topes se cobran **dentro** de la transacción, después
  de saber que hay algo que mandar: un 422 («ese día no tiene cierre») no gasta cupo. Si el envío no
  sale, el candado se suelta.
- **Mañana sin avisos abiertos** responde «esa mañana no había avisos abiertos», distinto de un día
  sin avisos: el día pudo tenerlos después de la hora del resumen.
- **Bitácora**: `report.resent`, grupo caja, `entity_id` = día como `AAAAMMDD`, `after` con reporte,
  día y destinatarios pedidos. Se escribe antes de mandar, en la transacción que lee los datos.
- **Probar en local**: la API local manda a mailpit solo si `SMTP_HOST` no viene del entorno
  (`dev-api.sh` lo fija a `localhost`). El `deploy/.env` de un worktree trae el servidor de correo real:
  con una base restaurada de producción, un `SMTP_HOST` exportado en la terminal mandaría resúmenes a
  personas reales. Al levantar la API para probar correos, fija `SMTP_HOST=localhost SMTP_PORT=11NN`.
