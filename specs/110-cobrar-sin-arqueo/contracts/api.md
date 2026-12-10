# Contratos

## PUT /api/v1/settings/charge-without-register (permiso `cash.configure`)

Cuerpo: `{ "enabled": true }`. `enabled` ausente o no booleano: 400.

- 200 `{ "chargeWithoutRegister": true }`
- 409 `CASH_SESSION_OPEN`: al encender con un turno abierto; el mensaje nombra la caja.
- 403 sin el permiso.

## GET /api/v1/business-settings

Agrega `chargeWithoutRegister: boolean`.

## GET /api/v1/cash-status

Agrega `chargeWithoutRegister: boolean`. Con `true`, `open` es `false` y el POS cobra igual.

## GET /api/v1/cash-registers

`countsCash` es el efectivo: `false` para toda caja con el ajuste encendido.

## POST /api/v1/cash-sessions (abrir)

Con el ajuste encendido: 409 `CHARGES_WITHOUT_REGISTER`.

## POST /api/v1/orders/{id}/pay

Con el ajuste encendido y sin turno: cobra (antes 409 `NO_OPEN_REGISTER`). Apagado, igual que hoy.
