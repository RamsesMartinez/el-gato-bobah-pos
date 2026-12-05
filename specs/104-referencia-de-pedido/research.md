# Research: Referencia de pedido

## R1. Dónde se genera y cómo se garantiza la unicidad

- **Decision**: `domain.NewOrderReference(branchCode, businessDate)` arma los 18 caracteres con
  `crypto/rand` y `domain.ParseOrderReference(texto)` valida y normaliza (mayúsculas, sin espacios).
  El servicio lee el código de la sucursal del pedido **antes** del insert y el insert lleva
  `on conflict (company_id, reference) where reference is not null do nothing`: si no devuelve fila,
  se genera otro sufijo (hasta 5 intentos; el sexto choque es un error interno).
- **Rationale**: un `23505` dentro de la transacción la aborta y obligaría a un savepoint; `on
  conflict do nothing` con árbitro explícito no aborta y solo silencia ESE índice (cualquier otra
  violación sigue tronando). 31^6 ≈ 887 millones de sufijos por sucursal y día: el reintento es la
  red que pidió el dueño, no un camino que se espere ver.
- **Alternatives considered**: generar en SQL (`gen_random_bytes`) — duplica la regla fuera de
  `domain`; `update` posterior al insert — necesita savepoint para reintentar; reintentar la
  petición completa — el operador vería un error.

## R2. Pedidos anteriores

- **Decision**: no reciben referencia. Siguen mostrándose y buscándose por su número.
- **Rationale**: el ticket que se imprimió decía su número; inventar hoy una referencia que nunca
  estuvo en papel es lo mismo que la 0046 rechazó para el nombre del pedido. Además evita un relleno
  masivo sobre `orders` con el negocio operando.
- **Alternatives considered**: rellenar con su fecha y sucursal — una referencia que el cliente
  nunca vio y un `update` de todas las ventas históricas.

## R3. El número por turno y `folio_counters`

- **Decision**: la versión nueva deja de pedir número: los pedidos nuevos se guardan con
  `daily_number = 0` y `folio_counters` ya no se escribe. La migración quita
  `orders_folio_turno_key` (único por turno y número), que con todos en 0 ya no tiene sentido.
  `folio_counters`, `order_counters` y la restricción de forma vieja del código de sucursal se
  borran en una subida posterior.
- **Rationale**: quien leía el contador era la propia numeración; ya nadie la muestra. Seguir
  escribiendo un número oculto dejaría el conteo visible por la API y el MCP, que es justo lo que
  el dueño quiere quitar. `daily_number` se queda como columna (los pedidos anteriores lo usan) y
  con `not null`: la versión anterior la escanea como entero no nulo, y un nulo le tumbaría las
  lecturas durante el traslape. Un 0 solo se ve como «#0» en esa versión, unos segundos.
- **El candado que se pierde**: el `insert … on conflict` sobre `folio_counters` serializaba también
  la elección del nombre del pedido dentro del turno. Se reemplaza por
  `pg_advisory_xact_lock(hashtextextended('folio:' || turno, 0))`. NO un `for update` sobre
  `register_sessions`: crear un pedido ya toma esa fila `for share` (como un cobro), y subir de
  `share` a `update` en dos transacciones a la vez es un deadlock.
- **Traslape**: la versión anterior sigue serializando nombres con el contador y la nueva con el
  candado; dos pedidos simultáneos uno de cada versión pueden elegir el mismo animal y uno recibe
  `23505` de `orders_folio_turno` (que sigue en pie). Ventana de segundos, sin dato perdido: la
  tableta reintenta con la misma llave de idempotencia.

## R4. Código de sucursal

- **Hallazgo**: `branches.code` ya existe (0076): `citext not null`, único por empresa, forma
  `^[A-Z0-9]{1,10}$`, e **inmutable** por trigger («ya está impreso en tickets»). Hoy no se imprime
  ni se muestra en ninguna pantalla, y no hay pantalla de sucursales. La matriz lo deriva del slug
  (`headquarters_code`, hasta 10 caracteres).
