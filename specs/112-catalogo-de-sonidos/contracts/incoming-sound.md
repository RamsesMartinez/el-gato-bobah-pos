# Contrato: sonido del aviso de pedido entrante

## GET /api/v1/orders/incoming/sound

Permiso: `orders.accept_incoming` **o** `business.configure`.

```json
{
  "sound": "chime",
  "everySeconds": 2,
  "volume": 100,
  "platforms": [
    { "id": 2, "name": "Uber Eats", "sound": "bell" },
    { "id": 1, "name": "Didi", "sound": null }
  ]
}
```

- `platforms`: las plataformas activas de la empresa que tienen al menos una tienda conectada,
  ordenadas por nombre. Siempre arreglo, aunque esté vacío.
- Sin fila de ajustes (empresa recién creada): los valores por omisión.

## PUT /api/v1/orders/incoming/sound

Permiso: `business.configure`. Mismo cuerpo que el GET (se ignora `name`). Responde el GET ya
guardado. `platforms` lleva solo las que cambian: una plataforma que no viene conserva su sonido (así
una pantalla con la lista vieja no pisa lo que otra persona guardó). Máximo 50.

- 400 `validation` si `sound` o el `sound` de una plataforma no está en el catálogo, si
  `everySeconds` ∉ {2,3,5,10,15}, si `volume` ∉ {25,50,75,100}, o si una plataforma no es de la
  empresa (RLS la oculta: 0 filas). Nada se guarda.
- Bitácora: `incoming_sound.settings_changed`, con antes y después.

## GET /api/v1/orders/incoming (existente) — campo nuevo

Cada pedido trae `sound`: el sonido propio de su plataforma, o se omite si es «Igual que el base».
