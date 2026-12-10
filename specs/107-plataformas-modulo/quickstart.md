# Quickstart: validar la feature 107 en local

Prerrequisitos: `make start` del worktree arriba (API :8007, web :3007), base restaurada con
`make db-restaurar`, usuario admin de `deploy/.env` del worktree.

1. **Migración**: `make db-migrate` aplica 0140; `make test-integration` corre la prueba de la 0140
   contra el respaldo restaurado con dos empresas (relleno, Down y aislamiento).
2. **Precio por tienda** (integración): `go test ./internal/integration -run 'StoreBranch|StorePrice'`
   con dos tiendas de Uber en la misma sucursal: cada lectura copia sus precios; la captura manual
   cobra el de la tienda; el mismo producto en las dos toma la de menor id; otra sucursal e inactiva
   no cuentan; el menú y el cobro dan lo mismo.
3. **Dominio**: `go test ./internal/domain -run 'PriceSync|SettlementsFilter'`.
4. **Web**: `cd web && bun run vitest run` (nav, pestañas, liquidaciones, alarma).
5. **Pantalla**: abrir `http://localhost:3007`, menú lateral → Plataformas. Con dos tiendas de Uber
   (crear la segunda desde Conexión; en local las tiendas disponibles salen simuladas si
   `PLATFORM_ORDERS_SIMULATED=true`), revisar a 1280×854 y a 1024×600: conteo «2», chips, cambio de
   tienda, Liquidaciones con cifras = lista, capturar una liquidación desde un renglón.
6. **Timbre**: `bun run vitest run src/shared/entrantes/alarma.test.ts` (pico entre 0.95 y 1.0).
