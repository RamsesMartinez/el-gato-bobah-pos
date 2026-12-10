import { describe, expect, it } from 'vitest';
import { estadoDeCerrado, renglonDeSeguimiento } from './seguimiento';
import { soloHora } from '../../utils/horaDelNegocio';

const zona = 'America/Mexico_City';

describe('renglonDeSeguimiento', () => {
  it('sin seguimiento no hay renglón: un pedido que recoge el cliente no dice nada de repartidor', () => {
    expect(renglonDeSeguimiento(undefined, zona)).toBeNull();
    expect(renglonDeSeguimiento({}, zona)).toBeNull();
  });

  it.each([
    ['unassigned', 'Sin repartidor todavía', 'neutro'],
    ['to_pickup', 'El repartidor va por el pedido', 'normal'],
    ['at_pickup', 'El repartidor llegó', 'normal'],
    ['to_dropoff', 'Recogido, va con el cliente', 'normal'],
    ['delivered', 'Entregado al cliente', 'bien'],
    ['failed', 'La entrega falló', 'mal'],
  ] as const)('%s se dice «%s»', (deliveryState, estado, tono) => {
    expect(renglonDeSeguimiento({ deliveryState }, zona)).toMatchObject({ estado, tono });
  });

  it('el detalle lleva al repartidor antes que la hora de recogida, sin separadores sueltos', () => {
    const r = renglonDeSeguimiento({
      deliveryState: 'to_pickup', courierName: 'Bruce', courierVehicle: 'Honda Wave roja',
      pickupEta: '2026-12-10T20:32:00Z',
    }, zona);
    expect(r?.detalle).toBe(`Bruce · Honda Wave roja · recoge ${soloHora('2026-12-10T20:32:00Z', zona)}`);
    expect(renglonDeSeguimiento({ deliveryState: 'unassigned' }, zona)?.detalle).toBe('');
    expect(renglonDeSeguimiento({ deliveryState: 'to_pickup', courierVehicle: 'Bici' }, zona)?.detalle).toBe('Bici');
  });

  it('un estado que no conoce no se inventa, tampoco uno que se llame como algo de Object', () => {
    expect(renglonDeSeguimiento({ deliveryState: 'teleporting' }, zona)).toBeNull();
    expect(renglonDeSeguimiento({ deliveryState: 'constructor' }, zona)).toBeNull();
    expect(renglonDeSeguimiento({ deliveryState: 'toString' }, zona)).toBeNull();
  });

  it('una hora ilegible o un nombre en blanco no dejan «recoge» ni separadores sueltos', () => {
    expect(renglonDeSeguimiento({ deliveryState: 'to_pickup', pickupEta: 'x', courierName: 'Bruce' }, zona)?.detalle).toBe('Bruce');
    expect(renglonDeSeguimiento({ deliveryState: 'to_pickup', courierName: '  ', courierVehicle: 'Bici' }, zona)?.detalle).toBe('Bici');
  });

  it('cancelado en la plataforma manda sobre todo lo demás, en rojo', () => {
    expect(renglonDeSeguimiento({ deliveryState: 'to_pickup', platformCancelled: true }, zona, 'Uber Eats'))
      .toMatchObject({ estado: 'Uber Eats lo marca como cancelado', tono: 'mal', detalle: '' });
  });
});

describe('estadoDeCerrado', () => {
  it.each([
    [{ deliveryState: 'delivered' }, 'Entregado al cliente', 'green'],
    [{ deliveryState: 'to_dropoff' }, 'Con el repartidor', 'blue'],
    [{ deliveryState: 'to_pickup' }, null, null],
    [{ deliveryState: 'failed' }, 'La entrega falló', 'red'],
    [undefined, null, null],
    [{ deliveryState: 'delivered', platformCancelled: true }, 'Cancelado en Uber Eats', 'red'],
  ] as const)('%o', (t, texto, color) => {
    const e = estadoDeCerrado(t, 'Uber Eats');
    expect(e?.texto ?? null).toBe(texto);
    expect(e?.color ?? null).toBe(color);
  });
});
