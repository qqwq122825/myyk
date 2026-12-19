import assert from 'node:assert/strict';
import test from 'node:test';
import { AuthOperationGate } from './auth-operation.ts';
import type { AuthOperation } from './auth-operation.ts';

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
type Snapshot = { user: string | null; loading: boolean; error: string | null };

function settleRestore(gate: AuthOperationGate, operation: AuthOperation, result: Promise<string>, state: Snapshot) {
  return result.then(user => { if (gate.isCurrent(operation)) state.user = user; })
    .finally(() => {
      const current = gate.isCurrent(operation); gate.finish(operation);
      if (current) state.loading = false;
    });
}

test('a delayed restoration cannot revive a user after logout starts and succeeds', async () => {
  const gate = new AuthOperationGate();
  const state: Snapshot = { user: 'current-user', loading: true, error: null };
  const restore = gate.begin('restore')!;
  const result = deferred<string>();
  const pending = settleRestore(gate, restore, result.promise, state);
  const logout = gate.begin('logout')!;
  assert.equal(restore.controller.signal.aborted, true);
  assert.equal(gate.isCurrent(logout), true);
  gate.cancel(); // The same second fence used after a successful server logout.
  state.user = null; state.loading = false;
  result.resolve('stale-restored-user');
  await pending;
  assert.deepEqual(state, { user: null, loading: false, error: null });
});

test('a delayed restoration cannot revive a user after an unauthorized event', async () => {
  const gate = new AuthOperationGate();
  const state: Snapshot = { user: 'current-user', loading: true, error: null };
  const restore = gate.begin('restore')!;
  const result = deferred<string>();
  const pending = settleRestore(gate, restore, result.promise, state);
  Object.assign(state, gate.revoke());
  assert.equal(restore.controller.signal.aborted, true);
  result.resolve('stale-restored-user');
  await pending;
  assert.deepEqual(state, { user: null, loading: false, error: null });
});

test('a normal initialization 401 explicitly ends loading even when its restore finally is stale', async () => {
  const gate = new AuthOperationGate();
  const state: Snapshot = { user: null, loading: true, error: null };
  const initial = gate.begin('restore')!;
  Object.assign(state, gate.revoke());
  assert.equal(gate.isCurrent(initial), false);
  assert.equal(state.loading, false);
  assert.equal(state.user, null);
  gate.finish(initial);
  assert.equal(state.loading, false);
});

test('an older login success cannot overwrite the later login result', async () => {
  const gate = new AuthOperationGate();
  const state: Snapshot = { user: null, loading: false, error: null };
  const first = gate.begin('login')!;
  const firstResult = deferred<string>();
  const firstPending = firstResult.promise.then(user => { if (gate.isCurrent(first)) state.user = user; })
    .finally(() => gate.finish(first));
  const second = gate.begin('login')!;
  const secondResult = deferred<string>();
  const secondPending = secondResult.promise.then(user => { if (gate.isCurrent(second)) state.user = user; })
    .finally(() => gate.finish(second));
  assert.equal(first.controller.signal.aborted, true);
  secondResult.resolve('newer-user'); await secondPending;
  firstResult.resolve('older-user'); await firstPending;
  assert.equal(state.user, 'newer-user');
});

test('a login own 401 still reports its safe error but stale login failures do not', () => {
  const gate = new AuthOperationGate();
  const current = gate.begin('login')!;
  const revoked = gate.revoke();
  assert.equal(revoked.loading, false);
  assert.equal(current.controller.signal.aborted, false);
  assert.equal(gate.isCurrent(current), false);
  assert.equal(gate.canReportLoginFailure(current), true);
  const state: Snapshot = { ...revoked };
  if (gate.canReportLoginFailure(current)) state.error = '用户名或密码错误';
  assert.equal(state.error, '用户名或密码错误');
  const next = gate.begin('login')!;
  assert.equal(gate.canReportLoginFailure(current), false);
  assert.equal(gate.isCurrent(next), true);
});

test('an older failed login cannot replace the error or state belonging to a newer intent', async () => {
  const gate = new AuthOperationGate();
  const state: Snapshot = { user: null, loading: false, error: null };
  const first = gate.begin('login')!;
  const result = deferred<string>();
  const pending = result.promise.catch(() => {
    if (gate.canReportLoginFailure(first)) state.error = 'stale-login-error';
  }).finally(() => gate.finish(first));
  const second = gate.begin('login')!;
  state.user = 'newer-user';
  result.reject(new Error('synthetic-stale-failure')); await pending;
  assert.equal(gate.isCurrent(second), true);
  assert.equal(state.user, 'newer-user');
  assert.equal(state.error, null);
});

test('background restoration never preempts an active login or logout', () => {
  const gate = new AuthOperationGate();
  const login = gate.begin('login')!;
  assert.equal(gate.begin('restore'), null);
  assert.equal(gate.isCurrent(login), true);
  assert.equal(login.controller.signal.aborted, false);
  gate.finish(login);
  const logout = gate.begin('logout')!;
  assert.equal(gate.begin('restore'), null);
  assert.equal(gate.isCurrent(logout), true);
  assert.equal(logout.controller.signal.aborted, false);
});

test('failed logout preserves the authenticated user instead of claiming server revocation', async () => {
  const gate = new AuthOperationGate();
  const state: Snapshot = { user: 'still-authenticated', loading: false, error: null };
  const logout = gate.begin('logout')!;
  const result = deferred<void>();
  const pending = result.promise.catch(() => {
    if (gate.isCurrent(logout)) { state.error = '网络连接失败'; state.loading = false; }
  }).finally(() => gate.finish(logout));
  result.reject(new Error('synthetic-offline')); await pending;
  assert.equal(state.user, 'still-authenticated');
  assert.equal(state.loading, false);
  assert.equal(state.error, '网络连接失败');
});

test('cancel invalidates all old operations and a finished older operation cannot cancel a newer one', () => {
  const gate = new AuthOperationGate();
  const first = gate.begin('restore')!;
  gate.cancel();
  assert.equal(first.controller.signal.aborted, true);
  assert.equal(gate.isCurrent(first), false);
  const second = gate.begin('login')!;
  gate.finish(first);
  assert.equal(gate.isCurrent(second), true);
  gate.finish(second);
  assert.equal(gate.isCurrent(second), false);
  assert.equal(gate.canReportLoginFailure(second), false);
});
