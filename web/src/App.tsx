import { useCallback, useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Checkbox, ConfigProvider, Drawer, Form, Input, Modal, Select, Switch, Tag, message, theme } from 'antd';
import { ArrowDown, ArrowDownUp, Battery, Bell, Blocks, CalendarDays, Check, ChevronLeft, ChevronRight, CircleOff, Download, Ellipsis, FileCode2, Folder, Gauge, Globe2, HardDrive, Languages, LogOut, Moon, Plus, Radio, RefreshCw, Search, ShieldCheck, Smartphone, Sparkles, Sun, Trash2, Users, Wifi, X } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { deviceStats, filterDevices, safeCSV } from './domain';
import type { Device, DeviceFilter } from './domain';
import DeviceGroups from './components/DeviceGroups';
import UsersPage from './components/UsersPage';
import PerformancePage from './components/PerformancePage';
import DeviceControlPage from './components/DeviceControlPage';
import DevicePageRoute from './components/DevicePageRoute';
import DeviceEditModal from './components/DeviceEditModal';
import { deviceControlHref, parseDeviceControlId, rowClickMayNavigate } from './components/device-navigation';
import { AuthProvider, useAuth } from './auth';
import { apiRequest } from './api';
import { fetchInventory, goInventory, inventoryPath, sortKeys } from './inventory';
import type { InventoryPage } from './inventory';
import LoginPage from './components/LoginPage';
import type { UserRecord } from './users';

type Page = 'devices' | 'users' | 'ai' | 'templates' | 'builds' | 'push' | 'blocklist' | 'performance' | 'translation';
const navigation: { id: Page; label: string; icon: LucideIcon }[] = [
  { id: 'devices', label: '设备', icon: Smartphone }, { id: 'users', label: '用户', icon: Users },
  { id: 'ai', label: 'AI', icon: Sun }, { id: 'templates', label: '注入', icon: Blocks },
  { id: 'builds', label: '构建', icon: ShieldCheck }, { id: 'push', label: '推送', icon: Bell },
  { id: 'blocklist', label: '拉黑', icon: CircleOff }, { id: 'performance', label: '性能', icon: Gauge },
  { id: 'translation', label: '翻译', icon: Languages },
];
const columns = ['ID', '壁纸', '账号', '备注', '备忘', '应用', '品牌', '版本', 'APK', '地区', '网络', '密码', '电池', '在线', '屏幕', '无障', '注入', 'AI', '安装时间', '延迟', '操作', '分组'];
const filterOptions: { id: DeviceFilter; label: string }[] = [{ id: 'online', label: '在线' }, { id: 'accessible', label: '无障碍' }, { id: 'today', label: '今天安装' }, { id: 'yesterday', label: '昨天安装' }, { id: 'injected', label: '有注入' }, { id: 'important', label: '重要' }, { id: 'followUp', label: '待跟进' }];
const pageCopy: Record<Exclude<Page, 'devices' | 'performance'>, { title: string; description: string; icon: LucideIcon }> = {
  users: { title: '用户管理', description: '管理控制台成员、角色与访问权限。', icon: Users },
  ai: { title: 'AI 助手', description: '设备运维智能助手的配置入口。', icon: Sparkles },
  templates: { title: '模板管理', description: '管理设备引导页面与资源模板。当前为界面预览，未启用注入功能。', icon: Blocks },
  builds: { title: '构建中心', description: '查看应用版本、构建队列与构建记录。', icon: ShieldCheck },
  push: { title: '消息推送', description: '向已授权设备发送通知，并跟踪发送状态。', icon: Bell },
  blocklist: { title: '设备黑名单', description: '管理禁止接入的设备。', icon: CircleOff },
  translation: { title: '语言与翻译', description: '设置控制台显示语言与时区。', icon: Languages },
};
const readStorage = (key: string) => { try { return typeof window !== 'undefined' ? window.localStorage.getItem(key) : null; } catch { return null; } };

