# Contrato: lectura de avisos en la consola de plataforma

Todas con `Authorization: Bearer <token de operador>` (`RequireOperador`). Sin sesión: 401. Un token
del POS no valida aquí (otra firma).

## GET /api/v1/platform/webhooks

Query (todos opcionales; un valor presente e inválido → 400 `validation`):

| Parámetro | Valores |
|---|---|
| `platform` | `uber-eats` · `didi` |
| `company` | id numérico · `none` (solo sin empresa) |
| `branch` | id numérico (exige `company` numérico) |
| `outcome` | `accepted` · `duplicate` · `rejected` · `failed` |
| `from`, `to` | `YYYY-MM-DD`, día de negocio; por omisión los últimos 7 días |
| `page` | ≥ 1 (páginas de 50) |

200:

```json
{
  "items": [
    {
      "id": 812, "receivedAt": "2026-12-09T23:52:46Z", "platform": "uber-eats",
      "eventType": "orders.notification", "externalStoreId": "…",
      "company": {"id": 2, "name": "…"} , "branch": {"id": 5, "name": "…"},
      "outcome": "rejected", "reason": "wrong_environment", "statusCode": 400,
      "environmentHeader": "…", "environmentUnknown": false, "bodyBytes": 412
    }
  ],
  "total": 1, "page": 1, "pageSize": 50
}
```

`company` y `branch` son `null` cuando no se resolvieron. `items` siempre arreglo.

## GET /api/v1/platform/webhooks/{id}

200: lo mismo que un renglón de la lista, más:

```json
{
  "headers": {"environment": "…", "contentType": "application/json", "userAgent": "…", "hasSignature": true},
  "failureKind": null, "bodyTruncated": false, "bodyOmitted": false,
  "body": "{…}", "bodyIsJson": true
}
```

`body` es UTF-8 con reemplazo de bytes inválidos; `null` si se omitió. 404 si no existe.

## GET /api/v1/platform/webhooks/branches?company={id}

200: `{"items": [{"id": 5, "name": "…"}]}` — sucursales que aparecen en el registro de esa empresa.
`company` obligatorio y numérico.

## Puerta pública (sin cambio de forma)

`POST /api/v1/webhooks/{uber-eats|didi}` responde lo mismo que hoy, salvo: un aviso de Uber firmado
con ambiente desconocido, o en un sistema de pruebas con cualquier ambiente, ahora responde 200 y se
procesa. Un aviso no autenticado responde 401 diga lo que diga `X-Environment`.
