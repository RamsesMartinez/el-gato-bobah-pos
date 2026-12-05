# Quickstart — validar la 103 en local

Requisitos: `make start` del worktree arriba (API `:8004`, web `:3004`, mailpit `http://localhost:8204`),
base restaurada (`make db-restaurar`) o con datos de prueba, usuario con rol admin.

## A. Correos

1. `cd web && bun run compilar-correos` → sin errores y cada correo < 102 KB; `git diff --exit-code
   server/internal/mailtpl/templates` limpio.
2. `cd server && go test ./internal/mailtpl/...` → golden HTML y texto por correo;
   `TestEveryTemplateUsesTheBase` en verde. Quitar la marca de la base de un `.mjml`, recompilar →
   la prueba falla nombrando el correo.
3. En mailpit, disparar cada correo: cierre (cerrar un turno y esperar la pasada de 10 min, o
   reenviarlo, ver B), avisos (dejar un insumo bajo su mínimo), lista de compra («Enviarme por
   correo»), contraseña («¿Olvidaste tu contraseña?» con un usuario con correo).
   - Esperado: cabecera con el nombre y logo de la empresa (o solo nombre), cifra principal arriba,
     pestaña «Text» de mailpit con la versión de texto, pestaña «HTML check» sin errores graves.
   - Ver a 375 px (vista móvil de mailpit) y con el sistema en oscuro.

## B. Reenvío

1. Caja › Histórico, un corte de un día pasado → «Reenviar resumen del día» → «Otro correo»
   `prueba@ejemplo.com` → en mailpit llega con las cifras de ese día.
2. Repetir el toque en menos de 5 min → «Ya se mandó hace un momento.»; once reenvíos que sí salieron en una hora
   → «vuelve a intentar en N minutos».
3. Reportes › Bitácora → evento «Reenvió un reporte por correo» con el día y el destino.
4. Un día sin turnos cerrados → «Ese día no tiene cierre.»
5. Un usuario cajero (sin `reports.resend`) no ve el botón; `curl -X POST` con su token → 403.
6. `cd server && make test-integration` (o `go test ./internal/integration -run Resend`) →
   aislamiento en los tres casos.

## C. Filtro por mes

1. Abrir Ventas, Reportes, Gastos, Merma, Bitácora, Asistencia, Salud del inventario y Caja ›
   Histórico: todas muestran del día 1 del mes del negocio a hoy, con el chip «Mes» marcado.
2. Tocar «Mes» → hoja de meses; los meses posteriores al actual no se pueden tocar; ‹ a 2025 →
   febrero → periodo del 1 al 28 de febrero de 2025.
3. `bun run vitest run src/domain/rangoDeFechas` y las pruebas de cada pantalla → verde.
4. `bun run e2e` contra el worktree (1280×854) → verde.
