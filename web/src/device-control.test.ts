import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { DEMO_DEVICES } from './domain.ts';
import { canViewSnapshot, EphemeralResource } from './mdm.ts';
import { DEVICE_CONTROL_TABS, DeviceRequestGate, deviceFacts, TAB_EMPTY_COPY, UNCOLLECTED_MARKERS, UNCONNECTED_DEVICE_TABS } from './components/device-control.ts';
import { DEVICE_ACTION_GROUPS, UNAVAILABLE_ACTION_COUNT, UNAVAILABLE_ACTION_LABELS, UNAVAILABLE_ACTION_TITLE } from './components/device-actions.ts';
import DeviceActionSidebar from './components/DeviceActionSidebar.tsx';

// Existing isolated test-only fixtures; the product page never imports them.
test('device page has nine unique tabs, six honest unsupported empty states and four unknown markers', () => {
  assert.equal(DEVICE_CONTROL_TABS.length, 9);
  assert.equal(new Set(DEVICE_CONTROL_TABS.map(tab => tab.key)).size, 9);
  assert.equal(UNCONNECTED_DEVICE_TABS.length, 6);
  for (const tab of UNCONNECTED_DEVICE_TABS) {
    assert.match(TAB_EMPTY_COPY[tab].title, /未接入/);
    assert.ok(TAB_EMPTY_COPY[tab].description);
  }
  assert.deepEqual(UNCOLLECTED_MARKERS, ['密码', '快捷', '键盘', 'ADB']);
});

test('device facts show missing data as unreported and never fabricate health measurements', () => {
  const rows = deviceFacts({ ...DEMO_DEVICES[0], lastSeenAt: null, state: undefined });
  assert.equal(rows.find(row => row.label === '最后在线')?.value, '未上报');
  assert.equal(rows.find(row => row.label === '运行时长（秒）')?.value, '未上报');
  const health = deviceFacts({ ...DEMO_DEVICES[0], state: { uptime_seconds: 12, memory_available_bytes: 0 } });
  assert.equal(health.find(row => row.label === '运行时长（秒）')?.value, '12');
  assert.equal(health.find(row => row.label === '可用内存（字节）')?.value, '0');
});

test('five action groups contain exactly fourteen named unavailable actions including the requested 模版', () => {
  assert.deepEqual(DEVICE_ACTION_GROUPS.map(group => group.actions.length), [3, 4, 2, 3, 2]);
  assert.equal(UNAVAILABLE_ACTION_COUNT, 14);
  assert.equal(new Set(UNAVAILABLE_ACTION_LABELS).size, 14);
  assert.ok(UNAVAILABLE_ACTION_LABELS.includes('模版'));
});

test('actual sidebar markup renders every unavailable action disabled and with the required no-request title', () => {
  const markup = renderToStaticMarkup(React.createElement(DeviceActionSidebar, {
    compact: false, open: true, onClose: () => undefined, onActionsTarget: () => undefined,
  }));
  assert.equal((markup.match(/data-unavailable-action=/g) || []).length, 14);
  assert.equal((markup.match(/disabled=""/g) || []).length, 14);
  assert.equal((markup.match(new RegExp(UNAVAILABLE_ACTION_TITLE, 'g')) || []).length, 14);
});

test('closing compact sidebar hides its controls without destroying the stable support portal target', () => {
  const markup = renderToStaticMarkup(React.createElement(DeviceActionSidebar, {
    compact: true, open: false, onClose: () => undefined, onActionsTarget: () => undefined,
  }));
  assert.match(markup, /hidden=""/);
  assert.match(markup, /device-actions-available-target/);
});

test('detail request replacement aborts the previous operation and drops late responses', () => {
  const gate = new DeviceRequestGate();
  const old = gate.begin();
  const next = gate.begin();
  assert.equal(old.signal.aborted, true);
  assert.equal(gate.current(old), false);
  assert.equal(gate.current(next), true);
  gate.cancel();
  assert.equal(next.signal.aborted, true);
  assert.equal(gate.current(next), false);
});

test('consented or captured sessions permit one manual fetch but pending, denied, expired and revoked do not', () => {
  const now = Date.parse('2026-11-20T08:00:00Z');
  for (const status of ['pending', 'consented', 'captured', 'denied', 'expired'] as const) {
    const support = { id: 'fixture-support', expires_at: '2026-11-20T08:05:00Z', status };
    assert.equal(canViewSnapshot(support, false, now), status === 'consented' || status === 'captured');
    assert.equal(canViewSnapshot(support, true, now), false);
    assert.equal(canViewSnapshot(support, false, now + 300000), false);
  }
});

test('existing ephemeral image resource revokes expired URLs and fences device changes', () => {
  const revoked: string[] = [];
  const image = new EphemeralResource(url => revoked.push(url));
  const first = image.begin();
  assert.equal(image.adopt(first.generation, 'blob:one', '2026-11-20T08:01:00Z', 'device-one', Date.parse('2026-11-20T08:00:00Z')), true);
  assert.equal(image.visible('device-two', Date.parse('2026-11-20T08:00:00Z')), null);
  assert.deepEqual(revoked, ['blob:one']);
  assert.equal(first.signal.aborted, true);
  const second = image.begin();
  assert.equal(image.adopt(second.generation, 'blob:expired', '2026-11-20T07:00:00Z', 'device-two', Date.parse('2026-11-20T08:00:00Z')), false);
  assert.deepEqual(revoked, ['blob:one', 'blob:expired']);
});

test('device image markup has no download link and prevents drag and context menu', () => {
  const source = readFileSync(new URL('./components/DeviceMdmPanel.tsx', import.meta.url), 'utf8');
  assert.match(source, /draggable=\{false\}/);
  assert.match(source, /onContextMenu=\{event => event\.preventDefault\(\)\}/);
  assert.doesNotMatch(source, /\bdownload\s*=/);
  assert.doesNotMatch(source, /实时|直播|远程控制/);
});

test('list integration replaces the old drawer without moving the filter state into the detail page', () => {
  const source = readFileSync(new URL('./App.tsx', import.meta.url), 'utf8');
  assert.match(source, /<DevicePageRoute/);
  assert.match(source, /target="_blank"/);
  assert.match(source, /rowClickMayNavigate/);
  assert.doesNotMatch(source, /<Drawer title="设备详情"/);
  assert.doesNotMatch(source, /className="server-auth-bar"/);
  assert.match(source, /const \[query, setQuery\] = useState/);
  assert.match(source, /queryClient\.setQueryData<Device\[\]>/);
  assert.doesNotMatch(source, /演示标记/);
});
