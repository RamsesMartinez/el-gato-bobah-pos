# Research: Tomar pedidos con la caja cerrada

## R-1. Dónde vive el pedido sin turno

- **Decisión**: `orders.register_session_id` nulo, sin columna nueva.
- **Por qué**: ya es nullable (0007) y es exactamente lo que hacen los pedidos de plataforma que se
  aceptan con la caja cerrada. Una marca aparte duplicaría el dato.
- **Alternativas**: columna `awaiting_shift` (migración y dos fuentes de verdad); turno «fantasma»
  abierto automáticamente (rompe el conteo de apertura a ciegas y el fondo).

## R-2. Qué pedidos reclama la apertura

- **Decisión**: los de plataforma por API con su regla de hoy (mismo día) y, aparte, los de
  mostrador (sin fila en `platform_incoming_orders`) de la sucursal abiertos después del último
  cierre de esa caja; sin cierre previo, las 24 h anteriores a la apertura.
- **Por qué**: «desde el último cierre» es justo el periodo con la caja cerrada; no arrastra
  pedidos históricos sin turno (anteriores a la 0007). Sin filtro de día porque un pedido de
  mostrador sin turno nunca se cobró (cobrar exige caja): no trae dinero de otro día.
- **Alternativas**: mismo día como plataforma (el de ayer se quedaría sin turno para siempre y no se
  podría cerrar en ningún corte); todos los nulos (arrastraría historia).

## R-3. Carrera abrir caja vs crear pedido

- **Decisión**: el pedido lee el turno dentro de su transacción (`for share`, como el cobro) y, sin
  turno, toma la caja principal `for share`; la apertura ya la toma `for update`.
- **Por qué**: serializa exactamente las dos operaciones que chocan sin frenar ventas entre sí
  (`for share` no choca con `for share`).
- **Alternativa**: reclamar en el cobro (un pedido huérfano con caja abierta se pega al turno al
  cobrarse). Arregla el dinero pero deja el pedido fuera de las ventas del turno hasta cobrarlo y no
  lo ve el cierre.

## R-4. Nombre del pedido sin turno

- **Decisión**: candado advisory por sucursal y nombres usados = pedidos sin turno de la sucursal
  desde el último cierre (el mismo conjunto que se reclamará). Al reclamar, un choque residual se
  renombra con `SiguienteFolioLibre`.
- **Por qué**: el índice único (0061) no protege nulos; sin candado dos tabletas sacarían el mismo
  nombre y la apertura reventaría con 23505.

## R-5. Qué se hace con un pedido sin turno mientras espera

- **Decisión**: `domain.OrderShiftLive`: un pedido abierto o listo sin turno se trata como del turno
  abierto para cancelar renglones, cambiar opciones, pasar productos (solo entre sin turno) y la
  forma del cobro.
- **Por qué**: hoy esos cinco lugares tratan «sin turno» como «turno cerrado», que era cierto solo
  para los pedidos de antes de la 0007.

## R-6. Revisión de arquitectura (2026-12-10)

- Red de seguridad en el cobro: un pedido de mostrador sin turno se reclama al turno del pago dentro
  de la transacción del cobro. El periodo del reclamo al abrir deja de ser la única garantía.
- Índice parcial 0142 para no barrer el historial de la sucursal bajo candado.
- La fecha de negocio no se mueve al reclamar: la venta es del día en que se tomó y el dinero del día
  en que se cobró, como ya pasa con un turno que cruza la medianoche.
- Advisory con empresa en la llave; nombres deduplicados en memoria al reclamar.
