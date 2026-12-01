import { describe, expect, it } from 'vitest';
import { alTocarUnaSola, cabeOtra, cantidadDe, coincideOpcion, esNoAplica, sinNoAplica, sumarUna, type Picks } from './seleccionModificadores';
import type { MenuOption } from '../../types/pos';

const salsa = (id: number, maxPerLine = 2): MenuOption =>
  ({ id, name: `Salsa ${id}`, priceDelta: '0', maxPerLine, favorite: false });

describe('repetir la misma opción', () => {
  // El caso que motivó todo: el grupo "Salsas" pide 2 y el cliente quiere las dos de mango.
  it('con cupo en el grupo y la opción permitiéndolo, cabe otra', () => {
    const picks: Picks = { 10: 1 };
    expect(cabeOtra(picks, salsa(10), 2)).toBe(true);
  });

  it('al llenar el grupo ya no cabe, aunque la opción lo permita', () => {
    expect(cabeOtra({ 10: 2 }, salsa(10), 2)).toBe(false);
    expect(cabeOtra({ 10: 1, 11: 1 }, salsa(10), 2)).toBe(false);
  });

  // 818 de las 1092 opciones tienen maxPerLine 1: para ellas nada cambia y el "+" no debe salir.
  it('una opción que no admite repetirse nunca ofrece otra', () => {
    expect(cabeOtra({ 10: 1 }, salsa(10, 1), 3)).toBe(false);
  });

  // El "+" solo suma; nunca aparece sobre algo que no está elegido, porque ahí el toque normal
  // ya hace el trabajo.
  it('sobre una opción no elegida no ofrece nada', () => {
    expect(cabeOtra({}, salsa(10), 2)).toBe(false);
  });

  it('un grupo de una sola selección nunca ofrece repetir', () => {
    expect(cabeOtra({ 10: 1 }, salsa(10), 1)).toBe(false);
  });

  it('sumarUna incrementa solo esa opción y deja el resto igual', () => {
    expect(sumarUna({ 10: 1, 11: 1 }, 10)).toEqual({ 10: 2, 11: 1 });
  });

  it('cantidadDe cuenta lo elegido de una opción', () => {
    expect(cantidadDe({ 10: 2 }, 10)).toBe(2);
    expect(cantidadDe({}, 10)).toBe(0);
  });
});

// EL ADEREZO DE CORTESÍA MARCADO POR ERROR TENÍA QUE PODER QUITARSE.
//
// El grupo dice "opcional" y aun así, una vez tocado, no había manera de dejarlo vacío: el toque
// repetido volvía a elegir lo mismo. La línea se iba a cocina con un aderezo que el cliente no
// pidió, y la única salida era borrar el renglón entero y recapturarlo.
describe('tocar una opción en un grupo de una sola', () => {
  it('en un grupo opcional, tocar la elegida la quita', () => {
    expect(alTocarUnaSola({ 30: 1 }, 30, 0)).toEqual({});
  });

  it('en un grupo opcional, tocar otra la reemplaza en un toque', () => {
    expect(alTocarUnaSola({ 30: 1 }, 31, 0)).toEqual({ 31: 1 });
  });

  it('sobre un grupo vacío elige, sin importar el mínimo', () => {
    expect(alTocarUnaSola({}, 30, 0)).toEqual({ 30: 1 });
    expect(alTocarUnaSola({}, 30, 1)).toEqual({ 30: 1 });
  });

  // En el obligatorio el toque repetido NO vacía: hay que elegir algo de todos modos, así que
  // vaciarlo solo produce una línea inválida que el operador tiene que deshacer. Cambiar de opción
  // sigue costando un toque, que es lo que de verdad se necesita ahí.
  it('en un grupo obligatorio, tocar la elegida la deja puesta', () => {
    expect(alTocarUnaSola({ 40: 1 }, 40, 1)).toEqual({ 40: 1 });
  });

  it('en un grupo obligatorio, tocar otra la reemplaza', () => {
    expect(alTocarUnaSola({ 40: 1 }, 41, 1)).toEqual({ 41: 1 });
  });
});

// Spec 100, FR-018: «No aplica» es la opción que cumple el mínimo de un grupo cuando no se quiere
// nada. Medido el 2026-12-01: el grupo de extras llegaba con «No aplica» marcada, al tocar un extra
// quedaban las dos, y la comanda llevaba «No aplica» y «Mozarella» a la vez.
describe('«No aplica» es excluyente con el resto del grupo', () => {
  const opciones = [{ id: 1, name: 'No Aplica' }, { id: 2, name: 'Mozarella' }, { id: 3, name: 'Jamón' }];

  it('elegir otra opción apaga «No aplica»', () => {
    expect(sinNoAplica({ 1: 1 }, 2, opciones)).toEqual({});
  });

  it('elegir «No aplica» apaga las demás', () => {
    expect(sinNoAplica({ 2: 1, 3: 1 }, 1, opciones)).toEqual({});
  });

  it('sin «No aplica» en el grupo no cambia nada', () => {
    expect(sinNoAplica({ 2: 1 }, 3, opciones)).toEqual({ 2: 1 });
  });

  it('reconoce el nombre sin importar mayúsculas ni acento', () => {
    expect(esNoAplica('no aplicá')).toBe(true);
    expect(esNoAplica('No aplica tocino')).toBe(false);
  });
});

// Issue #408 (prueba con usuario nuevo a 1024×600): «Sin aderezo» no apagaba el aderezo que venía
// marcado y la comanda decía «Catsup · Sin aderezo». «Sin X» es excluyente cuando X es de lo que trata
// el grupo; «Sin cebolla» en un grupo de ingredientes no lo es (se combina con «Sin tomate»).
describe('«Sin …» excluyente cuando es la ausencia de lo que ofrece el grupo', () => {
  const aderezos = [{ id: 1, name: 'Catsup' }, { id: 2, name: 'Queso para nachos' }, { id: 3, name: 'Sin aderezo' }];
  it('«Sin aderezo» en «Aderezos para papas» apaga los demás, y al revés', () => {
    expect(sinNoAplica({ 1: 1 }, 3, aderezos, 'Aderezos para papas')).toEqual({});
    expect(sinNoAplica({ 3: 1 }, 1, aderezos, 'Aderezos para papas')).toEqual({});
  });
  it('«Sin salsa» en unas salsas que piden dos ocupa un lugar junto a otra', () => {
    const salsas = [{ id: 10, name: 'BBQ' }, { id: 12, name: 'Sin salsa' }];
    expect(sinNoAplica({ 10: 1 }, 12, salsas, 'Salsas', 2)).toEqual({ 10: 1 });
  });
  it('«Sin cebolla» en «Ingredientes» se combina con lo demás', () => {
    const ingredientes = [{ id: 7, name: 'Sin cebolla' }, { id: 8, name: 'Sin tomate' }];
    expect(sinNoAplica({ 7: 1 }, 8, ingredientes, 'Ingredientes')).toEqual({ 7: 1 });
  });
});

// Issue #408: el portal escribe «Mozzarella» y el POS «Mozarella - Ramen»; buscarla no la encontraba.
describe('buscar una opción con la ortografía del portal', () => {
  it('ignora letras dobles', () => {
    expect(coincideOpcion('Mozarella - Ramen', 'Mozzarella')).toBe(true);
    expect(coincideOpcion('Mozarella - Ramen', 'jamón')).toBe(false);
  });
});
