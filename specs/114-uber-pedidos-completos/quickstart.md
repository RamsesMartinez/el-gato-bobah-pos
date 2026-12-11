# Quickstart: validar en local

Prerrequisitos: `make start` del worktree (API :8014, web :3014), base restaurada
(`make db-restaurar`), `PLATFORM_ORDERS_SIMULATED=true` en `deploy/.env` del worktree. Nada habla
con Uber.

1. **Pruebas automáticas**: `cd server && go test ./internal/domain/ ./internal/uber/ ./internal/app/`
   y `make test-integration` (cancelar hacia Uber, `orders.failure` en 4 casos, alergias de punta a
   punta, migración 0147). `cd web && bun run vitest run`.
2. **Alergias**: sembrar un pedido entrante con alergias (`make entrantes-de-prueba n=1` con el
   cuerpo de ejemplo de contracts/uber.md, o el aviso firmado de la prueba de integración). En
   «Por aceptar» la alergia se ve en su platillo; aceptar; la comanda y el tablero la muestran.
3. **Cancelar**: en el tablero, ⋮ → «Cancelar pedido» de un pedido de Uber aceptado; aparece la
   lista de motivos; elegir «Se acabó un producto»; sale del tablero. Con el simulador forzado a
   fallar (prueba de integración), el pedido sigue.
4. **Usuario nuevo** a 1024×600 contra :3014: cancelar un pedido de Uber y leer una alergia sin
   ayuda.
5. Pedidos de prueba creados: entregarlos y cobrarlos, o cancelarlos, antes de terminar.

En la tienda de prueba de Uber (la sesión que orquesta, después del merge): encender
`webhooks_version` 1.0.0 y pedir a Uber las alergias; un pedido con alergia y una cancelación desde
el POS.
