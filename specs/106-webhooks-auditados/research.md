# Research: Avisos de plataformas auditados

## R1. Regla de ambiente con la firma primero

**Decision**: `RecibirAviso` lee el sobre, resuelve la tienda con la firma (`resolverTienda`) y SOLO
después consulta `domain.ClassifyEnvironment(own, received)`:

| Este sistema | Recibido (trim + minúsculas) | Resultado |
|---|---|---|
| cualquiera | `""` | `EnvMatch` → procesa |
| cualquiera | igual a `own` | `EnvMatch` → procesa |
| `production` | `sandbox` | `EnvRejected` → `ErrAmbienteEquivocado` → 400 |
| `production` | otro | `EnvUnknown` → procesa y avisa |
| `sandbox` | otro (incluye `production`) | `EnvUnknown` → procesa y avisa |

**Rationale**:
- La vara del dueño: «el cliente quiere el 100% de sus pedidos, ni uno menos» y «producción nunca
  acepta un aviso de sandbox». Un valor desconocido NO se puede atribuir a sandbox; lo que sí ata un
  aviso a este ambiente es que la firma valide con la llave de una tienda conectada en ESTA base. Las
  tiendas de prueba de Uber tienen otros identificadores y no están conectadas en producción, así que un
  aviso de sandbox que llegara a producción con un valor raro cae en «firma o tienda no reconocida»
  (401), no en un pedido.
- El sistema de pruebas acepta incluso `production`: su base solo tiene tiendas de prueba, y rechazar
  ahí es exactamente lo que perdió el pedido del 2026-12-09 (el valor que llegó no era `sandbox`).
- El 400 se queda para producción + `sandbox`: reintentar no cambia el encabezado.
- Con la firma primero, un aviso falso recibe 401 diga lo que diga el encabezado: deja de haber el
  oráculo de «tu encabezado de ambiente está mal» (el de tiempo por tienda conocida sigue, y es previo).
- **La regla no es un control contra atacantes**: `X-Environment` no va firmado. Protege de un mal
  enrutamiento. La barrera real contra un aviso de sandbox en producción es que la tienda de prueba no
  esté conectada en producción; por eso el correo de `EnvUnknown` lleva empresa y tienda.
- `own` sale SOLO de `UBER_EATS_ENV`, nunca de `APP_ENV` (api-dev corre con `APP_ENV=production`). Con
  `UBER_EATS_ENV` vacío la puerta de Uber responde 404, como DiDi apagado.
- **Antes de subir a producción** se observó en api-dev el valor real que manda sandbox: es
  `production`, así que no hay valor que rechazar (ver docs/mecanica/plataformas.md). Esta feature llega solo a develop.

**Alternatives considered**:
- *Rechazar lo desconocido con 5xx para que Uber reintente mientras alguien mira*: el pedido vence a
  los 11.5 min; el reintento casi nunca alcanza a una persona.
- *Interpretar subcadenas («contiene test» = sandbox)*: adivina un valor que no conocemos; se registra
  y se decide con el dato real.
- *Ignorar el encabezado*: perdería la única barrera contra un aviso de sandbox con una tienda que
  alguien conectó en producción por error.

## R2. Dónde se escribe la auditoría

**Decision**: el handler escribe la respuesta, hace `Flush` y DESPUÉS registra (con la base lenta, la
plataforma no espera; DiDi corta a los 6 s). El handler arma un `app.WebhookDelivery` (plataforma, encabezados de la lista permitida,
bytes leídos, si excedió, código de respuesta) y, cuando el servicio ya respondió, lo completa con lo
que el servicio resolvió (empresa, conexión, tienda, tipo de evento, ambiente desconocido) y llama a
`WebhookAuditService.Record`. Una sola inserción, con `context.WithoutCancel` + 2 s. Si falla:
`slog.Error("webhook_audit_failed", …)` con SQLSTATE y clase, nunca `PgError.Detail` (un `check`
violado trae «Failing row contains (…)» con el cuerpo), y la respuesta no cambia.

Para eso `RecibirAviso` y `ReceiveDiDiWebhook` devuelven su resultado PARCIAL también cuando hay
error (empresa y conexión ya resueltas, tipo de evento leído).

