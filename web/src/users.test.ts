import assert from 'node:assert/strict';
import test from 'node:test';
import { DEFAULT_ADMIN, buildUser, canManageUser, createUserForActor, filterDevicesForActor, filterUsers, nextApkId, normalizeUsers, userCSV, userStats, validateUserValues, visibleUsersFor } from './users.ts';
import type { UserFormValues, UserRecord, UserRole } from './users.ts';

const NOW = '2026-11-20T00:00:00+08:00';
const defaults = (): UserFormValues => ({ username: 'operator_01', password: 'local-demo-password', role: 'admin', validityDays: 30, userQuota: 10, parentId: 'admin', apkId: 2 });
const fixtureApk = (id: string) => id === 'u1' ? 2 : (([...id].reduce((hash, char) => (Math.imul(hash, 31) + char.charCodeAt(0)) | 0, 0) >>> 0) % 2_147_483_644) + 3;
const record = (overrides: Partial<UserRecord> = {}): UserRecord => ({ ...DEFAULT_ADMIN, id: 'u1', username: 'operator_01', role: 'admin', apkId: fixtureApk(overrides.id ?? 'u1'), parentId: 'admin', userQuota: 10, ...overrides });

test('default admin has the exact protected permanent metadata', () => {
  assert.deepEqual(DEFAULT_ADMIN, { id: 'admin', username: 'admin', role: 'superadmin', apkId: 1, expiresAt: null, tgBound: false, deviceCount: 0, serverMode: 'shared', license: null, parentId: null, userQuota: 0, createdAt: NOW, enabled: true });
  for (const value of [null, undefined, {}, 'bad', 42, []]) {
    assert.deepEqual(normalizeUsers(value), [DEFAULT_ADMIN]);
    assert.notEqual(normalizeUsers(value)[0], DEFAULT_ADMIN);
  }
});

test('normalization restores one protected admin and strips extra fields/passwords', () => {
  const value = JSON.parse(JSON.stringify([
    { ...DEFAULT_ADMIN, role: 'user', apkId: -1, expiresAt: '2026-01-01T00:00:00Z', enabled: false, parentId: 'u1', password: 'do-not-store' },
    { ...DEFAULT_ADMIN, username: 'ADMIN', deviceCount: 999 },
    { ...record(), password: 'another-secret', unexpected: 12 },
  ]));
  const users = normalizeUsers(value);
  assert.equal(users.length, 2);
  assert.equal(users[0].id, 'admin');
  assert.equal(users[0].username, 'admin');
  assert.equal(users[0].role, 'superadmin');
  assert.equal(users[0].apkId, 1);
  assert.equal(users[0].expiresAt, null);
  assert.equal(users[0].enabled, true);
  assert.equal(users[0].parentId, null);
  assert.equal(JSON.stringify(users).includes('password'), false);
  assert.equal(JSON.stringify(users).includes('unexpected'), false);
});

test('normalization ignores duplicate ids, case-insensitive names, and admin impostors', () => {
  const users = normalizeUsers([
    record(), record({ username: 'another' }), record({ id: 'u2', username: 'OPERATOR_01' }),
    record({ id: 'fake', username: 'AdMiN' }), record({ id: 'admin', username: 'hijacked' }),
    record({ id: 'u3', username: 'distinct' }),
  ]);
  assert.deepEqual(users.map((user) => user.username), ['admin', 'operator_01', 'distinct']);
});

test('hostile keys and inherited or accessor fields never enter normalized records', () => {
  let invoked = false;
  const getter = Object.defineProperty({}, 'id', { get() { invoked = true; throw new Error('getter executed'); } });
  const inherited = Object.create(record());
  const nullPrototype = Object.assign(Object.create(null), record({ id: 'safe-null', username: 'null_proto' }));
  const hostile = JSON.parse('{"id":"u9","username":"safe_user","role":"user","apkId":9,"expiresAt":null,"__proto__":{"polluted":true},"constructor":{"polluted":true}}');
  const users = normalizeUsers([null, 5, [], getter, inherited, record({ id: '__proto__' }), record({ username: 'constructor' }), record({ id: 'prototype' }), hostile, nullPrototype]);
  assert.equal(invoked, false);
  assert.equal(({} as { polluted?: boolean }).polluted, undefined);
  assert.deepEqual(users.map((user) => user.id), ['admin', 'u9', 'safe-null']);
  assert.equal(Object.hasOwn(users[1], '__proto__'), false);
  assert.equal(Object.hasOwn(users[1], 'constructor'), false);
});

