import { describe, expect, it } from 'vitest';
import { formatJson, marcarInvisibles } from './formato-json';

// EL CUERPO CON FORMATO NO SE REESCRIBE (revisión de código de la 106). JSON.parse convierte los
// enteros a double: un order_id de DiDi de 19 dígitos se pintaba como otro folio, y una llave
// repetida desaparecía. Se indenta el TEXTO, sin interpretar los valores.
describe('formatJson', () => {
  it('conserva un entero de 19 dígitos y las llaves repetidas', () => {
    const out = formatJson('{"order_id":5764607523034234881,"a":1,"a":2}');
    expect(out).toContain('5764607523034234881');
    expect(out.match(/"a"/g)).toHaveLength(2);
  });

  it('indenta objetos y arreglos y respeta las cadenas con llaves, comas y comillas escapadas', () => {
    expect(formatJson('{"x":[1,{"y":"a,b{c}\\"d"}],"z":{}}')).toBe(
      '{\n  "x": [\n    1,\n    {\n      "y": "a,b{c}\\"d"\n    }\n  ],\n  "z": {}\n}',
    );
  });

  it('no toca 1.0, 1e2 ni -0', () => {
    expect(formatJson('[1.0,1e2,-0]')).toBe('[\n  1.0,\n  1e2,\n  -0\n]');
  });
});

describe('marcarInvisibles', () => {
  it('vuelve visibles los caracteres que invierten o esconden texto', () => {
    expect(marcarInvisibles('monto \u202E001\u200B')).toBe('monto ⟨U+202E⟩001⟨U+200B⟩');
  });
});