**Rationale**: un renglón por petición, sin `update`, deja al rol del negocio con `insert` sin
necesidad de leer lo de otros; y escribir al final evita dos viajes por aviso.

**Alternatives considered**: insertar al entrar y actualizar al salir (dos escrituras, y el rol
necesitaría `update`); escribir desde un middleware (no sabe la empresa resuelta ni el tipo de evento).

## R3. Forma de la tabla

**Decision**: `platform_webhook_deliveries` (ver [data-model.md](data-model.md)).
- `company_id` NULLABLE con FK a `companies` (`on delete cascade`, como el resto); RLS encendido con
  la política de empresa de siempre (`nullif(current_setting('app.company_id', true), '')`), más:
  - inserción para `gatobobah_app`: `company_id is null or company_id = <empresa de la sesión>`;
  - lectura para `gatobobah_platform`: `using (true)` (mismo patrón que `usage_daily`, 0069).
  Así la recoge `TestEveryCompanyTableIsIsolated` sin excepción y un rechazado sin empresa no lo ve
  ninguna empresa (su `company_id` es null y la política compara contra la de la sesión).
- `branch_id`, `connection_id` sin FK: son copia de lo que se resolvió en ese momento, como el nombre
  de la sucursal (`branch_name`). Un aviso de auditoría no debe desaparecer ni cambiar porque alguien
  borró o renombró una conexión.
- `body bytea`: bytes arbitrarios de una puerta pública. La consola lo muestra como UTF-8 con
  reemplazo de lo inválido.

**Alternatives considered**: tabla sin `company_id` (con `resolved_company_id`): esquiva la vigilancia
del catálogo en vez de cumplirla. Dar a la consola `select` sobre `branches`: amplía una barrera para
pintar un nombre.

## R4. Protección contra abuso

**Decision**:
- Lo que el límite por IP corta (429, 300/min/IP) no llega al handler y no se guarda.
- Todo aviso NO autenticado (`unauthenticated`, `invalid`, `too_large`, `platform_disabled`: todos los
  fabrica cualquiera; `invalid` y `too_large` salen antes de la firma):
  - cuerpo recortado a **8 KB** (la cabeza basta para ver el formato; los autenticados guardan 64 KB);
  - `platform_disabled` sin cuerpo;
  - si el sobre nombra una tienda conectada (hubo candidata activa: la falla real más probable es una
    llave rotada), cuerpo de 8 KB con su propio cupo de 30 por minuto; si no, cupo compartido de 30
    por minuto; agotado el cupo, `body = null` y `body_omitted = true`;
  - **tope de renglones** no autenticados anónimos por proceso: 60 por minuto y 5,000 por día; lo que
    excede no se escribe, se cuenta en memoria y sale una línea `webhook_audit_dropped` por minuto con
    el conteo por plataforma y razón;
  - **presupuesto diario de cuerpos** no autenticados por proceso: 20 MB; agotado, `body_omitted`;
  - lo que nombra una **tienda conectada** (candidata activa) va por su propio presupuesto: 20 renglones
    por minuto por tienda, con cuerpo de 8 KB. Un barrido anónimo no desplaza el renglón del aviso real
    con la llave rotada, y uno que nombre la tienda X solo afecta a X.
- El limitador por IP agrupa IPv6 por /64 (`rateKeyIP`): con la dirección completa, un /64 da cubetas
  sin fin.
- El correo se agrupa por plataforma + razón (R5): un barrido son dos correos por ventana.

**Rationale**: el peor caso sin cupo es ~19 MB/min por IP (300 × 64 KB). Como nada se poda (decisión
del dueño), el tope que importa es el anual: con 20 MB/día de cuerpos y 5,000 renglones/día (~2.5 MB)
lo anónimo queda en ~8 GB/año por proceso en el peor caso sostenido (estimado), contra ~250 GB/año con
solo topes por minuto (revisión de db-architect). Las tiendas conectadas son pocas y reales, así que su
presupuesto por tienda no abre un barrido. Sin esos topes, un barrido sostenido llena el disco de la VM y Postgres deja de aceptar escrituras:
el mostrador dejaría de cobrar por una tabla de auditoría (revisión de db-architect, H1). `// ponytail:` en el contador: es por proceso (dos durante una subida azul/verde); si un
barrido real lo pide, se mueve a Redis.

