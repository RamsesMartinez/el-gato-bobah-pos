# Quickstart: Tomar pedidos con la caja cerrada

Contra el `make start` del worktree (web `http://localhost:3008`, API `:8008`), base restaurada con
`make db-restaurar`, a 1024×600 con `hasTouch`.

1. Cerrar la caja principal (Caja › Cerrar).
2. Vender: se ve el catálogo y la franja «La caja está cerrada» (con «Abrir caja» si el usuario
   puede abrirla). Capturar dos productos y «Enviar»: sale la comanda, el pedido aparece en Pedidos.
3. Tocar «Cobrar»: aparece el aviso «Abre la caja para cobrar»; no se registra pago.
4. Abrir la caja. El pedido aparece en las ventas del turno abierto; cobrarlo y entregarlo.
5. Cerrar la caja: el corte cuadra y el pedido sale una vez.
6. Backend: `cd server && go build ./... && go test ./...` y `make test-integration`.
