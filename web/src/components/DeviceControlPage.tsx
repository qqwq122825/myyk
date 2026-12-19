import { useCallback, useEffect, useRef, useState } from 'react';
import { Alert, Button, Descriptions, Empty, Input, Popover, Tag, message } from 'antd';
import { ArrowLeft, Battery, BookOpen, ChevronDown, FileText, Grid2X2, LayoutPanelLeft, Monitor, Moon, MoreHorizontal, Settings2, Smartphone, Sparkles, Sun, Wifi } from 'lucide-react';
import { apiRequest } from '../api';
import type { Device } from '../domain';
import type { UserRecord } from '../users';
import DeviceMdmPanel from './DeviceMdmPanel';
import DeviceScreenWindow from './DeviceScreenWindow';
import DeviceReaderWindow from './DeviceReaderWindow';
import DeviceAppShortcutsWindow from './DeviceAppShortcutsWindow';
import type { FloatingId } from './device-floating';
import DeviceActionSidebar from './DeviceActionSidebar';
import { DEVICE_CONTROL_TABS, deviceFacts, DeviceRequestGate, formatDeviceTime, TAB_EMPTY_COPY, UNCOLLECTED_MARKERS } from './device-control';
import type { DeviceControlTab } from './device-control';
import './device-control.css';

type Props = {
  device: Device; actor: UserRecord; dark: boolean;
  onBack: () => void; onEdit: (device: Device) => void;
  onDeviceUpdated: (device: Device) => void; onThemeChange: () => void; externalMutationPending?: boolean;
};
function useBreakpoint(query: string) {
  const [matches, setMatches] = useState(() => window.matchMedia(query).matches);
  useEffect(() => { const media = window.matchMedia(query); const update = () => setMatches(media.matches); update(); media.addEventListener('change', update); return () => media.removeEventListener('change', update); }, [query]);
  return matches;
}

