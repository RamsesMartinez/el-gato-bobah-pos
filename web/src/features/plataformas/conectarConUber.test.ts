import { afterEach, expect, it, vi } from 'vitest';
import { integracionUber } from '../../api/integracionUber';
import { empezarConexion, salir } from './conectarConUber';

vi.mock('../../api/integracionUber', () => ({ integracionUber: { empezar: vi.fn() } }));
afterEach(() => vi.restoreAllMocks());

// Defensa en profundidad: el navegador solo va a una liga https o a la pantalla de regreso (modo
// simulado). Una respuesta alterada no puede mandar a quien opera a `javascript:` ni a http.
it.each([
  ['https://auth.uber.com/oauth/v2/authorize?x=1', true],
  ['/plataformas/uber/regreso?code=simulated&state=s', true],
  ['javascript:alert(1)', false],
  ['http://auth.uber.com/oauth/v2/authorize', false],
  ['//evil.example/x', false],
])('%s → %s', async (url, va) => {
  const a = vi.spyOn(salir, 'a').mockImplementation(() => {});
  vi.mocked(integracionUber.empezar).mockResolvedValue({ authorizeUrl: url });
  const p = empezarConexion();
  if (va) {
    await p;
    expect(a).toHaveBeenCalledWith(url);
  } else {
    await expect(p).rejects.toThrow();
    expect(a).not.toHaveBeenCalled();
  }
});
