import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Text } from '@chakra-ui/react';
import { Provider } from './ui/provider';
import { LabelWithInfo } from './LabelWithInfo';

// La regla de la constitución (1.33.0): el control lleva su nombre y la explicación vive detrás
// del (i). Si la ayuda se viera sin tocarlo, volvería a ser el subtítulo que la regla quita.
test('la ayuda no se ve hasta tocar el (i), y se vuelve a esconder', async () => {
  const u = userEvent.setup();
  render(<Provider><LabelWithInfo label="Qué es el costo de envío" info="Se suma al cobrar a domicilio.">
    <Text>Costo de envío</Text>
  </LabelWithInfo></Provider>);
  expect(screen.getByText('Costo de envío')).toBeInTheDocument();
  expect(screen.queryByText('Se suma al cobrar a domicilio.')).not.toBeInTheDocument();
  const boton = screen.getByRole('button', { name: 'Qué es el costo de envío' });
  await u.click(boton);
  expect(screen.getByText('Se suma al cobrar a domicilio.')).toBeInTheDocument();
  expect(boton).toHaveAttribute('aria-expanded', 'true');
  await u.click(boton);
  expect(screen.queryByText('Se suma al cobrar a domicilio.')).not.toBeInTheDocument();
});
