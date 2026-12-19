import React, { useEffect, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  Battery,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  LogOut,
  Moon,
  Radio,
  RefreshCw,
  Search,
  Smartphone,
  Sun,
  Users,
  Wifi,
  X,
} from 'lucide-react';
import './dashboard.css';

// Presentation components from device-console/App.tsx. YKGO owns auth and cursor paging.
const roles = { superadmin: '超级管理员', admin: '管理员', user: '普通用户' };
const navigation = [
  { id: 'devices', label: '设备', icon: Smartphone },
  { id: 'users', label: '用户', icon: Users },
];
function Brand() {
  return (
    <div className="brand">
      <div className="brand-mark" aria-hidden="true">
        <svg viewBox="0 0 40 40">
          <path
            d="M10 29V12l10 9 10-9v17M15 12l5 4 5-4"
            fill="none"
            stroke="currentColor"
            strokeWidth="3"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </div>
      <span className="brand-name">主通道</span>
      <span className="version-tag">V2</span>
    </div>
  );
}
function Status({ active, yes = '已开启', no = '未开启' }) {
  return <span className={`status-pill ${active ? 'is-online' : ''}`}>{active ? yes : no}</span>;
}

// Local calendar days, not the demonstration fixture's hard-coded dates.
function localDay(value) {
  if (!value) return '';
  const day = new Date(value);
  if (!Number.isFinite(day.getTime())) return '';
  return [
    day.getFullYear(),
    String(day.getMonth() + 1).padStart(2, '0'),
    String(day.getDate()).padStart(2, '0'),
  ].join('-');
}
function filterDevices(devices, query, filters, date, TODAY, YESTERDAY) {
  const needle = query.trim().toLocaleLowerCase();
  const matchFilter = {
    online: (device) => device.online,
    offline: (device) => !device.online,
    today: (device) => localDay(device.installedAt) === TODAY,
    yesterday: (device) => localDay(device.installedAt) === YESTERDAY,
    important: (device) => device.important,
    followUp: (device) => device.followUp,
  };
  return devices.filter((device) => {
    const searchable = [
      device.id,
      device.account,
      device.remark,
      device.region,
      device.brand,
      device.model,
      device.group,
    ];
    return (
      (!needle ||
        searchable.some((value) =>
          String(value ?? '')
            .toLocaleLowerCase()
            .includes(needle),
        )) &&
      (!date || localDay(device.installedAt) === date) &&
      filters.every((filter) => matchFilter[filter](device))
    );
  });
}

function deviceStats(devices, TODAY, YESTERDAY) {
  const forDay = (day) => {
    const installed = devices.filter((device) => localDay(device.installedAt) === day);
    return {
      installed: installed.length,
      offline: installed.filter((device) => !device.online).length,
    };
  };
  return {
    online: devices.filter((device) => device.online).length,
    total: devices.length,
    today: forDay(TODAY),
    yesterday: forDay(YESTERDAY),
  };
}

const preview = Object.freeze({
  id: 'UI-PREVIEW',
  remark: 'UI测试设备（非真实设备）',
  memo: '仅用于点击查看界面',
  brand: 'UI测试',
  model: '界面预览测试机',
  battery: 0,
  online: false,
  group: '界面预览',
});
const deviceColumns = [
  'ID',
  '壁纸',
  '账号',
  '备注',
  '备忘',
  '应用',
  '品牌',
  '版本',
  'APK',
  '地区',
  '网络',
  '电池',
  '在线',
  '分组',
  '安装时间',
];
const userColumns = ['用户名', '角色', 'APK ID', '设备数量', '账号状态', '创建时间', '有效期'];
const role = (u) => roles[u.role] || '普通用户';
const displayDate = (value) => (value ? new Date(value).toLocaleDateString('zh-CN') : '—');
function Detail({ device: d, close }) {
  const ref = useRef(null);
  useEffect(() => {
    ref.current.showModal();
  }, []);
  const items = [
    ['设备 ID', d.id],
    ['所属账号', d.account],
    ['备注', d.remark],
    ['备忘', d.memo],
    ['品牌', d.brand],
    ['型号', d.model],
    ['分组', d.group],
    ['电量', d.battery == null ? '未上报' : d.battery + '%'],
    ['连接状态', d.online ? '在线' : '离线'],
    ['安装时间', displayDate(d.installedAt)],
  ];
  return (
    <dialog ref={ref} aria-labelledby="detail-title" onClose={close}>
      <div className="dialog-title">
        <h2 id="detail-title">{d.preview ? '虚拟设备详情' : '设备详情'}</h2>
        <button className="icon-button" onClick={() => ref.current.close()} aria-label="关闭详情">
          <X size={18} />
        </button>
      </div>
      {d.preview && <p>仅供界面预览，不连接真实设备，不写入数据库。</p>}
      <dl>
        {items.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v || '—'}</dd>
          </div>
        ))}
      </dl>
    </dialog>
  );
}
function UserRow({ user: u }) {
  return (
    <tr>
      <td>
        <strong>{u.username}</strong>
      </td>
      <td>{role(u)}</td>
      <td>{u.apkId}</td>
      <td>{u.deviceCount}</td>
      <td>
        <Status active={u.enabled} yes="启用" no="停用" />
      </td>
      <td>{displayDate(u.createdAt)}</td>
      <td>{u.expiresAt ? displayDate(u.expiresAt) : '永久有效'}</td>
    </tr>
  );
}

