# Quickstart: probar el conector de DiDi en local

Worktree `egb-105-conector-didi`, infraestructura `n=5` (API :8005, web :3005).

## Preparación

1. `deploy/.env` del worktree: `DIDI_ENV=sandbox` y `PLATFORM_ORDERS_SIMULATED=true` (solo
   desarrollo: DiDi simulado acepta cualquier App ID numérico y secreto de 16+ caracteres, da enlace
   y token de mentira y confirma sin hablar con DiDi).
2. `make start` y `make reset-admin` (crea el admin si no existe).
3. Base restaurada opcional: `make db-restaurar` (trae el catálogo y las parejas reales).

## Conectar (pantalla, 1024×600)

1. Ajustes → Plataformas → «Conectar con Didi»: App ID `5764607636157235207`, App Secret de 32
   caracteres → «Comprobar y guardar» → «Conectada · App ID termina en 5207».
2. «Conectar una tienda» → Didi → nombre → «Conectar».
3. En la tienda: «Autorizar en DiDi» abre el enlace (simulado); «Ya autoricé» → «Ligada · el acceso
   vence el …».

## Mandar un pedido firmado

```bash
make didi-aviso-de-prueba tipo=orderNew   # firma con el secreto capturado y lo manda a :8005
make didi-aviso-de-prueba tipo=orderCancel pedido=<order_id>
```

Esperado: respuesta `{"errno":0,"errmsg":"ok"}`; en segundos el pedido aparece en cocina con el folio
de DiDi y cobrado; repetir el mismo aviso no crea otro; `orderCancel` lo deja cancelado con
«Cancelado en DiDi». Al terminar: entregar o cancelar los pedidos de prueba (no dejar abiertos).

## Pruebas automáticas

- `cd server && go test ./internal/domain/ ./internal/didi/ ./internal/app/ ./internal/httpapi/`
- `make test-integration` (aislamiento con `inTheThreeCases`, recepción, aceptación, cancelación).
- `cd web && bun run vitest run src/features/admin/PlataformasPage.test.tsx`
