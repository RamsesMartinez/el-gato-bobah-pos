import { describe, expect, test } from 'vitest';
import { ACTION_LABELS, actionLabel, auditGroupOf, summarizeChange, summarizeEvent } from './labels';

// La lista del servidor (domain.AllAuditActions). Una acción sin etiqueta saldría en pantalla como
// «payment.voided», que es texto para quien programa.
const FROM_SERVER = [
  'order.created', 'order.lines_added', 'order.line_removed', 'order.lines_moved', 'order.delivered',
  'order.cancelled', 'order.discount_set', 'order.platform_ref_set', 'payment.charged',
  'payment.voided', 'payment.bounced', 'payment.refunded', 'stock.written_off', 'cash.opened', 'cash.closed',
  'cash.closed_without_opener_clock_out', 'cash.closed_with_opener_clocked_in', 'settings.cash_close_opener_mode', 'settings.charge_without_register',
  'cash.movement', 'cash.movement_corrected', 'expense.created', 'expense.paid', 'expense.cancelled', 'tip.paid_out',
  'expense.received', 'expense.count_changed', 'cash.opening_backdated', 'expense.stock_corrected', 'stock.counted', 'settings.costing_method',
  'waste.recorded', 'waste.approved', 'waste.rejected', 'waste.undone', 'settings.waste_threshold',
  'stock.out_reported', 'stock.out_undone', 'stock.low_stock_configured', 'notification.recipients_changed',
  'notification.resolved',
  'price.set', 'price.deleted', 'price.synced', 'attendance.clock_in', 'attendance.clock_out',
  'attendance.corrected', 'attendance.manual_entry', 'attendance.settings_changed',
  'attendance.schedule_set', 'user.tracks_attendance_changed', 'payment.terminal_changed',
  'product.consumption_mode', 'product.sales_changed',
  'ingredient.created', 'ingredient.updated', 'ingredient.archived', 'ingredient.reactivated',
  'ingredient.cost_corrected', 'ingredient.unit_changed', 'ingredient.unit_changed.detail',
  'ingredient.replaced', 'presentation.created', 'presentation.updated', 'presentation.retired',
  'stock.count_confirm_asked', 'settings.count_limits_changed', 'expense.edited',
  'ingredient.merged', 'ingredient.merged_into',
  'product.image_set', 'product.image_removed', 'category.image_set', 'category.image_removed',
  'category.family_set', 'category.created', 'category.updated',
  'warehouse.created', 'warehouse.updated', 'warehouse.archived', 'warehouse.restored', 'transfer.created',
  'ingredient.density_set', 'ingredient.density_cleared', 'presentation.tare_set',
  'role.created', 'role.renamed', 'role.permissions_changed', 'role.reset', 'role.deactivated',
  'role.reactivated', 'role.deleted', 'user.role_changed',
  'api_token.created', 'api_token.revoked', 'mcp.tool_called',
  'report.resent',
  'platform_store.paused', 'platform_store.reopened', 'platform_store.prep_time_changed',
  'platform_store.connected', 'platform_store.integration_changed', 'platform_store.disconnected',
  'platform_store.menu_manager_changed', 'platform_store.menu_uploaded', 'platform_store.menu_restored',
];

test('cada acción del servidor tiene etiqueta en español', () => {
  for (const a of FROM_SERVER) {
    expect(ACTION_LABELS[a], a).toBeTruthy();
    expect(actionLabel(a)).not.toContain('.');
  }
  expect(Object.keys(ACTION_LABELS).sort()).toEqual([...FROM_SERVER].sort());
});

test('una acción desconocida no tumba la pantalla', () => {
  expect(actionLabel('algo.nuevo')).toBe('Otra acción');
});

test('el cambio se lee como antes → después y con dinero', () => {
  expect(summarizeChange({ discount: '0' }, { discount: '10' })).toBe('Descuento: $0 → $10');
  expect(summarizeChange(null, { amount: '45', paid: '45' })).toContain('Monto: $45');
  expect(summarizeChange(null, { reason: 'Llegó frío' })).toBe('Motivo: Llegó frío');
  expect(summarizeChange(null, null)).toBe('');
});

test('el cambio de terminal se lee con el nombre, no con el id', () => {
  expect(summarizeChange({ terminalId: 2, terminalName: 'Terminal A' }, { terminalId: 3, terminalName: 'Terminal B' }))
    .toBe('Terminal: Terminal A → Terminal B');
  expect(summarizeChange({ terminalId: null, terminalName: null }, { terminalId: 3, terminalName: 'Terminal B' }))
    .toBe('Terminal: Sin terminal → Terminal B');
});