export default function DeviceControlPage({ device, actor, dark, onBack, onEdit, onDeviceUpdated, onThemeChange, externalMutationPending = false }: Props) {
  const [record, setRecord] = useState(device);
  const [activeTab, setActiveTab] = useState<DeviceControlTab>('info');
  const [infoExpanded, setInfoExpanded] = useState(false);
  const [remark, setRemark] = useState(device.remark);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [blocked, setBlocked] = useState(false);
  const [revoked, setRevoked] = useState(!!device.clientRevoked);
  const [actionsOpen, setActionsOpen] = useState(false);
  const [actionsTarget, setActionsTarget] = useState<HTMLDivElement | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<HTMLDivElement | null>(null);
  const [toast, toastContext] = message.useMessage();
  const [floating, setFloating] = useState<Record<FloatingId, boolean>>({ screen: false, reader: false, 'app-shortcuts': false });
  const toggleFloating = (id: FloatingId) => setFloating(current => ({ ...current, [id]: !current[id] }));
  const floatingScope = `${actor.id}:${device.id}`;
  const detailGate = useRef(new DeviceRequestGate());
  const patchGate = useRef(new DeviceRequestGate());
  const savingRef = useRef(false);
  const externalPendingRef = useRef(externalMutationPending);
  externalPendingRef.current = externalMutationPending;
  useEffect(() => { if (externalMutationPending) detailGate.current.cancel(); }, [externalMutationPending]);
  const editingRemark = useRef(false);
  const lastFailed = useRef<'load' | 'save'>('load');
  const compactActions = useBreakpoint('(max-width: 1279px)');
  const compactTabs = useBreakpoint('(max-width: 1023px)');
  const canOperate = !blocked && !revoked && !record.clientRevoked && !externalMutationPending;
  const currentDevice = { ...record, clientRevoked: revoked || record.clientRevoked };

  useEffect(() => {
    setRecord(device);
    if (!editingRemark.current) setRemark(device.remark);
  }, [device]);
  const refreshDetail = useCallback(async () => {
    if (savingRef.current || externalPendingRef.current) return;
    const operation = detailGate.current.begin();
    try {
      const fresh = await apiRequest<Device>(`/devices/${encodeURIComponent(device.id)}`, { signal: operation.signal });
      if (!detailGate.current.current(operation)) return;
      setRecord(fresh); setBlocked(false); setError('');
      if (!editingRemark.current) setRemark(fresh.remark);
      onDeviceUpdated(fresh);
    } catch (cause) {
      if (!detailGate.current.current(operation)) return;
      lastFailed.current = 'load';
      setError(cause instanceof Error ? cause.message : '设备资料暂不可用');
      if (cause && typeof cause === 'object' && 'status' in cause && [401, 403, 404].includes(Number(cause.status))) setBlocked(true);
      throw cause;
    }
  }, [device.id, onDeviceUpdated]);
  useEffect(() => {
    void refreshDetail().catch(() => undefined);
    const refreshVisible = () => {
      if (!document.hidden && !savingRef.current) void refreshDetail().catch(() => undefined);
    };
    document.addEventListener('visibilitychange', refreshVisible);
    const timer = window.setInterval(refreshVisible, 5000);
    return () => { document.removeEventListener('visibilitychange', refreshVisible); clearInterval(timer); detailGate.current.cancel(); patchGate.current.cancel(); };
  }, [refreshDetail]);

  const saveRemark = async () => {
    if (!canOperate || savingRef.current || remark.length > 40) return;
    savingRef.current = true; setSaving(true); setError(''); detailGate.current.cancel();
    const operation = patchGate.current.begin();
    try {
      const fresh = await apiRequest<Device>(`/devices/${encodeURIComponent(device.id)}`, {
        method: 'PATCH', body: { remark }, signal: operation.signal,
      });
      if (!patchGate.current.current(operation)) return;
      editingRemark.current = false; setRecord(fresh); setRemark(fresh.remark); onDeviceUpdated(fresh);
      toast.success('已保存');
    } catch (cause) {
      if (!patchGate.current.current(operation)) return;
      lastFailed.current = 'save'; setError(cause instanceof Error ? cause.message : '备注保存失败');
      if (cause && typeof cause === 'object' && 'status' in cause && [401, 403, 404].includes(Number(cause.status))) setBlocked(true);
    } finally {
      if (patchGate.current.current(operation)) { savingRef.current = false; setSaving(false); }
    }
  };
  const selectTab = (value: DeviceControlTab) => { setActiveTab(value); if (value === 'info') setInfoExpanded(true); };
  const currentTab = DEVICE_CONTROL_TABS.find(tab => tab.key === activeTab)!;
  const renderTab = () => {
    if (activeTab === 'info') return <><Descriptions size="small" column={{ xs: 1, md: 2 }} items={deviceFacts(record).map(row => ({ key: row.label, label: row.label, children: row.value }))}/>{!record.state && <p className="device-control-muted">健康状态未上报。</p>}</>;
    if (activeTab === 'apps') return <><div className="device-control-app"><Smartphone size={18}/><span>当前前台应用</span><strong>{record.app || '未上报'}</strong></div><Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="未接入应用清单上报"/><Tag>待接入</Tag></>;
    if (activeTab === 'memo') return <><div className="device-control-memo"><FileText size={19}/><p>{record.memo || '暂无备忘录'}</p></div><Button disabled={!canOperate} onClick={() => onEdit(currentDevice)}>编辑备注与分组</Button></>;
    const copy = TAB_EMPTY_COPY[activeTab];
    return <div className="device-control-empty" data-unconnected-tab={activeTab}><Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<strong>{copy.title}</strong>}/><p>{copy.description}</p><Tag>待接入</Tag></div>;
  };

  return <section className="device-control-page" data-testid="device-control-page" data-device-id={device.id} aria-label="设备管理详情">
    {toastContext}
    <header className="device-control-topbar">
      <Button className="device-control-back" aria-label="返回设备列表" icon={<ArrowLeft size={19}/>} onClick={onBack}/>
      <div className="device-control-identity"><h1>{[record.brand, record.model].filter(Boolean).join(' ') || '设备详情'}</h1><span>{record.version || '系统未上报'}</span></div>
      <div className="device-control-remark"><Input aria-label="设备备注" placeholder="添加备注…" value={remark} maxLength={40} disabled={!canOperate || saving} onChange={event => { editingRemark.current = true; setRemark(event.target.value); }}/><Button type="primary" loading={saving} disabled={!canOperate || saving || remark === record.remark} onClick={() => void saveRemark()}>保存</Button></div>
      <div className="device-control-statusbar"><span className={`device-control-chip ${record.online ? 'is-online' : ''}`}>{record.online ? '在线' : '离线'}</span><span className="device-control-chip"><Battery size={14}/>{record.battery}%</span><span className="device-control-chip"><Wifi size={13}/>{record.network || '网络未上报'}</span><span className="device-control-chip">无障碍 · {record.accessible ? '是' : '否'}</span><span className="device-control-chip">应用内 · {record.app || '未上报'}</span><span className="device-control-chip">安装 · {formatDeviceTime(record.installedAt).split(' ')[0]}</span><div className="device-control-markers">{UNCOLLECTED_MARKERS.map(marker => <span key={marker} className="device-control-chip device-control-chip-unknown">{marker} · 未采集</span>)}</div></div>
      <div className="device-control-top-actions"><div className="device-control-floating-toggles" role="group" aria-label="浮动窗口"><Button size="small" icon={<Monitor size={14}/>} aria-pressed={floating.screen} onClick={() => toggleFloating('screen')}>画面</Button><Button size="small" icon={<BookOpen size={14}/>} aria-pressed={floating.reader} onClick={() => toggleFloating('reader')}>阅读器</Button><Button size="small" icon={<Grid2X2 size={14}/>} aria-pressed={floating['app-shortcuts']} onClick={() => toggleFloating('app-shortcuts')}>应用快捷</Button></div><Button aria-label={dark ? '切换浅色主题' : '切换深色主题'} icon={dark ? <Sun size={17}/> : <Moon size={17}/>} onClick={onThemeChange}/>{compactActions && <Button icon={<Settings2 size={16}/>} aria-expanded={actionsOpen} aria-controls="device-action-sidebar" onClick={() => setActionsOpen(true)}>操作</Button>}{actor.role === 'superadmin' && !blocked && <Popover trigger="click" placement="bottomRight" title="授权操作" content={<div className="device-control-revoke-target" ref={setRevokeTarget}/>}><Button aria-label="更多" icon={<MoreHorizontal size={18}/>}>更多</Button></Popover>}</div>
    </header>
    <div className="device-control-layout">
      <nav className="device-control-tabs" aria-label="设备详情导航">{compactTabs ? <label><LayoutPanelLeft size={16}/><span className="sr-only">设备详情分类</span><select aria-label="设备详情分类" value={activeTab} onChange={event => selectTab(event.target.value as DeviceControlTab)}>{DEVICE_CONTROL_TABS.map(tab => <option key={tab.key} value={tab.key}>{tab.label}</option>)}</select><ChevronDown size={15}/></label> : <div role="tablist" aria-label="设备详情分类" aria-orientation="vertical">{DEVICE_CONTROL_TABS.map(tab => <button key={tab.key} id={'device-tab-' + tab.key} role="tab" aria-selected={activeTab === tab.key} aria-controls="device-tab-panel" onClick={() => selectTab(tab.key)}>{tab.label}</button>)}</div>}</nav>
      <main className="device-control-main">
        {error && <Alert type="error" showIcon role="alert" message={error} action={<Button size="small" onClick={() => { if (lastFailed.current === 'save' && !blocked) void saveRemark(); else void refreshDetail().catch(() => undefined); }}>重试</Button>}/>}
        {!canOperate && <Alert type="warning" showIcon message={revoked || record.clientRevoked ? '设备接入授权已撤销，当前页面不可操作' : '当前设备不可访问，请返回列表检查权限'}/>}
        {blocked && <section className="device-control-card" aria-label="设备画面"><Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="设备画面不可访问，请返回列表检查权限"/></section>}
        {!blocked && <DeviceMdmPanel key={`${actor.id}:${actor.role}:${device.id}`} device={currentDevice} actorId={actor.id} actorRole={actor.role} variant="control-page" actionsTarget={actionsTarget} revokeTarget={revokeTarget} onRevoked={() => { setRevoked(true); toast.success('设备接入授权已撤销'); }} onRefresh={refreshDetail} onStartShark={() => setFloating({ screen: true, reader: true, 'app-shortcuts': false })}/>}
        <section className="device-control-card device-control-analysis"><div className="device-control-card-heading"><h2><Sparkles size={16}/>分析</h2><div className="device-control-analysis-actions"><Tag>待接入</Tag><Button size="small" disabled>立即分析</Button></div></div><p>未配置模型，当前不会发送任何请求</p></section>
        {activeTab === 'info' ? <details className="device-control-card device-control-facts" open={infoExpanded} onToggle={event => setInfoExpanded(event.currentTarget.open)}><summary><span>设备信息</span><span>查看详细资料 <ChevronDown size={13}/></span></summary><section id="device-tab-panel" role="tabpanel" aria-label={currentTab.label} aria-labelledby={compactTabs ? undefined : 'device-tab-' + activeTab}>{renderTab()}</section></details> : <section className="device-control-card device-control-tab-panel" id="device-tab-panel" role="tabpanel" aria-label={currentTab.label} aria-labelledby={compactTabs ? undefined : 'device-tab-' + activeTab}><div className="device-control-card-heading"><h2>{currentTab.label}</h2><span>仅展示已上报资料</span></div>{renderTab()}</section>}
      </main>
      <DeviceActionSidebar compact={compactActions} open={actionsOpen} onClose={() => setActionsOpen(false)} onActionsTarget={setActionsTarget}/>
    </div>
    {floating.screen && <DeviceScreenWindow scope={floatingScope} deviceId={device.id} onClose={() => toggleFloating('screen')}/>}
    {floating.reader && <DeviceReaderWindow scope={floatingScope} deviceId={device.id} onClose={() => toggleFloating('reader')}/>}
    {floating['app-shortcuts'] && <DeviceAppShortcutsWindow scope={floatingScope} onClose={() => toggleFloating('app-shortcuts')}/>}
  </section>;
}
