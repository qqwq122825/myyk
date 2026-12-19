export type Point = { x: number; y: number };
export type Size = { width: number; height: number };

/** Keep a floating object inside the viewport, including very small viewports. */
export function clampFloatingPosition(point: Point, size: Size, viewport: Size, padding = 12): Point {
  const minX = Math.min(padding, Math.max(0, (viewport.width - size.width) / 2));
  const minY = Math.min(padding, Math.max(0, (viewport.height - size.height) / 2));
  return {
    x: Math.min(Math.max(point.x, minX), Math.max(minX, viewport.width - size.width - minX)),
    y: Math.min(Math.max(point.y, minY), Math.max(minY, viewport.height - size.height - minY)),
  };
}