function Brand() { return <div className="brand"><div className="brand-mark" aria-hidden="true"><svg viewBox="0 0 40 40"><path d="M10 29V12l10 9 10-9v17M15 12l5 4 5-4" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round"/></svg></div><span className="brand-name">主通道</span><span className="version-tag">V2</span></div>; }
function Status({ active, yes = '已开启', no = '未开启' }: { active: boolean; yes?: string; no?: string }) { return <span className={`status-pill ${active ? 'is-online' : ''}`}>{active ? yes : no}</span>; }

export default function App({ initialPage = 'devices' }: { initialPage?: Page } = {}) {
  return <AuthProvider><AuthGate initialPage={initialPage}/></AuthProvider>;
}
function AuthGate({ initialPage }: { initialPage: Page }) {
  const { user, loading } = useAuth();
  const queryClient = useQueryClient();
  useEffect(() => { if (!loading && !user) queryClient.clear(); }, [loading, user, queryClient]);
  if (loading && !user) return <div className="auth-loading" data-phase="auth-pending"><ShieldCheck size={30}/><h1>正在验证登录状态</h1><p>正在连接服务端会话，请稍候…</p></div>;
  if (!user) return <LoginPage/>;
  if (window.location.pathname === '/device') return <DevicePageRoute key={`${user.id}:${user.role}:${window.location.search}`} actor={user} deviceId={parseDeviceControlId(window.location)}/>;
  return <ConsoleApp key={user.id} initialPage={initialPage} actor={user}/>;
}
function ConsoleApp({ initialPage, actor }: { initialPage: Page; actor: UserRecord }) {
  const auth = useAuth();
  const queryClient = useQueryClient();
  const [toast, contextHolder] = message.useMessage();
  const [modal, modalContextHolder] = Modal.useModal();
  const [page, setPage] = useState<Page>(initialPage);
  const [ownerModal, setOwnerModal] = useState(false);
  const [targetOwner, setTargetOwner] = useState(actor.id);
  const [dark, setDark] = useState(() => readStorage('console-theme') === 'dark');
  const [query, setQuery] = useState('');
  const [filters, setFilters] = useState<DeviceFilter[]>([]);
  const [date, setDate] = useState('');
  const [activeGroup, setActiveGroup] = useState('全部');
  const [selected, setSelected] = useState<string[]>([]);
  const [sort, setSort] = useState({ key: 'online', descending: true });
  const [pageNumber, setPageNumber] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [openedDevice, setOpenedDevice] = useState<Device | null>(null);
  const [edit, setEdit] = useState<Device | null>(null);
  const [filesOpen, setFilesOpen] = useState(false);
  const [noticeOpen, setNoticeOpen] = useState(false);
  const [pushOpen, setPushOpen] = useState(false);
  const [lastRefresh, setLastRefresh] = useState('');
  const [pushes, setPushes] = useState<{ title: string; body: string }[]>([]);
  const [pushForm] = Form.useForm();
  const [search, setSearch] = useState(query);
  useEffect(() => {
    const timer = window.setTimeout(() => setSearch(query), 250);
    return () => window.clearTimeout(timer);
  }, [query]);
  const path = inventoryPath({ pageNumber, pageSize, query: search, filters, date, activeGroup, sort });
  const deviceKey = ['devices', actor.id, actor.role, actor.parentId, actor.expiresAt];
  const { data: inventory, isFetching, refetch, error: deviceError } = useQuery<Device[] | InventoryPage>({
    queryKey: goInventory ? [...deviceKey, path] : deviceKey,
    queryFn: ({ signal }) => goInventory ? fetchInventory(path, signal) : apiRequest<Device[]>('/devices', { signal }),
    refetchInterval: openedDevice ? false : 15000, refetchOnWindowFocus: !openedDevice, refetchOnReconnect: !openedDevice,
    gcTime: goInventory ? 30_000 : 300_000,
  });
  const table = Array.isArray(inventory) ? undefined : inventory;
  const devices = Array.isArray(inventory) ? inventory : table?.rows ?? [];
  const { data: userRecords = [], refetch: refetchUsers, error: usersError } = useQuery<UserRecord[]>({ queryKey: ['users', actor.id, actor.role, actor.parentId, actor.expiresAt], queryFn: () => apiRequest<UserRecord[]>('/users'), initialData: [], refetchInterval: 30000 });
  const refreshUsers = async () => { await Promise.all([refetchUsers({ throwOnError: true }), refetch({ throwOnError: true }), auth.refreshSession()]); };
  const stats = table?.stats ?? deviceStats(devices);
  const visible = useMemo(() => {
    if (goInventory) return devices;
    const rows = filterDevices(devices, query, filters, date).filter(device => activeGroup === '全部' || device.group === activeGroup);
    const key = sortKeys[sort.key];
    if (key) rows.sort((a, b) => { const av = a[key], bv = b[key]; const result = typeof av === 'number' && typeof bv === 'number' ? av - bv : typeof av === 'boolean' && typeof bv === 'boolean' ? Number(av) - Number(bv) : String(av).localeCompare(String(bv), 'zh-CN', { numeric: true }); return sort.descending ? -result : result; });
    return rows;
  }, [devices, query, filters, date, sort, activeGroup]);
  const totalVisible = table?.matched ?? visible.length;
  const currentRows = goInventory ? visible : visible.slice((pageNumber - 1) * pageSize, pageNumber * pageSize);
  const maxPage = Math.max(1, Math.ceil(totalVisible / pageSize));
  useEffect(() => { setPageNumber(1); setSelected([]); }, [query, filters, date, pageSize, activeGroup]);
  useEffect(() => { if (inventory && pageNumber > maxPage) setPageNumber(maxPage); }, [inventory, pageNumber, maxPage]);
  useEffect(() => { document.documentElement.dataset.theme = dark ? 'dark' : 'light'; try { window.localStorage.setItem('console-theme', dark ? 'dark' : 'light'); } catch { /* Storage is optional. */ } }, [dark]);
  const toggleFilter = (id: DeviceFilter) => setFilters(old => old.includes(id) ? old.filter(f => f !== id) : [...old.filter(f => !(id === 'today' && f === 'yesterday') && !(id === 'yesterday' && f === 'today')), id]);
  const checkService = async () => { try { const response = await fetch('/healthz', { cache: 'no-store' }); if (!response.ok) throw new Error('服务暂不可用'); toast.success('API 与 PostgreSQL 服务正常'); } catch { toast.error('无法连接 API 或数据库，请检查服务状态'); } };
  const refresh = async () => { try { await refetch({ throwOnError: true }); setLastRefresh(new Date().toLocaleTimeString('zh-CN', { hour12: false, timeZone: 'Asia/Shanghai' })); toast.success('设备列表已从服务器更新'); } catch (error) { toast.error(error instanceof Error ? error.message : '刷新失败'); } };
  const resetFilters = () => { setQuery(''); setFilters([]); setDate(''); setActiveGroup('全部'); };
  const exportDevices = async () => { try { let rows: Device[];
    if (goInventory && !selected.length) {
      const exportPath = inventoryPath({ pageNumber: 1, pageSize, query, filters, date, activeGroup, sort });
      rows = (await fetchInventory(exportPath + '&export=1')).rows;
    } else {
      const fresh = await apiRequest<Device[]>('/devices');
      const chosen = new Set(selected);
      rows = chosen.size ? fresh.filter(device => chosen.has(device.id)) : filterDevices(fresh, query, filters, date).filter(device => activeGroup === '全部' || device.group === activeGroup);
    }
    if (!rows.length) { toast.info('当前没有可导出的设备'); return; } const url = URL.createObjectURL(new Blob([safeCSV(rows)], { type: 'text/csv;charset=utf-8' })); const link = document.createElement('a'); link.href = url; link.download = '设备列表.csv'; link.click(); setTimeout(() => URL.revokeObjectURL(url), 0); toast.success(`已导出 ${rows.length} 台授权范围内设备`); } catch (error) { toast.error(error instanceof Error ? error.message : '导出失败'); } };
  const clearOffline = () => { const offline = stats.total - stats.online; if (!offline) { toast.info('当前没有离线设备'); return; } modal.confirm({ title: '清理离线设备', content: `将清理当前授权范围内的 ${offline} 台离线设备。`, okText: '确认清理', cancelText: '取消', okButtonProps: { danger: true }, onOk: async () => { try { const result = await apiRequest<{ removed: number }>('/devices/clear-offline', { method: 'POST' }); await refreshUsers(); setSelected([]); toast.success(`已清理 ${result.removed} 台离线设备`); } catch (error) { toast.error(error instanceof Error ? error.message : '清理失败'); throw error; } } }); };
  const showEdit = (device: Device) => { setEdit(device); };
  const showDetail = (device: Device) => { window.open(deviceControlHref(device.id), '_blank', 'noopener,noreferrer'); };
  const moveSelectedDevices = async (group: string) => { const eligible = goInventory ? selected : selected.filter(id => devices.some(device => device.id === id)); if (!eligible.length) return; try { const result = await apiRequest<{ updated: number }>('/devices/groups', { method: 'POST', body: { deviceIds: eligible, group } }); await refetch({ throwOnError: true }); setSelected([]); toast.success(`已将 ${result.updated} 台设备移入「${group}」`); } catch (error) { toast.error(error instanceof Error ? error.message : '分组更新失败'); } };
  const devicePageDevice = openedDevice ? devices.find(device => device.id === openedDevice.id) ?? openedDevice : null;
  const updateDeviceCache = useCallback((updated: Device) => {
    if (goInventory) void queryClient.invalidateQueries({ queryKey: ['devices', actor.id] });
    else queryClient.setQueryData<Device[]>(['devices', actor.id, actor.role, actor.parentId, actor.expiresAt], old => old?.map(row => row.id === updated.id ? updated : row));
    setOpenedDevice(old => old?.id === updated.id ? updated : old);
  }, [queryClient, actor.id, actor.role, actor.parentId, actor.expiresAt]);
  const assignSelectedOwner = async () => { if (actor.role !== 'superadmin') return; try { const result = await apiRequest<{ updated: number }>('/devices/assign', { method: 'POST', body: { deviceIds: selected, ownerId: targetOwner } }); await refreshUsers(); setSelected([]); setOwnerModal(false); toast.success(`已分配 ${result.updated} 台设备归属`); } catch (error) { toast.error(error instanceof Error ? error.message : '归属分配失败'); } };
  const saveDevice = async (values: { remark?: string; memo?: string; group?: string }) => { if (!edit || !devices.some(device => device.id === edit.id)) return; try { const updated = await apiRequest<Device>(`/devices/${encodeURIComponent(edit.id)}`, { method: 'PATCH', body: { remark: values.remark?.trim() || '', memo: values.memo?.trim() || '', group: values.group?.trim() || '未分组' } }); updateDeviceCache(updated); setEdit(null); toast.success('设备资料已保存至服务器'); } catch (error) { toast.error(error instanceof Error ? error.message : '保存失败'); } };
  return <ConfigProvider theme={{ algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm }}><div className="app-shell" data-theme={dark ? 'dark' : 'light'} data-phase="console">{contextHolder}{modalContextHolder}
    {devicePageDevice ? <DeviceControlPage key={`${actor.id}:${actor.role}:${devicePageDevice.id}`} device={devicePageDevice} actor={actor} dark={dark} onBack={() => setOpenedDevice(null)} onEdit={showEdit} onDeviceUpdated={updateDeviceCache} onThemeChange={() => setDark(old => !old)}/> : <>
    <header className="app-header">
      <Brand/>
      <label className="header-search"><Search size={18}/><input aria-label="搜索设备" maxLength={256} placeholder="搜索设备ID / 备注 / IP / 账号 / 地区..." value={query} onChange={e => { setQuery(e.target.value); setPage('devices'); }}/>{query && <button aria-label="清空搜索" onClick={() => setQuery('')}><X size={15}/></button>}</label>
      <div className="overview"><div className="metric online"><span className="metric-icon"><Radio size={20}/></span><span><b className="metric-value">{stats.online}</b><span className="metric-label">在线设备</span></span></div><div className="metric"><span className="metric-icon"><Smartphone size={19}/></span><span><b className="metric-value">{stats.total}</b><span className="metric-label">设备总数</span></span></div></div>
      <div className="period-stats">{(['today', 'yesterday'] as const).map(period => <div className="period-group" key={period}><span className="period-label">{period === 'today' ? '今日' : '昨日'}</span>{(['installed', 'offline', 'accessible'] as const).map((key, i) => <span className={`period-item ${period}-${key}`} key={key}><b>{stats[period][key]}</b><small>{['安装', '离线', '无障碍'][i]}</small></span>)}</div>)}</div>
      <div className="account-card" data-account-apk-id={actor.apkId}><span className="avatar">{actor.username[0].toUpperCase()}</span><span className="account-info"><b>{actor.username}</b><small>{{ superadmin: '超级管理员', admin: '普通管理员', user: '普通用户' }[actor.role]} · APK {actor.apkId}</small></span><span className="expiry-tag">已验证登录</span></div>
      <div className="header-actions"><button className="icon-button" aria-label={dark ? '切换浅色主题' : '切换深色主题'} onClick={() => setDark(v => !v)}>{dark ? <Moon size={18}/> : <Sun size={18}/>}<span>{dark ? '深色模式' : '极简纯白'}</span></button><button className="icon-button" aria-label="服务状态" onClick={checkService}><Gauge size={18}/><span>服务</span></button><button className="icon-button" aria-label="退出" onClick={() => modal.confirm({ title: '退出登录？', content: '退出会立即撤销当前服务端会话。', okText: '退出', cancelText: '取消', onOk: async () => { try { await auth.logout(); queryClient.clear(); } catch (error) { toast.error(error instanceof Error ? error.message : '退出失败'); throw error; } } })}><LogOut size={18}/><span>退出</span></button></div>
    </header>
    <aside className="sidebar"><nav className="nav-list" aria-label="主导航">{navigation.map(item => <button key={item.id} data-nav-item={item.id} className={`nav-item ${page === item.id ? 'active' : ''}`} aria-current={page === item.id ? 'page' : undefined} onClick={() => setPage(item.id)}><item.icon size={24} strokeWidth={1.7}/><span className="nav-label">{item.label}</span></button>)}</nav><button className="nav-item nav-bottom" onClick={() => setNoticeOpen(true)}><Bell size={24} strokeWidth={1.7}/><span className="nav-label">公告</span></button></aside>
    <main className="workspace">
      {(deviceError || usersError) && <div className="connection-banner" role="alert">{(deviceError || usersError) instanceof Error ? (deviceError || usersError)?.message : '服务器数据暂不可用'}</div>}
      {page === 'devices' ? <>
        <section className="toolbar" aria-label="设备列表工具栏"><div className="device-count"><b>{totalVisible}</b><span>当前设备</span></div><button className="toolbar-button primary" onClick={refresh} disabled={isFetching}><RefreshCw size={17} className={isFetching ? 'spinning' : ''}/>{isFetching ? '刷新中' : '刷新状态'}</button><button className="toolbar-button danger" onClick={clearOffline}><Trash2 size={17}/>清理离线</button>{actor.role === 'superadmin' && <button className="toolbar-button" disabled={!selected.length} onClick={() => { setTargetOwner(actor.id); setOwnerModal(true); }}>分配设备归属</button>}<span className="refresh-note"><span className="filter-dot"/>{lastRefresh ? `${lastRefresh} 已更新` : '刷新后更新列表'}</span><div className="filter-list">{filterOptions.map(filter => <button key={filter.id} className={`filter-chip ${filters.includes(filter.id) ? 'active' : ''}`} aria-pressed={filters.includes(filter.id)} onClick={() => toggleFilter(filter.id)}><span className="filter-dot"/>{filter.label}</button>)}</div><label className="date-filter"><CalendarDays size={18}/><input aria-label="按安装日期筛选" type="date" value={date} onChange={e => setDate(e.target.value)}/></label><button className="icon-button" aria-label="打开文件中心" title="文件中心" onClick={() => setFilesOpen(true)}><Folder size={17}/></button>{(query || filters.length > 0 || date || activeGroup !== '全部') && <button className="icon-button" onClick={resetFilters} aria-label="重置筛选"><X size={16}/></button>}{activeGroup !== '全部' && <span className="view-chip">分组：{activeGroup}</span>}</section>
        <section className="table-panel" aria-label="设备列表"><div className="table-scroll"><table className="device-table"><thead><tr><th className="table-check"><Checkbox aria-label="选择当前页全部设备" checked={currentRows.length > 0 && currentRows.every(d => selected.includes(d.id))} indeterminate={currentRows.some(d => selected.includes(d.id)) && !currentRows.every(d => selected.includes(d.id))} disabled={!currentRows.length} onChange={e => setSelected(e.target.checked ? [...new Set([...selected, ...currentRows.map(d => d.id)])] : selected.filter(id => !currentRows.some(d => d.id === id)))}/></th>{columns.map(label => <th key={label} data-device-column={label}><button className="sort-button" disabled={['壁纸', '密码', 'AI', '操作'].includes(label)} onClick={() => setSort(old => ({ key: label, descending: old.key === label ? !old.descending : false }))}>{label}{!['壁纸', '操作'].includes(label) && (sort.key === label || (label === '在线' && sort.key === 'online') ? <ArrowDown size={14} style={{ transform: sort.descending ? undefined : 'rotate(180deg)' }}/> : <ArrowDownUp size={14}/>)}</button></th>)}</tr></thead><tbody>{currentRows.map(device => <tr key={device.id} data-device-row={device.id} className={`device-open-row ${selected.includes(device.id) ? 'selected' : ''}`} onClick={event => { if (rowClickMayNavigate(event.target) && !window.getSelection()?.toString()) showDetail(device); }}><td><Checkbox aria-label={`选择设备 ${device.id}`} checked={selected.includes(device.id)} onChange={e => setSelected(old => e.target.checked ? [...old, device.id] : old.filter(id => id !== device.id))}/></td><td className="device-id-cell"><a className="device-id" href={deviceControlHref(device.id)} target="_blank" rel="noopener noreferrer" title="在新标签页打开设备详情">{device.id}</a></td><td><div className={`wallpaper-thumb wallpaper-${device.brand.toLowerCase().replace(/\s/g, '')}`}><Smartphone size={17}/></div></td><td>{device.account}</td><td><button className="cell-main" onClick={() => showEdit(device)}>{device.remark || '添加备注'}</button></td><td className="cell-muted">{device.memo || '—'}</td><td>{device.app}</td><td>{device.brand}<small className="device-subline">{device.model}</small></td><td>{device.version}</td><td className="cell-muted">{device.apk}</td><td>{device.region}</td><td><span className="cell-inline"><Wifi size={13}/>{device.network}</span></td><td className="cell-muted">未采集</td><td><span className={`battery ${device.battery < 20 ? 'battery-low' : ''}`}><Battery size={17}/>{device.battery}%</span></td><td><Status active={device.online} yes="在线" no="离线"/></td><td><Status active={device.screen} yes="亮屏" no="息屏"/></td><td><Status active={device.accessible}/></td><td className="cell-muted">未接入</td><td className="cell-muted">—</td><td className="cell-muted">{device.installedAt.replace('T', ' ').slice(0, 16)}</td><td><span className={device.online ? '' : 'cell-muted'}>{device.online ? `${device.latency} ms` : '—'}</span></td><td><a className="row-action" href={deviceControlHref(device.id)} target="_blank" rel="noopener noreferrer">详情</a><button className="row-action" aria-label={`编辑设备 ${device.id}`} onClick={() => showEdit(device)}><Ellipsis size={17}/></button></td><td><Tag bordered={false}>{device.group}</Tag></td></tr>)}</tbody></table></div>
          {!totalVisible && !isFetching && !deviceError && <div className="empty-state"><span className="empty-icon"><Smartphone size={30} strokeWidth={1.3}/><span className="empty-icon-badge"><Search size={12}/></span></span><p className="empty-title">暂无数据</p><p className="empty-subtitle">{stats.total ? '没有找到符合条件的设备，试试调整搜索或筛选条件。' : '已授权设备接入后将在这里显示。当前列表由服务器按账号权限返回。'}</p><div className="empty-actions">{stats.total ? <button className="toolbar-button" onClick={resetFilters}>重置筛选</button> : <button className="toolbar-button" onClick={refresh}><RefreshCw size={15}/>刷新设备列表</button>}</div></div>}

        </section>
        <footer className="table-footer"><span className="local-note"><span className="filter-dot"/>服务端权限已校验</span>{selected.length > 0 && <span className="table-selection">已选择 {selected.length} 台<button className="row-action" onClick={exportDevices}>导出所选</button><button className="row-action" onClick={() => setSelected([])}>取消选择</button></span>}<div className="pagination"><span>共 {totalVisible} 台</span><button className="page-button" aria-label="上一页" disabled={pageNumber <= 1} onClick={() => setPageNumber(p => p - 1)}><ChevronLeft size={16}/></button><button className="page-button active" aria-label={`第 ${pageNumber} 页`}>{pageNumber}</button><button className="page-button" aria-label="下一页" disabled={pageNumber >= maxPage} onClick={() => setPageNumber(p => p + 1)}><ChevronRight size={16}/></button><select aria-label="每页设备数" value={pageSize} onChange={e => setPageSize(Number(e.target.value))}><option value={20}>20 条 / 页</option><option value={50}>50 条 / 页</option><option value={100}>100 条 / 页</option></select></div></footer>
      </> : page === 'users' ? <UsersPage key={actor.id} users={userRecords} actor={actor} onUsersRefresh={refreshUsers}/>
        : page === 'performance' ? <PerformancePage/>
        : <section className="content-page"><div className="page-heading"><div><p className="page-kicker">WORKSPACE / {page.toUpperCase()}</p><h1>{pageCopy[page].title}</h1><p className="page-description">{pageCopy[page].description}</p></div><span className="mode-badge">本地预览</span></div>
        {page === 'translation' ? <div className="panel-card"><h2>区域设置</h2><div className="setting-row"><div><strong>显示语言</strong><p className="cell-muted">基础版本目前提供简体中文。</p></div><Select aria-label="显示语言" defaultValue="zh-CN" options={[{ label: '简体中文', value: 'zh-CN' }]} style={{ width: 180 }}/></div><div className="setting-row"><div><strong>时区</strong><p className="cell-muted">设备时间以中国标准时间展示。</p></div><Tag>Asia/Shanghai · UTC+8</Tag></div><div className="setting-row"><strong>深色模式</strong><Switch aria-label="深色模式" checked={dark} onChange={setDark}/></div></div>
        : page === 'push' ? <div className="panel-card"><div className="panel-heading"><h2>通知草稿</h2><Button type="primary" icon={<Plus size={16}/>} onClick={() => { pushForm.resetFields(); setPushOpen(true); }}>新建草稿</Button></div>{pushes.length ? pushes.map((push, i) => <div className="asset-row" key={i}><Bell size={20}/><div><b>{push.title}</b><p className="cell-muted">{push.body}</p></div><Tag>本地草稿 · 未发送</Tag></div>) : <div className="placeholder-state"><Bell size={34}/><h3>还没有通知草稿</h3><p>先创建一条本地草稿，后端接入后再启用发送。</p></div>}</div>
        : <div className="panel-card"><div className="placeholder-state">{(() => { const Icon = pageCopy[page].icon; return <Icon size={40} strokeWidth={1.3}/>; })()}<h3>{page === 'builds' ? '还没有构建记录' : page === 'templates' ? '还没有资源模板' : page === 'blocklist' ? '黑名单为空' : 'AI 服务尚未连接'}</h3><p>{page === 'builds' ? '构建任务将通过独立 Worker 执行，此处仅提供基础界面。' : page === 'templates' ? '后续接入模板 API 后，可以管理已授权的设备引导资源。' : page === 'blocklist' ? '设备接入与权限校验服务上线后，在这里管理访问限制。' : '请在后续服务配置中连接模型提供商，当前不会发送任何请求。'}</p><Tag>待接入后端</Tag></div></div>}
      </section>}
    </main>
    {page !== 'performance' && <DeviceGroups key={actor.id} storageScope={actor.id} devices={devices} groupCounts={table?.groups} selectedIds={selected} activeGroup={activeGroup} onActiveGroupChange={setActiveGroup} onMoveDevices={moveSelectedDevices}/>}
    </>}
    <DeviceEditModal device={edit && devices.some(device => device.id === edit.id) ? edit : null} onSave={saveDevice} onCancel={() => setEdit(null)}/>
    <Drawer title="文件中心" open={filesOpen} onClose={() => setFilesOpen(false)} width={420}><p className="page-description">本地导出与工程资源</p><div className="asset-row"><span className="asset-icon"><Download size={21}/></span><div><b>设备列表</b><p className="cell-muted">CSV · 导出当前筛选或已选设备</p></div><Button onClick={exportDevices}>导出</Button></div><div className="asset-row"><span className="asset-icon"><FileCode2 size={21}/></span><div><b>前端源码</b><p className="cell-muted">React 18 + TypeScript + Vite</p></div><Tag>本地工程</Tag></div><div className="connection-banner"><HardDrive size={17}/>未接入对象存储，暂无 APK 构建产物。</div></Drawer>
    <Drawer title="公告" open={noticeOpen} onClose={() => setNoticeOpen(false)} width={420}><span className="mode-badge">基础页面 · v0.1.0</span><h2>控制台基础版本已就绪</h2><p className="page-description">已还原设备管理主界面，支持本地演示数据、搜索筛选、设备详情、备注编辑和 CSV 导出。</p><div className="activity-item"><Check size={18}/>React 18 + TypeScript 源码工程</div><div className="activity-item"><Check size={18}/>设备列表与基础交互</div><div className="activity-item"><Check size={18}/>浅色 / 深色主题</div><div className="connection-banner"><Globe2 size={17}/>API、登录鉴权、用户和设备资料已接入 PostgreSQL；实时通道和构建 Worker 尚未实现。</div></Drawer>
    <Modal title="分配设备归属" open={ownerModal && actor.role === 'superadmin'} onCancel={() => setOwnerModal(false)} onOk={assignSelectedOwner} okText="确认分配" cancelText="取消"><p>把选中的 {selected.length} 台设备分配给以下账号；此操作会保存到数据库。</p><Select aria-label="设备归属账号" value={targetOwner} onChange={setTargetOwner} style={{ width: '100%' }} options={userRecords.filter(user => user.enabled).map(user => ({ value: user.id, label: `${user.username} · APK ${user.apkId}` }))}/><p className="local-note">仅系统管理员可操作；服务器会验证权限并在同一事务中更新设备归属与审计记录。</p></Modal>
    <Modal title="新建通知草稿" open={pushOpen} onCancel={() => setPushOpen(false)} okText="保存草稿" cancelText="取消" onOk={() => pushForm.submit()}><Form form={pushForm} layout="vertical" onFinish={values => { setPushes(old => [{ title: values.title.trim(), body: values.body.trim() }, ...old]); setPushOpen(false); toast.success('草稿已保存，未发送到任何设备'); }}><Form.Item name="title" label="标题" rules={[{ required: true, whitespace: true, message: '请输入标题' }]}><Input maxLength={60}/></Form.Item><Form.Item name="body" label="正文" rules={[{ required: true, whitespace: true, message: '请输入正文' }]}><Input.TextArea rows={4} maxLength={500} showCount/></Form.Item></Form></Modal>
  </div></ConfigProvider>;
}
