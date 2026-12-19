import assert from 'node:assert/strict';
import test from 'node:test';
import { clampFloatingPosition } from './floating-position.ts';

const panel = { width: 360, height: 400 };
const desktop = { width: 1200, height: 800 };

test('keeps an in-bounds floating position without mutating its input', () => {
  const point = { x: 100, y: 120 };
  const result = clampFloatingPosition(point, panel, desktop);
  assert.deepEqual(result, point);
  assert.notEqual(result, point);
  assert.deepEqual(point, { x: 100, y: 120 });
});

test('clamps negative coordinates to the default 12px top-left inset', () => {
  assert.deepEqual(clampFloatingPosition({ x: -150, y: -90 }, panel, desktop), { x: 12, y: 12 });
});

test('clamps right-bottom overflow using the full floating-object size', () => {
  assert.deepEqual(clampFloatingPosition({ x: 5000, y: 5000 }, panel, desktop), { x: 828, y: 388 });
});

test('reduces the inset to fit a small viewport when 12px padding cannot fit', () => {
  assert.deepEqual(clampFloatingPosition({ x: -20, y: 500 },
    { width: 60, height: 70 }, { width: 80, height: 90 }), { x: 10, y: 10 });
});

test('anchors an object larger than its viewport at a non-negative origin', () => {
  assert.deepEqual(clampFloatingPosition({ x: 200, y: -500 }, panel,
    { width: 300, height: 200 }), { x: 0, y: 0 });
});

test('reclamps a saved position after resizing and supports an explicit zero inset', () => {
  const saved = { x: 1100, y: 700 };
  const resized = { width: 600, height: 500 };
  assert.deepEqual(clampFloatingPosition(saved, panel, resized), { x: 228, y: 88 });
  assert.deepEqual(clampFloatingPosition(saved, panel, resized, 0), { x: 240, y: 100 });
});
