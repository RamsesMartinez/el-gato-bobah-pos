import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Provider } from '../components/ui/provider';
import { AvisoDeAlergia } from './AvisoDeAlergia';

describe('AvisoDeAlergia', () => {
  it('dice «Alergia» y el texto completo, sin recortarlo', () => {
    const texto = 'Sin: lácteos, cacahuate · «soy alérgico a la leche»';
    render(<Provider><AvisoDeAlergia texto={texto} /></Provider>);
    const aviso = screen.getByRole('note');
    expect(aviso).toHaveTextContent(`Alergia ${texto}`);
    expect(screen.getByText('Alergia').tagName).toBe('STRONG');
  });
});
