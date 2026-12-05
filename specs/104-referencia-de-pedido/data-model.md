# Data model: Referencia de pedido

## orders (columna nueva)

| Columna | Tipo | Nulo | Regla |
|---|---|---|---|
| `reference` | text | sí | 18 caracteres `^[A-Z0-9]{6}[0-9]{6}[2-9A-HJKMNP-Z]{6}$` (check `not valid`). Nulo = pedido anterior a esta feature o creado por la versión anterior en el traslape. Se escribe una vez al insertar y nunca se actualiza. |

- Restricción: `orders_reference_key unique (company_id, reference)` (los nulos no chocan), construida con un índice `concurrently` en 0138 y adjuntada con `using index`.
- `daily_number`: sigue `not null`; los pedidos nuevos llevan 0. Se quita
  `orders_folio_turno_key unique (company_id, register_session_id, daily_number)`.
- `orders_folio_turno` (nombre único por turno) se queda.
- Respaldo anónimo: `orders.reference` va a `noPersonalData` (no identifica a una persona: sucursal,
  fecha y azar).

## branches (columna existente `code`)

| Antes | Después |
|---|---|
| `^[A-Z0-9]{1,10}$`, inmutable | `^[A-Z0-9]{3,6}$`, editable, único por empresa (sin cambio) |
| matriz = slug (≤10) | todas derivadas del nombre al migrar; empresa nueva = nombre |

- Funciones SQL: `branch_code_from_name(company bigint, name text, self bigint) returns text`;
  `headquarters_code(slug)` redefinida a 3-6.
- `branches.code` ya estaba clasificado para el respaldo anónimo (existía); se verifica.

## Referencia (dominio)

```
reference = rpad(code, 6, '0') + YYMMDD(business_date) + 6 × alphabet[crypto/rand]
alphabet  = 23456789ABCDEFGHJKMNPQRSTUVWXYZ   (31 símbolos)
```

`ParseOrderReference(s)`: quita espacios, pasa a mayúsculas, exige 18 y la forma; error
`domain.ErrValidation` si no.

## Lo que se borra en la subida siguiente (no en ésta)

- `folio_counters`, `order_counters`.
- (`NextFolioNumber` ya se quitó en esta subida: nadie lo llamaba.)
