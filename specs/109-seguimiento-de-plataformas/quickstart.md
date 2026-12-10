# Quickstart: validar el seguimiento de pedidos de plataforma

Todo en local, en el worktree, con `make start` arriba y `PLATFORM_ORDERS_SIMULATED=true`.

1. Pruebas: `cd server && go test ./internal/domain/ ./internal/uber/ ./internal/app/` y
   `make test-integration` (migración 0142, aviso una sola vez con dos entregas concurrentes,
   pedido del local sin aviso, RLS en los tres casos de las consultas nuevas). `cd web && bun run vitest run`.
2. Restaurar datos: `make db-restaurar`.
3. Sembrar pedidos de plataforma: `make entrantes-de-prueba n=2`, aceptarlos en el tablero.
4. «Entregar todo» en uno: el pedido se cierra sin aviso en pantalla; en la base,
   `ready_state = 'sent'` en ≤ 10 s (decisor simulado).
5. Seguimiento: el decisor simulado no da seguimiento; para ver la tarjeta, poner a mano
   `delivery_state`, `courier_name`, `courier_vehicle`, `pickup_eta` en la fila del pedido entrante
   (como owner, solo en local) y mirar «En curso» y «Cerrados» a 1024×600.
6. Contra el sandbox de Uber (solo tienda de prueba b876513b…, nunca la real): lo hace el
   orquestador con un pedido real del sandbox; se espera `ready_state = 'sent'` y
   `delivery_state = 'unassigned'`. El efecto en la app del cliente no es verificable ahí.
7. Cerrar lo creado: entregar y cobrar todo pedido de prueba.