- **Decision**:
  - La migración quita la regla de inmutabilidad del trigger (con la referencia guardada como hecho
    del pedido, cambiar el código ya no reescribe nada impreso) y conserva las otras tres reglas.
  - Rellena el código de TODAS las sucursales derivándolo del nombre con
    `branch_code_from_name(empresa, nombre, id)`: mayúsculas, sin acentos ni símbolos, primeros 6;
    menos de 3 se completa con `0` (vacío → `SUC`); si choca en la empresa, el final se cambia por
    `2`, `3`… Antes, a todas se les pone un código temporal único (`T<id>`) para que el orden del
    relleno no choque con un código viejo.
  - La forma pasa a `^[A-Z0-9]{3,6}$` en esta misma subida. **Se adelanta a propósito** (la regla IV
    pediría la siguiente): con un código de 7 a 10, `NewOrderReference` no puede armar la referencia
    y crear un pedido truena, que es peor que el único efecto en la versión anterior — dar de alta
    una empresa con un slug largo durante el traslape. Para cerrar también ese caso,
    `headquarters_code(slug)` se redefine para devolver 3 a 6 caracteres.
  - `CreateCompany` (versión nueva) usa `branch_code_from_name` con el nombre, igual que el relleno.
  - Editar: `PATCH /branches/{id}/code` con `business.configure`; valida `domain.ValidBranchCode`,
    responde 409 si otra sucursal de la empresa ya lo usa.
- **Alternatives considered**: conservar los códigos válidos existentes — el dueño pidió derivarlos
  del nombre y hoy nadie los ve; validar 3-6 solo en Go — un código de 7 por SQL tumbaría la venta.

## R5. Búsqueda

- **Decision**: el buscador de Ventas acepta tres cosas y el servidor decide por la forma:
  referencia válida → `FindSaleByReference` (igualdad exacta, sin rango de fechas: la referencia es
  única por empresa y ya trae su fecha); `#12` o `12` → `FindSalesByLegacyNumber` dentro del
  periodo y solo pedidos sin referencia; cualquier otra cosa → folio de plataforma como hoy.
  Como el tablero muestra solo los 6 del final (maqueta elegida), 6 caracteres del alfabeto →
  `FindSalesByReferenceSuffix` dentro del periodo; `#12` se interpreta como número viejo solo con 1 a
  5 dígitos, para que un sufijo de 6 dígitos no se lea como número. «Todas las cuentas» y «Pasar a otro pedido» filtran en el cliente por `reference` sin distinguir
  mayúsculas.
- **Rationale**: un solo cuadro, como hoy; la forma de la referencia no se confunde con un folio de
  plataforma real (UUID de 36, enteros de 10 o 19).
- **Orden por «Folio»** en Ventas: se sigue aceptando `sort=folio` (el front desplegado lo manda) y
  ordena por `reference` y luego `daily_number`.

## R6. Índice único sin bloquear ventas

- **Decision**: `create unique index orders_reference_key on orders (company_id, reference) where
  reference is not null` dentro de la transacción de la migración. La columna nace toda en nulo, así
  que el índice parcial queda vacío y la construcción solo recorre la tabla una vez con candado
  `share` (bloquea escrituras durante ese recorrido). Medir el tiempo contra la base restaurada en el
  test de migración; si pasa de 1 s, pasar a `concurrently` en una migración `NO TRANSACTION`.
- `add column` sin default y `drop constraint` son cambios de catálogo instantáneos.

## R7. Un solo lugar que nombra un pedido

- **Decision**: `domain.OrderLabel(reference, number, name)` en el servidor y
  `web/src/utils/orderRef.ts` en el front son los únicos que pueden escribir `#N` (solo para pedidos
  sin referencia). Dos pruebas estáticas —una en Go sobre `server/internal`, otra en vitest sobre
  `web/src`— truenan si otro archivo arma `#` con un número de pedido.