test('normalization cleans optional values and drops invalid core records', () => {
  const users = normalizeUsers([
    record({ username: '  valid_name  ', deviceCount: -1, userQuota: Number.NaN, serverMode: 'wrong' as UserRecord['serverMode'], tgBound: 'true' as unknown as boolean, expiresAt: null, license: '  ', createdAt: 'bad-date', enabled: 'false' as unknown as boolean }),
    record({ id: 'bad-role', username: 'valid2', role: 'owner' as UserRole }),
    record({ id: 'bad-apk', username: 'valid3', apkId: 1.5 }),
    record({ id: 'bad-name', username: '<script>' }),
  ]);
  assert.equal(users.length, 2);
  assert.equal(users[1].username, 'valid_name');
  assert.equal(users[1].deviceCount, 0);
  assert.equal(users[1].userQuota, 0);
  assert.equal(users[1].tgBound, false);
  assert.equal(users[1].serverMode, 'shared');
  assert.equal(users[1].license, null);
  assert.equal(users[1].expiresAt, null);
  assert.equal(users[1].createdAt, NOW);
  assert.equal(users[1].enabled, true);
});

test('normalization clears unknown, ordinary-user, disabled, self and cyclic parents', () => {
  const users = normalizeUsers([
    record({ id: 'unknown-child', username: 'unknown_child', parentId: 'missing' }),
    record({ id: 'self', username: 'self_user', parentId: 'self' }),
    record({ id: 'disabled', username: 'disabled_admin', enabled: false }),
    record({ id: 'disabled-child', username: 'disabled_child', parentId: 'disabled' }),
    record({ id: 'ordinary', username: 'ordinary_user', role: 'user', userQuota: 20 }),
    record({ id: 'ordinary-child', username: 'ordinary_child', parentId: 'ordinary' }),
    record({ id: 'cycle-a', username: 'cycle_a', parentId: 'cycle-b' }),
    record({ id: 'cycle-b', username: 'cycle_b', parentId: 'cycle-a' }),
  ]);
  for (const id of ['unknown-child', 'self', 'disabled-child', 'ordinary-child']) assert.equal(users.find((user) => user.id === id)?.parentId, null, id);
  assert.equal(users.find((user) => user.id === 'ordinary')?.userQuota, 0);
  assert.ok(users.find((user) => user.id === 'cycle-a')?.parentId === null || users.find((user) => user.id === 'cycle-b')?.parentId === null);
});

test('buildUser creates metadata, trims name, computes expiry, and never stores password', () => {
  const form = defaults();
  form.username = '  operator_01  ';
  const built = buildUser(form, [DEFAULT_ADMIN], NOW, 'user-1');
  assert.equal(built.username, 'operator_01');
  assert.equal(built.expiresAt, '2026-12-19T16:00:00.000Z');
  assert.equal(built.createdAt, NOW);
  assert.equal(built.parentId, 'admin');
  assert.equal(built.userQuota, 10);
  assert.equal(built.enabled, true);
  assert.equal(Object.hasOwn(built, 'password'), false);
  assert.equal(JSON.stringify(built).includes(form.password!), false);
  assert.equal(form.password, 'local-demo-password');
});

test('permanent users have null expiry and ordinary users have zero quota', () => {
  const built = buildUser({ ...defaults(), role: 'user', validityDays: null, userQuota: 10 }, [DEFAULT_ADMIN], NOW, 'user-2');
  assert.equal(built.expiresAt, null);
  assert.equal(built.userQuota, 0);
});

