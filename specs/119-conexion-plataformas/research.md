# Research: 119 Conexión de plataformas

## R1. Avisos de entrega al volver a encender (#471)

- **Decision**: en `UpdateIntegration`, cuando se enciende desde apagado y el cambio no trae
  `deliveryNotices`, se manda `delivery_status_webhooks.is_enabled = true`.
- **Rationale**: medido en el sandbox el 2026-12-11 (#471): Uber pone `delivery_status_webhooks` en
  false al apagar; el GET siguiente ya no conserva el valor anterior, así que el POS no tiene de
  dónde recuperarlo. El POS soporta los avisos; encenderlos es lo que se espera de «recibir pedidos».
- **Alternatives**: recordar el valor previo en el POS — exige columna nueva y una escritura en cada
  cambio, para un caso (alguien que los apagó a propósito y luego apagó la integración) que se
  corrige con un toque en la misma hoja.

## R2. Aviso «otro sistema» (#471)

- **Decision**: se quita, junto con `OrderManager` del dominio.
- **Rationale**: el GET de `pos_data` no trae `is_order_manager`; derivarlo de
  `pos_integration_enabled` repetiría lo que ya dice el interruptor «Recibir pedidos» y sería un
  segundo aviso (#466).
- **Alternatives**: derivarlo — descartado por duplicar.

## R3. Referencias de producto para la pantalla

Para /maquetas: cómo muestran integraciones conectadas productos reales.

- **Shopify Admin › Settings › Apps and sales channels**: lista de canales, cada uno un renglón con
  nombre, estado y una sola acción; el detalle en la página del canal.
- **Square Dashboard › Apps › My apps**: tarjetas de app conectada con estado y «Manage»; la
  configuración dentro.
- **Stripe Dashboard › Settings › Connected accounts / Webhooks**: un renglón por endpoint con
  estado, y el secreto de firma como dato del endpoint («Signing secret · Reveal»), no como bloque
  aparte.
- **Toast › Integrations**: estado «Connected» por integración y ubicaciones conectadas debajo.

Se usan como fuente en las opciones de maqueta; cada opción cita cuál sigue.
