import type { UserRecord } from './users';

export type HealthState = { uptime_seconds?: number; storage_free_bytes?: number; memory_available_bytes?: number };
export type SupportRequest = { id: string; expires_at: string; status: 'pending' | 'consented' | 'captured' | 'denied' | 'expired' };
export type EnrollmentGrant = { id: string; enrollment_token: string; expires_at: string; owner_id: string; device_uid: string };

export function activeAt(user: UserRecord, now = Date.now()): boolean {
  return user.enabled && (user.expiresAt === null || Number.isFinite(Date.parse(user.expiresAt)) && Date.parse(user.expiresAt) > now);
}

/** This only limits the UI; the API independently validates actor, owner and hierarchy. */
export function enrollmentOwners(actor: UserRecord, users: UserRecord[], now = Date.now()): UserRecord[] {
  if (!activeAt(actor, now)) return [];
  const unique = new Map<string, UserRecord>([[actor.id, actor]]);
  for (const user of users) if (!unique.has(user.id)) unique.set(user.id, user);
  return [...unique.values()].filter(user => activeAt(user, now) && (actor.role === 'superadmin' || user.id === actor.id ||
    actor.role === 'admin' && user.role === 'user' && user.parentId === actor.id));
}

export function validDeviceUid(value: string): boolean { return /^[A-Za-z0-9_-]{8,64}$/.test(value); }
export function isSupportLive(support: SupportRequest | null | undefined, now = Date.now()): boolean {
  return !!support && ['pending', 'consented', 'captured'].includes(support.status) &&
    Number.isFinite(Date.parse(support.expires_at)) && Date.parse(support.expires_at) > now;
}
export function canViewSnapshot(support: SupportRequest | null | undefined, revoked = false, now = Date.now()): boolean {
  return !revoked && isSupportLive(support, now) && (support?.status === 'consented' || support?.status === 'captured');
}

export function healthRows(state: HealthState | null | undefined): { key: string; label: string; value: string }[] {
  const labels: Record<keyof HealthState, string> = { uptime_seconds: '运行时长（秒）', storage_free_bytes: '可用存储（字节）', memory_available_bytes: '可用内存（字节）' };
  if (!state) return [];
  return (Object.keys(labels) as (keyof HealthState)[]).flatMap(key => {
    const value = state[key];
    return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? [{ key, label: labels[key], value: value.toLocaleString('zh-CN') }] : [];
  });
}

/** A short-lived in-memory resource. Disposing also fences late responses from prior intent. */
export class EphemeralResource {
  private generation = 0;
  private controller: AbortController | null = null;
  private resource: { url: string; expiresAt: number; scope: string } | null = null;
  constructor(private readonly revoke: (url: string) => void) {}
  begin() { this.clear(); this.controller = new AbortController(); return { generation: this.generation, signal: this.controller.signal }; }
  current(generation: number): boolean { return this.generation === generation && !!this.controller && !this.controller.signal.aborted; }
  adopt(generation: number, url: string, expiresAt: string, scope: string, now = Date.now()): boolean {
    const expiry = Date.parse(expiresAt);
    if (!this.current(generation) || !Number.isFinite(expiry) || expiry <= now) { this.revoke(url); return false; }
    if (this.resource) this.revoke(this.resource.url);
    this.resource = { url, expiresAt: expiry, scope };
    return true;
  }
  visible(scope: string, now = Date.now()): string | null {
    if (!this.resource) return null;
    if (this.resource.scope !== scope || this.resource.expiresAt <= now) { this.clear(); return null; }
    return this.resource.url;
  }
  clear() {
    this.generation += 1;
    this.controller?.abort(); this.controller = null;
    if (this.resource) this.revoke(this.resource.url);
    this.resource = null;
  }
}
