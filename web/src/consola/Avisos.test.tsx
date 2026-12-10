import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Consola } from './Consola';
import { fechaDeNegocio } from './avisos-filtro';

// Los avisos de plataformas en la consola (spec 106). Maquetas: «Lista de avisos» A y «Detalle de un
// aviso» A del plan. Lo que se prueba es lo que el backend no puede atrapar: que la pantalla pida lo
// que el filtro dice, que el detalle no pierda la lista y que el cuerpo —texto de un tercero— nunca
// se pinte como HTML.

function respuesta(cuerpo: unknown, status = 200) {
  return Promise.resolve({ ok: status >= 200 && status < 300, status, json: () => Promise.resolve(cuerpo) } as Response);
}

const RENGLON = {
  id: 7,
  receivedAt: '2026-12-09T23:52:46Z',
  platform: 'uber-eats',
  eventType: 'orders.notification',
  externalStoreId: 'tienda-a1',
  company: { id: 2, name: 'Taquería Norte' },
  branch: { id: 5, name: 'Centro' },
  outcome: 'rejected',
  reason: 'wrong_environment',
  statusCode: 400,
  environmentHeader: 'Sandbox ',
  environmentUnknown: false,
  bodyBytes: 120,
};

const DETALLE = {
  ...RENGLON,
  headers: { environment: 'Sandbox ', contentType: 'application/json', userAgent: 'Uber', hasSignature: true },
  failureKind: null,
  bodyTruncated: false,
  bodyOmitted: false,
  body: '<img src=x onerror="window.__xss=1">',
  bodyIsJson: false,
};

function stub(overrides: Record<string, () => Promise<Response>> = {}) {
  const calls: string[] = [];
  const fn = vi.fn((url: string) => {
    const u = String(url);
    calls.push(u);
    for (const [k, v] of Object.entries(overrides)) if (u.includes(k)) return v();
    if (u.endsWith('/platform/auth/login')) {
      return respuesta({ accessToken: 'tok', operator: { id: 1, username: 'soporte', name: 'Soporte' } });
    }
    if (u.includes('/platform/usage')) return respuesta({ periodo: { desde: '', hasta: '' }, pantallas: [] });
    if (u.includes('/platform/companies')) {
      return respuesta({ items: [{ id: 2, slug: 'tn', name: 'Taquería Norte', activa: true, createdAt: '2026-08-26T18:21:06Z' }], schema: { version: 139 } });
    }
    if (u.includes('/platform/webhooks/branches')) return respuesta({ items: [{ id: 5, name: 'Centro' }] });
    if (/\/platform\/webhooks\/\d+/.test(u)) return respuesta(DETALLE);
    if (u.includes('/platform/webhooks')) return respuesta({ items: [RENGLON], total: 1, page: 1, pageSize: 50 });
    return respuesta({});
  });
  return { fn, calls };
}

