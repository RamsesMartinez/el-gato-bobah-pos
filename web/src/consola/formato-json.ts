// Formato del cuerpo de un aviso (spec 106), SIN interpretarlo.
//
// JSON.parse convierte cada número a double y se queda con la última de dos llaves iguales: un
// order_id de DiDi de 19 dígitos salía como otro folio y una llave repetida —lo que interesa ver en
// un cuerpo hostil— desaparecía. Aquí solo se agregan saltos de línea y sangría alrededor de los
// signos de estructura, fuera de las cadenas; cada carácter del cuerpo queda tal cual.
export function formatJson(text: string): string {
  let out = '';
  let nivel = 0;
  let enCadena = false;
  let escapado = false;
  const salto = () => '\n' + '  '.repeat(nivel);
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (enCadena) {
      out += c;
      if (escapado) escapado = false;
      else if (c === '\\') escapado = true;
      else if (c === '"') enCadena = false;
      continue;
    }
    switch (c) {
      case '"':
        enCadena = true;
        out += c;
        break;
      case '{':
      case '[': {
        const cierre = c === '{' ? '}' : ']';
        let j = i + 1;
        while (j < text.length && /\s/.test(text[j])) j++;
        if (text[j] === cierre) {
          out += c + cierre;
          i = j;
          break;
        }
        nivel++;
        out += c + salto();
        break;
      }
      case '}':
      case ']':
        nivel = Math.max(0, nivel - 1);
        out += salto() + c;
        break;
      case ',':
        out += ',' + salto();
        break;
      case ':':
        out += ': ';
        break;
      default:
        if (!/\s/.test(c)) out += c;
    }
  }
  return out;
}

// marcarInvisibles hace visibles los caracteres de formato (U+202E invierte lo que sigue, U+200B no
// se ve): en un cuerpo sin autenticar, un monto o un folio podría leerse al revés.
export function marcarInvisibles(text: string): string {
  return text.replace(/\p{Cf}/gu, (c) => `⟨U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}⟩`);
}
