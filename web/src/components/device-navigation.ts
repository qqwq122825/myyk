/** A device page carries only an identifier; its own session must authorize it. */
export function deviceControlHref(id: string): string {
  return '/device?id=' + encodeURIComponent(id);
}

export function parseDeviceControlId(location: { pathname: string; search: string }): string | null {
  if (location.pathname !== '/device') return null;
  const ids = new URLSearchParams(location.search).getAll('id');
  return ids.length === 1 && ids[0].length >= 1 && ids[0].length <= 128 ? ids[0] : null;
}

const INTERACTIVE_DEVICE_TARGET = 'a,button,input,select,textarea,label,[role="checkbox"]';
type ClosestTarget = { closest(selector: string): unknown };

/** Structural input keeps the interaction guard independently testable without a DOM. */
export function shouldIgnoreDeviceClick(target: ClosestTarget | null): boolean {
  return !!target?.closest(INTERACTIVE_DEVICE_TARGET);
}

export function rowClickMayNavigate(target: EventTarget | null): boolean {
  if (!target) return false;
  return !(typeof Element !== 'undefined' && target instanceof Element && shouldIgnoreDeviceClick(target));
}