test('editing preserves non-form metadata and permits omitted or empty passwords', () => {
  const current = record({ tgBound: true, deviceCount: 7, serverMode: 'dedicated', license: 'LOCAL-LICENSE', enabled: false, createdAt: '2026-01-01T00:00:00Z' });
  const { password: omitted, ...withoutPassword } = defaults();
  assert.ok(omitted);
  for (const form of [withoutPassword, { ...defaults(), password: '' }]) {
    assert.equal(validateUserValues(form, [DEFAULT_ADMIN, current], current.id), null);
    const updated = buildUser(form, [DEFAULT_ADMIN, current], NOW, current.id);
    for (const key of ['tgBound', 'deviceCount', 'serverMode', 'license', 'enabled', 'createdAt'] as const) assert.equal(updated[key], current[key], key);
    assert.equal(Object.hasOwn(updated, 'password'), false);
  }
});

test('username validation handles boundaries, characters, and case-insensitive duplicates', () => {
  const base = defaults();
  for (const username of ['a', 'a'.repeat(33), '含中文', 'with space', '<script>', '__proto__', 'constructor', 'prototype']) assert.ok(validateUserValues({ ...base, username }, [DEFAULT_ADMIN]), username);
  for (const username of ['ab', 'a'.repeat(32), 'name.with_dots-and-123']) assert.equal(validateUserValues({ ...base, username }, [DEFAULT_ADMIN]), null, username);
  assert.match(validateUserValues({ ...base, username: 'OPERATOR_01' }, [DEFAULT_ADMIN, record()])!, /已存在/);
  assert.equal(validateUserValues(base, [DEFAULT_ADMIN, record()], 'u1'), null);
  assert.ok(validateUserValues({ ...base, username: 'ADMIN' }, []));
});

test('password validation is required on create and bounded on edit', () => {
  for (const password of [undefined, '', '1234567', 'x'.repeat(129)]) assert.match(validateUserValues({ ...defaults(), password }, [DEFAULT_ADMIN])!, /密码/);
  for (const password of ['12345678', 'x'.repeat(128)]) assert.equal(validateUserValues({ ...defaults(), password }, [DEFAULT_ADMIN]), null);
  assert.match(validateUserValues({ ...defaults(), password: 'short' }, [DEFAULT_ADMIN, record()], 'u1')!, /密码/);
});

test('role, APK, quota and validity bounds are enforced without coercion', () => {
  const base = defaults();
  for (const apkId of [0, -1, 1.5, 2_147_483_648, Number.NaN, '2' as unknown as number]) assert.match(validateUserValues({ ...base, apkId }, [DEFAULT_ADMIN])!, /APK/);
  assert.equal(validateUserValues({ ...base, apkId: 2_147_483_647 }, [DEFAULT_ADMIN]), null);
  for (const userQuota of [-1, 0.1, 100_001, Infinity]) assert.match(validateUserValues({ ...base, userQuota }, [DEFAULT_ADMIN])!, /配额/);
  for (const userQuota of [0, 100_000]) assert.equal(validateUserValues({ ...base, userQuota }, [DEFAULT_ADMIN]), null);
  for (const validityDays of [0, -1, 1.2, 36_501, Number.NaN]) assert.match(validateUserValues({ ...base, validityDays }, [DEFAULT_ADMIN])!, /有效期/);
  for (const validityDays of [null, 1, 36_500]) assert.equal(validateUserValues({ ...base, validityDays }, [DEFAULT_ADMIN]), null);
  assert.match(validateUserValues({ ...base, role: 'owner' as UserRole }, [DEFAULT_ADMIN])!, /角色/);
});

test('parent validation requires an enabled administrator and prevents self/cycles', () => {
  const existing = [DEFAULT_ADMIN, record(), record({ id: 'regular', username: 'regular', role: 'user' }), record({ id: 'disabled', username: 'disabled', enabled: false }), record({ id: 'child', username: 'child_admin', parentId: 'u1' })];
  for (const parentId of ['missing', 'regular', 'disabled']) assert.ok(validateUserValues({ ...defaults(), username: 'new_user', parentId }, existing));
  assert.match(validateUserValues({ ...defaults(), parentId: 'u1' }, existing, 'u1')!, /自己/);
  assert.match(validateUserValues({ ...defaults(), role: 'user', parentId: 'child' }, existing, 'u1')!, /仍有下属/);
  const cycle = [DEFAULT_ADMIN, record({ id: 'cycle-a', username: 'cycle_a', parentId: 'cycle-b' }), record({ id: 'cycle-b', username: 'cycle_b', parentId: 'cycle-a' })];
  assert.match(validateUserValues({ ...defaults(), username: 'new_cycle_user', role: 'user', parentId: 'cycle-a' }, cycle)!, /循环/);
  assert.equal(validateUserValues({ ...defaults(), username: 'new_user', parentId: null, apkId: 3 }, existing), null);
});

