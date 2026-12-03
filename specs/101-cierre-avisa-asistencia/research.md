# Research: cierre de caja con aviso de asistencia

## Dónde vive el ajuste
- **Decision**: columna en `business_settings`, junto a `cash_difference_tolerance` (0114).
- **Rationale**: es configuración de caja por empresa con el mismo permiso y la misma pantalla que la tolerancia; la tabla ya tiene RLS y está en `TestEveryCompanyTableIsIsolated`.
- **Alternatives**: `attendance_settings` (lo propone finanzas «como `attendance_enabled`»): la descarta que el permiso para cambiarla es el de configurar la caja, no el de asistencia, y la pantalla que la muestra es Caja › Administrar. Un booleano: descartado; dos valores con nombre leen mejor en la bitácora y dejan lugar a un tercero sin migrar el tipo.

## Tipo de la columna
- **Decision**: `text` con `check in ('warn','block')`.
- **Rationale**: cambiar un `check` es barato; un `enum` de Postgres exige `alter type` fuera de transacción para crecer.

## Valor cero del modo en domain
- **Decision**: todo lo que no sea `warn` se comporta como `block`.
- **Rationale**: falla del lado de la regla de hoy si un camino olvida pasar el modo; nunca abre el cierre por omisión de código. El «avisar por omisión» lo pone la base (default + `coalesce`), que es donde el dueño lo decidió.

## Motivo recibido en «avisar»
- **Decision**: se guarda en el evento del aviso; no se exige permiso ni largo mínimo.
- **Rationale**: durante la subida una tableta con el front anterior puede mandar el cierre autorizado; rechazarlo sería volver a bloquear. Tirar el texto perdería lo que escribió quien cierra.

## Evento de bitácora
- **Decision**: `cash.closed_with_opener_clocked_in`, grupo caja, sujeto = quien abrió.
- **Rationale**: distinto de `cash.closed_without_opener_clock_out` porque no autoriza ni marca nada; quien filtre la bitácora por persona ve los dos.

## Selector en la pantalla
- **Decision**: `Segmented` (componente común, 44 px) con guardado al tocar.
- **Rationale**: dos opciones; el selector con íconos de Ajustes es para cambiar de vista, no para un ajuste.
