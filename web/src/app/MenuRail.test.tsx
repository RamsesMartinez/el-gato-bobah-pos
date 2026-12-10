import { describe, expect, it, test } from 'vitest';
import { render, screen, within, fireEvent, act } from '@testing-library/react';
import { Link, MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router';
import { Provider } from '../components/ui/provider';
import { MenuRail, RAIL_BUTTON_H } from './MenuRail';
import { MENU_MODULES, visibleModules } from './nav';
import type { Permission } from './permissions';
import type { SessionUser } from '../stores/session';

const ADMIN: Permission[] = ['cash.operate', 'expenses.capture', 'inventory.view', 'inventory.write_off', 'sales.view',
  'reports.view', 'menu.configure', 'platforms.configure', 'employees.manage', 'business.configure', 'integrations.manage'];
const CAJERO: Permission[] = ['cash.operate', 'inventory.write_off'];

function Donde() {
  return <span data-testid="donde">{useLocation().pathname}</span>;
}
const donde = () => screen.getByTestId('donde').textContent;
function Historial() {
  const navigate = useNavigate();
  return <><button type="button" onClick={() => navigate(-1)}>atrás</button><button type="button" onClick={() => navigate(1)}>adelante</button></>;
}

function renderRail(perms: Permission[], path = '/pos', opts: { wide?: boolean; pending?: number } = {}) {
  const user = { id: 1, name: 'X', role: '', permissions: perms } as unknown as SessionUser;
  const modules = visibleModules(user, { attendanceEnabled: true });
  return render(
    <Provider>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="*" element={<><MenuRail modules={modules} wide={opts.wide ?? false} pendingWaste={opts.pending ?? 0} /><Donde /><Link to="/reportes">fuera del riel</Link><Historial /></>} />
        </Routes>
      </MemoryRouter>
    </Provider>,
  );
}

const panel = () => screen.queryByRole('navigation', { name: /./ });

describe('el riel en dos niveles (maqueta C)', () => {
  test('Vender y Pedidos abren directo y van separados del resto', () => {
    renderRail(ADMIN);
    const vender = screen.getByRole('link', { name: 'Vender' });
    const pedidos = screen.getByRole('link', { name: 'Pedidos' });
    expect(vender).toHaveAttribute('href', '/pos');
    expect(pedidos).toHaveAttribute('href', '/pedidos');
    const divisoria = document.querySelector('[data-rail-divider]')!;
    expect(divisoria).not.toBeNull();
    expect(pedidos.compareDocumentPosition(divisoria) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(divisoria.compareDocumentPosition(screen.getByRole('button', { name: 'Caja' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  // 64 px desde la spec 107 (nueve módulos a 1280×854); muy por encima de los 44 px de un toque.
  test('cada botón del primer nivel mide al menos 64 px', () => {
    renderRail(ADMIN);
    const botones = [...screen.getAllByRole('link'), ...screen.getAllByRole('button')].filter((b) => !['fuera del riel', 'atrás', 'adelante'].includes(b.textContent ?? ''));
    expect(botones.length).toBe(9);
    for (const b of botones) expect(parseInt(getComputedStyle(b).minHeight, 10), b.textContent ?? '').toBeGreaterThanOrEqual(64);
  });

  // El cajero solo tiene Caja dentro de Caja: tocarlo no le pide un segundo toque.
  test('un módulo con un solo destino abre directo', () => {
    renderRail(CAJERO);
    expect(screen.getByRole('link', { name: 'Caja' })).toHaveAttribute('href', '/caja');
    expect(screen.queryByRole('button', { name: 'Caja' })).toBeNull();
  });

  test('lo que espera aprobación de «Se echó a perder» va sobre Inventario y se lee', () => {
    renderRail(ADMIN, '/pos', { pending: 3 });
    const inv = screen.getByRole('button', { name: /Inventario/ });
    expect(within(inv).getByLabelText('3 por aprobar en Se echó a perder')).toHaveTextContent('3');
  });

  test('tocar un módulo abre su panel con sus destinos y el foco en el primero', () => {
    renderRail(ADMIN);
    const caja = screen.getByRole('button', { name: 'Caja' });
    expect(caja).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(caja);
    expect(caja).toHaveAttribute('aria-expanded', 'true');
    const nav = panel()!;
    expect(caja.getAttribute('aria-controls')).toBe(nav.id);
    const enlaces = within(nav).getAllByRole('link');
    expect(enlaces.map((a) => a.textContent)).toEqual(['Caja', 'Ventas', 'Gastos']);
    expect(document.activeElement).toBe(enlaces[0]);
    for (const a of enlaces) expect(parseInt(getComputedStyle(a).minHeight, 10)).toBeGreaterThanOrEqual(52);
  });

  test('elegir un destino navega y cierra el panel', () => {
    renderRail(ADMIN);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    fireEvent.click(within(panel()!).getByRole('link', { name: 'Gastos' }));
    expect(donde()).toBe('/gastos');
    expect(panel()).toBeNull();
  });

  test('Escape cierra sin navegar y devuelve el foco al módulo', () => {
    renderRail(ADMIN, '/pos');
    const ajustes = screen.getByRole('button', { name: 'Ajustes' });
    fireEvent.click(ajustes);
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
    expect(panel()).toBeNull();
    expect(donde()).toBe('/pos');
    expect(document.activeElement).toBe(ajustes);
  });

  test('tocar el velo cierra sin navegar', () => {
    renderRail(ADMIN, '/pos');
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    fireEvent.click(document.querySelector('[data-rail-veil]')!);
    expect(panel()).toBeNull();
    expect(donde()).toBe('/pos');
  });

  test('tocar otro módulo cambia de panel', () => {
    renderRail(ADMIN);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    fireEvent.click(screen.getByRole('button', { name: 'Personal' }));
    expect(within(panel()!).getAllByRole('link').map((a) => a.textContent)).toEqual(['Asistencia', 'Empleados']);
    expect(screen.getByRole('button', { name: 'Caja' })).toHaveAttribute('aria-expanded', 'false');
  });

  test('cambiar de ruta por otro lado cierra el panel', () => {
    renderRail(ADMIN);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    act(() => { fireEvent.click(screen.getByRole('link', { name: 'fuera del riel' })); });
    expect(panel()).toBeNull();
  });

  // Emparejar es parte de «Menú y precios» (spec 107): el módulo Plataformas se ve abierto y, en su
  // panel, esa sección.
  test('la pantalla abierta marca su módulo y su destino', () => {
    renderRail(ADMIN, '/plataformas/3/emparejar');
    const plataformas = screen.getByRole('button', { name: 'Plataformas' });
    expect(plataformas).toHaveAttribute('data-active', 'true');
    expect(screen.getByRole('button', { name: 'Caja' })).toHaveAttribute('data-active', 'false');
    fireEvent.click(plataformas);
    expect(within(panel()!).getByRole('link', { name: 'Menú y precios' })).toHaveAttribute('aria-current', 'page');
  });

  test('en pantalla ancha se ven todos los destinos sin panel', () => {
    renderRail(ADMIN, '/pos', { wide: true, pending: 2 });
    for (const l of ['Ventas', 'Gastos', 'Almacén', 'Liquidaciones', 'Conexión', 'Asistencia', 'Empleados', 'Negocio', 'Integraciones', 'Mi cuenta']) {
      expect(screen.getByRole('link', { name: l }), l).toBeInTheDocument();
    }
    expect(screen.queryByRole('button', { expanded: false })).toBeNull();
    expect(screen.getByLabelText('2 por aprobar en Se echó a perder')).toBeInTheDocument();
  });

  // Revisión de código (spec 085): un módulo de un solo destino en la vista ancha pintaba su nombre
  // dos veces (cabecera «Reportes» y debajo el enlace «Reportes»), 88 px por nada.
  test('en pantalla ancha un módulo de un solo destino es un solo renglón', () => {
    renderRail(ADMIN, '/pos', { wide: true });
    expect(screen.getAllByText('Reportes')).toHaveLength(1);
    expect(screen.getByRole('link', { name: 'Reportes' })).toHaveAttribute('href', '/reportes');
  });

  test('en pantalla ancha cada grupo dice de qué módulo es', () => {
    renderRail(ADMIN, '/pos', { wide: true });
    expect(within(screen.getByRole('list', { name: 'Caja' })).getAllByRole('link').map((a) => a.textContent))
      .toEqual(['Caja', 'Ventas', 'Gastos']);
  });

  // Al elegir, el panel se desmonta con el foco dentro y el foco caía en <body>: el siguiente Tab
  // empezaba desde arriba de la página. Va al área de trabajo, donde está la pantalla que se abrió.
  test('al elegir un destino el foco va al área de trabajo', () => {
    const { container } = renderRail(ADMIN);
    const area = document.createElement('div');
    area.setAttribute('data-work-area', '');
    area.tabIndex = -1;
    container.appendChild(area);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    fireEvent.click(within(panel()!).getByRole('link', { name: 'Ventas' }));
    expect(document.activeElement).toBe(area);
  });

  // Con el foco en el botón del módulo (abrir con el ratón y no tabular), Escape no cerraba.
  test('Escape cierra aunque el foco no esté dentro del panel', () => {
    renderRail(ADMIN);
    const caja = screen.getByRole('button', { name: 'Caja' });
    fireEvent.click(caja);
    caja.focus();
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(panel()).toBeNull();
  });

  // El panel se coloca al abrir; si la ventana cambia de tamaño queda despegado de su botón.
  test('redimensionar la ventana cierra el panel', () => {
    renderRail(ADMIN);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    act(() => { window.dispatchEvent(new Event('resize')); });
    expect(panel()).toBeNull();
  });

  // Un botón medio recortado por el desplazamiento del riel daba un `top` negativo: la cabecera del
  // panel quedaba fuera de la pantalla.
  test('el panel nunca empieza arriba del borde', () => {
    renderRail(ADMIN);
    const caja = screen.getByRole('button', { name: 'Caja' });
    caja.getBoundingClientRect = () => ({ top: -30, bottom: 42, left: 0, right: 96, width: 96, height: 72, x: 0, y: -30, toJSON: () => ({}) });
    fireEvent.click(caja);
    const top = parseInt((panel()!.parentElement as HTMLElement).style.top || panel()!.style.top, 10);
    expect(top).toBeGreaterThanOrEqual(8);
  });

  test('el módulo de la pantalla abierta lo dice al lector', () => {
    renderRail(ADMIN, '/gastos');
    expect(screen.getByRole('button', { name: 'Caja' })).toHaveAttribute('aria-current', 'true');
    expect(screen.getByRole('button', { name: 'Plataformas' })).not.toHaveAttribute('aria-current');
  });

  // Revisión de código: el panel se escondía al cambiar de ruta pero seguía guardado; al volver con
  // «atrás/adelante» a la ruta donde se abrió, reaparecía sin que nadie lo tocara.
  test('volver por el historial no reabre un panel cerrado', () => {
    renderRail(ADMIN);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    fireEvent.click(screen.getByRole('link', { name: 'fuera del riel' }));
    expect(panel()).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'atrás' }));
    expect(donde()).toBe('/pos');
    expect(panel()).toBeNull();
  });

  // Si los permisos cambian con el panel abierto y al módulo le queda un solo destino, el botón ya es
  // un enlace directo: el panel no se queda colgado de un botón que ya no existe.
  test('si el módulo se queda con un destino, el panel se cierra', () => {
    const { rerender } = renderRail(ADMIN);
    fireEvent.click(screen.getByRole('button', { name: 'Caja' }));
    const solo = visibleModules({ id: 1, name: 'X', role: '', permissions: ['cash.operate'] } as unknown as SessionUser, { attendanceEnabled: true });
    rerender(
      <Provider>
        <MemoryRouter initialEntries={['/pos']}>
          <Routes><Route path="*" element={<MenuRail modules={solo} wide={false} pendingWaste={0} />} /></Routes>
        </MemoryRouter>
      </Provider>,
    );
    expect(panel()).toBeNull();
  });

  // Usuario nuevo en 2K: el encabezado «Caja» medía y se veía igual que la opción «Caja» de abajo, y
  // tocarlo no hacía nada. El encabezado es un rótulo chico en mayúsculas, como el título del panel.
  test('en pantalla ancha el encabezado de grupo no se confunde con una opción', () => {
    renderRail(ADMIN, '/pos', { wide: true });
    const rotulo = document.querySelector('[data-rail-group="cash"]') as HTMLElement;
    expect(rotulo).not.toBeNull();
    expect(rotulo.closest('a, button')).toBeNull();
    expect(getComputedStyle(rotulo).textTransform).toBe('uppercase');
  });
});

// A 1280×854 los nueve módulos caben sin desplazar (spec 107). La cuenta usa lo que fija el riel:
// 854 de alto menos el relleno (24), el logo con su margen (52), la flecha (16) y el pie con Tema,
// Avisos, quien entró, Salir y versión (~130, estimado del componente) deja ~630 px para la lista.
describe('el riel a 1280×854', () => {
  it('los nueve módulos caben sin desplazar', () => {
    const lista = 854 - 24 - 52 - 16 - 130;
    const modulos = MENU_MODULES.length;
    const ocupa = modulos * RAIL_BUTTON_H + (modulos - 1) * 4 + 9; // gap de 4 px y la línea divisoria
    expect(modulos).toBe(9);
    expect(ocupa).toBeLessThanOrEqual(lista);
  });
});
