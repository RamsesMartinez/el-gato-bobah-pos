import type { ComponentProps } from 'react';
import { Switch } from './ui/switch';

// El área tappable de un Switch de Chakra mide 24 px de alto —medido a 1024×600— y la constitución
// pide 44. Tres interruptores de 24 px en un renglón de 41 es exactamente el caso que la regla
// nombra: el dedo falla por milímetros y cae en el de al lado, que aquí significa apagar un método
// de cobro a media jornada. El relleno vertical crece el objetivo sin crecer el control.
export function Interruptor(props: ComponentProps<typeof Switch>) {
  return <Switch size="lg" py="10px" {...props} />;
}
