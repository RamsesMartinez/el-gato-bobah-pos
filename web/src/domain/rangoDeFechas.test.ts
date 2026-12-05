import { describe, expect, test } from 'vitest';
import {
  MAX_DIAS_RANGO, diaValido, diasDelRango, inicioDeMes, mensajeDeRango, mesAnterior, mesBloqueado,
  mesSiguiente, nombreDelMes, rangoDelMes, textoDelPeriodo, validarRango,
} from './rangoDeFechas';

// El día del negocio para los casos que no hablan del futuro: bien posterior a todas sus fechas.
const HOY = '2027-12-31';

// EL 31 DE FEBRERO NO EXISTE, Y ACEPTARLO ES CONSULTAR OTRO DÍA.
//
// `new Date('2026-02-31')` no falla: rueda al 3 de marzo. Un campo que lo acepta manda al servidor
// una fecha distinta de la que el operador tecleó, y la pantalla se ve perfecta contestando un
// periodo que nadie pidió — el modo de falla que el principio V nombra.
describe('diaValido', () => {
  test.each(['2026-08-01', '2024-02-29', '2026-12-31'])('acepta %s', (v) => {
    expect(diaValido(v)).toBe(true);
  });

  test.each([
    ['2026-02-31', 'un día que no existe'],
    ['2026-13-01', 'un mes que no existe'],
    ['2026-00-10', 'el mes cero'],
    ['2026-8-1', 'sin ceros a la izquierda'],
    ['01/08/2026', 'con diagonales'],
    ['', 'vacío'],
    ['hoy', 'una palabra'],
    ['2025-02-29', 'el 29 de un febrero que no es bisiesto'],
  ])('rechaza %s (%s)', (v) => {
    expect(diaValido(v)).toBe(false);
  });
});

describe('diasDelRango', () => {
  // Inclusivo en los dos extremos: del 1 al 1 es UN día, no cero. Con la cuenta exclusiva, un
  // "rango de hoy a hoy" mediría cero días y el tope de 366 dejaría pasar uno de 367.
  test('del mismo día a sí mismo es un día', () => {
    expect(diasDelRango('2026-08-01', '2026-08-01')).toBe(1);
  });

  test('cuenta los dos extremos', () => {
    expect(diasDelRango('2026-08-01', '2026-08-31')).toBe(31);
  });

  // Cruza el cambio de horario de verano de México sin perder ni ganar un día: contar con Date
  // local restaría una hora y el redondeo se comería un día en un rango largo.
  test('cruzar el cambio de horario no mueve la cuenta', () => {
    expect(diasDelRango('2026-10-25', '2026-10-27')).toBe(3);
  });

  test('invertido cuenta cero', () => {
    expect(diasDelRango('2026-08-31', '2026-08-01')).toBe(0);
  });
});

describe('validarRango', () => {
  test('un rango normal pasa', () => {
    expect(validarRango('2026-08-01', '2026-08-15', HOY)).toBeNull();
  });

  // Media fecha NO es un rango. Mandarlo con una sola haría que el servidor conteste el default y
  // la pantalla enseñe un periodo distinto del que se está capturando.
  test.each([
    ['2026-08-01', ''],
    ['', '2026-08-01'],
    ['', ''],
  ])('media fecha (%s, %s) queda incompleta', (a, b) => {
    expect(validarRango(a, b, HOY)).toBe('incompleto');
  });

  // Invertido devolvería CERO filas sin error, y el operador creería que no vendió.
  test('invertido se rechaza', () => {
    expect(validarRango('2026-08-31', '2026-08-01', HOY)).toBe('invertido');
  });

  test('una fecha que no existe se rechaza', () => {
    expect(validarRango('2026-02-31', '2026-03-05', HOY)).toBe('malformado');
  });

  // El tope es el MISMO que el del servidor. Si el front dejara pedir 400 días, el rebote llegaría
  // con el dedo ya levantado del botón y sin decir qué corregir.
  // UN DÍA QUE NO HA PASADO NO TIENE VENTAS.
  //
  // El calendario lo topa con `max`, pero `max` no impide TECLEAR la fecha: el navegador marca el
  // campo como inválido y ya, y aquí no hay validación de formulario que lo frene. Un rango en el
  // futuro devuelve una pantalla vacía que se lee como "no vendimos nada".
  test('un rango que termina después de hoy se rechaza', () => {
    expect(validarRango('2026-09-01', '2027-01-01', '2026-09-03')).toBe('en-el-futuro');
    // Hasta hoy inclusive sí: el día de hoy ya empezó a vender.
    expect(validarRango('2026-09-01', '2026-09-03', '2026-09-03')).toBeNull();
  });

  // El día del NEGOCIO, no el del navegador: una tableta con la hora corrida decidiría distinto que
  // el servidor, y el rebote llegaría desde el otro lado sin que la pantalla lo hubiera anticipado.
  test('el tope es el día del negocio que se le pasa', () => {
    expect(validarRango('2026-09-01', '2026-09-03', '2026-09-02')).toBe('en-el-futuro');
  });

  test('el tope son 366 días, y el 366 pasa', () => {
    expect(validarRango('2026-01-01', '2026-12-31', HOY)).toBeNull(); // 365
    expect(diasDelRango('2025-01-01', '2026-01-01')).toBe(MAX_DIAS_RANGO);
    expect(validarRango('2025-01-01', '2026-01-01', HOY)).toBeNull();
    expect(validarRango('2025-01-01', '2026-01-02', HOY)).toBe('demasiados-dias');
  });
});

