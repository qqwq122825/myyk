import assert from 'node:assert/strict';
import test from 'node:test';
import type { ApiRequestOptions } from './api.ts';
import { observeViewer, SupportViewer } from './support-viewer.ts';

const fixture = () => ({ id: 'tab-one', expires_at: new Date(Date.now() + 300_000).toISOString() });
const until = () => new Date(Date.now() + 30_000).toISOString();

function harness(send: (url: string, options: ApiRequestOptions) => unknown) {
  const calls: { url: string; options: ApiRequestOptions }[] = [];
  const states: (string | null)[] = [];
  const viewer = new SupportViewer('test', support => states.push(support?.status ?? null),
    async <T>(url: string, options: ApiRequestOptions = {}) => {
      calls.push({ url, options });
      return await send(url, options) as T;
    });
  return { viewer, calls, states };
}

for (const event of ['visibilitychange', 'pagehide', 'offline', 'unmount']) {
  test(event + ' clears locally and releases only the initiating request exactly once', async () => {
    const { viewer, calls, states } = harness(() => fixture());
    const page = Object.assign(new EventTarget(), { hidden: false });
    const tab = new EventTarget();
    const dispose = observeViewer(viewer, page as Document, tab as Window);
    assert.equal(calls.length, 0);
    await viewer.start();
    page.hidden = true;
    if (event === 'visibilitychange') page.dispatchEvent(new Event(event));
    else if (event !== 'unmount') tab.dispatchEvent(new Event(event));
    dispose();
    await viewer.refresh();
    assert.deepEqual(states, ['pending', null]);
    assert.equal(calls.length, 2);
    assert.equal(calls[1].url, '/devices/test/support/tab-one/viewer');
    assert.equal(calls[1].options.method, 'DELETE');
    assert.equal(calls[1].options.keepalive, true);
  });
}

test('a create response arriving after page exit never becomes visible', async () => {
  let complete!: (value: unknown) => void;
  const first = new Promise(resolve => { complete = resolve; });
  const { viewer, calls, states } = harness((_, options) => options.method === 'POST' ? first : undefined);
  const pending = viewer.start();
  await viewer.close();
  complete(fixture());
  await pending;
  assert.deepEqual(states, []);
  assert.equal(calls[1].options.method, 'DELETE');
});

test('one refresh at a time and a stale response cannot restart a closed viewer', async () => {
  let resolve!: (value: unknown) => void;
  const renewal = new Promise(done => { resolve = done; });
  const { viewer, calls, states } = harness((url, options) =>
    url.endsWith('/viewer') && options.method === 'POST' ? renewal : fixture());
  await viewer.start();
  const pending = viewer.refresh();
  await viewer.refresh();
  await viewer.close();
  assert.ok(calls[1].options.signal?.aborted);
  resolve({ status: 'captured', viewer_until: until() });
  await pending;
  assert.deepEqual(states, ['pending', null]);
  assert.equal(calls.length, 3);
});

test('losing the server closes the viewer without retrying or retrieving a picture', async () => {
  const { viewer, calls, states } = harness(url => {
    if (url.endsWith('/viewer')) throw new Error('offline');
    return fixture();
  });
  await viewer.start();
  await viewer.refresh();
  await viewer.refresh();
  assert.deepEqual(states, ['pending', null]);
  assert.deepEqual(calls.map(c => c.options.method), ['POST', 'POST', 'DELETE']);
});

test('presence only updates status and never initiates an image request', async () => {
  const { viewer, calls, states } = harness(url => url.endsWith('/viewer') ?
    {status:'captured', viewer_until:until()} : fixture());
  try {
    await viewer.start();
    await viewer.refresh();
    assert.deepEqual(states,['pending','captured']);
    assert.ok(calls.every(c => !c.url.includes('/frame')));
  } finally { await viewer.close(); }
});
