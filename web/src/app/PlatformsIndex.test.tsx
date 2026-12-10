import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { PlatformsIndex } from './PlatformsIndex';
import { useSessionStore } from '../stores/session';

function Donde() {
  return <output data-testid="donde">{useLocation().pathname}</output>;
}

const montar = (permissions: string[]) => {
  useSessionStore.setState({ user: { id: 1, name: 'X', role: '', permissions } as never });
  render(
    <MemoryRouter initialEntries={['/plataformas']}>
      <Routes>
        <Route path="/plataformas" element={<PlatformsIndex />} />
        <Route path="*" element={<Donde />} />
      </Routes>
    </MemoryRouter>,
  );
};

// Un enlace guardado a `/plataformas` (antes de la spec 107) lleva a la primera sección que la
// sesión puede abrir, no a una pantalla que terminaría en 403.
describe('PlatformsIndex', () => {
  it('lleva a Resumen a quien configura plataformas', () => {
    montar(['platforms.configure', 'sales.view']);
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/resumen');
  });
  it('lleva a Liquidaciones a quien solo ve ventas', () => {
    montar(['sales.view']);
    expect(screen.getByTestId('donde').textContent).toBe('/plataformas/liquidaciones');
  });
  it('sin ninguna sección, al POS', () => {
    montar([]);
    expect(screen.getByTestId('donde').textContent).toBe('/pos');
  });
});
