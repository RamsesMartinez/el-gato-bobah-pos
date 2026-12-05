# Quickstart: Referencia de pedido

Contra el `make start` del worktree (API :8006, web :3006), base restaurada con `make db-restaurar`.

1. `cd server && go test ./internal/domain -run OrderReference` — tabla verde.
2. `make test-integration` — incluye la migración contra base restaurada con dos empresas y más de
   una sucursal, `inTheThreeCases` de `GET /branches` y de la búsqueda por referencia, la
   concurrencia de dos pedidos en el mismo turno y el respaldo anónimo.
3. `cd web && bun run vitest run` — incluye la prueba que truena con un `#N` nuevo.
4. En el POS a 1280×854: crear un pedido → el ticket y la comanda muestran 18 caracteres, sin `#`.
5. Ajustes del negocio → Sucursales → cambiar el código a `cen` → se guarda `CEN`; el pedido
   siguiente empieza por `CEN000`; el anterior conserva el suyo.
6. Ventas → buscar la referencia en minúsculas → aparece; buscar `#<n>` de un pedido viejo del
   periodo → aparece.
7. Cerrar los pedidos de prueba (entregar y cobrar).
