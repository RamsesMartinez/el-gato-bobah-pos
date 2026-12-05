# Contratos

## Campo nuevo `reference` (string | null)

Aparece junto a `number`/`dailyNumber` (que se conservan: 0 en pedidos nuevos) en:

- `OrderView`, tablero (`BoardOrder`), entrantes aceptados (`PedidoAceptado`), cuentas
  (`AccountView`), pedidos por cobrar del corte (`PendingOrder`), pedidos del reporte de caja,
  `SaleRow`, el destino de pasar renglones (`to`).
- Textos ya armados por el servidor (`orderLabel` de bitácora, `orderFolio` de pagos devueltos y
  devoluciones del corte, mensajes de pedidos por cobrar al cerrar, conflicto de folio de
  plataforma) usan `domain.OrderLabel`.

## Ventas: búsqueda

`GET /sales?folio=<texto>` (parámetro existente): referencia válida → por referencia sin rango;
`#?\d{1,5}` → número de pedido anterior dentro del periodo; 6 caracteres del alfabeto → sufijo de
referencia dentro del periodo; otro → folio de plataforma.

## Sucursales

- `GET /branches` (`business.configure`) → `{ items: [{ id, name, code, isHeadquarters, isActive }] }`.
- `PATCH /branches/{id}/code` (`business.configure`) body `{ "code": "cen" }` →
  200 `{ id, code: "CEN" }`; 400 `VALIDATION` si no es alfanumérico de 3 a 6; 409 `CONFLICT` si otra
  sucursal de la empresa lo usa; 404 si la sucursal no es de la empresa.