test('protected admin keeps username, APK 1, superadmin, permanent expiry and no parent', () => {
  const protectedValues: UserFormValues = { username: 'admin', role: 'superadmin', apkId: 1, validityDays: null, userQuota: 0, parentId: null };
  assert.equal(validateUserValues(protectedValues, [DEFAULT_ADMIN], 'admin'), null);
  assert.deepEqual(buildUser(protectedValues, [DEFAULT_ADMIN], NOW, 'admin'), DEFAULT_ADMIN);
  const changes: Partial<UserFormValues>[] = [{ username: 'renamed' }, { apkId: 2 }, { role: 'admin' }, { validityDays: 1 }, { parentId: 'u1' }];
  for (const change of changes) assert.ok(validateUserValues({ ...protectedValues, ...change }, [DEFAULT_ADMIN, record()], 'admin'));
});

test('buildUser throws errors for invalid forms, timestamps, identities and unknown edits', () => {
  assert.throws(() => buildUser({ ...defaults(), username: '!' }, [DEFAULT_ADMIN], NOW, 'u2'));
  assert.throws(() => buildUser(defaults(), [DEFAULT_ADMIN], 'not-a-date', 'u2'), /时间/);
  assert.throws(() => buildUser(defaults(), [DEFAULT_ADMIN], NOW, '__proto__'), /ID/);
  assert.throws(() => buildUser(defaults(), [], NOW, 'admin'), /admin/);
  assert.match(validateUserValues(defaults(), [DEFAULT_ADMIN], 'missing')!, /不存在/);
});

test('filter searches username and owning username, not unrelated metadata', () => {
  const users = [DEFAULT_ADMIN, record(), record({ id: 'u2', username: 'second_user', role: 'user', parentId: 'u1' }), record({ id: 'u3', username: 'independent', parentId: null, license: 'secret-key' })];
  assert.deepEqual(filterUsers(users, '  OPERATOR_01 ').map((user) => user.id), ['u1', 'u2']);
  assert.deepEqual(filterUsers(users, 'admin').map((user) => user.id), ['admin', 'u1']);
  assert.deepEqual(filterUsers(users, 'secret-key'), []);
  assert.deepEqual(filterUsers(users, ''), users);
  assert.notEqual(filterUsers(users, ''), users);
});

test('statistics count only ordinary admins, expired timestamps and device totals', () => {
  const users = [DEFAULT_ADMIN, record({ deviceCount: 4, tgBound: true, expiresAt: NOW }), record({ id: 'u2', username: 'regular', role: 'user', deviceCount: 3, expiresAt: '2026-11-20T00:00:01+08:00' }), record({ id: 'u3', username: 'expired', role: 'user', expiresAt: '2026-11-19T00:00:00Z', enabled: false })];
  assert.deepEqual(userStats(users, NOW), { total: 4, admins: 1, regularUsers: 2, tgBound: 1, expired: 2, devices: 7 });
  assert.deepEqual(userStats([], NOW), { total: 0, admins: 0, regularUsers: 0, tgBound: 0, expired: 0, devices: 0 });
  assert.throws(() => userStats(users, 'bad-date'), /统计时间/);
});

test('CSV has BOM, exact columns, quoted values and readable owner/status fields', () => {
  const csv = userCSV([DEFAULT_ADMIN, record({ enabled: false })]);
  assert.ok(csv.startsWith('\uFEFF"用户名","角色","有效期","TG","设备","APK ID","服务器","许可证","所属","普通用户配额","创建时间","状态"\r\n'));
  assert.ok(csv.includes('"普通管理员","永久有效","未绑定"'));
  assert.ok(csv.includes('"admin","10"'));
  assert.ok(csv.includes('"停用"\r\n'));
  assert.equal(userCSV([]).split('\r\n').length, 2);
  assert.equal(csv.includes('password'), false);
});

