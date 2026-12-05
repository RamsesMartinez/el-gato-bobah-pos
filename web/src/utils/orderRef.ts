// La referencia del pedido (spec 104): código de sucursal + fecha + 6 al azar. Es lo que se ve en
// lugar del «#N» por turno, que le decía al cliente cuántos pedidos iban. Este archivo es el ÚNICO
// que puede escribir «#N», y solo para un pedido anterior a la referencia (lo vigila
// sin-numero-de-pedido.test.ts).
export interface ConReferencia {
  reference?: string | null;
  number?: number | null;
  dailyNumber?: number | null;
}

function numeroViejo(o: ConReferencia): number {
  return o.number || o.dailyNumber || 0;
}

/** La referencia completa, o «#N» de un pedido anterior; vacío si no tiene ninguna (nunca «#0»). */
export function orderRef(o: ConReferencia): string {
  if (o.reference) return o.reference;
  const n = numeroViejo(o);
  return n > 0 ? `#${n}` : '';
}

/** Los 6 caracteres del final, que son lo que muestra el tablero (maqueta elegida). */
export function orderRefShort(o: ConReferencia): string {
  return o.reference ? o.reference.slice(-6) : orderRef(o);
}

const compactar = (s: string) => s.replace(/\s+/g, '').toUpperCase();

/** ¿Lo que escribió quien busca nombra este pedido? Contiene, desde 3 caracteres; o su número viejo. */
export function matchesOrderRef(o: ConReferencia, q: string): boolean {
  const t = compactar(q).replace(/^#/, '');
  if (o.reference && t.length >= 3 && o.reference.includes(t)) return true;
  const n = numeroViejo(o);
  return n > 0 && String(n) === t;
}
