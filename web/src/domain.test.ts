import assert from 'node:assert/strict';
import test from 'node:test';
import { DEMO_DEVICES, deviceStats, filterDevices, safeCSV } from './domain.ts';
import type { Device, DeviceFilter } from './domain.ts';

const ids = (devices: Device[]) => devices.map((device) => device.id);

test('fixture contains eight unique, varied local demo devices', () => {
  assert.equal(DEMO_DEVICES.length, 8);
  assert.equal(new Set(ids(DEMO_DEVICES)).size, 8);
  assert.ok(new Set(DEMO_DEVICES.map((device) => device.brand)).size > 3);
  assert.ok(DEMO_DEVICES.some((device) => device.online));
  assert.ok(DEMO_DEVICES.some((device) => !device.online));
});

test('empty search returns a separate array without mutating its input', () => {
  const result = filterDevices(DEMO_DEVICES, ' ', [], '');
  assert.deepEqual(result, DEMO_DEVICES);
  assert.notEqual(result, DEMO_DEVICES);
});

test('search matches every requested field and ignores case and surrounding spaces', () => {
  const first = DEMO_DEVICES[0];
  for (const value of [first.id, first.account, first.remark, first.ip, first.region, first.brand, first.model, first.group]) {
    assert.ok(filterDevices(DEMO_DEVICES, ` ${value.toUpperCase()} `, [], '').some((device) => device.id === first.id), value);
  }
  assert.deepEqual(filterDevices(DEMO_DEVICES, '不存在的设备', [], ''), []);
});

test('each boolean filter includes only matching devices', () => {
  for (const filter of ['online', 'accessible', 'injected', 'important', 'followUp'] as const) {
    const result = filterDevices(DEMO_DEVICES, '', [filter], '');
    assert.ok(result.length > 0);
    assert.ok(result.every((device) => device[filter]));
  }
});

test('today and yesterday use the fixed reference dates', () => {
  assert.deepEqual(ids(filterDevices(DEMO_DEVICES, '', ['today'], '')), ['D1001', 'D1002', 'D1003']);
  assert.deepEqual(ids(filterDevices(DEMO_DEVICES, '', ['yesterday'], '')), ['D1004', 'D1005', 'D1006']);
  assert.deepEqual(filterDevices(DEMO_DEVICES, '', ['today', 'yesterday'], ''), []);
});

test('search, multiple filters, and explicit date combine with AND', () => {
  const filters: DeviceFilter[] = ['online', 'accessible', 'important'];
  assert.deepEqual(ids(filterDevices(DEMO_DEVICES, '测试', filters, '2026-11-20')), ['D1001']);
  assert.deepEqual(ids(filterDevices(DEMO_DEVICES, '', [], '2026-11-18')), ['D1007']);
  assert.deepEqual(filterDevices(DEMO_DEVICES, '', ['today'], '2026-11-19'), []);
});

test('statistics count totals and per-install-date current state', () => {
  assert.deepEqual(deviceStats(DEMO_DEVICES), {
    online: 5,
    total: 8,
    today: { installed: 3, offline: 1, accessible: 2 },
    yesterday: { installed: 3, offline: 1, accessible: 2 },
  });
  assert.deepEqual(deviceStats([]), {
    online: 0,
    total: 0,
    today: { installed: 0, offline: 0, accessible: 0 },
    yesterday: { installed: 0, offline: 0, accessible: 0 },
  });
});

test('CSV includes BOM, Chinese headers, CRLF, and readable status', () => {
  const csv = safeCSV([DEMO_DEVICES[0]]);
  assert.ok(csv.startsWith('\uFEFF"ID","账号","备注","品牌","地区","在线","电量","分组"\r\n'));
  assert.ok(csv.includes('"在线","86%","测试设备"'));
  assert.ok(csv.endsWith('\r\n'));
  assert.equal(safeCSV([]).split('\r\n').length, 2);
});

test('CSV quotes commas, quotes, and multiline content', () => {
  const device = { ...DEMO_DEVICES[0], remark: '检查,"引号"\n下一行' };
  assert.ok(safeCSV([device]).includes('"检查,""引号""\n下一行"'));
});

test('CSV neutralizes formula and whitespace-control prefixes', () => {
  for (const remark of ['=1+1', '+SUM(A1)', '-1+1', '@SUM(A1)', '   =HYPERLINK("x")', '\tformula', '\rformula', '\nformula']) {
    const csv = safeCSV([{ ...DEMO_DEVICES[0], remark }]);
    assert.ok(csv.includes(`"'${remark.replaceAll('"', '""')}"`), remark);
  }
});
