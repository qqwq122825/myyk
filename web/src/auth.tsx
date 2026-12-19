import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { ApiError, apiRequest, setCsrfToken, subscribeUnauthorized } from './api';
import { AuthOperationGate } from './auth-operation';
import type { UserRecord } from './users';

type SessionData = { user: UserRecord; csrfToken: string };
export type AuthContextValue = {
  user: UserRecord | null;
  loading: boolean;
  error: string | null;
  login: (username: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  refreshSession: () => Promise<void>;
};
const AuthContext = createContext<AuthContextValue | null>(null);
const errorMessage = (error: unknown) => error instanceof Error ? error.message : '身份验证暂时不可用，请稍后重试。';

function acceptSession(data: SessionData): UserRecord {
  if (!data || !data.user || typeof data.user.id !== 'string' || !data.user.id || typeof data.user.username !== 'string' || !data.user.username || !['superadmin', 'admin', 'user'].includes(data.user.role) || data.user.enabled !== true || !Number.isInteger(data.user.apkId) || data.user.apkId < 1 || typeof data.csrfToken !== 'string' || !data.csrfToken) {
    throw new ApiError('服务器会话响应无效。', 0, 'INVALID_SESSION');
  }
  setCsrfToken(data.csrfToken);
  return data.user;
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<UserRecord | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const mounted = useRef(true);
  const operations = useRef(new AuthOperationGate());

  const refreshSession = useCallback(async () => {
    if (!mounted.current) return;
    const operation = operations.current.begin('restore');
    if (!operation) return;
    setLoading(true); setError(null);
    try {
      const data = await apiRequest<SessionData>('/auth/session', { signal: operation.controller.signal });
      if (mounted.current && operations.current.isCurrent(operation)) {
        setUser(acceptSession(data)); setError(null);
      }
    } catch (cause) {
      if (mounted.current && operations.current.isCurrent(operation)) {
        setCsrfToken(null); setUser(null);
        setError(cause instanceof ApiError && cause.status === 401 ? null : errorMessage(cause));
      }
    } finally {
      const current = operations.current.isCurrent(operation);
      operations.current.finish(operation);
      if (mounted.current && current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    mounted.current = true;
    const unsubscribe = subscribeUnauthorized(() => {
      const revoked = operations.current.revoke();
      setCsrfToken(null);
      if (mounted.current) { setUser(revoked.user); setLoading(revoked.loading); setError(revoked.error); }
    });
    void refreshSession();
    return () => { mounted.current = false; operations.current.cancel(); unsubscribe(); };
  }, [refreshSession]);

  const login = useCallback(async (username: string, password: string) => {
    if (!mounted.current) throw new DOMException('AuthProvider unmounted', 'AbortError');
    const operation = operations.current.begin('login')!;
    setError(null); setLoading(false);
    try {
      const data = await apiRequest<SessionData>('/auth/login', {
        method: 'POST', body: { username: username.trim(), password }, signal: operation.controller.signal,
      });
      if (mounted.current && operations.current.isCurrent(operation)) {
        setUser(acceptSession(data)); setError(null);
      }
    } catch (cause) {
      if (mounted.current && operations.current.canReportLoginFailure(operation)) setError(errorMessage(cause));
      throw cause;
    } finally { operations.current.finish(operation); }
  }, []);

  const logout = useCallback(async () => {
    if (!mounted.current) throw new DOMException('AuthProvider unmounted', 'AbortError');
    const operation = operations.current.begin('logout')!;
    setLoading(false); setError(null);
    // Keep the current user and CSRF token until the server confirms revocation.
    try {
      await apiRequest<void>('/auth/logout', { method: 'POST', signal: operation.controller.signal });
      if (mounted.current && operations.current.isCurrent(operation)) {
        operations.current.cancel();
        setCsrfToken(null); setUser(null); setError(null); setLoading(false);
      }
    } catch (cause) {
      if (mounted.current && operations.current.isCurrent(operation)) {
        setError(errorMessage(cause)); setLoading(false);
      }
      throw cause;
    } finally { operations.current.finish(operation); }
  }, []);

  const value = useMemo(() => ({ user, loading, error, login, logout, refreshSession }), [user, loading, error, login, logout, refreshSession]);
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);
  if (!context) throw new Error('useAuth 必须在 AuthProvider 中使用');
  return context;
}
