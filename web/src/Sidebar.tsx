import React, { useEffect, useRef, useState } from 'react';
import { Bell, Blocks, Check, CircleOff, Gauge, Languages, ShieldCheck, Smartphone, Sparkles, Sun, Users, X, type LucideIcon } from 'lucide-react';
import PerformancePage from './PerformancePage';
import './workspace.css';

// From device-console/App.tsx. Navigation and page metadata are kept verbatim.
type Page = 'devices' | 'users' | 'ai' | 'templates' | 'builds' | 'push' | 'blocklist' | 'performance' | 'translation';
const navigation: { id: Page; label: string; icon: LucideIcon }[] = [
  { id: 'devices', label: '设备', icon: Smartphone }, { id: 'users', label: '用户', icon: Users },
  { id: 'ai', label: 'AI', icon: Sun }, { id: 'templates', label: '注入', icon: Blocks },
  { id: 'builds', label: '构建', icon: ShieldCheck }, { id: 'push', label: '推送', icon: Bell },
  { id: 'blocklist', label: '拉黑', icon: CircleOff }, { id: 'performance', label: '性能', icon: Gauge },
  { id: 'translation', label: '翻译', icon: Languages },
];
const pageCopy: Record<Exclude<Page, 'devices' | 'performance'>, { title: string; description: string; icon: LucideIcon }> = {
  users: { title: '用户管理', description: '管理控制台成员、角色与访问权限。', icon: Users },
  ai: { title: 'AI 助手', description: '设备运维智能助手的配置入口。', icon: Sparkles },
  templates: { title: '模板管理', description: '管理设备引导页面与资源模板。当前为界面预览，未启用注入功能。', icon: Blocks },
  builds: { title: '构建中心', description: '查看应用版本、构建队列与构建记录。', icon: ShieldCheck },
  push: { title: '消息推送', description: '向已授权设备发送通知，并跟踪发送状态。', icon: Bell },
  blocklist: { title: '设备黑名单', description: '管理禁止接入的设备。', icon: CircleOff },
  translation: { title: '语言与翻译', description: '设置控制台显示语言与时区。', icon: Languages },
};

export function Sidebar({page, setPage, canManageUsers}: {
  page: Page; setPage: (page: Page) => void; canManageUsers: boolean;
}) {
  const items = navigation.filter(item => item.id !== 'users' || canManageUsers);
  const [noticeOpen, setNoticeOpen] = useState(false);
  const notice = useRef<HTMLDialogElement>(null);
  useEffect(() => { if (noticeOpen) notice.current?.showModal(); }, [noticeOpen]);
  return <>
    <aside className="sidebar"><nav className="nav-list" aria-label="主导航">{items.map(item => <button key={item.id} data-nav-item={item.id} aria-label={item.id === 'users' || item.id === 'devices' ? item.label + '列表' : item.label} className={`nav-item ${page === item.id ? 'active' : ''}`} aria-current={page === item.id ? 'page' : undefined} onClick={() => setPage(item.id)}><item.icon size={24} strokeWidth={1.7}/><span className="nav-label">{item.label}</span></button>)}</nav><button className="nav-item nav-bottom" onClick={() => setNoticeOpen(true)}><Bell size={24} strokeWidth={1.7}/><span className="nav-label">公告</span></button></aside>
    {noticeOpen && <dialog ref={notice} aria-label="公告" onClose={() => setNoticeOpen(false)}>
      <div className="dialog-title"><h2>公告</h2><button className="icon-button" aria-label="关闭公告" onClick={()=>notice.current?.close()}><X size={18}/></button></div>
      <span className="mode-badge">基础页面 · v0.1.0</span><h2>控制台基础版本已就绪</h2><p className="page-description">支持搜索筛选、只读设备详情和本地界面预览。</p><div className="activity-item"><Check size={18}/>React 18</div><div className="activity-item"><Check size={18}/>设备列表与基础交互</div><div className="activity-item"><Check size={18}/>浅色 / 深色主题</div>
    </dialog>}
  </>;
}

// The original empty states have no backend operations.
export function PreviewPage({ page, dark, setDark }: {
  page: Exclude<Page, 'devices' | 'users'>; dark: boolean; setDark: (value: boolean) => void;
}) {
  if (page === 'performance') return <PerformancePage/>;
  return (
    <section className="content-page"><div className="page-heading"><div><p className="page-kicker">WORKSPACE / {page.toUpperCase()}</p><h1>{pageCopy[page].title}</h1><p className="page-description">{pageCopy[page].description}</p></div><span className="mode-badge">本地预览</span></div>
      {page === 'translation' ? <div className="panel-card"><h2>区域设置</h2><div className="setting-row"><div><strong>显示语言</strong><p className="cell-muted">基础版本目前提供简体中文。</p></div><select aria-label="显示语言" disabled><option>简体中文</option></select></div><div className="setting-row"><div><strong>时区</strong><p className="cell-muted">设备时间以浏览器本地时区展示。</p></div><span className="mode-badge">{Intl.DateTimeFormat().resolvedOptions().timeZone}</span></div><div className="setting-row"><strong>深色模式</strong><input type="checkbox" role="switch" aria-label="深色模式" checked={dark} onChange={event=>setDark(event.target.checked)}/></div></div>
      : page === 'push' ? <div className="panel-card"><div className="panel-heading"><h2>通知草稿</h2></div><div className="placeholder-state"><Bell size={34}/><h3>还没有通知草稿</h3><p>本地预览，未启用发送。</p></div></div>
      : <div className="panel-card"><div className="placeholder-state">{(() => { const Icon = pageCopy[page].icon; return <Icon size={40} strokeWidth={1.3}/>; })()}<h3>{page === 'builds' ? '还没有构建记录' : page === 'templates' ? '还没有资源模板' : page === 'blocklist' ? '黑名单为空' : 'AI 服务尚未连接'}</h3><p>{page === 'builds' ? '构建任务将通过独立 Worker 执行，此处仅提供基础界面。' : page === 'templates' ? '后续接入模板 API 后，可以管理已授权的设备引导资源。' : page === 'blocklist' ? '设备接入与权限校验服务上线后，在这里管理访问限制。' : '请在后续服务配置中连接模型提供商，当前不会发送任何请求。'}</p><span className="mode-badge">待接入后端</span></div></div>}
    </section>
  );
}