test('CSV neutralizes formula prefixes and escapes quotes, commas, newlines', () => {
  for (const license of ['=1+1', '+SUM(A1)', '-1+1', '@SUM(A1)', '  =HYPERLINK("x")', '\tformula', '\rformula', '\nformula']) {
    assert.ok(userCSV([record({ license })]).includes(`"'${license.replaceAll('"', '""')}"`), license);
  }
  assert.ok(userCSV([record({ license: '本地,"演示"\n下一行' })]).includes('"本地,""演示""\n下一行"'));
});


test('three-level parent hierarchy is enforced and malformed stored relations are repaired', () => {
  const manager = record({ id: 'manager', username: 'manager', userQuota: 10 });
  const existing = [DEFAULT_ADMIN, manager];
  assert.match(validateUserValues({ ...defaults(), username: 'super_two', role: 'superadmin', parentId: 'admin' }, existing)!, /不能设置所属/);
  assert.equal(validateUserValues({ ...defaults(), username: 'super_two', role: 'superadmin', parentId: null }, existing), null);
  assert.match(validateUserValues({ ...defaults(), username: 'manager_two', role: 'admin', parentId: 'manager' }, existing)!, /只能归属超级管理员/);
  assert.equal(validateUserValues({ ...defaults(), username: 'manager_two', role: 'admin', parentId: 'admin' }, existing), null);
  assert.equal(validateUserValues({ ...defaults(), username: 'regular_two', role: 'user', parentId: 'manager' }, existing), null);
  const stored = normalizeUsers([manager, record({ id: 'nested-manager', username: 'nested_manager', parentId: 'manager' }), record({ id: 'super-two', username: 'super_two', role: 'superadmin', parentId: 'admin' })]);
  assert.equal(stored.find((user) => user.id === 'nested-manager')?.parentId, null);
  assert.equal(stored.find((user) => user.id === 'super-two')?.parentId, null);
});

test('ordinary-user quota is enforced at zero, boundary, edit and transfer', () => {
  const manager = record({ id: 'manager', username: 'manager', userQuota: 1 });
  const child = record({ id: 'child', username: 'child_user', role: 'user', parentId: 'manager', userQuota: 0 });
  const form: UserFormValues = { ...defaults(), username: 'new_child', role: 'user', parentId: 'manager', userQuota: 0 };
  assert.equal(validateUserValues(form, [DEFAULT_ADMIN, manager]), null);
  assert.match(validateUserValues(form, [DEFAULT_ADMIN, manager, child])!, /配额已满/);
  assert.throws(() => buildUser(form, [DEFAULT_ADMIN, manager, child], NOW, 'new-child'), /配额已满/);
  assert.match(validateUserValues(form, [DEFAULT_ADMIN, { ...manager, userQuota: 0 }])!, /0\/0/);
  const edit = { ...form, username: child.username, password: '', apkId: child.apkId };
  assert.equal(validateUserValues(edit, [DEFAULT_ADMIN, manager, child], child.id), null);
  assert.equal(buildUser(edit, [DEFAULT_ADMIN, manager, child], NOW, child.id).parentId, 'manager');
  const outsider = record({ id: 'outsider', username: 'outsider', role: 'user', parentId: 'admin' });
  assert.match(validateUserValues({ ...form, username: outsider.username, apkId: outsider.apkId }, [DEFAULT_ADMIN, manager, child, outsider], outsider.id)!, /配额已满/);
  assert.equal(validateUserValues({ ...form, parentId: 'admin' }, [DEFAULT_ADMIN, manager, child]), null);
});


test('normalization rejects invalid/missing expiry without upgrading it to permanent', () => {
  const invalid = ['bad-date', '2026-02-30T00:00:00Z', '2026-11-20T24:00:00Z', '2026-11-20', undefined, 123];
  for (const expiresAt of invalid) {
    assert.deepEqual(normalizeUsers([record({ expiresAt: expiresAt as string | null })]), [DEFAULT_ADMIN], String(expiresAt));
  }
  assert.equal(normalizeUsers([record({ expiresAt: null })]).length, 2);
  assert.equal(normalizeUsers([record({ expiresAt: '2028-02-29T12:00:00+08:00' })]).length, 2);
  const protectedAdmin = normalizeUsers([{ ...DEFAULT_ADMIN, expiresAt: 'bad-date' }])[0];
  assert.equal(protectedAdmin.expiresAt, null);
});

