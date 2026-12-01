// nombresDeOpciones distingue las opciones de un renglón cuyo nombre se repite (spec 100, FR-021): el
// grupo «incluido» y el de «extras» suelen tener la misma opción, y el renglón y la comanda decían el
// mismo nombre dos veces. La que cuesta se lee «Extra:»; si valen lo mismo, cada una lleva su grupo.
export function nombresDeOpciones(mods: Array<{ name: string; priceDelta?: string | number; group?: string }>): string[] {
  const veces = new Map<string, number>();
  for (const m of mods) veces.set(m.name, (veces.get(m.name) ?? 0) + 1);
  return mods.map((m) => {
    if ((veces.get(m.name) ?? 0) < 2) return m.name;
    const conCargo = mods.filter((o) => o.name === m.name && Number(o.priceDelta ?? 0) > 0).length;
    // «Extra:» solo distingue cuando UNA cuesta; si cuestan varias, cada una con su grupo.
    if (conCargo === 1) return Number(m.priceDelta ?? 0) > 0 ? `Extra: ${m.name}` : m.name;
    return m.group ? `${m.group}: ${m.name}` : m.name;
  });
}
