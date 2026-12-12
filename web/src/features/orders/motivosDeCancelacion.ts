// Los motivos que Uber Eats acepta al cancelar un pedido, con las palabras de quien opera. La llave
// es la que entiende el servidor; el texto de pantalla nunca la muestra.
export const MOTIVOS_DE_CANCELACION = [
  { value: 'out_of_items', label: 'Se acabó un producto' },
  { value: 'kitchen_closed', label: 'La cocina ya cerró' },
  { value: 'customer_asked', label: 'El cliente pidió cancelar' },
  { value: 'too_busy', label: 'Hay demasiados pedidos' },
  { value: 'cannot_meet_note', label: 'No se puede cumplir lo que pidió el cliente' },
  { value: 'other', label: 'Otro motivo' },
] as const;

// Lo mismo que exige el servidor al detallar «Otro motivo».
export const DETALLE_MIN = 3;
export const DETALLE_MAX = 180;