test('CSV resolves owning usernames from allUsers when the export is filtered', () => {
  const manager = record({ id: 'manager', username: 'owner_manager' });
  const regular = record({ id: 'child', username: 'child_user', role: 'user', parentId: 'manager', userQuota: 0 });
  const full = [DEFAULT_ADMIN, manager, regular];
  const csv = userCSV([regular], full);
  assert.ok(csv.includes('"owner_manager","0"'));
  assert.equal(csv.split('\r\n').length, 3);
  assert.equal(csv.includes('"owner_manager","普通管理员"'), false);
});


test('editing an administrator cannot reduce quota below its direct ordinary users', () => {
  const manager = record({ id: 'manager', username: 'manager', userQuota: 3 });
  const children = [record({ id: 'child-a', username: 'child_a', role: 'user', parentId: 'manager' }), record({ id: 'child-b', username: 'child_b', role: 'user', parentId: 'manager', enabled: false })];
  const existing = [DEFAULT_ADMIN, manager, ...children];
  const form = { ...defaults(), username: manager.username, password: '', apkId: manager.apkId, userQuota: 1 };
  assert.match(validateUserValues(form, existing, manager.id)!, /不能低于.*2/);
  assert.throws(() => buildUser(form, existing, NOW, manager.id), /不能低于/);
  for (const userQuota of [2, 3]) assert.equal(validateUserValues({ ...form, userQuota }, existing, manager.id), null);
});

test('users with any child cannot become ordinary users, but can become root admins', () => {
  const manager = record({ id: 'manager', username: 'manager' });
  const form = { ...defaults(), username: manager.username, password: '', apkId: manager.apkId, role: 'user' as UserRole, userQuota: 0 };
  for (const role of ['admin', 'user'] as const) {
    const child = record({ id: 'child', username: 'child_user', role, parentId: manager.id });
    const existing = [DEFAULT_ADMIN, manager, child];
    assert.match(validateUserValues(form, existing, manager.id)!, /仍有下属/);
    assert.throws(() => buildUser(form, existing, NOW, manager.id), /仍有下属/);
    const promotion = { ...form, role: 'superadmin' as UserRole, parentId: null, validityDays: null };
    assert.equal(validateUserValues(promotion, existing, manager.id), null);
    assert.equal(buildUser(promotion, existing, NOW, manager.id).role, 'superadmin');
  }
  assert.equal(validateUserValues(form, [DEFAULT_ADMIN, manager], manager.id), null);
});


function scopedFixtures() {
  const managerA = record({ id: 'manager-a', username: 'manager_a', apkId: 2, userQuota: 2 });
  const managerB = record({ id: 'manager-b', username: 'manager_b', apkId: 3, userQuota: 2 });
  const userA = record({ id: 'user-a', username: 'user_a', apkId: 4, role: 'user', parentId: managerA.id, userQuota: 0 });
  const userB = record({ id: 'user-b', username: 'user_b', apkId: 5, role: 'user', parentId: managerB.id, userQuota: 0 });
  const users = [DEFAULT_ADMIN, managerA, managerB, userA, userB];
  const devices = users.map((user) => ({ id: `device-${user.id}`, ownerId: user.id, label: user.username }));
  devices.push({ id: 'device-orphan', ownerId: 'unknown-owner', label: 'orphan' });
  return { managerA, managerB, userA, userB, users, devices };
}

test('APK allocation advances beyond all existing IDs and persistent high watermarks', () => {
  assert.equal(nextApkId([]), 2);
  assert.equal(nextApkId([DEFAULT_ADMIN]), 2);
  assert.equal(nextApkId([DEFAULT_ADMIN, record({ apkId: 8 })]), 9);
  assert.equal(nextApkId([DEFAULT_ADMIN], 42), 43);
  assert.equal(nextApkId([DEFAULT_ADMIN, record({ apkId: 80 })], 42), 81);
  assert.throws(() => nextApkId([DEFAULT_ADMIN], 2_147_483_647), /上限/);
  assert.throws(() => nextApkId([record({ apkId: 2_147_483_647 })]), /上限/);
  assert.throws(() => nextApkId([DEFAULT_ADMIN], Number.NaN), /高水位/);
});

