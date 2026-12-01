# Quickstart: Pedidos de plataforma a mano

Todo en local, contra el `make start` del worktree con un respaldo de producción restaurado
(`make db-restaurar dump=…`). Las capturas van a `test-results/` o al scratchpad, nunca al repo.

## 1. Backend

```bash
cd server && go build ./... && go test ./...
make test-integration   # Postgres de pruebas del worktree (5602)
```

Debe pasar, entre otros:

- `TestChargeCorrection*` (domain): la tabla de reglas de [data-model.md](data-model.md).
- `TestModifierEditPlan*` (domain): mín/máx por grupo, «No Aplica» excluyente, precio con pagos.
- `TestChargeCorrectionKeepsClosedShiftSummary` (integración): tras corregir un pago «en línea» de
  un turno cerrado, la suma de pagos del turno por método = la foto del corte, método por método.
- `TestChargeCorrectionNeverTouchesClosedShiftCash`: un pedido con efectivo de turno cerrado se
  rechaza y nada cambia.
- `TestLineModifiersEditRestocksAndDepletes`: la opción que sale repone sus movimientos y la que
  entra descuenta su receta; nada más se mueve.
- `inTheThreeCases` bajo `appRoleStore` para las tres operaciones.
- `TestEveryToolMatchesItsRouteGate`, `TestEveryWriteToolWithIDsDeclaresItsRefs`.

## 2. MCP (contra la API local, con un token de admin)

1. `order_charge_correct` con `order_id` de un pedido de plataforma cobrado en un turno cerrado,
   `discount: "50"`, `discount_absorbed_by: "store"`, `reason` → vista previa: total baja 50, el pago
   «en línea» baja 50, `sessionClosed: true`. Nada cambió (`order_get`).
2. La misma con `dry_run: false` e `idempotency_key` → `order_get`: descuento 50, absorbente tienda,
   saldo 0. Repetir con la misma llave → misma respuesta, sin segundo cambio.
3. `order_line_modifiers_set` cambiando un aderezo de $0 por otro de $0 en un pedido pagado → vista
   previa con insumos a reponer y descontar; aplicar; revisar los movimientos del pedido.
4. `order_platform_ref_set` con un folio que ya usa otro pedido → `attention` con ese pedido.

## 3. Pantalla (Historia 4)

A 1280×854 con `hasTouch` (y 1024×600 como modo angosto): capturar el pedido de Uber del caso
(ramen con extra, papas con dos aderezos, uno de cortesía), teclear el total del portal, corregir el
precio viejo desde el renglón y terminar con diferencia $0 sin descuento. Luego un pedido con
promoción: registrar «Promoción de la plataforma», absorbida por la tienda, y enviarlo. Cerrar
(entregar y cobrar con el método de su plataforma) todo lo creado.
