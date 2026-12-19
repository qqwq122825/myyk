/** Browser-local user metadata only. Passwords are validated, never retained. */
export type UserRole = 'superadmin' | 'admin' | 'user';

export type UserRecord = {
  id: string;
  username: string;
  role: UserRole;
  apkId: number;
  expiresAt: string | null;
  tgBound: boolean;
  deviceCount: number;
  serverMode: 'shared' | 'dedicated';
  license: string | null;
  parentId: string | null;
  userQuota: number;
  createdAt: string;
  enabled: boolean;
};

export type UserFormValues = {
  username: string;
  password?: string;
  role: UserRole;
  validityDays: number | null;
  userQuota: number;
  parentId: string | null;
  apkId: number;
};

export const DEFAULT_ADMIN: UserRecord = Object.freeze({
  id: 'admin', username: 'admin', role: 'superadmin', apkId: 1,
  expiresAt: null, tgBound: false, deviceCount: 0, serverMode: 'shared',
  license: null, parentId: null, userQuota: 0,
  createdAt: '2026-11-20T00:00:00+08:00', enabled: true,
});

const MAX_ID = 2_147_483_647;
const RESERVED_KEYS = new Set(['__proto__', 'constructor', 'prototype']);
const USERNAME = /^[A-Za-z0-9_.-]{2,32}$/;
const RECORD_ID = /^[A-Za-z0-9_.:-]{1,128}$/;
const ROLES = new Set<UserRole>(['superadmin', 'admin', 'user']);
const DAY_MS = 86_400_000;
const validRole = (value: unknown): value is UserRole => typeof value === 'string' && ROLES.has(value as UserRole);
const isInteger = (value: unknown, max = MAX_ID, min = 0): value is number => typeof value === 'number' && Number.isInteger(value) && value >= min && value <= max;
const safeName = (name: string) => USERNAME.test(name) && !RESERVED_KEYS.has(name.toLowerCase());
const safeId = (id: string) => RECORD_ID.test(id) && !RESERVED_KEYS.has(id.toLowerCase());
function timestamp(value: unknown): value is string {
  if (typeof value !== 'string' || value.length > 64) return false;
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d{1,3})?(?:Z|[+-]\d{2}:\d{2})$/.exec(value);
  if (!match || !Number.isFinite(Date.parse(value))) return false;
  const [, year, month, day, hour, minute, second] = match.map(Number);
  const leapYear = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const monthDays = [31, leapYear ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return month >= 1 && month <= 12 && day >= 1 && day <= monthDays[month - 1] && hour < 24 && minute < 60 && second < 60;
}

/** Do not invoke accessors or read inherited/prototype properties in storage data. */
function own(record: object, key: string): unknown {
  const descriptor = Object.getOwnPropertyDescriptor(record, key);
  return descriptor && 'value' in descriptor ? descriptor.value : undefined;
}

function plainRecord(value: unknown): value is object {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
  const prototype = Object.getPrototypeOf(value);
  return prototype === Object.prototype || prototype === null;
}

