import { useEffect, useRef, useState } from 'react';
import { Alert, Button, Input, Modal, Select } from 'antd';
import { Plus, ShieldCheck } from 'lucide-react';
import { apiRequest } from '../api';
import { activeAt, enrollmentOwners, validDeviceUid } from '../mdm';
import type { EnrollmentGrant } from '../mdm';
import type { UserRecord } from '../users';
import './mdm.css';

export default function MdmEnrollment({ actor, users }: { actor: UserRecord; users: UserRecord[] }) {
  const [open, setOpen] = useState(false);
  const [ownerId, setOwnerId] = useState(actor.id);
  const [uid, setUid] = useState('');
  const [grant, setGrant] = useState<EnrollmentGrant | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const current = useRef({ generation: 0, controller: null as AbortController | null });
  const owners = enrollmentOwners(actor, users);
  const clear = () => { current.current.generation += 1; current.current.controller?.abort(); current.current.controller = null; setGrant(null); setBusy(false); };
  const close = () => { clear(); setOpen(false); setUid(''); setError(''); setNotice(''); };
  useEffect(() => () => { current.current.generation += 1; current.current.controller?.abort(); }, []);
  useEffect(() => {
    if (!grant) return;
    const delay = Date.parse(grant.expires_at) - Date.now();
    const expire = () => { clear(); setNotice('入网凭证已过期，已从本窗口清除；如仍需入网，请重新签发。'); };
    if (!Number.isFinite(delay) || delay <= 0) { expire(); return; }
    const timer = setTimeout(expire, delay);
    return () => clearTimeout(timer);
  }, [grant]);

  const begin = () => { current.current.controller?.abort(); const controller = new AbortController(); current.current = { generation: current.current.generation + 1, controller }; setBusy(true); setError(''); setNotice(''); return { generation: current.current.generation, signal: controller.signal }; };
  const create = async () => {
    if (!validDeviceUid(uid) || !owners.some(user => user.id === ownerId)) { setError('请选择有效所属账号，设备 UID 须为 8–64 位字母、数字、下划线或短横线。'); return; }
    const operation = begin();
    try {
      const data = await apiRequest<EnrollmentGrant>('/enrollments', { method: 'POST', body: { ownerId, deviceUid: uid }, signal: operation.signal });
      if (operation.generation !== current.current.generation) return;
      if (!data || typeof data.id !== 'string' || typeof data.enrollment_token !== 'string' || data.enrollment_token.length < 32 || data.enrollment_token.length > 256 ||
        data.owner_id !== ownerId || data.device_uid !== uid || !Number.isFinite(Date.parse(data.expires_at)) || Date.parse(data.expires_at) <= Date.now()) throw new Error('服务端入网凭证响应无效。');
      setGrant(data);
    } catch (cause) { if (operation.generation === current.current.generation && !operation.signal.aborted) setError(cause instanceof Error ? cause.message : '签发失败'); }
    finally { if (operation.generation === current.current.generation) setBusy(false); }
  };
  const revoke = async () => {
    if (!grant) return;
    const id = grant.id;
    const operation = begin();
    try {
      await apiRequest<void>(`/enrollments/${encodeURIComponent(id)}`, { method: 'DELETE', signal: operation.signal });
      if (operation.generation === current.current.generation) { setGrant(null); setNotice('该入网凭证已由服务器撤销，不能再用于注册。'); }
    } catch (cause) { if (operation.generation === current.current.generation && !operation.signal.aborted) setError(cause instanceof Error ? cause.message : '撤销失败，不能视为已撤销'); }
    finally { if (operation.generation === current.current.generation) setBusy(false); }
  };
  return <>
    <button className="toolbar-button" onClick={() => { clear(); setOwnerId(actor.id); setUid(''); setError(''); setNotice(''); setOpen(true); }} disabled={!activeAt(actor)}><Plus size={17}/>授权设备入网</button>
    <Modal title="授权设备入网" open={open} onCancel={close} destroyOnHidden
      footer={grant ? <><Button danger loading={busy} onClick={revoke}>撤销未用凭证</Button><Button type="primary" onClick={close}>关闭并清除显示</Button></> : <><Button onClick={close}>取消</Button><Button type="primary" loading={busy} onClick={create} disabled={!owners.some(user => user.id === ownerId) || !validDeviceUid(uid)}>签发一次性凭证</Button></>}>
      <div className="mdm-panel" data-mdm-enrollment="true">
        <Alert type="info" showIcon message="仅限已授权且设备持有人明确同意的设备" description="凭证绑定设备 UID 与所属账号，15 分钟内单次使用。设备仍需在客户端确认健康遥测政策；不会授予远程控制或截图权限。"/>
        {error && <Alert type="error" showIcon message={error} role="alert"/>}
        {notice && <Alert type="info" showIcon message={notice} role="status"/>}
        {grant ? <>
          <div className="mdm-grant-summary"><ShieldCheck size={20}/><b>一次性入网凭证已签发</b></div>
          <dl className="mdm-facts"><dt>设备 UID</dt><dd>{grant.device_uid}</dd><dt>所属账号</dt><dd>{owners.find(user => user.id === grant.owner_id)?.username || '已授权账号'}</dd><dt>到期时间</dt><dd>{new Date(grant.expires_at).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })}</dd></dl>
          <label className="mdm-label" htmlFor="enrollment-token">入网凭证（本次显示）</label>
          <Input.Password id="enrollment-token" aria-label="一次性入网凭证" readOnly value={grant.enrollment_token} autoComplete="off"/>
          <p className="mdm-note">请通过可信方式交给设备持有人。关闭后无法再次查看，凭证不会保存在浏览器存储；关闭窗口不等于服务器撤销，若不使用请先点“撤销未用凭证”。</p>
        </> : <>
          <label className="mdm-label" htmlFor="enrollment-owner">所属账号</label>
          <Select id="enrollment-owner" aria-label="入网设备所属账号" value={ownerId} onChange={setOwnerId} disabled={busy} style={{ width: '100%' }} options={owners.map(user => ({ value: user.id, label: `${user.username} · APK ${user.apkId}` }))}/>
          <label className="mdm-label" htmlFor="enrollment-uid">设备 UID</label>
          <Input id="enrollment-uid" aria-label="入网设备 UID" value={uid} onChange={event => setUid(event.target.value)} maxLength={64} disabled={busy} autoComplete="off" placeholder="设备生成的稳定标识，非 IMEI / 硬件序列号"/>
          <p className="mdm-note">归属由服务器绑定的审批凭证解析，不能由客户端指定 APK ID 或所属账号。本轮未提供 Android 客户端，真实设备端同意流程仍需单独验证。</p>
        </>}
      </div>
    </Modal>
  </>;
}