// Qué resta un producto (spec 037) se lee con las palabras de la hoja, no con el modo interno.
test('el cambio de modo se lee en español', () => {
  expect(summarizeChange({ mode: 'own_stock' }, { mode: 'recipe' })).toBe('Qué resta: Su propia existencia → Lo que lleva');
  expect(summarizeChange({ mode: 'recipe' }, { mode: 'undecided' })).toBe('Qué resta: Lo que lleva → Falta decir qué resta');
});

// Los eventos de roles salían como «Qué cambió: —»: el servidor guarda `name`, `permissions`,
// `added`, `removed` y `roleId`, y ninguno estaba en la lista de campos.
describe('eventos de roles', () => {
  const LABELS: Record<string, string> = { 'orders.cancel': 'Cancelar pedidos', 'cash.operate': 'Operar caja' };
  const ctx = { permissionLabel: (c: string) => LABELS[c], roleName: (id: number) => ({ 3: 'Cajero', 12: 'Encargado' } as Record<number, string>)[id] };

  test('crear nombra el rol y lo que puede', () => {
    expect(summarizeEvent('role.created', null, { name: 'Encargado', permissions: ['orders.cancel', 'cash.operate'] }, ctx))
      .toBe('Rol: Encargado · Puede: Cancelar pedidos, Operar caja');
  });
  test('renombrar dice antes → después', () => {
    expect(summarizeEvent('role.renamed', { name: 'Barista' }, { name: 'Barra' }, ctx)).toBe('Rol: Barista → Barra');
  });
  test('cambiar permisos dice qué agregó y qué quitó', () => {
    expect(summarizeEvent('role.permissions_changed', null, { name: 'Cajero', added: ['orders.cancel'], removed: ['cash.operate'] }, ctx))
      .toBe('Rol: Cajero · Agregó: Cancelar pedidos · Quitó: Operar caja');
  });
  test('sin las etiquetas de permiso, dice cuántos (nunca el código)', () => {
    const s = summarizeEvent('role.permissions_changed', null, { name: 'Cajero', added: ['orders.cancel', 'x.y'], removed: [] }, {});
    expect(s).toBe('Rol: Cajero · Agregó: 2 permisos');
  });
  test.each(['role.reset', 'role.deactivated', 'role.reactivated', 'role.deleted'])('%s nombra el rol', (a) => {
    expect(summarizeEvent(a, { name: 'Barista' }, null, ctx)).toBe('Rol: Barista');
  });
  test('el cambio de rol de una persona dice de cuál a cuál, o «Cambió de rol» si no se saben', () => {
    expect(summarizeEvent('user.role_changed', { roleId: 3 }, { roleId: 12 }, ctx)).toBe('Rol: Cajero → Encargado');
    expect(summarizeEvent('user.role_changed', { roleId: 3 }, { roleId: 12 }, {})).toBe('Cambió de rol');
  });
  test('lo demás se lee igual que antes', () => {
    expect(summarizeEvent('price.set', { price: '80' }, { price: '85' }, ctx)).toBe('Precio: $80 → $85');
  });
});

// Espejo de domain.AuditGroupOf: los role.* iban con el color de Pedidos y el servidor los cuenta en
// Asistencia, junto con user.role_changed.
test('los eventos de roles van en el grupo de Asistencia, como en el servidor', () => {
  for (const a of ['role.created', 'role.renamed', 'role.permissions_changed', 'role.reset', 'role.deactivated', 'role.reactivated', 'role.deleted', 'user.role_changed']) {
    expect(auditGroupOf(a), a).toBe('attendance');
  }
  expect(auditGroupOf('payment.charged')).toBe('money');
});

test('el cambio de dónde se vende se lee en palabras de quien opera', () => {
  expect(summarizeEvent('product.sales_changed', { counter: true, web: true, allowOversell: true }, { counter: false, web: true, allowOversell: false }))
    .toBe('Se vende en: Mostrador · Web → Web · Vender sin existencia: sí → no');
});

// Spec 101: el cambio del ajuste se lee con las palabras de la pantalla, no con «warn».
test('el modo del cierre se resume en español', () => {
  expect(summarizeChange({ openerClockOutMode: 'warn' }, { openerClockOutMode: 'block' }))
    .toBe('Si quien abrió no marcó su salida: Avisar → Bloquear');
});

