import { expect, it } from 'vitest';
import { storeStatus } from './estadoDeTienda';

// Resumen y Conexión dicen lo mismo de una tienda porque salen de esta sola función.
it.each([
  [true, true, 'Recibe pedidos', true],
  [true, false, 'Sin conexión', false],
  // Desconectada de la plataforma (spec 116): no es lo mismo que «falta el acceso a la app».
  [false, true, 'Desconectada', false],
])('activa=%s, con acceso=%s → %s', (active, credentialsConfigured, label, ok) => {
  expect(storeStatus({ active, credentialsConfigured })).toEqual({ label, ok });
});
