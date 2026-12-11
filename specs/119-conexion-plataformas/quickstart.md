# Quickstart: validar 119

1. Backend: `cd server && go test ./internal/uber/ -run Integration` — incluye el caso apagado→encendido con avisos en false (#471).
2. Web: `cd web && bun run vitest run src/features/plataformas` — la hoja sin «otro sistema»; la pestaña con un solo «Agregar tienda».
3. Pantalla: `make start` del worktree (web :3019), entrar como admin, Plataformas › Conexión en las tres pestañas a 1280×854: el bloque de acceso, la lista de tiendas sin desplazarse con tres tiendas y una sola entrada para agregar.
4. Prueba con usuario nuevo (subagente) a 1280×854: SC-001 y SC-002 del spec.