test('normalization preserves legacy duplicate-APK users and repairs beyond the maximum', () => {
  const input = [record({ id: 'one', username: 'one_user', apkId: 2 }), record({ id: 'two', username: 'two_user', apkId: 2 }), record({ id: 'three', username: 'three_user', apkId: 1 }), record({ id: 'four', username: 'four_user', apkId: 8 })];
  const before = JSON.stringify(input);
  const result = normalizeUsers(input);
  assert.equal(result.length, 5);
  assert.deepEqual(result.map((user) => user.apkId), [1, 2, 9, 10, 8]);
  assert.equal(new Set(result.map((user) => user.apkId)).size, result.length);
  assert.equal(JSON.stringify(input), before);
});

test('creation refuses duplicate APK identities and editing never changes an APK id', () => {
  const user = record();
  const existing = [DEFAULT_ADMIN, user];
  const create = { ...defaults(), username: 'another_user' };
  assert.match(validateUserValues(create, existing)!, /APK ID 已被/);
  assert.throws(() => buildUser(create, existing, NOW, 'another-user'), /APK ID 已被/);
  assert.match(validateUserValues({ ...defaults(), apkId: 3 }, existing, user.id)!, /创建后不可修改/);
  assert.throws(() => buildUser({ ...defaults(), apkId: 3 }, existing, NOW, user.id), /创建后不可修改/);
  assert.equal(buildUser({ ...defaults(), password: '' }, existing, NOW, user.id).apkId, 2);
  assert.match(validateUserValues({ ...create, apkId: 1 }, [] )!, /系统 admin 保留/);
});

test('user management scope is all, direct ordinary users, or none', () => {
  const { managerA, managerB, userA, userB, users } = scopedFixtures();
  assert.equal(canManageUser(DEFAULT_ADMIN, managerB, users), true);
  assert.equal(canManageUser(managerA, userA, users), true);
  for (const target of [DEFAULT_ADMIN, managerA, managerB, userB]) assert.equal(canManageUser(managerA, target, users), false);
  assert.equal(canManageUser(userA, userA, users), false);
  assert.equal(canManageUser(userA, userB, users), false);
  assert.deepEqual(visibleUsersFor(DEFAULT_ADMIN, users).map((user) => user.id), users.map((user) => user.id));
  assert.deepEqual(visibleUsersFor(managerA, users).map((user) => user.id), [managerA.id, userA.id]);
  assert.deepEqual(visibleUsersFor(userB, users).map((user) => user.id), [userB.id]);
});

test('owner-scoped device filtering isolates both administrators and ordinary users', () => {
  const { managerA, managerB, userA, userB, users, devices } = scopedFixtures();
  assert.equal(filterDevicesForActor(devices, DEFAULT_ADMIN, users, NOW).length, devices.length);
  assert.deepEqual(filterDevicesForActor(devices, managerA, users, NOW).map((device) => device.ownerId), [managerA.id, userA.id]);
  assert.deepEqual(filterDevicesForActor(devices, managerB, users, NOW).map((device) => device.ownerId), [managerB.id, userB.id]);
  assert.deepEqual(filterDevicesForActor(devices, userA, users, NOW).map((device) => device.ownerId), [userA.id]);
  assert.equal(filterDevicesForActor(devices, managerA, users, NOW).some((device) => device.ownerId === 'unknown-owner'), false);
  assert.equal(filterDevicesForActor(devices, userB, users, NOW).some((device) => device.ownerId === 'unknown-owner'), false);
});

