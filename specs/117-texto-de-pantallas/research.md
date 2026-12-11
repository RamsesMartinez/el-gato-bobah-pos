# Research: Quitar el exceso de texto de las pantallas

## Recorrido

- **Decisión**: recorrer a 1024×600 con Playwright contra el `make start` del worktree, datos
  restaurados, y leer el código de cada pantalla para los estados que no se reproducen. Las
  respuestas de Uber se simularon solo para la captura; no se habló con Uber.
- **Resultado**: 50 capturas de Plataformas y 111 del resto, en `web/test-results/recorrido-117/`
  (ignorado por git). Ranking del resto por renglones sobrantes (estimado, contado en capturas):
  Impresión ~19, Negocio ~24 repartidos en 8 secciones, cierre de caja ~6, Caja › Administrar ~9,
  Editar producto ~13, Almacén ~10, Apariencia ~8, Receta ~7, Ventas y Reportes ~7, el resto ≤ 3.

## Alcance del PR

- **Decisión**: Plataformas completa + Impresión + Negocio.
- **Por qué**: el encargo pide Plataformas primero y luego por cuánto texto sobra; Impresión y
  Negocio son las dos primeras y son pantallas de configuración, sin riesgo para el cobro. El
  cierre de caja, siguiente en la lista, mezcla texto del servidor (`gate.reason`, `nextSteps`):
  recortarlo exige tocar los dos lados y va mejor en su propio PR.
- **Alternativas**: todo en un PR (más de 40 archivos y decenas de tests de pantallas de cobro en el
  mismo diff; demasiado para revisar bien).

## Dónde va lo que sobra

- **Decisión**: `InfoButton` existente envuelto en `LabelWithInfo`.
- **Por qué**: la constitución nombra `InfoButton`; 14 pantallas ya lo usan con el mismo patrón
  (estado local + texto debajo). Envolverlo evita repetir ~17 veces el `useState`.
- **Alternativas**: tooltip (no existe al tacto), diálogo de ayuda como el de impresión directa
  (dos toques para leer una frase).

## Lo que no entra aunque el recorrido lo propuso

- Quitar «Lo pone {plataforma}» de cada precio: lo exige la constitución donde se ve el precio.
- Quitar los rótulos «Client ID» / «Client Secret» sobre sus campos: un campo sin rótulo visible
  depende del placeholder, que desaparece al escribir.
- Renombrar los botones de pausa, juntar botones de Conteo, quitar la descripción del mosaico de
  producto: cambian la disposición; van a #466 con maqueta pendiente.
