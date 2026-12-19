import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Alert, Button, Checkbox, Descriptions, Empty, Modal, Tag } from 'antd';
import { Camera, ShieldCheck, ShieldOff } from 'lucide-react';
import { apiRequest, apiSnapshot } from '../api';
import type { Device } from '../domain';
import type { UserRecord } from '../users';
import type { SupportRequest } from '../mdm';
import { canViewSnapshot, EphemeralResource, healthRows, isSupportLive } from '../mdm';
import { observeViewer, SupportViewer } from '../support-viewer';
import './mdm.css';

const supportLabels = { pending: '等待设备持有人同意', consented: '已同意，等待单张截图', captured: '单张截图已上报', denied: '设备持有人拒绝或支持已结束', expired: '支持已过期' };

type DeviceMdmPanelProps = {
  device: Device;
  actorId: string;
  actorRole: UserRecord['role'];
  variant?: 'control-page';
  actionsTarget?: HTMLElement | null;
  revokeTarget?: HTMLElement | null;
  onRefresh: () => Promise<unknown>;
  onRevoked?: () => void;
  onStartShark?: () => void;
};

export default function DeviceMdmPanel({ device, actorId, actorRole, variant, actionsTarget, revokeTarget, onRefresh, onRevoked, onStartShark }: DeviceMdmPanelProps) {
  const [modal, modalContextHolder] = Modal.useModal();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [snapshot, setSnapshot] = useState<{ url: string; expiresAt: string } | null>(null);
  const [now, setNow] = useState(Date.now());
  const retryAction = useRef<(() => void) | null>(null);
  const revokeDialog = useRef<{ destroy: () => void } | null>(null);
  const request = useRef({ generation: 0, controller: null as AbortController | null });
  const image = useRef(new EphemeralResource(url => URL.revokeObjectURL(url)));
  const [support, setSupport] = useState<SupportRequest | null>(null);
  // DeviceControlPage keys the panel by actor, role and device. Never adopt another tab's request.
  const [viewer] = useState(() => new SupportViewer(device.id, value => {
    if (!value) {
      setNotice('本次查看已停止。如需继续，请重新申请并等待设备持有人同意。');
      image.current.clear();
      request.current.generation += 1;
      request.current.controller?.abort();
      retryAction.current = null;
      setSnapshot(null);
      setBusy(false);
    }
    setSupport(value);
  }));
  useEffect(() => observeViewer(viewer, document, window), [viewer]);
  useEffect(() => { if (device.clientRevoked) void viewer.close(); }, [device.clientRevoked, viewer]);
  const scope = `${actorId}:${device.id}:${support?.id || ''}`;
  const live = isSupportLive(support, now) && !device.clientRevoked;
  const canView = support?.status === 'captured' && canViewSnapshot(support, !!device.clientRevoked, now);
  const clearImage = () => { image.current.clear(); setSnapshot(null); };
  useEffect(() => { const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer); }, []);
  useEffect(() => {
    clearImage(); setError('');
    request.current.generation += 1; request.current.controller?.abort(); setBusy(false);
    return () => { image.current.clear(); request.current.generation += 1; request.current.controller?.abort(); };
  }, [scope, device.clientRevoked, support?.expires_at]);
  useEffect(() => {
    if (!snapshot) return;
    const delay = Date.parse(snapshot.expiresAt) - Date.now();
    if (!Number.isFinite(delay) || delay <= 0 || !canView) { clearImage(); return; }
    const timer = setTimeout(clearImage, delay);
    return () => clearTimeout(timer);
  }, [snapshot, canView]);

  useEffect(() => () => { revokeDialog.current?.destroy(); revokeDialog.current = null; }, [scope, actorRole]);

  const begin = () => { request.current.controller?.abort(); const controller = new AbortController(); request.current = { generation: request.current.generation + 1, controller }; setBusy(true); setError(''); setNotice(''); return { generation: request.current.generation, signal: controller.signal }; };
  const report = (cause: unknown, operation: ReturnType<typeof begin>) => { if (operation.generation === request.current.generation && !operation.signal.aborted) setError(cause instanceof Error ? cause.message : '请求失败，请稍后重试'); };
  const finish = (operation: ReturnType<typeof begin>) => { if (operation.generation === request.current.generation) setBusy(false); };

  const startSupport = async () => {
    if (document.hidden || !device.online || device.clientRevoked || live || busy) return;
    clearImage();
    const operation = begin();
    try {
      await viewer.start();
    } catch (cause) { report(cause, operation); }
    finally { finish(operation); }
  };
  const endSupport = async () => {
    const closed = await viewer.close();
    setNotice(closed ? '本次查看已结束。' : '本地显示已清除，未收到服务器回执。查看许可将在最后一次确认后 30 秒内失效。');
  };
  const viewSnapshot = async () => {
    if (!canView || !support || document.hidden) return;
    const operation = begin(); const resource = image.current.begin(); setSnapshot(null);
    try {
      const data = await apiSnapshot(`/devices/${encodeURIComponent(device.id)}/frame?support_id=${encodeURIComponent(support.id)}`, resource.signal);
      const url = URL.createObjectURL(data.blob);
      const accepted = image.current.adopt(resource.generation, url, data.expiresAt, scope);
      if (accepted && operation.generation === request.current.generation) setSnapshot({ url, expiresAt: data.expiresAt });
      else if (accepted) image.current.clear();
    } catch (cause) { report(cause, operation); }
    finally { finish(operation); }
  };
  const revokeDevice = () => {
    if (actorRole !== 'superadmin') return;
    let confirmed = false;
    const dialog = modal.confirm({ title: '撤销这台设备的接入授权？', content: <div className="mdm-confirm">
      <p>旧设备凭证将立即失效，健康上报与支持会话停止。此操作不会自动签发新的凭证。</p>
      <p>设备 ID：<code>{device.id}</code></p>
      <Checkbox onChange={event => { confirmed = event.target.checked; dialog.update({ okButtonProps: { danger: true, disabled: !confirmed } }); }}>我确认这台设备将立即失效</Checkbox>
    </div>, okText: '撤销授权', cancelText: '取消', okButtonProps: { danger: true, disabled: true }, onOk: async () => {
      if (!confirmed) throw new Error('请先勾选确认项');
      clearImage(); const operation = begin();
      try {
        await apiRequest<void>(`/devices/${encodeURIComponent(device.id)}/revoke`, { method: 'POST', signal: operation.signal });
        if (operation.generation !== request.current.generation) return;
        onRevoked?.();
        await onRefresh();
        if (operation.generation === request.current.generation) setNotice('设备接入授权已撤销。');
      } catch (cause) { report(cause, operation); throw cause; }
      finally { finish(operation); }
    } });
    revokeDialog.current = dialog;
  };

  const perform = (action: () => void | Promise<void>) => { retryAction.current = () => { void action(); }; void action(); };
  const controlPage = variant === 'control-page';
  const expiresAt = snapshot?.expiresAt || support?.expires_at;
  const deadline = expiresAt ? Date.parse(expiresAt) : NaN;
  const seconds = live && Number.isFinite(deadline) ? Math.max(0, Math.ceil((deadline - now) / 1000)) : 0;
  const remaining = `${Math.floor(seconds / 60).toString().padStart(2, '0')}:${(seconds % 60).toString().padStart(2, '0')}`;
  const statusLabel = device.clientRevoked ? '接入授权已撤销' : !support ? (device.online ? '未发起支持' : '设备离线') : live ? supportLabels[support.status] : support.status === 'denied' ? supportLabels.denied : supportLabels.expired;
  const visibleSnapshot = snapshot && canView && Date.parse(snapshot.expiresAt) > now;
  const shark = controlPage && onStartShark;
  const requestButton = <Button className={controlPage ? 'mdm-orb' : undefined} icon={controlPage ? undefined : <Camera size={15}/>} disabled={shark ? false : (!device.online || device.enrolled === false || !!device.clientRevoked || live || busy)} loading={shark ? false : busy} onClick={() => { if (shark) onStartShark?.(); else perform(startSupport); }}>{controlPage ? <><span className="orb-version">V2</span><strong className="orb-label">开始鲨鱼</strong></> : support && !live && support.status !== 'denied' ? '重新申请' : '申请查看单张画面'}</Button>;
  const actions = <div className="mdm-actions"><Button type="primary" disabled={!canView || busy} loading={busy} onClick={() => perform(viewSnapshot)}>获取单张画面</Button><Button disabled={!live} onClick={() => void endSupport()}>结束支持</Button></div>;
  const revoke = actorRole === 'superadmin' ? <Button danger icon={<ShieldOff size={15}/>} disabled={device.enrolled === false || !!device.clientRevoked || busy} onClick={() => perform(revokeDevice)}>撤销设备接入授权</Button> : null;

  return <section className={`mdm-panel${controlPage ? ' mdm-panel-control' : ''}`} aria-label="授权设备管理">{modalContextHolder}
    {!controlPage && <><h2><ShieldCheck size={18}/>授权设备管理</h2>
      <div className="mdm-status"><Tag color={device.clientRevoked ? 'red' : device.enrolled ? 'green' : 'default'}>{device.clientRevoked ? '接入授权已撤销' : device.enrolled === true ? '已授权入网' : device.enrolled === false ? '尚未通过设备入网' : '授权状态未上报'}</Tag><span>最近心跳：{device.lastSeenAt ? new Date(device.lastSeenAt).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) : '暂无'}</span></div>
      <p className="mdm-note">已入网设备的在线状态来自服务器 90 秒心跳 TTL；不会采集按键、凭据、解锁信息或应用前台记录。</p>
      <h3>非敏感健康状态</h3>
      {healthRows(device.state).length ? <Descriptions size="small" column={1} items={healthRows(device.state).map(row => ({ key: row.key, label: row.label, children: row.value }))}/> : <p className="mdm-note">尚未上报白名单健康指标。</p>}
    </>}
    {error && <Alert type="error" showIcon message={error} role="alert" action={<Button size="small" disabled={busy || !retryAction.current} onClick={() => retryAction.current?.()}>{error === '画面已过期或不可用' ? '重新获取' : '重试'}</Button>}/>}
    {notice && <Alert type="info" showIcon message={notice} role="status"/>}
    <div className="mdm-canvas" role="region" aria-label="设备画面">
      {visibleSnapshot ? <figure className="mdm-snapshot"><img src={snapshot.url} alt="设备持有人同意后上报的单张支持截图" draggable={false} onContextMenu={event => event.preventDefault()} onError={() => { clearImage(); retryAction.current = () => { void viewSnapshot(); }; setError('画面已过期或不可用'); }}/><figcaption>限时显示，到期或结束支持后自动清除。</figcaption><Button size="small" onClick={clearImage}>清除本地显示</Button></figure> : controlPage ? <div className="mdm-orb-stage">{requestButton}</div> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<div className="mdm-canvas-empty"><strong>设备画面</strong><span>{statusLabel}</span><p>出于授权限制，画面需设备持有人同意。</p></div>}>{requestButton}</Empty>}
    </div>
    <div className="mdm-session-status" role="status" aria-live="polite"><Tag color={device.clientRevoked || support?.status === 'denied' ? 'default' : live ? 'blue' : 'default'}>{statusLabel}</Tag><span>剩余 {remaining}</span><time dateTime={expiresAt}>到期时间：{Number.isFinite(deadline) ? new Date(deadline).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) : '暂无'}</time></div>
    {controlPage ? <details className="mdm-policy"><summary>授权与画面说明</summary><div className="mdm-policy-content"><Alert type="info" showIcon message="默认不采集画面，每次支持仅允许单张截图" description="申请最长 5 分钟，需设备持有人在前台明确同意。切换标签、离开页面或断网会结束查看；服务器最迟在最后一次确认后 30 秒拒绝新上传和读取。此工程不包含 Android 客户端。"/>{device.enrolled === undefined && !device.clientRevoked && <p className="mdm-note">授权状态未上报，申请结果以服务器校验为准。支持会话状态未上报时不会推定设备已同意。</p>}</div></details> : <><Alert type="info" showIcon message="默认不采集画面，每次支持仅允许单张截图" description="申请最长 5 分钟，需设备持有人在前台明确同意。切换标签、离开页面或断网会结束查看；服务器最迟在最后一次确认后 30 秒拒绝新上传和读取。此工程不包含 Android 客户端。"/>{device.enrolled === undefined && !device.clientRevoked && <p className="mdm-note">授权状态未上报，申请结果以服务器校验为准。支持会话状态未上报时不会推定设备已同意。</p>}</>}
    {controlPage ? actionsTarget && createPortal(actions, actionsTarget) : actions}
    {revoke && (controlPage ? revokeTarget && createPortal(revoke, revokeTarget) : <div className="mdm-revoke">{revoke}</div>)}
  </section>;
}
