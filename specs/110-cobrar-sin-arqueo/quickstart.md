# Quickstart: Cobrar sin abrir caja

Contra el `make start` del worktree (`http://localhost:3010`), base restaurada, a 1024×600.

1. Con la caja principal cerrada, Ajustes del negocio › Caja → encender «Cobrar sin abrir caja» y
   confirmar. Con la caja abierta, el intento dice que hay que cerrarla.
2. Vender: sin franja de caja cerrada; tomar un pedido y cobrarlo en efectivo, con tarjeta y por
   partes. Entregar y cobrar todo lo creado.
3. Ventas del día: cada cobro una vez, por método y con su propina.
4. Caja: dice que el negocio cobra sin abrir caja.
5. Apagar el ajuste, abrir caja: el pedido ya cobrado no aparece en las ventas del turno.

Pruebas: `cd server && go test ./...`, `make test-integration`, `cd web && bun run vitest run`.
