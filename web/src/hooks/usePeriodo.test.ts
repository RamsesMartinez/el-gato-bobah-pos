import { describe, expect, test } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { usePeriodo } from './usePeriodo';

describe('usePeriodo', () => {
  // Revisión de código de la 103: el mes en curso elegido con el chip guardaba `hasta` del momento, y
  // con la pantalla abierta pasada la medianoche al periodo le faltaba el día nuevo.
  test('el mes en curso elegido a mano sigue terminando en hoy tras la medianoche', () => {
    const { result, rerender } = renderHook(({ hoy }) => usePeriodo(hoy), { initialProps: { hoy: '2026-12-05' } });
    act(() => { result.current.setRango('2026-12-01', '2026-12-05'); result.current.setPreset('mes'); });
    rerender({ hoy: '2026-12-06' });
    expect(result.current.desde).toBe('2026-12-01');
    expect(result.current.hasta).toBe('2026-12-06');
  });

  test('un mes pasado elegido no se mueve con el día', () => {
    const { result, rerender } = renderHook(({ hoy }) => usePeriodo(hoy), { initialProps: { hoy: '2026-12-05' } });
    act(() => { result.current.setRango('2026-11-01', '2026-11-30'); result.current.setPreset('mes'); });
    rerender({ hoy: '2026-12-06' });
    expect([result.current.desde, result.current.hasta]).toEqual(['2026-11-01', '2026-11-30']);
  });
});
