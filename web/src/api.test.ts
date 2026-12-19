import assert from 'node:assert/strict';
import { afterEach, beforeEach, describe, test } from 'node:test';
import { ApiError, apiRequest, getCsrfToken, setCsrfToken, subscribeUnauthorized } from './api.ts';
import type { ApiRequestOptions } from './api.ts';

const originalFetch = globalThis.fetch;
const SYNTHETIC_SECRET = 'fixture-only-not-a-real-password';
let subscriptions: (() => void)[] = [];

function jsonResponse(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
}
function watchUnauthorized(listener: () => void) {
  const unsubscribe = subscribeUnauthorized(listener);
  subscriptions.push(unsubscribe);
  return unsubscribe;
}

describe('same-origin API client', { concurrency: false }, () => {
  beforeEach(() => {
    globalThis.fetch = originalFetch;
    setCsrfToken(null);
    subscriptions = [];
  });
  afterEach(() => {
    globalThis.fetch = originalFetch;
    setCsrfToken(null);
    for (const unsubscribe of subscriptions) unsubscribe();
    subscriptions = [];
  });

  test('forces same-origin credentials and no-store even when runtime options request otherwise', async () => {
    let called = false;
    globalThis.fetch = async (input, options) => {
      called = true;
      assert.equal(input, '/api/v1/devices');
      assert.equal(options?.credentials, 'same-origin');
      assert.equal(options?.cache, 'no-store');
      assert.equal(options?.method, 'GET');
      assert.equal(new Headers(options?.headers).get('Accept'), 'application/json');
      return jsonResponse({ ok: true, data: [{ id: 'fixture-device' }] });
    };
    const unsafeRuntimeOptions = { cache: 'force-cache', credentials: 'include' } as unknown as ApiRequestOptions;
    assert.deepEqual(await apiRequest('/devices', unsafeRuntimeOptions), [{ id: 'fixture-device' }]);
    assert.equal(called, true);
  });

  test('serializes JSON bodies and clones caller headers without mutating them', async () => {
    const body = { username: 'fixture_user', tags: ['中文', 'test'], nested: { enabled: true } };
    const suppliedHeaders = new Headers({ 'X-Request-ID': 'fixture-request' });
    globalThis.fetch = async (input, options) => {
      assert.equal(input, '/api/v1/users');
      assert.equal(options?.method, 'POST');
      assert.equal(typeof options?.body, 'string');
      assert.deepEqual(JSON.parse(String(options?.body)), body);
      const headers = new Headers(options?.headers);
      assert.equal(headers.get('Content-Type'), 'application/json');
      assert.equal(headers.get('Accept'), 'application/json');
      assert.equal(headers.get('X-Request-ID'), 'fixture-request');
      return jsonResponse({ ok: true, data: { id: 'fixture-user' } }, 201);
    };
    assert.deepEqual(await apiRequest('/users', { method: 'post', body, headers: suppliedHeaders }), { id: 'fixture-user' });
    assert.equal(suppliedHeaders.get('Accept'), null);
    assert.equal(suppliedHeaders.get('Content-Type'), null);
  });

  test('preserves an already-prefixed v1 path and pre-serialized JSON body', async () => {
    const body = JSON.stringify({ query: 'fixture' });
    globalThis.fetch = async (input, options) => {
      assert.equal(input, '/api/v1/users');
      assert.equal(options?.body, body);
      return jsonResponse({ ok: true, data: true });
    };
    assert.equal(await apiRequest('/api/v1/users', { method: 'POST', body }), true);
  });

  test('adds the in-memory CSRF nonce only to unsafe methods', async () => {
    setCsrfToken('fixture-memory-csrf');
    const seen: string[] = [];
    globalThis.fetch = async (_input, options) => {
      const method = options?.method || '';
      seen.push(method);
      const header = new Headers(options?.headers).get('X-CSRF-Token');
      assert.equal(header, ['GET', 'HEAD', 'OPTIONS'].includes(method) ? null : 'fixture-memory-csrf');
      return new Response(null, { status: 204 });
    };
    for (const method of ['GET', 'HEAD', 'OPTIONS', 'POST', 'PUT', 'PATCH', 'DELETE']) {
      await apiRequest('/fixture', { method });
    }
    assert.deepEqual(seen, ['GET', 'HEAD', 'OPTIONS', 'POST', 'PUT', 'PATCH', 'DELETE']);
    assert.equal(getCsrfToken(), 'fixture-memory-csrf');
  });

  test('omits CSRF when there is no in-memory nonce', async () => {
    globalThis.fetch = async (_input, options) => {
      assert.equal(new Headers(options?.headers).has('X-CSRF-Token'), false);
      return new Response(null, { status: 204 });
    };
    await apiRequest('/auth/login', { method: 'POST', body: { username: 'fixture' } });
  });

  test('rejects external, protocol-relative, non-v1 API, and fragment paths before fetch', async () => {
    let calls = 0;
    globalThis.fetch = async () => { calls += 1; return jsonResponse({ ok: true, data: null }); };
    for (const path of ['https://example.invalid/users', '//example.invalid/users', 'users', '/api/v2/users', '/api/legacy', '/users#fragment']) {
      await assert.rejects(apiRequest(path), (error: unknown) =>
        error instanceof ApiError && error.status === 0 && error.code === 'INVALID_API_PATH');
    }
    assert.equal(calls, 0);
  });

  test('401 clears the nonce before notifying listeners and retains the safe API error', async () => {
    setCsrfToken('fixture-revoked-csrf');
    let notifications = 0;
    watchUnauthorized(() => {
      notifications += 1;
      assert.equal(getCsrfToken(), null);
    });
    globalThis.fetch = async () => jsonResponse({ ok: false, error: { code: 'UNAUTHENTICATED', message: '请重新登录' } }, 401);
    await assert.rejects(apiRequest('/auth/session'), (error: unknown) =>
      error instanceof ApiError && error.status === 401 && error.code === 'UNAUTHENTICATED' && error.message === '请重新登录');
    assert.equal(getCsrfToken(), null);
    assert.equal(notifications, 1);
  });

  test('one throwing unauthorized listener does not block remaining listeners', async () => {
    let notifications = 0;
    watchUnauthorized(() => { throw new Error('synthetic-listener-failure'); });
    watchUnauthorized(() => { notifications += 1; });
    globalThis.fetch = async () => jsonResponse({ ok: false, error: { code: 'UNAUTHENTICATED', message: '请登录' } }, 401);
    await assert.rejects(apiRequest('/users'), (error: unknown) => error instanceof ApiError && error.code === 'UNAUTHENTICATED');
    assert.equal(notifications, 1);
  });

  test('unsubscribe removes only its listener and is safe to call repeatedly', async () => {
    let removedNotifications = 0;
    let activeNotifications = 0;
    const unsubscribeRemoved = watchUnauthorized(() => { removedNotifications += 1; });
    const unsubscribeActive = watchUnauthorized(() => { activeNotifications += 1; });
    unsubscribeRemoved();
    unsubscribeRemoved();
    globalThis.fetch = async () => jsonResponse({ ok: false, error: { code: 'UNAUTHENTICATED', message: '请登录' } }, 401);
    await assert.rejects(apiRequest('/users'), ApiError);
    assert.equal(removedNotifications, 0);
    assert.equal(activeNotifications, 1);
    unsubscribeActive();
    await assert.rejects(apiRequest('/users'), ApiError);
    assert.equal(activeNotifications, 1);
  });

  test('204 succeeds without attempting to parse a JSON body', async () => {
    globalThis.fetch = async () => new Response(null, { status: 204 });
    assert.equal(await apiRequest<void>('/auth/logout', { method: 'POST' }), undefined);
  });

  test('422 exposes only the safe error code/message, not request or validation-input passwords', async () => {
    globalThis.fetch = async () => jsonResponse({
      ok: false,
      error: { code: 'VALIDATION_ERROR', message: '参数验证失败', details: [{ field: 'password', input: SYNTHETIC_SECRET }] },
      request: { password: SYNTHETIC_SECRET },
      password: SYNTHETIC_SECRET,
    }, 422);
    await assert.rejects(apiRequest('/users', { method: 'POST', body: { username: 'fixture_user', password: SYNTHETIC_SECRET } }), (error: unknown) => {
      assert.ok(error instanceof ApiError);
      assert.equal(error.status, 422);
      assert.equal(error.code, 'VALIDATION_ERROR');
      assert.equal(error.message, '参数验证失败');
      assert.equal(String(error).includes(SYNTHETIC_SECRET), false);
      assert.equal(JSON.stringify(error).includes(SYNTHETIC_SECRET), false);
      assert.equal(Object.hasOwn(error, 'body'), false);
      assert.equal(Object.hasOwn(error, 'details'), false);
      return true;
    });
  });

  test('invalid JSON returns a generic invalid-response error without reflecting raw response text', async () => {
    for (const status of [200, 502]) {
      globalThis.fetch = async () => new Response('<html>' + SYNTHETIC_SECRET + '</html>', { status });
      await assert.rejects(apiRequest('/users'), (error: unknown) =>
        error instanceof ApiError && error.status === status && error.code === 'INVALID_RESPONSE' && !error.message.includes(SYNTHETIC_SECRET));
    }
  });

  test('null JSON and a non-success envelope fail closed', async () => {
    globalThis.fetch = async () => jsonResponse(null);
    await assert.rejects(apiRequest('/users'), (error: unknown) => error instanceof ApiError && error.code === 'INVALID_RESPONSE');
    globalThis.fetch = async () => jsonResponse({ ok: false, data: [{ id: 'must-not-return' }] });
    await assert.rejects(apiRequest('/users'), (error: unknown) => error instanceof ApiError && error.code === 'API_ERROR');
  });

  test('network failures become safe NETWORK_ERROR without reflecting the underlying message', async () => {
    globalThis.fetch = async () => { throw new TypeError('synthetic-offline-' + SYNTHETIC_SECRET); };
    await assert.rejects(apiRequest('/users'), (error: unknown) =>
      error instanceof ApiError && error.status === 0 && error.code === 'NETWORK_ERROR' && !error.message.includes(SYNTHETIC_SECRET));
  });

  test('AbortError and the supplied abort signal are preserved, not converted to network failures', async () => {
    const controller = new AbortController();
    controller.abort();
    const abort = new DOMException('synthetic-aborted', 'AbortError');
    globalThis.fetch = async (_input, options) => {
      assert.equal(options?.signal, controller.signal);
      assert.equal(options?.signal?.aborted, true);
      throw abort;
    };
    await assert.rejects(apiRequest('/users', { signal: controller.signal }), (error: unknown) => error === abort);
  });
});
