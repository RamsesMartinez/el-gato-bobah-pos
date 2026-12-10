# Research: Cobrar sin abrir caja

## R-1. Cómo se cobra sin turno

- **Decisión**: el pago se inserta con `register_session_id` nulo y su `business_date`.
- **Por qué**: la columna es nullable desde 0007, los pagos de plataforma ya nacen así con la caja
  cerrada, y Ventas y Reportes suman por `business_date`, no por turno (revisado: `sales.sql` y
  `reports.sql` no unen `register_sessions`). Nada que hoy sume por día pierde el pago.
- **Alternativas**: un turno «automático» siempre abierto (sin arqueo): metería meses de ventas en un
  solo corte, rompería la apertura a ciegas y el resumen diario; descartado. Abrir y cerrar un turno
  por día solo: inventa conteos que nadie hizo.

## R-2. La restricción 0099 (la principal lleva arqueo)

- **Decisión**: no se toca. El ajuste de la empresa manda sobre `counts_cash` al leer
  (`EffectiveCountsCash`).
- **Por qué**: quitar la restricción y poner `counts_cash = false` en la principal cambiaría datos de
  configuración que la API anterior lee durante la subida (para ella la principal dejaría de abrir
  turno), y apagar el ajuste exigiría recordar qué valor tenía cada caja. Leído al vuelo, apagar el
  ajuste devuelve cada caja a su configuración sin escribir nada.
- **Alternativas**: dropear la restricción y escribir la columna (descartado por lo anterior); un
  ajuste por caja (no es lo que pidió el dueño: es del negocio).

## R-3. Qué pasa con lo que ya existe del modelo «caja sin arqueo»

- **Decisión**: reusar. `GET /cash-registers` devuelve `countsCash` efectivo; el front ya etiqueta
  «· sin arqueo», ya no ofrece «Incluir en el arqueo» y ya filtra esas cajas de la pantalla de turno
  (`cajasConTurno`). El servidor ya rechaza abrir una caja sin arqueo; aquí con su propio mensaje.

## R-4. El borde de cambiar el ajuste

- **Decisión**: encender se niega con turno abierto; apagar siempre se permite.
- **Por qué**: cerrar el turno por el operador perdería el conteo del cajón (no se puede inventar).
  Aplicar «al siguiente» deja un estado intermedio que ninguna pantalla explica. Pedidos sin cobrar
  no estorban: se cobran sin caja igual que los nuevos.
- **Al apagar**: lo cobrado sin caja se queda fuera de todo corte (su dinero nunca entró a un cajón
  contado); lo no cobrado lo reclama la siguiente apertura (108). Por eso el reclamo excluye pedidos
  con un cobro.

## R-5. Pago mal cobrado sin turno

- **Decisión**: se puede devolver el mismo día de negocio, con el ajuste encendido; requiere que
  `order_payment_voids.register_session_id` admita nulo (0144).
- **Por qué**: sin turno, «el día» es lo que hace de turno; un pago de ayer ya está en Ventas de ayer
  y se corrige con la devolución de siempre. La API anterior no selecciona la columna, así que el
  `drop not null` no la rompe.

## R-6. Nombres de los pedidos

- **Decisión**: con el ajuste encendido, únicos por día de negocio y sucursal.
- **Por qué**: el periodo de la 108 («desde el último cierre») crece sin fin cuando no hay cierres;
  los nombres dejarían de repetirse nunca y la consulta barrería semanas.
