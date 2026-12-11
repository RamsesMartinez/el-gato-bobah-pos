# Lo que se manda a Uber (spec 116)

Hosts por ambiente: prueba `sandbox-login.uber.com` / `test-api.uber.com`; producción
`auth.uber.com` / `api.uber.com`.

1. **Autorizar** (navegador): `GET {auth}/oauth/v2/authorize?client_id=…&response_type=code&redirect_uri=…&scope=eats.pos_provisioning&state=…&code_challenge=…&code_challenge_method=S256`
2. **Canje**: `POST {auth}/oauth/v2/token` (form) `client_id, client_secret, grant_type=authorization_code, redirect_uri, code, code_verifier` → `{access_token, expires_in}`.
3. **Tiendas de la persona**: `GET {api}/v1/eats/stores?limit=50[&start_key=…]` con su token; sigue
   `next_key` hasta 10 páginas. Se toma `store_id`, `name`, `location.address`, `location.city`.
4. **Activar**: `POST {api}/v1/eats/stores/{store_id}/pos_data` con su token; cuerpo en research.md R5.
   200/204 = listo.
5. **Leer**: `GET {api}/v1/eats/stores/{store_id}/pos_data` con el token de la app.
6. **Cambiar**: `PATCH {api}/v1/eats/stores/{store_id}/pos_data` con el token de la app:
   `{"integration_enabled": bool, "webhooks_config": <completo leído, con el cambio>}`.
7. **Quitar**: `DELETE {api}/v1/eats/stores/{store_id}/pos_data` con el token de la app.

Lista blanca nueva del transporte: `POST|PATCH|DELETE ^/v1/eats/stores/[^/]+/pos_data$` (sin `.` ni
`..`). Todo lo demás sigue bloqueado, incluido `PUT pos_data` y cualquier verbo sobre `/v1/eats/stores/{id}`.

Mapeo de respuestas: 2xx ok; 401/403 → credenciales rechazadas o permiso faltante; 404 en
`pos_data` → la tienda no está conectada a la app; 429 y 5xx → Uber no respondió; otro → respuesta
inválida. El cuerpo de error se lee acotado y no se devuelve ni se registra.
