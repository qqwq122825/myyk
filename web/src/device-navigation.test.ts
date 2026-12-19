import assert from 'node:assert/strict';
import test from 'node:test';
import { deviceControlHref, parseDeviceControlId, rowClickMayNavigate, shouldIgnoreDeviceClick } from './components/device-navigation.ts';

test('device href is an independent path containing only the encoded identifier', () => {
  assert.equal(deviceControlHref('UI-PREVIEW-001'), '/device?id=UI-PREVIEW-001');
  const id = '设备 / +&?#=100%';
  assert.equal(deviceControlHref(id), '/device?id=' + encodeURIComponent(id));
  const url = new URL(deviceControlHref(id), 'https://console.invalid');
  assert.equal(url.pathname, '/device');
  assert.deepEqual([...url.searchParams.keys()], ['id']);
  assert.equal(url.searchParams.get('id'), id);
  assert.equal(url.hash, '');
});

test('device page parsing accepts valid IDs and both decoded length boundaries', () => {
  for (const id of ['a', 'UI-PREVIEW-001', '00000000-0000-0000-0000-000000000001', '设备 / +&?#=100%', 'x'.repeat(128)]) {
    const url = new URL(deviceControlHref(id), 'https://console.invalid');
    assert.equal(parseDeviceControlId(url), id);
  }
});

test('device page parsing requires the exact independent pathname', () => {
  for (const pathname of ['/', '/devices', '/device/', '/device/anything', '/Device', '//device']) {
    assert.equal(parseDeviceControlId({ pathname, search: '?id=valid' }), null);
  }
});

test('device page parsing rejects missing and empty IDs', () => {
  for (const search of ['', '?', '?other=value', '?ID=valid', '?id', '?id=', '?other=value&id=']) {
    assert.equal(parseDeviceControlId({ pathname: '/device', search }), null);
  }
});

test('device page parsing rejects duplicate IDs even when identical or percent-encoded', () => {
  for (const search of ['?id=first&id=second', '?id=same&id=same', '?id=&id=valid', '?id=valid&i%64=second']) {
    assert.equal(parseDeviceControlId({ pathname: '/device', search }), null);
  }
});

test('device page parsing checks the decoded length rather than the URL length', () => {
  assert.equal(parseDeviceControlId({ pathname: '/device', search: '?id=' + encodeURIComponent('中'.repeat(128)) }), '中'.repeat(128));
  assert.equal(parseDeviceControlId({ pathname: '/device', search: '?id=' + 'x'.repeat(129) }), null);
  assert.equal(parseDeviceControlId({ pathname: '/device', search: '?id=' + encodeURIComponent('中'.repeat(129)) }), null);
});

test('extra parameters are not treated as identity, authorization or support metadata', () => {
  const location = { pathname: '/device', search: '?id=valid&token=ignored&role=superadmin&support=consented' };
  assert.equal(parseDeviceControlId(location), 'valid');
  assert.equal(deviceControlHref(parseDeviceControlId(location)!), '/device?id=valid');
});

test('interaction guard covers links, controls, labels and nested checkbox targets', () => {
  const expected = ['a', 'button', 'input', 'select', 'textarea', 'label', '[role="checkbox"]'];
  for (const interactive of expected) {
    assert.equal(shouldIgnoreDeviceClick({ closest(selector) {
      assert.deepEqual(selector.split(','), expected);
      return selector.split(',').includes(interactive) ? { matched: interactive } : null;
    } }), true);
  }
});

test('noninteractive cells remain navigable and null targets fail closed without a DOM', () => {
  assert.equal(shouldIgnoreDeviceClick({ closest: () => null }), false);
  assert.equal(shouldIgnoreDeviceClick(null), false);
  assert.equal(rowClickMayNavigate(null), false);
  assert.equal(rowClickMayNavigate(new EventTarget()), true);
});