test('scope helpers ignore forged role/parent metadata and reject unknown actors', () => {
  const { managerA, userA, userB, users, devices } = scopedFixtures();
  const forgedActor = { ...managerA, role: 'superadmin' as UserRole };
  assert.equal(canManageUser(forgedActor, userB, users), false);
  assert.equal(canManageUser(managerA, { ...userB, parentId: managerA.id }, users), false);
  assert.deepEqual(visibleUsersFor(forgedActor, users).map((user) => user.id), [managerA.id, userA.id]);
  assert.deepEqual(filterDevicesForActor(devices, forgedActor, users, NOW).map((device) => device.ownerId), [managerA.id, userA.id]);
  const unknown = { ...DEFAULT_ADMIN, id: 'unknown' };
  assert.deepEqual(filterDevicesForActor(devices, unknown, users, NOW), []);
  assert.deepEqual(visibleUsersFor(unknown, users), []);
  assert.equal(canManageUser(unknown, userA, users), false);
});

test('disabled, expired, exact-expiry and malformed-expiry actors have no device access', () => {
  const { managerA, userA, users, devices } = scopedFixtures();
  for (const patch of [{ enabled: false }, { expiresAt: NOW }, { expiresAt: '2026-11-19T00:00:00Z' }, { expiresAt: 'bad-date' }]) {
    const actor = { ...managerA, ...patch };
    const currentUsers = users.map((user) => user.id === actor.id ? actor : user);
    assert.deepEqual(filterDevicesForActor(devices, actor, currentUsers, NOW), []);
  }
  const disabled = { ...managerA, enabled: false };
  const disabledUsers = users.map((user) => user.id === disabled.id ? disabled : user);
  assert.equal(canManageUser(disabled, userA, disabledUsers), false);
  assert.deepEqual(visibleUsersFor(disabled, disabledUsers), []);
  const expired = { ...managerA, expiresAt: '2000-01-01T00:00:00Z' };
  const expiredUsers = users.map((user) => user.id === expired.id ? expired : user);
  assert.equal(canManageUser(expired, userA, expiredUsers), false);
  assert.deepEqual(visibleUsersFor(expired, expiredUsers), []);
});

test('system administrator can create a manager, who can only create its own ordinary users', () => {
  const managerForm = { ...defaults(), username: 'new_manager', role: 'admin' as UserRole, userQuota: 1, apkId: 1 };
  const manager = createUserForActor(managerForm, [DEFAULT_ADMIN], DEFAULT_ADMIN, NOW, 'manager-new');
  assert.equal(manager.apkId, 2);
  const users = [DEFAULT_ADMIN, manager];
  const userForm = { ...defaults(), username: 'new_user', role: 'user' as UserRole, userQuota: 0, parentId: manager.id, apkId: 1 };
  const child = createUserForActor(userForm, users, manager, NOW, 'child-new', 10);
  assert.equal(child.apkId, 11);
  assert.equal(child.parentId, manager.id);
  assert.equal(child.role, 'user');
  assert.equal(Object.hasOwn(child, 'password'), false);
  assert.throws(() => createUserForActor({ ...userForm, username: 'second_user' }, [...users, child], manager, NOW, 'second-child'), /配额已满/);
  assert.throws(() => createUserForActor(userForm, [...users, child], child, NOW, 'forbidden'), /无权/);
});

test('authorized creation rejects forged roles, ownership, inactive actors and existing ids', () => {
  const { managerA, managerB, userA, users } = scopedFixtures();
  const form = { ...defaults(), username: 'new_scoped', role: 'user' as UserRole, userQuota: 0, parentId: managerA.id };
  assert.throws(() => createUserForActor({ ...form, parentId: managerB.id }, users, managerA, NOW, 'new'), /归属自己的/);
  assert.throws(() => createUserForActor({ ...form, role: 'admin' }, users, managerA, NOW, 'new'), /归属自己的/);
  assert.throws(() => createUserForActor({ ...form, role: 'superadmin', parentId: null }, users, { ...managerA, role: 'superadmin' }, NOW, 'new'), /归属自己的/);
  assert.throws(() => createUserForActor(form, users, managerA, NOW, userA.id), /ID 已存在/);
  const disabled = { ...managerA, enabled: false };
  assert.throws(() => createUserForActor(form, users.map((user) => user.id === disabled.id ? disabled : user), disabled, NOW, 'new'), /停用/);
  const expired = { ...managerA, expiresAt: NOW };
  assert.throws(() => createUserForActor(form, users.map((user) => user.id === expired.id ? expired : user), expired, NOW, 'new'), /过期/);
});
