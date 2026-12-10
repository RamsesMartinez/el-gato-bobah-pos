# Quickstart: Avisos de plataformas auditados

Contra el `make start` del worktree (`.env.worktree.local`: API `:8006`, web `:3006`), base local.

## 1. Regresión del ambiente (backend)

```bash
cd server && go test ./internal/domain -run 'ClassifyEnvironment|WebhookDelivery' -v
make test-integration   # incluye TestSignedNoticeWithUnexpectedEnvironmentIsNotLost
```

Esperado: el test de integración, corrido sobre `develop`, falla con «aviso firmado rechazado por
ambiente»; con el arreglo pasa.

## 2. Registro de avisos (a mano)

```bash
curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:8006/api/v1/webhooks/uber-eats \
  -H 'X-Environment: Sandbox-Prueba' -H 'X-Uber-Signature: 00' -d '{"event_id":"x","meta":{"user_id":"t"}}'
```

Esperado: 401. En la consola (`bun run dev:consola`, :3100) → Avisos: un renglón «rechazado · firma o
tienda no reconocida», sin empresa, con el ambiente `Sandbox-Prueba` y el cuerpo. En mailpit
(`:8206`): un correo «Aviso rechazado» sin el cuerpo.

## 3. Consola

- Filtrar por plataforma, empresa, «sin empresa», resultado y fechas; el total cambia con el filtro.
- Abrir un renglón: encabezados, metadatos, cuerpo con formato.
- Con un token del POS, `GET /api/v1/platform/webhooks` → 401.

## 4. Extra

```bash
bash scripts/tests/nuevo-worktree-test.sh
```

Esperado: pasa con `n=106` (puertos `5506…`, proyecto `egb106`).