async function abrirAvisos(fetchStub: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchStub);
  render(<Consola />);
  await userEvent.type(screen.getByLabelText('Usuario'), 'soporte');
  await userEvent.type(screen.getByLabelText('Contraseña'), 'una-contrasena');
  await userEvent.click(screen.getByRole('button', { name: 'Entrar' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Avisos' }));
}

afterEach(() => vi.unstubAllGlobals());

describe('los avisos de plataformas en la consola', () => {
  it('lista los avisos con su resultado y su razón', async () => {
    const { fn } = stub();
    await abrirAvisos(fn);
    expect(await screen.findByText('Rechazado')).toBeInTheDocument();
    expect(screen.getByText('ambiente de pruebas')).toBeInTheDocument();
    expect(screen.getByText(/Taquería Norte/)).toBeInTheDocument();
    expect(screen.getByText('1–1 de 1 avisos')).toBeInTheDocument();
  });

  it('cada filtro abre su hoja y lo elegido viaja a la consulta', async () => {
    const { fn, calls } = stub();
    await abrirAvisos(fn);
    await screen.findByText('Rechazado');

    await userEvent.click(screen.getByRole('button', { name: /Plataforma/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'DiDi' }));
    await waitFor(() => expect(calls.some((c) => c.includes('platform=didi'))).toBe(true));

    await userEvent.click(screen.getByRole('button', { name: /Resultado/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Fallidos' }));
    await waitFor(() => expect(calls.some((c) => c.includes('outcome=failed'))).toBe(true));

    expect(screen.getByRole('button', { name: /Sucursal/ })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: /^Empresa:/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Sin empresa' }));
    await waitFor(() => expect(calls.some((c) => c.includes('company=none'))).toBe(true));

    await userEvent.click(screen.getByRole('button', { name: /^Empresa:/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Taquería Norte' }));
    await waitFor(() => expect(screen.getByRole('button', { name: /Sucursal/ })).toBeEnabled());
    await userEvent.click(screen.getByRole('button', { name: /Sucursal/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Centro' }));
    await waitFor(() => expect(calls.some((c) => c.includes('company=2') && c.includes('branch=5'))).toBe(true));

    await userEvent.click(screen.getByRole('button', { name: /Fechas/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Hoy' }));
    const iso = fechaDeNegocio(0);
    await waitFor(() => expect(calls.some((c) => c.includes(`from=${iso}`) && c.includes(`to=${iso}`))).toBe(true));
  });

  it('el detalle vuelve a la lista con el filtro intacto, y el cuerpo es texto, no HTML', async () => {
    const { fn, calls } = stub();
    await abrirAvisos(fn);
    await screen.findByText('Rechazado');
    await userEvent.click(screen.getByRole('button', { name: /Resultado/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Rechazados' }));

    await userEvent.click(await screen.findByRole('button', { name: /Abrir el aviso/ }));
    expect(await screen.findByText(DETALLE.body)).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
    expect((window as unknown as { __xss?: number }).__xss).toBeUndefined();
    // Sin JSON no hay nada que «ver crudo».
    expect(screen.queryByRole('button', { name: 'Ver crudo' })).not.toBeInTheDocument();
    expect(screen.getAllByText('"Sandbox "').length).toBeGreaterThan(0);

    const antes = calls.length;
    await userEvent.click(screen.getByRole('button', { name: '← Avisos' }));
    expect(await screen.findByRole('button', { name: /Resultado: Rechazados/ })).toBeInTheDocument();
    expect(calls.slice(antes).every((c) => !c.includes('/platform/webhooks?') || c.includes('outcome=rejected'))).toBe(true);
  });

  it('un cuerpo JSON se ve con formato y se puede ver crudo', async () => {
    const { fn } = stub({ '/platform/webhooks/7': () => respuesta({ ...DETALLE, body: '{"a":1}', bodyIsJson: true }) });
    await abrirAvisos(fn);
    await userEvent.click(await screen.findByRole('button', { name: /Abrir el aviso/ }));
    expect(await screen.findByText(/"a": 1/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Ver crudo' }));
    expect(screen.getByText('{"a":1}')).toBeInTheDocument();
  });

  it('una respuesta sin items no tumba la pantalla', async () => {
    const { fn } = stub({ '/platform/webhooks?': () => respuesta({ total: 0 }) });
    await abrirAvisos(fn);
    expect(await screen.findByText(/No hay avisos con este filtro/)).toBeInTheDocument();
  });

  it('si el acceso deja de servir, regresa a pedir entrar', async () => {
    const { fn } = stub({ '/platform/webhooks?': () => respuesta({ error: { message: 'no autenticado' } }, 401) });
    await abrirAvisos(fn);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Entrar' })).toBeInTheDocument());
  });

  it('al cambiar de empresa, la hoja no ofrece las sucursales de la anterior', async () => {
    let soltar: (r: Response) => void = () => {};
    const { fn, calls } = stub({
      'branches?company=3': () => new Promise<Response>((res) => (soltar = res)),
      '/platform/companies': () =>
        respuesta({
          items: [
            { id: 2, slug: 'tn', name: 'Taquería Norte', activa: true, createdAt: '2026-08-26T18:21:06Z' },
            { id: 3, slug: 'fe', name: 'Fonda La Esquina', activa: true, createdAt: '2026-08-26T18:21:06Z' },
          ],
          schema: { version: 139 },
        }),
    });
    await abrirAvisos(fn);
    await screen.findByText('Rechazado');
    await userEvent.click(screen.getByRole('button', { name: /^Empresa:/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Taquería Norte' }));
    await waitFor(() => expect(calls.some((c) => c.includes('branches?company=2'))).toBe(true));
    await userEvent.click(screen.getByRole('button', { name: /^Empresa:/ }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Fonda La Esquina' }));
    await userEvent.click(screen.getByRole('button', { name: /Sucursal/ }));
    expect(within(screen.getByRole('dialog')).queryByRole('button', { name: 'Centro' })).not.toBeInTheDocument();
    soltar(await respuesta({ items: [] }));
  });

  it('una página fuera del total lo dice y lleva a la primera, sin rango contradictorio', async () => {
    let n = 0;
    const { fn, calls } = stub({
      '/platform/webhooks?': () =>
        n++ === 0
          ? respuesta({ items: [RENGLON], total: 60, page: 1, pageSize: 50 })
          : calls.at(-1)!.includes('page=2')
            ? respuesta({ items: [], total: 40, page: 2, pageSize: 50 })
            : respuesta({ items: [RENGLON], total: 40, page: 1, pageSize: 50 }),
    });
    await abrirAvisos(fn);
    await screen.findByText('Rechazado');
    await userEvent.click(screen.getByRole('button', { name: 'Siguiente' }));
    expect(await screen.findByText('Esta página ya no tiene avisos.')).toBeInTheDocument();
    expect(screen.queryByText(/de 40 avisos/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Ir a la primera página' }));
    expect(await screen.findByText('1–1 de 40 avisos')).toBeInTheDocument();
  });

  it('Escape cierra la hoja', async () => {
    const { fn } = stub();
    await abrirAvisos(fn);
    await userEvent.click(await screen.findByRole('button', { name: /Plataforma/ }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('un carácter que invierte el texto se ve como marca en el cuerpo', async () => {
    const { fn } = stub({ '/platform/webhooks/7': () => respuesta({ ...DETALLE, body: 'monto \u202E001' }) });
    await abrirAvisos(fn);
    await userEvent.click(await screen.findByRole('button', { name: /Abrir el aviso/ }));
    expect(await screen.findByText('monto ⟨U+202E⟩001')).toBeInTheDocument();
  });
});
