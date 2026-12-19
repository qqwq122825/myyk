import type { Point, Size } from './floating-position';
import { clampFloatingPosition } from './floating-position';

export type FloatingId = 'screen' | 'reader' | 'app-shortcuts';

export const FLOATING_STORAGE_PREFIX = 'device-console.floating.v1';

/** Storage key is scoped per account so two operators never inherit each other's layout. */
export function floatingStorageKey(scope: string, id: FloatingId): string {
  const safe = scope.replace(/[^A-Za-z0-9_.:-]/g, '_');
  return `${FLOATING_STORAGE_PREFIX}:${safe}:${id}`;
}

export function parseFloatingPoint(raw: string | null): Point | null {
  if (!raw) return null;
  try {
    const value: unknown = JSON.parse(raw);
    if (typeof value !== 'object' || value === null) return null;
    const { x, y } = value as { x?: unknown; y?: unknown };
    if (typeof x !== 'number' || typeof y !== 'number') return null;
    if (!Number.isFinite(x) || !Number.isFinite(y)) return null;
    return { x: Math.round(x), y: Math.round(y) };
  } catch {
    return null;
  }
}

/** Saved positions are re-clamped on every load so a smaller window never strands a panel. */
export function resolveFloatingPoint(saved: Point | null, fallback: Point, size: Size, viewport: Size): Point {
  return clampFloatingPosition(saved ?? fallback, size, viewport);
}

const STEPS: Record<string, { dx: number; dy: number }> = {
  ArrowLeft: { dx: -1, dy: 0 },
  ArrowRight: { dx: 1, dy: 0 },
  ArrowUp: { dx: 0, dy: -1 },
  ArrowDown: { dx: 0, dy: 1 },
};

/** Keyboard moving mirrors pointer dragging: 8px normally, 32px with Shift. */
export function stepFloatingPoint(point: Point, key: string, shift = false, size?: Size, viewport?: Size): Point {
  const step = STEPS[key];
  if (!step) return point;
  const distance = shift ? 32 : 8;
  const next = { x: point.x + step.dx * distance, y: point.y + step.dy * distance };
  return size && viewport ? clampFloatingPosition(next, size, viewport) : next;
}

export function isFloatingKey(key: string): boolean {
  return key in STEPS;
}

/** Panels stack above the page chrome but below modals; the last touched one returns to front. */
export const FLOATING_BASE_Z = 40;

export function nextFloatingZ(current: number, top: number): number {
  return Math.max(current, top + 1);
}

/** Reader chrome bounds: font 12–20px, panel width 220–620px, both stepped by 1 / 40. */
export const READER_FONT_RANGE = { min: 12, max: 20 } as const;
export const READER_WIDTH_RANGE = { min: 220, max: 620 } as const;

export function clampReaderFont(size: number): number {
  if (!Number.isFinite(size)) return READER_FONT_RANGE.min;
  return Math.min(READER_FONT_RANGE.max, Math.max(READER_FONT_RANGE.min, Math.round(size)));
}

export function clampReaderWidth(width: number): number {
  if (!Number.isFinite(width)) return READER_WIDTH_RANGE.min;
  return Math.min(READER_WIDTH_RANGE.max, Math.max(READER_WIDTH_RANGE.min, Math.round(width)));
}

export function stepReaderFont(size: number, delta: number): number {
  return clampReaderFont(clampReaderFont(size) + Math.sign(delta));
}

export function stepReaderWidth(width: number, delta: number): number {
  return clampReaderWidth(clampReaderWidth(width) + Math.sign(delta) * 40);
}
