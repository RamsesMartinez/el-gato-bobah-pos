# Implementation Plan: Desglose por forma de pago en el correo del cierre

**Branch**: `122-corte-desglose-pagos` | **Date**: 2026-12-12 | **Spec**: [spec.md](spec.md)

## Resumen

Una sección «Cobrado por forma de pago» en el correo del cierre. Sale de una consulta nueva que usa
**el mismo conjunto de cobros** que `DaySummaryMoney.pagos` (turnos cerrados del día), agrupada por
forma de pago, así que la suma es el «Cobrado» por construcción; un test lo vigila.

## Capas (principio I)

| Pieza | Capa | Archivo |
|---|---|---|
| `DaySummaryByMethod` (`:many`) | `store/db` vía sqlc | `server/queries/daily_summary.sql` |
| Armar la sección con lo que devuelve | `app` | `server/internal/app/daily_summary.go` (`dailyCloseMessage`, lo comparten el envío y el reenvío) |
| `DailyClose.ByMethod` + `Section` | correo | `server/internal/mailtpl/emails.go` |
| Texto plano | `report.txt.tmpl` ya es genérico sobre `Sections`: sin cambio |
| `.mjml` | `report.mjml` ya itera `Sections`: sin cambio; si se tocara, `bun run compilar-correos` |

## Decisiones

- **Etiqueta del renglón**: nombre de la forma de pago (`payment_methods.name`); si es tarjeta con
  terminal registrada, «Tarjeta · {card_terminal_name}» con el nombre guardado en el cobro (snapshot,
  no el de hoy). Las plataformas ya son métodos con su nombre (Uber Eats, DiDi Food, Rappi).
- **Agrupar por método y terminal**, ordenado por `pm.sort_key`, un renglón por grupo; suma con el
  mismo `op.amount` que `pagos.ventas` (propina fuera, fondo fuera: no son `order_payments.amount`).
- **Pago dividido**: cada `order_payments` es una fila con su método, así que cuenta por su monto sin
  lógica extra. Un pago devuelto sale de `order_payments` (caja-y-cobro.md): no hay que filtrar.
- **Nota de la sección**: «Las propinas y el fondo de caja no son ventas y no suman aquí.»
- **Vacío**: «Sin cobros.».

## Constitución

- III: una sola clasificación; mismo predicado que el total; test nombra el concepto duplicado. OK.
- IV: test de integración (Postgres real; `appRoleStore` y `inTheThreeCases` porque lee tablas de
  empresa) antes del código y visto en rojo. Unitario del `mailtpl` con golden.
- VIII: ¿se puede agregar después al mismo costo? Sí, es solo lectura; sin migración ni columnas.
- Sin dependencias nuevas, sin migración, sin cambio de contrato HTTP.

## Maquetas

**No aplica**: es un correo, no una pantalla de `web/`. El estilo es el de las secciones existentes del
correo (tabla de dos columnas, nota al pie) y el criterio lo tomó quien implementa por delegación del
dueño. Revisores: `go-backend-reviewer` y `db-architect` (consulta nueva); no `tablet-ui-reviewer`.

## Pruebas

1. Integración `TestElDesgloseDelCierreSumaElCobrado` (`server/internal/integration/`): efectivo,
   tarjeta con terminal, pago dividido, propina; afirma suma == `Sales` y falla nombrando la forma de
   pago que duplicó o faltó y la propina si se coló.
2. Unitario `mailtpl`: sección con renglones y vacía; goldens `report_daily_close*` actualizados.
3. Local: base restaurada + mailpit del worktree; suma contra un corte real (sin montos en el repo).
