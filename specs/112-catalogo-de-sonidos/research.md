# Research: Catálogo de sonidos para el aviso de pedido entrante

## R1. De dónde salen los sonidos

- **Decision**: generados en el código del front con Web Audio (muestras calculadas en memoria),
  como ya se genera el timbre de la spec 093. Seis sonidos: Timbre (el de hoy), Campana, Tres
  pitidos, Grave, Marimba y Sirena corta.
- **Rationale**: obra propia del proyecto, sin licencia de terceros que rastrear (FR-013); cero
  bytes de audio que descargar o que se pierdan de la caché (FR-014, SC-005); el timbre de hoy
  sigue siendo exactamente el mismo código.
- **Alternatives**: archivos CC0 (freesound, etc.): cada uno pesa de 10 a 60 KB, hay que precargarlos
  y el service worker debe guardarlos o la primera alarma sin red suena muda; además la licencia de
  cada archivo hay que verificarla una por una. Descartado.
- **Licencia**: escrita en el encabezado de `web/src/shared/entrantes/sonidos.ts`: «generados por
  este código, obra propia, misma licencia que el repositorio; ningún sonido de plataforma».

## R2. Por empresa, sucursal o tableta

- **Decision**: por empresa (spec, «Decisiones tomadas»).
- **Principio VIII**: ¿se puede agregar después al mismo costo? Sí: un ajuste por sucursal que cae
  al de la empresa cuando está vacío es una tabla o columnas nuevas; no hay un hecho que hoy se deje
  de registrar. No se construye.

## R3. Dónde se guarda

- **Decision**: tres columnas en `business_settings` (sonido base, intervalo, volumen) y una en
  `delivery_platforms` (sonido propio, nulo = el base).
- **Rationale**: los dos ya son tablas por empresa con RLS, GRANT y la fila sembrada; la plataforma
  ya es la llave natural (una fila por plataforma de la empresa). Una plataforma que la empresa
  agregue después aparece sola, sin migración.
- **Alternatives**: una tabla nueva `incoming_sound_settings` (RLS, GRANT, siembra y prueba de
  aislamiento nuevas para tres valores: descartado); `jsonb` con mapa plataforma→sonido en
  `business_settings` (sin integridad contra la plataforma: descartado).
- **Sin check del id de sonido en la base**: el catálogo vive en el código; un check obligaría a una
  migración por sonido nuevo. Lo valida `domain`; un id desconocido suena como el timbre (spec,
  casos de borde). Intervalo y volumen sí llevan check: son rangos que no cambian.

## R4. Intervalo

- **Decision**: «se repite cada N s» = el periodo del ciclo (sonido + silencio), en {2, 3, 5, 10, 15}.
  Hoy el ciclo es de 2 s: el valor por omisión reproduce el de hoy muestra por muestra.
- **Rationale**: se sigue reproduciendo UN búfer en bucle (spec 093: un temporizador se frena con la
  pestaña en segundo plano); cambiar el intervalo es cambiar el largo del búfer. Todos los sonidos
  duran menos de 2 s, así que el mínimo nunca encima uno con otro.

## R5. Volumen

- **Decision**: amplitud = 0.97 × volumen/100, con volumen en {100, 75, 50, 25}. Sin silencio.
- **Rationale**: el volumen ya es la amplitud de las muestras (spec 107); bajar la amplitud no agrega
  nodos. 25 % es ~-12 dB: se oye en un local callado y nunca queda mudo.
- **Control**: un `Picker` o botones de 44 px, nunca `<input type=range>` nativo (su perilla mide
  ~16 px).

## R6. Varias plataformas pendientes

- **Decision**: se calcula el sonido de cada pendiente (el propio de su plataforma o el base); si
  todos coinciden suena ése, si no el base. Función pura en el front, con prueba.

## R7. Cómo se entera la tableta de un ajuste nuevo

- **Decision**: la consulta de ajustes se refresca con el mismo sondeo de 15 s que los pendientes y
  al guardar se invalida en la tableta que guardó. El sonido propio de cada pendiente viaja en la
  lista de pendientes (que ya se refresca por evento y sondeo).
- **Alternatives**: un evento nuevo por /events: más piezas para un ajuste que se cambia una vez al
  año. Descartado (VI).
- **Al cambiar mientras suena**: la alarma detiene la fuente y arranca otra con el búfer nuevo en el
  mismo paso: nunca dos encimadas ni un hueco mayor a un ciclo.

## R8. Escuchar

- **Decision**: la alarma expone `probar(ajuste)`, que reproduce una vez (sin bucle) el sonido al
  volumen dado en el mismo contexto de audio. El toque de «Escuchar» destraba el audio igual que
  cualquier toque. Si la alarma ya suena, la prueba suena encima una sola vez y la alarma sigue.
