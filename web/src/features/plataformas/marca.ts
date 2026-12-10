import type { MenuPlatform } from '../../types/pos';

// La marca de cada plataforma en las pestañas del módulo (spec 107).
//
// SIN ARCHIVO DE LOGO, a propósito: ninguna de las tres publica una licencia que deje a un
// integrador usarlo (research R7). Va el nombre y un cuadro con las iniciales y el color de la
// plataforma, sin imitar su tipografía. Vive en un solo archivo para cambiarlo por el logo el día que
// haya permiso escrito.
//
// Los colores son fijos y no salen del tema: son de la plataforma, no del negocio. El borde es un gris
// medio que se ve sobre fondo claro y sobre oscuro; sin él, el cuadro negro de Uber desaparece en el
// tema oscuro.

export interface PlatformBrand {
  label: string;
  initials: string;
  bg: string;
  fg: string;
  border: string;
  // accent pinta la franja de la tarjeta de un pedido (spec 109). No es `bg`: el negro de Uber se
  // pierde contra el tema oscuro, así que su franja va con su verde.
  accent: string;
}

const BORDER = '#8a8a8a';

const KNOWN: Record<string, Omit<PlatformBrand, 'border'>> = {
  'uber eats': { label: 'Uber Eats', initials: 'Ub', bg: '#000000', fg: '#06c167', accent: '#06c167' },
  didi: { label: 'DiDi Food', initials: 'Di', bg: '#fc4c02', fg: '#ffffff', accent: '#fc4c02' },
  rappi: { label: 'Rappi', initials: 'Ra', bg: '#ff441f', fg: '#ffffff', accent: '#ff441f' },
};

export function platformBrand(name: string): PlatformBrand {
  const known = KNOWN[name.trim().toLowerCase()];
  if (known) return { ...known, border: BORDER };
  const letters = name.trim().slice(0, 2);
  return {
    label: name,
    initials: letters.charAt(0).toUpperCase() + letters.slice(1).toLowerCase(),
    bg: '#71717a',
    fg: '#ffffff',
    border: BORDER,
    accent: '#71717a',
  };
}

// esPlataforma: si un pedido con este nombre de plataforma lleva marca. «Propio» es reparto del
// propio negocio y se ve como pedido del local.
export function esPlataforma(name: string | undefined | null): boolean {
  const n = (name ?? '').trim().toLowerCase();
  return n !== '' && n !== 'propio';
}

// deliveryPlatforms deja fuera «Propio»: es reparto del propio negocio, sin app que conectar ni
// pedidos que liquidar.
export function deliveryPlatforms(platforms: MenuPlatform[]): MenuPlatform[] {
  return platforms.filter((p) => esPlataforma(p.name));
}