const filterOptions = [
  { id: 'all', label: '全部' },
  { id: 'online', label: '在线' },
  { id: 'offline', label: '离线' },
  { id: 'today', label: '今天安装' },
  { id: 'yesterday', label: '昨天安装' },
  { id: 'important', label: '重要' },
  { id: 'followUp', label: '待跟进' },
];
const sortKeys = {
  ID: 'id',
  账号: 'account',
  备注: 'remark',
  备忘: 'memo',
  应用: 'app',
  品牌: 'brand',
  版本: 'version',
  APK: 'apk',
  地区: 'region',
  网络: 'network',
  电池: 'battery',
  在线: 'online',
  分组: 'group',
  安装时间: 'installedAt',
};
function DeviceRow({ device, open }) {
  return (
    <tr>
      <td className="device-id-cell">
        <button className="device-id row-link" title={device.id} onClick={() => open(device)}>
          {device.id}
        </button>
      </td>
      <td>
        <div className="wallpaper-thumb" data-brand={device.brand}>
          <Smartphone size={17} />
        </div>
      </td>
      <td>{device.account}</td>
      <td title={device.remark}>{device.remark || '—'}</td>
      <td className="cell-muted" title={device.memo}>
        {device.memo || '—'}
      </td>
      <td>{device.app || '未上报'}</td>
      <td>
        {device.brand || '未上报'}
        <small className="device-subline">{device.model}</small>
      </td>
      <td>{device.version || '未上报'}</td>
      <td className="cell-muted">{device.apk || '未上报'}</td>
      <td>{device.region || '未上报'}</td>
      <td>
        <span className="cell-inline">
          <Wifi size={13} />
          {device.network || '未上报'}
        </span>
      </td>
      <td>
        <span className={`battery ${device.battery != null && device.battery < 20 ? 'battery-low' : ''}`}>
          <Battery size={17} />
          {device.battery == null ? '—' : device.battery + '%'}
        </span>
      </td>
      <td>
        <Status active={device.online} yes="在线" no="离线" />
      </td>
      <td>{device.group || '—'}</td>
      <td>{displayDate(device.installedAt)}</td>
    </tr>
  );
}

