# Quickstart: validar el estado de la tienda en local

Prerrequisitos: worktree con `make start` arriba, base restaurada (`make db-restaurar`),
`PLATFORM_ORDERS_SIMULATED=true` y `UBER_EATS_ENV=sandbox` en `deploy/.env`, una conexión de Uber
activa en la base (la del respaldo).

1. `cd server && go test ./internal/domain/ ./internal/uber/ ./internal/app/` — verde.
2. `make test-integration` — incluye permisos, RLS en tres casos, bitácora y la 0147.
3. Entrar como cajero a 1024×600 → Pedidos: el chip de Uber dice «Abierta». Tocarlo → «30 min» →
   «Pausada · vuelve a las HH:MM». En otra pestaña, el estado cambia en ≤ 60 s.
4. «Reabrir» → «Abierta». Bitácora: dos renglones con quien lo hizo.
5. Como admin → Plataformas › Resumen → «Preparación: 15 min» → 20 → se ve 20; mesero no ve las
   acciones y `curl -X POST …/pause` con su token responde 403.
6. `bun run build && bun run preview` y repetir 3.

Contra Uber (lo hace el dueño, fuera de este flujo): en la tienda de prueba, pausar 15 min desde el
POS, ver en Uber Eats Orders que los pedidos quedaron pausados, reabrir, y confirmar que el aviso
`store.status.changed` refresca la tableta.
