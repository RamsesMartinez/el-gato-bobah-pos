import type { Menu } from '../../types/pos';
import { round2 } from '../../domain/cobro';
import { montoTecleado } from '../../domain/numeros';
import { deltaDeLista, precioDeLista } from '../../domain/precioPlataforma';

// Un precio de la plataforma que aparece en la cuenta: un producto o el cargo de una opción. Es lo que
// la hoja «¿Por qué no cuadra?» ofrece corregir (spec 100, opción A de las maquetas).
export interface PrecioEnCuenta {
  kind: 'producto' | 'opcion';
  id: number;
  nombre: string;
  // en: el producto en el que va la opción.
  en?: string;
  base: number;
  vigente: number;
  // Con la plataforma conectada el precio lo pone ella y no se edita en el POS (constitución).
  loPoneLaPlataforma: boolean;
}

interface RenglonConPrecio {
  productId: number;
  name: string;
  modifiers: Array<{ optionId: number; name: string; priceDelta: string }>;
}

// preciosDeLaCuenta lista cada producto una vez y cada opción con cargo una vez, en el orden en que
// aparecen. Una opción sin cargo no explica ninguna diferencia y se omite.
export function preciosDeLaCuenta(renglones: RenglonConPrecio[], menu: Menu | undefined, plataforma: number): PrecioEnCuenta[] {
  const out: PrecioEnCuenta[] = [];
  const vistos = new Set<string>();
  for (const r of renglones) {
    const p = menu?.products.find((x) => x.id === r.productId);
    if (!vistos.has(`p${r.productId}`)) {
      vistos.add(`p${r.productId}`);
      const base = Number(p?.price ?? 0);
      out.push({ kind: 'producto', id: r.productId, nombre: r.name, base, vigente: precioDeLista(menu, plataforma, r.productId, base),
        loPoneLaPlataforma: Boolean(menu?.platformSynced?.[plataforma]?.[r.productId]) });
    }
    for (const m of r.modifiers) {
      if (vistos.has(`o${m.optionId}`)) continue;
      const opt = p?.groups.flatMap((g) => g.options).find((o) => o.id === m.optionId);
      const base = Number(opt?.priceDelta ?? m.priceDelta);
      const vigente = deltaDeLista(menu, plataforma, m.optionId, base);
      if (vigente === 0) continue;
      vistos.add(`o${m.optionId}`);
      out.push({ kind: 'opcion', id: m.optionId, nombre: m.name, en: r.name, base, vigente,
        loPoneLaPlataforma: Boolean(menu?.platformModSynced?.[plataforma]?.[m.optionId]) });
    }
  }
  return out;
}

// diferenciaConPortal: total de la cuenta menos lo que dice el portal. Positiva = la cuenta da de más.
export function diferenciaConPortal(total: number, portal: string | null | undefined): number | null {
  if (portal === null || portal === undefined || portal === '') return null;
  return round2(total - Number(portal));
}

// leerPortal lee el total como se copia del portal: con signo de pesos y comas de miles.
export function leerPortal(texto: string): number | undefined {
  return montoTecleado(texto.replace(/[$\s,]/g, ''));
}