/** Whitelist known fields, deduplicate identities, and repair parent references. */
export function normalizeUsers(value: unknown): UserRecord[] {
  let admin = { ...DEFAULT_ADMIN };
  const records: UserRecord[] = [];
  const ids = new Set(['admin']);
  const usernames = new Set(['admin']);
  let sawAdmin = false;
  if (Array.isArray(value)) {
    // A storage item must not expand into an unbounded number of table records.
    for (let index = 0; index < Math.min(value.length, 10_000); index += 1) {
      try {
        const item = own(value, String(index));
        if (!plainRecord(item)) continue;
        const rawId = own(item, 'id');
        const rawName = own(item, 'username');
        if (typeof rawId !== 'string' || typeof rawName !== 'string') continue;
        const id = rawId.trim();
        const username = rawName.trim();
        if (!safeId(id) || !safeName(username)) continue;
        const isAdmin = id === 'admin' && username.toLowerCase() === 'admin';
        if ((id === 'admin' || username.toLowerCase() === 'admin') && !isAdmin) continue;
        const rawRole = own(item, 'role');
        const rawApk = own(item, 'apkId');
        if (!isAdmin && (!validRole(rawRole) || !isInteger(rawApk, MAX_ID, 1))) continue;
        if (isAdmin ? sawAdmin : ids.has(id) || usernames.has(username.toLowerCase())) continue;
        const rawExpiry = own(item, 'expiresAt');
        // Invalid/missing lease metadata must never be upgraded to permanent access.
        if (!isAdmin && rawExpiry !== null && !timestamp(rawExpiry)) continue;
        const rawCreated = own(item, 'createdAt');
        const rawParent = own(item, 'parentId');
        const rawLicense = own(item, 'license');
        const rawCount = own(item, 'deviceCount');
        const rawQuota = own(item, 'userQuota');
        const rawEnabled = own(item, 'enabled');
        const role = isAdmin ? 'superadmin' : rawRole as UserRole;
        const parent = typeof rawParent === 'string' ? rawParent.trim() : '';
        const record: UserRecord = {
          id,
          username,
          role,
          apkId: isAdmin ? 1 : rawApk as number,
          expiresAt: timestamp(rawExpiry) ? rawExpiry : null,
          tgBound: own(item, 'tgBound') === true,
          deviceCount: isInteger(rawCount) ? rawCount : 0,
          serverMode: own(item, 'serverMode') === 'dedicated' ? 'dedicated' : 'shared',
          license: typeof rawLicense === 'string' && rawLicense.trim() && rawLicense.length <= 256 ? rawLicense.trim() : null,
          parentId: safeId(parent) && parent !== id ? parent : null,
          userQuota: role === 'admin' && isInteger(rawQuota, 100_000) ? rawQuota : 0,
          createdAt: timestamp(rawCreated) ? rawCreated : DEFAULT_ADMIN.createdAt,
          enabled: typeof rawEnabled === 'boolean' ? rawEnabled : true,
        };
        if (isAdmin) {
          admin = { ...record, id: 'admin', username: 'admin', role: 'superadmin', apkId: 1, expiresAt: null, parentId: null, userQuota: 0, enabled: true };
          sawAdmin = true;
        } else {
          ids.add(id);
          usernames.add(username.toLowerCase());
          records.push(record);
        }
      } catch {
        // A malformed entry or Proxy must not prevent restoring the protected admin.
      }
    }
  }
  const result = [admin, ...records];
  const byId = new Map(result.map((record) => [record.id, record]));
  for (const record of records) {
    if (!record.parentId) continue;
    const parent = byId.get(record.parentId);
    if (!parent || !parent.enabled || parent.role === 'user' || record.role === 'superadmin' || (record.role === 'admin' && parent.role !== 'superadmin')) {
      record.parentId = null;
      continue;
    }
    const visited = new Set([record.id]);
    let ancestor: UserRecord | undefined = parent;
    while (ancestor) {
      if (visited.has(ancestor.id)) { record.parentId = null; break; }
      visited.add(ancestor.id);
      ancestor = ancestor.parentId ? byId.get(ancestor.parentId) : undefined;
    }
  }
  // Preserve old accounts while repairing legacy duplicate APK identities.
  let maxApk = result.reduce((max, record) => Math.max(max, record.apkId), 1);
  const usedApks = new Set([1]);
  for (const record of records) {
    if (usedApks.has(record.apkId)) {
      record.apkId = nextApkId(result, maxApk);
      maxApk = record.apkId;
    }
    usedApks.add(record.apkId);
  }
  return result;
}

