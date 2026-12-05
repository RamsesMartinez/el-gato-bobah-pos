import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { Provider } from './ui/provider';
import { SelectorDeMes } from './SelectorDeMes';

const HOY = '2026-12-05';

function montar(props: Partial<Parameters<typeof SelectorDeMes>[0]> = {}) {
  const onMes = vi.fn();
  const r = render(<Provider><SelectorDeMes anio={2026} mes={12} activo hoy={HOY} onMes={onMes} {...props} /></Provider>);
  return { onMes, ...r };
}

test('‹ salta al mes anterior completo en un toque', () => {
  const { onMes } = montar();
  fireEvent.click(screen.getByRole('button', { name: 'Ver el mes anterior' }));
  expect(onMes).toHaveBeenCalledWith('2026-11-01', '2026-11-30');
});

test('› está apagada en el mes en curso: el siguiente todavía no llega', () => {
  montar();
  expect(screen.getByRole('button', { name: 'Ver el mes siguiente' })).toBeDisabled();
});

test('› salta al siguiente; si es el mes en curso, termina hoy', () => {
  const { onMes } = montar({ anio: 2026, mes: 11 });
  fireEvent.click(screen.getByRole('button', { name: 'Ver el mes siguiente' }));
  expect(onMes).toHaveBeenCalledWith('2026-12-01', '2026-12-05');
});

test('el chip dice el mes y marca si es el periodo elegido', () => {
  montar({ activo: false });
  const chip = screen.getByRole('button', { name: 'Diciembre 2026' });
  expect(chip).toHaveAttribute('aria-pressed', 'false');
});

test('la hoja trae 12 meses con los futuros apagados, ‹ › de año, y un toque aplica y cierra', async () => {
  const { onMes } = montar();
  fireEvent.click(screen.getByRole('button', { name: 'Diciembre 2026' }));
  const hoja = await screen.findByRole('dialog', { name: 'Elegir mes' });
  const meses = within(hoja).getAllByRole('button', { name: /^[a-z]{3} \d{4}$/ });
  expect(meses).toHaveLength(12);
  expect(within(hoja).getByRole('button', { name: 'dic 2026' })).toBeEnabled();
  expect(within(hoja).getByRole('button', { name: 'Año siguiente' })).toBeDisabled();

  fireEvent.click(within(hoja).getByRole('button', { name: 'Año anterior' }));
  fireEvent.click(await within(hoja).findByRole('button', { name: 'feb 2025' }));
  expect(onMes).toHaveBeenCalledWith('2025-02-01', '2025-02-28');
  await vi.waitFor(() => expect(screen.queryByRole('dialog', { name: 'Elegir mes' })).toBeNull());
});

test('en un año pasado, los meses posteriores al de hoy siguen siendo elegibles; en el actual no', async () => {
  montar({ hoy: '2026-03-10', anio: 2026, mes: 3 });
  fireEvent.click(screen.getByRole('button', { name: 'Marzo 2026' }));
  const hoja = await screen.findByRole('dialog', { name: 'Elegir mes' });
  expect(within(hoja).getByRole('button', { name: 'abr 2026' })).toBeDisabled();
  fireEvent.click(within(hoja).getByRole('button', { name: 'Año anterior' }));
  expect(await within(hoja).findByRole('button', { name: 'abr 2025' })).toBeEnabled();
});

test('todos los controles miden al menos 44 px y no hay select nativo', async () => {
  const { container } = montar({ anio: 2026, mes: 6 });
  for (const b of screen.getAllByRole('button')) {
    expect(parseInt(getComputedStyle(b).minHeight, 10)).toBeGreaterThanOrEqual(44);
  }
  expect(container.querySelector('select')).toBeNull();
});
