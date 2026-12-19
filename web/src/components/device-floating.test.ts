import assert from 'node:assert/strict';
import test from 'node:test';
import {
  clampReaderFont, clampReaderWidth, FLOATING_BASE_Z, FLOATING_STORAGE_PREFIX, floatingStorageKey,
  isFloatingKey, nextFloatingZ, parseFloatingPoint, resolveFloatingPoint, stepFloatingPoint,
  stepReaderFont, stepReaderWidth,
} from './device-floating.ts';

const panel = { width: 340, height: 300 };
const desktop = { width: 1280, height: 800 };

test('storage keys are namespaced per account and sanitize the scope', () => {
  const key = floatingStorageKey('user/one:device two', 'screen');
  assert.ok(key.startsWith(`${FLOATING_STORAGE_PREFIX}:`));
  assert.ok(key.endsWith(':screen'));
  assert.ok(!key.includes('/') && !key.includes(' '));
  assert.notEqual(floatingStorageKey('a', 'screen'), floatingStorageKey('a', 'reader'));
});

test('parsed points must be finite numbers', () => {
  assert.deepEqual(parseFloatingPoint('{"x":10,"y":20}'), { x: 10, y: 20 });
  assert.deepEqual(parseFloatingPoint('{"x":10.6,"y":20.2}'), { x: 11, y: 20 });
  assert.equal(parseFloatingPoint('{"x":"10","y":20}'), null);
  assert.equal(parseFloatingPoint('{"x":null,"y":20}'), null);
  assert.equal(parseFloatingPoint('not json'), null);
  assert.equal(parseFloatingPoint(null), null);
  assert.equal(parseFloatingPoint('[]'), null);
});

test('saved positions are re-clamped so a smaller window never strands the panel', () => {
  assert.deepEqual(resolveFloatingPoint({ x: 5000, y: 5000 }, { x: 0, y: 0 }, panel, desktop),
    { x: 928, y: 488 });
  assert.deepEqual(resolveFloatingPoint(null, { x: 24, y: 384 }, panel, desktop), { x: 24, y: 384 });
  assert.deepEqual(resolveFloatingPoint({ x: 1200, y: 700 }, { x: 0, y: 0 }, panel,
    { width: 600, height: 500 }), { x: 248, y: 188 });
});

test('keyboard nudging uses 8px, or 32px with shift, and respects bounds', () => {
  assert.deepEqual(stepFloatingPoint({ x: 100, y: 100 }, 'ArrowRight'), { x: 108, y: 100 });
  assert.deepEqual(stepFloatingPoint({ x: 100, y: 100 }, 'ArrowUp', true), { x: 100, y: 68 });
  assert.deepEqual(stepFloatingPoint({ x: 0, y: 0 }, 'ArrowLeft', false, panel, desktop), { x: 12, y: 12 });
  assert.deepEqual(stepFloatingPoint({ x: 900, y: 400 }, 'ArrowRight', true, panel, { width: 1280, height: 800 }),
    { x: 928, y: 400 });
  const untouched = { x: 5, y: 5 };
  assert.equal(stepFloatingPoint(untouched, 'Enter'), untouched);
});

test('only arrow keys are treated as floating movement keys', () => {
  assert.ok(isFloatingKey('ArrowLeft'));
  assert.ok(!isFloatingKey('Tab'));
  assert.ok(!isFloatingKey('Enter'));
});

test('stacking keeps the touched window above the current top', () => {
  assert.equal(nextFloatingZ(FLOATING_BASE_Z, FLOATING_BASE_Z), FLOATING_BASE_Z + 1);
  assert.equal(nextFloatingZ(90, 41), 90);
});

test('reader font and width stay inside their published bounds', () => {
  assert.equal(clampReaderFont(4), 12);
  assert.equal(clampReaderFont(99), 20);
  assert.equal(clampReaderFont(Number.NaN), 12);
  assert.equal(clampReaderFont(16.4), 16);
  assert.equal(clampReaderWidth(10), 220);
  assert.equal(clampReaderWidth(2000), 620);
});

test('reader steps move one font point or 40 pixels and never escape bounds', () => {
  assert.equal(stepReaderFont(16, 1), 17);
  assert.equal(stepReaderFont(16, -1), 15);
  assert.equal(stepReaderFont(20, 1), 20);
  assert.equal(stepReaderFont(12, -1), 12);
  assert.equal(stepReaderWidth(320, 1), 360);
  assert.equal(stepReaderWidth(320, -1), 280);
  assert.equal(stepReaderWidth(620, 1), 620);
  assert.equal(stepReaderWidth(220, -1), 220);
});