export default function Dashboard({ user, logout, busy, message, expired }) {
  const [devices, setDevices] = useState(true);
  const [query, setQuery] = useState('');

  const [showPreview, setPreview] = useState(true);
  const [history, setHistory] = useState([]);
  const [size, setSize] = useState(20);
  const [revision, setRevision] = useState(0);
  const [detail, setDetail] = useState(null);
  const [result, setResult] = useState(null);
  const page = history.length + 1;
  const after = history.at(-1);
  const params = new URLSearchParams({ limit: String(size) });
  if (after) params.set('after', after);
  const path = devices ? '/api/v1/devices?' + params : '/api/v1/users';
  useEffect(() => {
    const request = new AbortController();
    (async () => {
      try {
        const res = await fetch(path, {
          credentials: 'same-origin',
          cache: 'no-store',
          redirect: 'error',
          signal: AbortSignal.any([request.signal, AbortSignal.timeout(15000)]),
        });
        if (request.signal.aborted) return;
        if (res.status === 401) {
          expired();
          return;
        }
        if (!res.ok) throw Error();
        const { ok, data, nextCursor } = await res.json();
        if (!ok || !Array.isArray(data)) throw Error();
        if (!request.signal.aborted) setResult({ path, revision, rows: data, next: nextCursor });
      } catch {
        if (!request.signal.aborted) setResult({ path, revision, error: true });
      }
    })();
    return () => request.abort();
  }, [path, revision]);
  const current = result?.path === path && result.revision === revision ? result : null;
  const loaded = current && !current.error;
  const rows = current?.rows || [];
  const virtual = devices && showPreview && page === 1 && loaded;
  const source = virtual ? [{ ...preview, preview: true, account: user.username }, ...rows] : rows;

  const [dark, setDark] = useState(false);
  const [filters, setFilters] = useState([]);
  const [date, setDate] = useState('');
  const [sort, setSort] = useState({ key: '在线', descending: true });
  const today = new Date(),
    yesterday = new Date(today);
  yesterday.setDate(today.getDate() - 1);
  const days = [localDay(today), localDay(yesterday)];
  const stats = deviceStats(devices ? rows : [], ...days);
  const pageOnly = devices && (page > 1 || !!current?.next);
  const visible = devices
    ? filterDevices(source, query, filters, date, ...days)
    : rows.filter((u) =>
        [u.username, role(u), u.apkId].some((v) =>
          String(v ?? '')
            .toLowerCase()
            .includes(query.trim().toLowerCase()),
        ),
      );
  const key = devices && sortKeys[sort.key];
  if (key)
    visible.sort((a, b) => {
      const av = a[key],
        bv = b[key];
      const result =
        typeof av === 'number' && typeof bv === 'number'
          ? av - bv
          : typeof av === 'boolean' && typeof bv === 'boolean'
            ? Number(av) - Number(bv)
            : String(av).localeCompare(String(bv), 'zh-CN', { numeric: true });
      return sort.descending ? -result : result;
    });
  const list = devices ? visible : visible.slice((page - 1) * size, page * size);
  const next = devices ? current?.next : page * size < visible.length;
  const columns = devices ? deviceColumns : userColumns;
  const refresh = () => setRevision((r) => r + 1);
  const isFetching = !current;
  const actor = user,
    totalVisible = visible.length;
  function resetFilters() {
    setQuery('');
    setFilters([]);
    setDate('');
    if (!devices) setHistory([]);
  }
  function switchTab(value) {
    setHistory([]);
    setDevices(value);
    resetFilters();
    setDetail(null);
  }
  function toggleFilter(id) {
    if (id === 'all') {
      resetFilters();
      return;
    }
    const opposite = { offline: 'online', online: 'offline', today: 'yesterday', yesterday: 'today' };
    if (id === 'today' || id === 'yesterday') setDate('');
    setFilters((prev) =>
      prev.includes(id) ? prev.filter((k) => k !== id) : [...prev.filter((k) => k !== opposite[id]), id],
    );
  }
  const tab = devices ? 'devices' : 'users';
  const search = (value) => {
    setQuery(value);
    if (!devices) setHistory([]);
  };
  return (
    <div className="app-shell" data-theme={dark ? 'dark' : 'light'} data-phase="console">
      <header className="app-header">
        <Brand />
        <label className="header-search">
          <Search size={18} />
          <input
            type="search"
            aria-label={devices ? '搜索设备' : '搜索用户'}
            maxLength={256}
            placeholder={
              devices
                ? pageOnly
                  ? '搜索本页设备 / 备注 / 账号'
                  : '搜索设备ID / 备注 / 账号 / 地区...'
                : '搜索用户名 / 角色 / APK ID'
            }
            value={query}
            onChange={(e) => search(e.target.value)}
          />
          {query && (
            <button aria-label="清空搜索" onClick={() => search('')}>
              <X size={15} />
            </button>
          )}
        </label>
        {devices && (
          <>
            <div className="overview">
              <div className="metric online">
                <span className="metric-icon">
                  <Radio size={20} />
                </span>
                <span>
                  <b className="metric-value">{loaded ? stats.online : '—'}</b>
                  <span className="metric-label">{pageOnly ? '本页在线' : '在线设备'}</span>
                </span>
              </div>
              <div className="metric">
                <span className="metric-icon">
                  <Smartphone size={19} />
                </span>
                <span>
                  <b className="metric-value">{loaded ? stats.total : '—'}</b>
                  <span className="metric-label">{pageOnly ? '本页真实设备' : '真实设备'}</span>
                </span>
              </div>
            </div>
            <div className="period-stats" title="当前页真实设备，按安装日期统计；离线为其中目前离线的设备">
              {['today', 'yesterday'].map((period) => (
                <div className="period-group" key={period}>
                  <span className="period-label">{period === 'today' ? '今日' : '昨日'}</span>
                  {['installed', 'offline'].map((key, i) => (
                    <span className={`period-item ${period}-${key}`} key={key}>
                      <b>{loaded ? stats[period][key] : '—'}</b>
                      <small>{['安装', '离线'][i]}</small>
                    </span>
                  ))}
                </div>
              ))}
            </div>
          </>
        )}
        <div className="account-card" data-account-apk-id={actor.apkId}>
          <span className="avatar">{actor.username[0].toUpperCase()}</span>
          <span className="account-info">
            <b>{actor.username}</b>
            <small>
              {role(actor)} · APK {actor.apkId}
            </small>
          </span>
          <span className="expiry-tag">已验证登录</span>
        </div>
        <div className="header-actions">
          <button
            className="icon-button"
            aria-label={dark ? '切换浅色主题' : '切换深色主题'}
            onClick={() => setDark((v) => !v)}
          >
            {dark ? <Moon size={18} /> : <Sun size={18} />}
            <span>{dark ? '深色模式' : '极简纯白'}</span>
          </button>
          <button className="icon-button" aria-label="退出" disabled={busy} onClick={logout}>
            <LogOut size={18} />
            <span>退出</span>
          </button>
        </div>
      </header>
      <aside className="sidebar">
        <nav className="nav-list" aria-label="主导航">
          {navigation
            .filter((item) => item.id === 'devices' || ['admin', 'superadmin'].includes(user.role))
            .map((item) => (
              <button
                key={item.id}
                aria-label={item.label + '列表'}
                data-nav-item={item.id}
                className={`nav-item ${tab === item.id ? 'active' : ''}`}
                aria-current={tab === item.id ? 'page' : undefined}
                onClick={() => switchTab(item.id === 'devices')}
              >
                <item.icon size={24} strokeWidth={1.7} />
                <span className="nav-label">{item.label}</span>
              </button>
            ))}
        </nav>
      </aside>
      <div className="workspace">
        <section className="toolbar" aria-label={devices ? '设备列表工具栏' : '用户列表工具栏'}>
          <div className="device-count">
            <b>{loaded ? totalVisible : '—'}</b>
            <span>{devices ? '当前设备' : '当前用户'}</span>
          </div>
          <button className="toolbar-button primary" onClick={refresh} disabled={isFetching}>
            <RefreshCw size={17} className={isFetching ? 'spinning' : ''} />
            {isFetching ? '刷新中' : '刷新状态'}
          </button>
          {devices && (
            <>
              <span className="refresh-note">
                <span className="filter-dot" />
                {pageOnly ? '筛选与排序仅限本页' : '刷新后更新列表'}
              </span>
              <div className="filter-list">
                {filterOptions.map((filter) => (
                  <button
                    key={filter.id}
                    className={`filter-chip ${(filter.id === 'all' ? !filters.length && !date : filters.includes(filter.id)) ? 'active' : ''}`}
                    aria-pressed={filter.id === 'all' ? !filters.length && !date : filters.includes(filter.id)}
                    onClick={() => toggleFilter(filter.id)}
                  >
                    <span className="filter-dot" />
                    {filter.label}
                  </button>
                ))}
              </div>
              <label className="date-filter">
                <CalendarDays size={18} />
                <input
                  aria-label="按安装日期筛选"
                  type="date"
                  value={date}
                  onChange={(e) => {
                    setDate(e.target.value);
                    setFilters((prev) => prev.filter((id) => id !== 'today' && id !== 'yesterday'));
                  }}
                />
              </label>
              <button
                className={`filter-chip ${showPreview ? 'active' : ''}`}
                aria-pressed={showPreview}
                onClick={() => setPreview((v) => !v)}
              >
                <Smartphone size={16} />
                显示虚拟设备
              </button>
              {(query || filters.length > 0 || date) && (
                <button className="icon-button" onClick={resetFilters} aria-label="重置筛选">
                  <X size={16} />
                </button>
              )}
            </>
          )}
        </section>

        {message && (
          <div className="connection-banner" role="alert">
            {message}
          </div>
        )}
        <section className="table-panel">
          <div className="table-scroll" key={path + page} tabIndex={0} aria-busy={!current}>
            <table
              className={devices ? 'device-table' : 'device-table user-table'}
              aria-label={devices ? '设备列表' : '用户列表'}
            >
              <thead>
                <tr>
                  {columns.map((label) => {
                    const active = devices && sort.key === label;
                    return (
                      <th
                        key={label}
                        scope="col"
                        aria-sort={active ? (sort.descending ? 'descending' : 'ascending') : undefined}
                      >
                        {devices && sortKeys[label] ? (
                          <button
                            className="sort-button"
                            aria-pressed={active}
                            onClick={() =>
                              setSort((old) => ({
                                key: label,
                                descending: old.key === label ? !old.descending : false,
                              }))
                            }
                          >
                            {label}
                            {active ? sort.descending ? <ArrowDown /> : <ArrowUp /> : <ArrowDownUp />}
                          </button>
                        ) : (
                          label
                        )}
                      </th>
                    );
                  })}
                </tr>
              </thead>
              <tbody>
                {list.map((d) =>
                  devices ? (
                    <DeviceRow key={d.preview ? 'preview' : 'id:' + d.id} device={d} open={setDetail} />
                  ) : (
                    <UserRow key={d.id} user={d} />
                  ),
                )}
              </tbody>
            </table>
          </div>
          {!list.length && (
            <div className="empty-state">
              <span className="empty-icon">{devices ? <Smartphone size={30} /> : <Users size={30} />}</span>
              {!current ? (
                '正在加载…'
              ) : current.error ? (
                <div role="alert">
                  列表暂时无法加载。
                  <button className="toolbar-button" onClick={refresh}>
                    重试
                  </button>
                </div>
              ) : query.trim() || filters.length || date ? (
                <>
                  <p className="empty-title">没有匹配的记录</p>
                  <div className="empty-actions">
                    <button className="toolbar-button" onClick={resetFilters}>
                      重置筛选
                    </button>
                  </div>
                </>
              ) : devices ? (
                '暂无设备'
              ) : (
                '暂无用户'
              )}
            </div>
          )}
        </section>

        <footer className="table-footer">
          <span className="local-note">
            <span className="filter-dot" />
            {list.some((d) => d.preview)
              ? '含 1 台虚拟设备，仅供预览'
              : pageOnly
                ? '筛选范围：本页'
                : '已按账号权限显示'}
          </span>
          <div className="pagination">
            <span>
              {pageOnly ? '本页' : '共'} {loaded ? totalVisible : '—'} {devices ? '台' : '人'}
            </span>
            <button
              className="page-button"
              aria-label="上一页"
              disabled={!loaded || page <= 1}
              onClick={() => setHistory((h) => h.slice(0, -1))}
            >
              <ChevronLeft size={16} />
            </button>
            <span className="page-button active" aria-current="page" aria-label={`第 ${page} 页`}>
              {page}
            </span>
            <button
              className="page-button"
              aria-label="下一页"
              disabled={!loaded || !next}
              onClick={() => setHistory((h) => [...h, devices ? next : null])}
            >
              <ChevronRight size={16} />
            </button>
            <select
              aria-label="每页条数"
              value={size}
              onChange={(e) => {
                setSize(Number(e.target.value));
                setHistory([]);
              }}
            >
              <option value={20}>20 条 / 页</option>
              <option value={50}>50 条 / 页</option>
              <option value={100}>100 条 / 页</option>
            </select>
          </div>
        </footer>
      </div>
      {detail && <Detail device={detail} close={() => setDetail(null)} />}
    </div>
  );
}
