import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { integracionUber } from './integracionUber';

// Las rutas y los cuerpos de la integración con Uber (spec 116). El regreso manda SOLO state, code y
// error: cualquier otro parámetro de la URL de regreso no viaja al servidor.
let fetchMock: ReturnType<typeof vi.fn>;
beforeEach(() => {
  fetchMock = vi.fn(async () => new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', fetchMock);
});
afterEach(() => vi.unstubAllGlobals());

const call = (i = 0) => {
  const [u, init] = fetchMock.mock.calls[i] as [RequestInfo | URL, RequestInit];
  return { url: String(u), method: init.method, body: init.body ? JSON.parse(String(init.body)) : undefined };
};

test('empezar, regresar y activar', async () => {
  await integracionUber.empezar();
  await integracionUber.regresar({ state: 's', code: 'c', error: '' });
  await integracionUber.activar('a', 'store-1');
  expect(call(0)).toMatchObject({ method: 'POST' });
  expect(call(0).url).toMatch(/\/admin\/platform-menus\/uber\/connect\/start$/);
  expect(call(1).url).toMatch(/\/uber\/connect\/return$/);
  expect(call(1).body).toEqual({ state: 's', code: 'c', error: '' });
  expect(call(2).body).toEqual({ attempt: 'a', externalStoreId: 'store-1' });
});

test('leer, cambiar y desconectar la configuración de una tienda', async () => {
  await integracionUber.configuracion(7);
  await integracionUber.cambiar(7, { ordersEnabled: false });
  await integracionUber.desconectar(7, 'Bobah Centro');
  expect(call(0)).toMatchObject({ method: 'GET' });
  expect(call(0).url).toMatch(/\/admin\/platform-menus\/connections\/7\/integration$/);
  expect(call(1)).toMatchObject({ method: 'PATCH', body: { ordersEnabled: false } });
  expect(call(2)).toMatchObject({ method: 'DELETE', body: { confirm: 'Bobah Centro' } });
});
