import { useCallback, useEffect, useRef, useState } from 'react';
import { Alert, Button, ConfigProvider, Spin, message, theme } from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest } from '../api';
import type { Device } from '../domain';
import type { UserRecord } from '../users';
import DeviceControlPage from './DeviceControlPage';
import DeviceEditModal from './DeviceEditModal';
import type { DeviceEditValues } from './DeviceEditModal';
import { DeviceRequestGate } from './device-control';

/** Runs only after AuthGate confirmed a server session. The URL is not authorization. */
export default function DevicePageRoute({ actor, deviceId }: { actor: UserRecord; deviceId: string | null }) {
  const queryClient = useQueryClient();
  const [dark, setDark] = useState(() => { try { return localStorage.getItem('console-theme') === 'dark'; } catch { return false; } });
  const [editing, setEditing] = useState<Device | null>(null);
  const [error, setError] = useState('');
  const [denied, setDenied] = useState(false);
  const [externalSaving, setExternalSaving] = useState(false);
  const saveGate = useRef(new DeviceRequestGate());
  const [toast, toastContext] = message.useMessage();
  const key = ['device', actor.id, actor.role, actor.parentId, actor.expiresAt, deviceId];
  const query = useQuery<Device>({ queryKey: key, enabled: !!deviceId,
    queryFn: ({ signal }) => apiRequest<Device>(`/devices/${encodeURIComponent(deviceId!)}`, { signal }), retry: false });
  const update = useCallback((fresh: Device) => {
    if (fresh.id !== deviceId) return;
    queryClient.setQueryData(['device', actor.id, actor.role, actor.parentId, actor.expiresAt, deviceId], fresh);
  }, [queryClient, actor.id, actor.role, actor.parentId, actor.expiresAt, deviceId]);
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    try { localStorage.setItem('console-theme', dark ? 'dark' : 'light'); } catch { /* Optional preference only. */ }
  }, [dark]);
  useEffect(() => () => saveGate.current.cancel(), []);
  useEffect(() => {
    const previous = document.title;
    document.title = deviceId ? `${deviceId} · 设备详情` : '设备地址无效';
    return () => { document.title = previous; };
  }, [deviceId]);
  const save = async (values: DeviceEditValues) => {
    if (!deviceId || !query.data || query.data.id !== deviceId || denied) return;
    const operation = saveGate.current.begin(); setError(''); setExternalSaving(true);
    try {
      const fresh = await apiRequest<Device>(`/devices/${encodeURIComponent(deviceId)}`, { method: 'PATCH', signal: operation.signal,
        body: { remark: values.remark?.trim() || '', memo: values.memo?.trim() || '', group: values.group?.trim() || '未分组' } });
      if (!saveGate.current.current(operation)) return;
      update(fresh); setEditing(null); toast.success('已保存');
    } catch (cause) {
      if (!saveGate.current.current(operation)) return;
      setError(cause instanceof Error ? cause.message : '保存失败');
      if (cause && typeof cause === 'object' && 'status' in cause && [401, 403, 404].includes(Number(cause.status))) { setDenied(true); setEditing(null); }
    } finally { if (saveGate.current.current(operation)) setExternalSaving(false); }
  };
  const back = () => window.location.assign('/');
  const unavailable = !deviceId || denied || !!query.error || (!!query.data && query.data.id !== deviceId);
  return <ConfigProvider theme={{ algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm }}><div className="app-shell" data-theme={dark ? 'dark' : 'light'} data-phase="device-page">
    {toastContext}
    {unavailable ? <section className="device-route-status" role="alert"><Alert type="error" showIcon message={!deviceId ? '设备地址无效' : error || (query.error instanceof Error ? query.error.message : '设备不存在或无访问权限')}/><Button onClick={() => { setDenied(false); setError(''); void query.refetch(); }} disabled={!deviceId}>重试</Button><Button onClick={back}>返回设备列表</Button></section>
      : query.data ? <DeviceControlPage key={`${actor.id}:${actor.role}:${deviceId}`} device={query.data} actor={actor} dark={dark} onBack={back} onEdit={setEditing} onDeviceUpdated={update} onThemeChange={() => setDark(value => !value)} externalMutationPending={externalSaving}/>
      : <section className="device-route-status" role="status"><Spin/><p>正在加载设备资料…</p><Button onClick={back}>返回设备列表</Button></section>}
    {error && !denied && <Alert type="error" message={error} role="alert" className="device-route-save-error"/>}
    <DeviceEditModal device={editing} onSave={save} onCancel={() => setEditing(null)}/>
  </div></ConfigProvider>;
}