/** Create requires a password; edit may omit it. No password is returned or stored. */
export function validateUserValues(values: UserFormValues, existing: UserRecord[], editingId?: string): string | null {
  if (!values || typeof values !== 'object') return '请输入有效的用户信息';
  const username = typeof values.username === 'string' ? values.username.trim() : '';
  if (!safeName(username)) return '用户名须为 2–32 位字母、数字、下划线、点或连字符，且不能使用保留名称';
  if (editingId && !existing.some((user) => user.id === editingId)) return '要编辑的用户不存在';
  if (username.toLowerCase() === 'admin' && editingId !== 'admin') return 'admin 是系统保留账号';
  if (existing.some((user) => user.id !== editingId && user.username.toLowerCase() === username.toLowerCase())) return '用户名已存在（不区分大小写）';
  const passwordRequired = !editingId;
  const passwordProvided = values.password !== undefined && values.password !== '';
  if ((passwordRequired || passwordProvided) && (typeof values.password !== 'string' || values.password.length < 8 || values.password.length > 128)) return '密码长度须为 8–128 个字符';
  if (!validRole(values.role)) return '请选择有效的用户角色';
  if (!isInteger(values.apkId, MAX_ID, 1)) return 'APK ID 须为 1–2147483647 的整数';
  const current = editingId ? existing.find((user) => user.id === editingId) : undefined;
  if (current && values.apkId !== current.apkId) return 'APK ID 创建后不可修改';
  if (!editingId && values.apkId === 1) return 'APK ID 1 为系统 admin 保留';
  if (existing.some((user) => user.id !== editingId && user.apkId === values.apkId)) return 'APK ID 已被其他用户使用';
  if (values.validityDays !== null && !isInteger(values.validityDays, 36_500, 1)) return '有效期须为 1–36500 天的整数，或选择永久有效';
  if (!isInteger(values.userQuota, 100_000)) return '普通用户配额须为 0–100000 的整数';
  if (editingId) {
    const directChildren = existing.filter((user) => user.id !== editingId && user.parentId === editingId);
    if (values.role === 'user' && directChildren.length) return '该用户仍有下属，不能降为普通用户';
    const ordinaryChildren = directChildren.filter((user) => user.role === 'user').length;
    if (values.role === 'admin' && values.userQuota < ordinaryChildren) return `普通用户配额不能低于当前直属普通用户数（${ordinaryChildren}）`;
  }
  if (values.parentId !== null && typeof values.parentId !== 'string') return '请选择有效的所属管理员';
  const parentId = values.parentId?.trim() || null;
  if (values.role === 'superadmin' && parentId !== null) return '超级管理员不能设置所属用户';
  if (parentId) {
    if (parentId === editingId) return '用户不能属于自己';
    const parent = existing.find((user) => user.id === parentId);
    if (!parent || !parent.enabled || parent.role === 'user') return '所属用户必须是已启用的超级管理员或普通管理员';
    if (values.role === 'admin' && parent.role !== 'superadmin') return '普通管理员只能归属超级管理员';
    const visited = new Set<string>(editingId ? [editingId] : []);
    let ancestor: UserRecord | undefined = parent;
    while (ancestor) {
      if (visited.has(ancestor.id)) return '所属关系不能形成循环';
      visited.add(ancestor.id);
      const nextParentId: string | null = ancestor.parentId;
      ancestor = nextParentId ? existing.find((user) => user.id === nextParentId) : undefined;
    }
    if (values.role === 'user' && parent.role === 'admin') {
      const used = existing.filter((user) => user.id !== editingId && user.role === 'user' && user.parentId === parentId).length;
      const quota = isInteger(parent.userQuota, 100_000) ? parent.userQuota : 0;
      if (used >= quota) return `所属管理员的普通用户配额已满（${used}/${quota}）`;
    }
  }
  if (editingId === 'admin' && (username !== 'admin' || values.role !== 'superadmin' || values.apkId !== 1 || values.validityDays !== null || parentId !== null)) return '系统 admin 必须保留原用户名、超级管理员角色、APK ID 1、永久有效且无所属用户';
  return null;
}

/** Build a whitelisted record; an existing id means edit and preserves metadata. */
export function buildUser(values: UserFormValues, existing: UserRecord[], now: string, id: string): UserRecord {
  if (typeof id !== 'string' || !safeId(id)) throw new Error('用户 ID 无效');
  if (!timestamp(now)) throw new Error('创建时间无效');
  const current = existing.find((user) => user.id === id);
  if (id === 'admin' && !current) throw new Error('不能创建第二个系统 admin');
  const error = validateUserValues(values, existing, current?.id);
  if (error) throw new Error(error);
  return {
    id,
    username: values.username.trim(),
    role: values.role,
    apkId: values.apkId,
    expiresAt: values.validityDays === null ? null : new Date(Date.parse(now) + values.validityDays * DAY_MS).toISOString(),
    tgBound: current?.tgBound ?? false,
    deviceCount: current?.deviceCount ?? 0,
    serverMode: current?.serverMode ?? 'shared',
    license: current?.license ?? null,
    parentId: values.parentId?.trim() || null,
    userQuota: values.role === 'admin' ? values.userQuota : 0,
    createdAt: current?.createdAt ?? now,
    enabled: current?.enabled ?? true,
  };
}

export function filterUsers(users: UserRecord[], query: string): UserRecord[] {
  const needle = query.trim().toLowerCase();
  const names = new Map(users.map((user) => [user.id, user.username]));
  return users.filter((user) => !needle || user.username.toLowerCase().includes(needle) || (user.parentId ? names.get(user.parentId)?.toLowerCase().includes(needle) : false));
}

export function userStats(users: UserRecord[], now: string) {
  if (!timestamp(now)) throw new Error('统计时间无效');
  const nowMs = Date.parse(now);
  return {
    total: users.length,
    admins: users.filter((user) => user.role === 'admin').length,
    regularUsers: users.filter((user) => user.role === 'user').length,
    tgBound: users.filter((user) => user.tgBound).length,
    expired: users.filter((user) => user.expiresAt !== null && Date.parse(user.expiresAt) <= nowMs).length,
    devices: users.reduce((total, user) => total + (isInteger(user.deviceCount) ? user.deviceCount : 0), 0),
  };
}

