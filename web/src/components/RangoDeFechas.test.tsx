import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { Provider } from './ui/provider';
import { RangoDeFechas } from './RangoDeFechas';

const HOY = '2026-12-05';

function montar(props: Partial<Parameters<typeof RangoDeFechas>[0]> = {}) {
  const onPreset = vi.fn();
  const onRango = vi.fn();
  const r = render(<Provider><RangoDeFechas presets={[{ id: '30d', label: '30 días' }]} preset="mes" onPreset={onPreset}
    desde="2026-12-01" hasta={HOY} onRango={onRango} hoy={HOY} {...props} /></Provider>);
  return { onPreset, onRango, ...r };
}

test('abre con el mes en curso en el chip, marcado', () => {
  montar();
  expect(screen.getByRole('button', { name: 'Diciembre 2026' })).toHaveAttribute('aria-pressed', 'true');
});

test('‹ pone el mes anterior como rango y el chip en «mes»', () => {
  const { onPreset, onRango } = montar();
  fireEvent.click(screen.getByRole('button', { name: 'Ver el mes anterior' }));
  expect(onRango).toHaveBeenCalledWith('2026-11-01', '2026-11-30');
  expect(onPreset).toHaveBeenCalledWith('mes');
});

test('el chip dice el mes elegido, no el de hoy', () => {
  montar({ desde: '2025-02-01', hasta: '2025-02-28' });
  expect(screen.getByRole('button', { name: 'Febrero 2025' })).toHaveAttribute('aria-pressed', 'true');
});

test('con otro preset el chip dice el mes en curso, sin marcar', () => {
  montar({ preset: '30d', desde: '', hasta: '' });
  expect(screen.getByRole('button', { name: 'Diciembre 2026' })).toHaveAttribute('aria-pressed', 'false');
});

// La liga del correo del cierre abre el Histórico con un solo día: desde = hasta.
test('un rango de un solo día se acepta sin aviso', () => {
  montar({ preset: 'rango', desde: '2026-12-03', hasta: '2026-12-03' });
  expect(screen.queryByRole('status')).toBeNull();
});

test('«Todos» solo aparece si la pantalla lo pide, y va al final', () => {
  const { onPreset, unmount } = montar();
  expect(screen.queryByRole('button', { name: 'Todos' })).toBeNull();
  unmount();
  const m = montar({ conTodos: true });
  const botones = screen.getAllByRole('button');
  expect(botones[botones.length - 1]).toHaveTextContent('Todos');
  fireEvent.click(screen.getByRole('button', { name: 'Todos' }));
  expect(m.onPreset).toHaveBeenCalledWith('todos');
  expect(onPreset).not.toHaveBeenCalled();
});

test('controles de 44 px y sin select nativo', () => {
  const { container } = montar({ conTodos: true });
  for (const b of screen.getAllByRole('button')) {
    expect(parseInt(getComputedStyle(b).minHeight, 10)).toBeGreaterThanOrEqual(44);
  }
  expect(container.querySelector('select')).toBeNull();
});
