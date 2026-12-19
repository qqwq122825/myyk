import { apiRequest } from './api';
import type { SupportRequest } from './mdm';

type Presence = { status: 'pending' | 'consented' | 'captured'; viewer_until: string };
type Change = (support: SupportRequest | null) => void;

/** Belongs to one tab. No storage, no reconnect, no image request, no device commands. */
export class SupportViewer {
  private current: SupportRequest | null = null;
  private generation = 0;
  private renewing = false;
  private timer?: ReturnType<typeof setInterval>;
  private controller?: AbortController;
  private readonly path: string;

  constructor(deviceId: string, private readonly change: Change, private readonly send = apiRequest) {
    this.path = '/devices/' + encodeURIComponent(deviceId) + '/support';
  }

  private endpoint(id: string) {
    return this.path + '/' + encodeURIComponent(id) + '/viewer';
  }

  private async release(id: string) {
    try {
      await this.send<void>(this.endpoint(id), { method: 'DELETE', keepalive: true });
      return true;
    } catch {
      // The server independently denies use when the viewer deadline passes.
      return false;
    }
  }

  async start() {
    if (this.current) return;
    const generation = ++this.generation;
    const created = await this.send<Pick<SupportRequest, 'id' | 'expires_at'>>(this.path, { method: 'POST' });
    if (generation !== this.generation || !(Date.parse(created.expires_at) > Date.now())) {
      await this.release(created.id);
      return;
    }
    this.current = { ...created, status: 'pending' };
    this.change(this.current);
    this.timer = setInterval(() => void this.refresh(), 10_000);
  }

  async refresh() {
    const active = this.current;
    if (!active || this.renewing) return;
    if (Date.parse(active.expires_at) <= Date.now()) return this.close();
    const generation = this.generation;
    this.renewing = true;
    const controller = this.controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 6000);
    try {
      const result = await this.send<Presence>(this.endpoint(active.id), { method: 'POST', signal: controller.signal });
      if (generation !== this.generation) return;
      if (controller.signal.aborted || !(Date.parse(result.viewer_until) > Date.now())) return this.close();
      if (active.status !== result.status) {
        this.current = { ...active, status: result.status };
        this.change(this.current);
      }
    } catch {
      if (generation === this.generation) return this.close();
    } finally {
      clearTimeout(timeout);
      if (generation === this.generation) this.renewing = false;
    }
  }

  async close() {
    ++this.generation;
    clearInterval(this.timer);
    this.controller?.abort();
    this.renewing = false;
    const active = this.current;
    this.current = null;
    if (!active) return true;
    this.change(null);
    return this.release(active.id);
  }
}

/** Page transitions are best-effort. The server deadline covers process death. */
export function observeViewer(viewer: SupportViewer, page: Document, tab: Window) {
  const close = () => { void viewer.close(); };
  const visibility = () => { if (page.hidden) close(); };
  page.addEventListener('visibilitychange', visibility);
  tab.addEventListener('pagehide', close);
  tab.addEventListener('offline', close);
  return () => {
    page.removeEventListener('visibilitychange', visibility);
    tab.removeEventListener('pagehide', close);
    tab.removeEventListener('offline', close);
    close();
  };
}