// Un cierre con aviso no es un cambio de ajuste: no dice «Avisar», dice desde cuándo seguía la
// entrada abierta y el motivo si un cliente anterior lo mandó.
test('el cierre con aviso dice desde cuándo, no el modo', () => {
  const txt = summarizeEvent('cash.closed_with_opener_clocked_in', null,
    { openerClockOutMode: 'warn', openSince: '2026-12-02T15:18:00Z', stale: true, reason: 'Se fue' });
  expect(txt).not.toContain('Avisar');
  expect(txt).toContain('Entrada abierta desde');
  expect(txt).toContain('más de 16 horas');
  expect(txt).toContain('Motivo: Se fue');
});

// El reenvío de un reporte dice qué, de qué día y a quién (spec 103), y va con caja.
test('el reenvío de un reporte se lee en palabras de quien opera', () => {
  expect(auditGroupOf('report.resent')).toBe('cash');
  expect(summarizeEvent('report.resent', null, { report: 'daily_close', date: '2026-11-28', requestedTo: ['a@ejemplo.mx', 'b@ejemplo.mx'] }))
    .toBe('Resumen del cierre del 28 nov 2026 · a a@ejemplo.mx y b@ejemplo.mx');
  expect(summarizeEvent('report.resent', null, { report: 'stock_alerts', date: '2026-11-03', requestedTo: ['c@ejemplo.mx'] }))
    .toBe('Avisos de inventario del 3 nov 2026 · a c@ejemplo.mx');
});

// La pausa de una tienda de plataforma dice cuál, por cuánto y hasta qué hora del negocio (spec 115).
test('pausar, reabrir y el tiempo de preparación se leen en palabras de quien opera', () => {
  expect(summarizeEvent('platform_store.paused', null,
    { store: 'Sucursal Centro', duration: '30m', until: '2026-12-10T21:30:00Z' }, { zona: 'America/Mexico_City' }))
    .toBe('Sucursal Centro · 30 min · hasta las 03:30 p.m.');
  expect(summarizeEvent('platform_store.paused', null,
    { store: 'Sucursal Centro', duration: 'rest_of_day', until: '2026-12-11T05:59:00Z' }, { zona: 'America/Mexico_City' }))
    .toBe('Sucursal Centro · resto del día · hasta las 11:59 p.m.');
  expect(summarizeEvent('platform_store.reopened', null, { store: 'Sucursal Centro' })).toBe('Sucursal Centro');
  expect(summarizeEvent('platform_store.prep_time_changed', { minutes: 15 }, { store: 'Sucursal Centro', minutes: 20 }))
    .toBe('Sucursal Centro · preparación 15 → 20 min');
  expect(summarizeEvent('platform_store.prep_time_changed', null, { store: 'Sucursal Centro', minutes: 20 }))
    .toBe('Sucursal Centro · preparación 20 min');
});

// La integración de la tienda (spec 116): qué cambió, en palabras de quien opera.
test('conectar, cambiar y desconectar la tienda de Uber se leen en palabras de quien opera', () => {
  expect(summarizeEvent('platform_store.connected', null, { store: 'Sucursal Centro', reactivated: true }))
    .toBe('Sucursal Centro · conectada otra vez');
  expect(summarizeEvent('platform_store.integration_changed', { ordersEnabled: true, deliveryNotices: true },
    { store: 'Sucursal Centro', ordersEnabled: false, deliveryNotices: true }))
    .toBe('Sucursal Centro · pedidos en el POS apagados');
  expect(summarizeEvent('platform_store.integration_changed', { ordersEnabled: true, deliveryNotices: false },
    { store: 'Sucursal Centro', ordersEnabled: true, deliveryNotices: true }))
    .toBe('Sucursal Centro · avisos de entrega encendidos');
  expect(summarizeEvent('platform_store.disconnected', null, { store: 'Sucursal Centro' })).toBe('Sucursal Centro');
  expect(summarizeEvent('platform_store.menu_manager_changed', { menuManager: 'platform' }, { store: 'Sucursal Centro', menuManager: 'pos' }))
    .toBe('Sucursal Centro · lo maneja el POS');
  expect(summarizeEvent('platform_store.menu_uploaded', null, { store: 'Sucursal Centro', changes: 1 })).toBe('Sucursal Centro · 1 cambio');
  // Sin el «antes» no se afirma que algo cambió.
  expect(summarizeEvent('platform_store.integration_changed', null, { store: 'Sucursal Centro', deliveryNotices: false }))
    .toBe('Sucursal Centro');
});
