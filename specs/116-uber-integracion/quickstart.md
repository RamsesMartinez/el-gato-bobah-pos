# Quickstart: probar la 116 en local

1. En `deploy/.env` del worktree: `UBER_EATS_ENV=sandbox` y `PLATFORM_ORDERS_SIMULATED=true`;
   `make start`; datos con `make db-restaurar`.
2. Entrar como admin a `http://localhost:3016/plataformas/conexion`, pestaña Uber Eats, con el acceso a
   la app capturado (en simulación cualquier Client ID y secreto).
3. «Conectar con Uber Eats» → regresa a `/plataformas/uber/regreso` → elegir una tienda → «Listo».
   La tienda aparece en «Tus tiendas»; la bitácora tiene `platform_store.connected`.
4. Abrir su configuración: recibe pedidos y avisos de entrega con sus valores; apagar y encender cada
   uno; la bitácora tiene `platform_store.integration_changed` con antes y después.
5. Desconectar: escribir el nombre, confirmar. La tienda queda inactiva; reconectar la reactiva con
   su emparejamiento.
6. Volver a abrir la liga de regreso con el mismo `state`: «Esta conexión ya se procesó».
7. Pruebas: `cd server && go test ./internal/uber/ ./internal/domain/ ./internal/app/`,
   `make test-integration`, `cd web && bun run vitest run`.

En la tienda de prueba de Uber (lo hace la sesión que orquesta): registrar la liga de regreso de
app-dev en la app de prueba, conectar la tienda de prueba, leer, apagar y encender pedidos y avisos
de entrega, y desconectar y reconectar.