**Alternatives considered**: no guardar los no autenticados (contradice FR-005); cupo en Redis (más
piezas para un caso que hoy no existe).

## R5. Correo

**Decision**: `domain.ServerAlert` gana `Title string`; `AlertEmail` usa `Title` en lugar de «Error
500» cuando viene. `domain.WebhookAlert(d)` arma la alerta: `Method "POST"`, `Route
"/api/v1/webhooks/{plataforma}"`, `Kind "webhook:<plataforma>:<razón>"` (la llave de agrupamiento ya
es método+ruta+tipo), `CompanyID` si se resolvió, y un mensaje con plataforma, razón y el ambiente
recibido saneado. Sin cuerpo, sin encabezados más allá del ambiente.

Se avisa SOLO lo que exige firma válida: `wrong_environment` y todo aviso procesado con `EnvUnknown`
(con empresa y tienda, para notar una tienda de prueba conectada en producción). No se avisa:
`accepted`, `duplicate`, `failed` (responde 5xx y la plataforma reintenta), ni ningún rechazo sin
autenticar: cualquiera lo fabrica, con dos peticiones cada 15 minutos por llave saldrían cientos de
correos al día por la misma cuenta SMTP que manda los restablecimientos de contraseña, y la cola del
Notifier es la misma de los 500 (revisión de security-auditor, H2). Esos quedan en la consola y en
`webhook_no_autenticado`. El `Kind` se arma solo con valores de lista cerrada, nunca con texto del
cliente.

**Alternatives considered**: un Notifier aparte (duplica la ventana y la cola).

## R6. Encabezados guardados

**Decision**: lista cerrada leída en el handler: `X-Environment` (128 caracteres), `Content-Type`
(256), `User-Agent` (256) y `has_signature` (Uber: `X-Uber-Signature` no vacío; DiDi:
`didi-header-sign` no vacío). Recorte por runas con `domain.TruncateHeader`; los caracteres de control
se reemplazan para que el valor no rompa una tabla ni un correo.

Además de recortar, `domain.CleanText` deja todo campo de texto en UTF-8 válido sin `\0`, sin
caracteres de control ni de formato Unicode (U+200B, U+202A–202E, U+2066–2069): un `\0` en un
identificador hacía fallar el `insert` (22021) y el aviso no dejaba renglón. La consola pinta el cuerpo
y los encabezados como texto, nunca como HTML.

## R7. Lectura en la consola

**Decision**: `PlatformService` (rol `gatobobah_platform`) con `ListWebhookDeliveries`/
`CountWebhookDeliveries` (mismo `where`, en el mismo archivo), `GetWebhookDelivery` y
`ListWebhookDeliveryBranches` (sucursales distintas que aparecen en el registro de una empresa).
Orden fijo por `received_at desc, id desc`. Fechas `from`/`to` en día de negocio
(`America/Mexico_City`), validadas por `domain.WebhookDeliveryFilter.Validate`; `company=none` filtra
los sin empresa. Página de 50.

## R8. Extra: worktrees de tres dígitos

**Decision**: `worktree-env.sh` acepta 1–999. Puertos con `P = N % 100` (si da 0, `P = 100`):
la 106 usa los mismos puertos que tendría la 6, que lleva meses cerrada; si un puerto está ocupado por
otro proceso, el chequeo que ya existe lo dice y no escribe nada. `COMPOSE_PROJECT_NAME=egb<N>` con el
número completo, para que un worktree vivo de la 6 y uno de la 106 no compartan contenedores.
`nuevo-worktree.sh` espera `/readyz` en el `BACKEND_PORT` que escribió `worktree-env`, no en
`8000+N`. Prueba en `scripts/tests/nuevo-worktree-test.sh` con `n=106`.

**Alternatives considered**: otra fórmula de puertos (`5500+N` con N ≤ 999) choca con los rangos de
los otros servicios.
