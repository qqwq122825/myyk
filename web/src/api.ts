/** Same-origin JSON API transport. Session cookies are owned by the browser. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  constructor(message: string, status = 0, code = 'API_ERROR') {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

export type ApiRequestOptions = Omit<RequestInit, 'body' | 'credentials'> & { body?: unknown };
let csrfToken: string | null = null;
const unauthorizedListeners = new Set<() => void>();

export function setCsrfToken(token: string | null) { csrfToken = token; }
export function getCsrfToken(): string | null { return csrfToken; }
export function subscribeUnauthorized(listener: () => void): () => void {
  unauthorizedListeners.add(listener);
  return () => { unauthorizedListeners.delete(listener); };
}

function notifyUnauthorized() {
  setCsrfToken(null);
  for (const listener of unauthorizedListeners) { try { listener(); } catch { /* A listener cannot block revocation. */ } }
}

function apiPath(path: string): string {
  if (!path.startsWith('/') || path.startsWith('//') || path.includes('://') || path.includes('#')) {
    throw new ApiError('只允许请求同源 API 路径', 0, 'INVALID_API_PATH');
  }
  if (path === '/api/v1' || path.startsWith('/api/v1/')) return path;
  if (path.startsWith('/api/')) throw new ApiError('API 路径版本无效', 0, 'INVALID_API_PATH');
  return '/api/v1' + path;
}

/** Pass a JSON object as body; no token, password, or response is persisted/logged. */
export async function apiRequest<T>(path: string, options: ApiRequestOptions = {}): Promise<T> {
  const url = apiPath(path);
  const { body, headers: suppliedHeaders, ...request } = options;
  const method = (request.method || 'GET').toUpperCase();
  const headers = new Headers(suppliedHeaders);
  headers.set('Accept', 'application/json');
  if (body !== undefined) headers.set('Content-Type', 'application/json');
  if (!['GET', 'HEAD', 'OPTIONS'].includes(method) && csrfToken) headers.set('X-CSRF-Token', csrfToken);
  let response: Response;
  try {
    response = await fetch(url, { ...request, method, headers, credentials: 'same-origin', cache: 'no-store',
      body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body) });
  } catch (error) {
    if (error && typeof error === 'object' && 'name' in error && error.name === 'AbortError') throw error;
    throw new ApiError('无法连接后端服务，请确认服务已启动并检查网络。', 0, 'NETWORK_ERROR');
  }
  if (response.status === 401) {
    notifyUnauthorized();
  }
  if (response.status === 204 && response.ok) return undefined as T;
  let payload: unknown;
  try { payload = await response.json(); }
  catch { throw new ApiError(response.ok ? '服务器返回了无法识别的响应。' : '后端服务暂不可用，请稍后重试。', response.status, 'INVALID_RESPONSE'); }
  if (!payload || typeof payload !== 'object') throw new ApiError('服务器响应格式无效。', response.status, 'INVALID_RESPONSE');
  const envelope = payload as { ok?: unknown; data?: T; error?: { code?: unknown; message?: unknown } };
  if (!response.ok || envelope.ok !== true) {
    throw new ApiError(typeof envelope.error?.message === 'string' ? envelope.error.message : '请求未能完成，请稍后重试。',
      response.status, typeof envelope.error?.code === 'string' ? envelope.error.code : 'API_ERROR');
  }
  return envelope.data as T;
}

/** Explicit, bounded snapshot download; no object key, device token or signed URL enters the browser. */
export async function apiSnapshot(path: string, signal?: AbortSignal): Promise<{ blob: Blob; expiresAt: string }> {
  const url = apiPath(path);
  let response: Response;
  try {
    response = await fetch(url, { method: 'GET', credentials: 'same-origin', cache: 'no-store',
      headers: { Accept: 'image/jpeg, image/webp' }, signal });
  } catch (error) {
    if (error && typeof error === 'object' && 'name' in error && error.name === 'AbortError') throw error;
    throw new ApiError('无法连接后端服务，请稍后重试。', 0, 'NETWORK_ERROR');
  }
  if (response.status === 401) notifyUnauthorized();
  if (!response.ok) {
    let payload: { error?: { message?: unknown; code?: unknown } } | null = null;
    try { payload = await response.json(); } catch { /* Never reflect a raw response into the UI. */ }
    throw new ApiError(typeof payload?.error?.message === 'string' ? payload.error.message : '暂时没有可查看的授权截图。',
      response.status, typeof payload?.error?.code === 'string' ? payload.error.code : 'SNAPSHOT_UNAVAILABLE');
  }
  const contentType = response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase();
  const expiresAt = response.headers.get('X-Support-Expires-At') || '';
  const expiry = Date.parse(expiresAt);
  const now = Date.now();
  const limit = 3 * 1024 * 1024;
  const declaredSize = Number(response.headers.get('Content-Length'));
  if (!['image/jpeg', 'image/webp'].includes(contentType || '') || !Number.isFinite(expiry) || expiry <= now || expiry > now + 305000 || declaredSize > limit) {
    await response.body?.cancel();
    throw new ApiError('截图响应无效或授权已过期。', response.status, 'INVALID_SNAPSHOT');
  }
  const reader = response.body?.getReader();
  if (!reader) throw new ApiError('截图内容为空。', response.status, 'INVALID_SNAPSHOT');
  const chunks: BlobPart[] = [];
  let bytes = 0;
  try {
    while (true) {
      const part = await reader.read();
      if (part.done) break;
      bytes += part.value.byteLength;
      if (bytes > limit) {
        await reader.cancel();
        throw new ApiError('截图超过大小限制。', response.status, 'INVALID_SNAPSHOT');
      }
      // Copy to an owned ArrayBuffer (rather than retaining the stream's backing buffer).
      chunks.push(new Uint8Array(part.value).buffer);
    }
  } finally { reader.releaseLock(); }
  if (!bytes || Date.parse(expiresAt) <= Date.now()) throw new ApiError('截图为空或授权已过期。', response.status, 'INVALID_SNAPSHOT');
  return { blob: new Blob(chunks, { type: contentType }), expiresAt };
}