// El texto es para quien atiende el negocio, no para quien lo programó: sin nombres de parámetros,
// de endpoints ni de columnas.
describe('mensajeDeRango', () => {
  test.each(['incompleto', 'malformado', 'invertido', 'demasiados-dias', 'en-el-futuro'] as const)(
    '%s dice algo accionable y sin internals', (motivo) => {
      const m = mensajeDeRango(motivo);
      expect(m.length).toBeGreaterThan(10);
      // Palabra por palabra: un `includes` sobre la frase entera rechazaría "todavía" por
      // contener "to", y el mensaje correcto se leería como defecto.
      const palabras = m.toLowerCase().split(/[^a-záéíóúñ]+/);
      for (const prohibida of ['from', 'to', 'preset', 'query', 'param', 'endpoint', 'null', 'undefined']) {
        expect(palabras).not.toContain(prohibida);
      }
    },
  );
});

// EL MES (spec 103). Viaja como rango: ningún servidor entiende «mes X de Y».
describe('inicioDeMes', () => {
  test('el día 1 del mes de hoy', () => {
    expect(inicioDeMes('2026-12-05')).toBe('2026-12-01');
    expect(inicioDeMes('2026-01-01')).toBe('2026-01-01');
  });
});

describe('rangoDelMes', () => {
  test.each([
    [2026, 4, { desde: '2026-04-01', hasta: '2026-04-30' }, '30 días'],
    [2026, 1, { desde: '2026-01-01', hasta: '2026-01-31' }, '31 días'],
    [2025, 2, { desde: '2025-02-01', hasta: '2025-02-28' }, 'febrero común'],
    [2028, 2, { desde: '2028-02-01', hasta: '2028-02-29' }, 'febrero bisiesto 2028'],
  ])('%i-%i completo (%s)', (anio, mes, esperado) => {
    expect(rangoDelMes(anio, mes, HOY.replace('2027', '2029'))).toEqual(esperado);
  });

  // El mes en curso termina HOY: pedir hasta el 31 es pedir días que el servidor rechaza.
  test('el mes en curso se topa en hoy', () => {
    expect(rangoDelMes(2026, 12, '2026-12-05')).toEqual({ desde: '2026-12-01', hasta: '2026-12-05' });
  });
});

describe('mesBloqueado', () => {
  test('los meses futuros no se pueden elegir', () => {
    expect(mesBloqueado(2027, 1, '2026-12-05')).toBe(true);
    expect(mesBloqueado(2026, 12, '2026-12-05')).toBe(false);
    expect(mesBloqueado(2026, 11, '2026-12-05')).toBe(false);
  });
});

describe('mesAnterior y mesSiguiente', () => {
  test('cruzan el año', () => {
    expect(mesAnterior(2026, 1)).toEqual({ anio: 2025, mes: 12 });
    expect(mesSiguiente(2025, 12)).toEqual({ anio: 2026, mes: 1 });
    expect(mesAnterior(2026, 12)).toEqual({ anio: 2026, mes: 11 });
    expect(mesSiguiente(2026, 3)).toEqual({ anio: 2026, mes: 4 });
  });
});

describe('textoDelPeriodo', () => {
  test.each([
    ['2026-12-01', '2026-12-05', '1 al 5 dic 2026'],
    ['2025-02-01', '2025-02-28', '1 al 28 feb 2025'],
    ['2026-12-05', '2026-12-05', '5 dic 2026'],
    ['2026-11-28', '2026-12-05', '28 nov al 5 dic 2026'],
    ['2025-12-28', '2026-01-04', '28 dic 2025 al 4 ene 2026'],
  ])('%s → %s', (desde, hasta, esperado) => {
    expect(textoDelPeriodo(desde, hasta)).toBe(esperado);
  });
});

describe('nombreDelMes', () => {
  test('el chip dice el mes completo', () => {
    expect(nombreDelMes(2026, 12)).toBe('Diciembre 2026');
    expect(nombreDelMes(2025, 2)).toBe('Febrero 2025');
  });
});