export function userCSV(users: UserRecord[], allUsers: UserRecord[] = users): string {
  const names = new Map(allUsers.map((user) => [user.id, user.username]));
  const roles: Record<UserRole, string> = { superadmin: '超级管理员', admin: '普通管理员', user: '普通用户' };
  const rows: (string | number)[][] = [
    ['用户名', '角色', '有效期', 'TG', '设备', 'APK ID', '服务器', '许可证', '所属', '普通用户配额', '创建时间', '状态'],
    ...users.map((user) => [user.username, roles[user.role], user.expiresAt ?? '永久有效', user.tgBound ? '已绑定' : '未绑定', user.deviceCount, user.apkId, user.serverMode === 'dedicated' ? '独立服务器' : '共享服务器', user.license ?? '—', user.parentId ? names.get(user.parentId) ?? '—' : '—', user.userQuota, user.createdAt, user.enabled ? '启用' : '停用']),
  ];
  const cell = (value: string | number) => {
    let text = String(value);
    if (/^\s*[=+\-@]/u.test(text) || /^[\t\r\n]/u.test(text)) text = `'${text}`;
    return `"${text.replaceAll('"', '""')}"`;
  };
  return `\uFEFF${rows.map((row) => row.map(cell).join(',')).join('\r\n')}\r\n`;
}


/** Monotonic local identity allocator; the watermark prevents reuse after deletion. */
export function nextApkId(users: UserRecord[], highWatermark?: number): number {
  if (highWatermark !== undefined && !isInteger(highWatermark)) throw new Error('APK ID 高水位无效');
  const max = users.reduce((highest, user) => {
    if (!isInteger(user.apkId, MAX_ID, 1)) throw new Error('现有用户的 APK ID 无效');
    return Math.max(highest, user.apkId);
  }, Math.max(1, highWatermark ?? 1));
  if (max >= MAX_ID) throw new Error('APK ID 已达到上限，无法继续创建用户');
  return max + 1;
}

function currentActor(actor: UserRecord, allUsers: UserRecord[], now: string): UserRecord | null {
  if (!timestamp(now)) return null;
  const current = allUsers.find((user) => user.id === actor.id);
  if (!current || !current.enabled || !validRole(current.role)) return null;
  if (current.expiresAt !== null && (!timestamp(current.expiresAt) || Date.parse(current.expiresAt) <= Date.parse(now))) return null;
  return current;
}

/** UI-level metadata guard, not a replacement for authenticated backend RBAC. */
export function canManageUser(actor: UserRecord, target: UserRecord, allUsers: UserRecord[]): boolean {
  const current = currentActor(actor, allUsers, new Date().toISOString());
  const subject = allUsers.find((user) => user.id === target.id);
  if (!current || !subject) return false;
  return current.role === 'superadmin' || (current.role === 'admin' && subject.role === 'user' && subject.parentId === current.id && subject.id !== current.id);
}

export function visibleUsersFor(actor: UserRecord, allUsers: UserRecord[]): UserRecord[] {
  const current = currentActor(actor, allUsers, new Date().toISOString());
  if (!current) return [];
  if (current.role === 'superadmin') return [...allUsers];
  return allUsers.filter((user) => user.id === current.id || (current.role === 'admin' && user.role === 'user' && user.parentId === current.id));
}

export function filterDevicesForActor<T extends { ownerId: string }>(devices: T[], actor: UserRecord, allUsers: UserRecord[], now = new Date().toISOString()): T[] {
  const current = currentActor(actor, allUsers, now);
  if (!current) return [];
  if (current.role === 'superadmin') return [...devices];
  const owners = new Set(allUsers.filter((user) => user.id === current.id || (current.role === 'admin' && user.role === 'user' && user.parentId === current.id)).map((user) => user.id));
  return devices.filter((device) => owners.has(device.ownerId));
}

/** Authorized local creation always allocates its APK id; form ids are ignored. */
export function createUserForActor(values: UserFormValues, users: UserRecord[], actor: UserRecord, now: string, id: string, highWatermark?: number): UserRecord {
  const current = currentActor(actor, users, now);
  if (!current) throw new Error('当前用户已停用、过期或不存在，不能创建用户');
  if (users.some((user) => user.id === id)) throw new Error('新建用户 ID 已存在');
  if (current.role === 'user') throw new Error('普通用户无权创建账号');
  if (current.role === 'admin' && (values.role !== 'user' || values.parentId?.trim() !== current.id)) throw new Error('普通管理员只能创建归属自己的普通用户');
  if (current.role === 'superadmin' && values.role !== 'admin' && values.role !== 'user') throw new Error('当前仅支持创建普通管理员或普通用户');
  return buildUser({ ...values, apkId: nextApkId(users, highWatermark) }, users, now, id);
}
