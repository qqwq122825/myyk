import { useMemo, useState } from 'react';
import { Button, Empty, Form, Input, InputNumber, Modal, Select, Switch, Tooltip, message } from 'antd';
import { ArrowDown, ArrowDownUp, CalendarDays, ChevronRight, Clock3, Download, Info, KeyRound, Pencil, Plus, RefreshCw, Search, Send, Server, ShieldCheck, Smartphone, CircleOff, UserRound, Users } from 'lucide-react';
import { canManageUser, filterUsers, userCSV, userStats } from '../users';
import { apiRequest } from '../api';
import type { UserFormValues, UserRecord, UserRole } from '../users';
import './users-page.css';

const ROLE_LABELS: Record<UserRole, string> = { superadmin: '超级管理员', admin: '普通管理员', user: '普通用户' };
const VALIDITY_OPTIONS = [3, 7, 15, 30, 90, 180, 365, null];
const DAY = 86_400_000;
type SortKey = 'username' | 'expiresAt' | 'deviceCount' | 'createdAt';
const SORTABLE_COLUMNS: Record<string, SortKey> = { 用户名: 'username', 有效期: 'expiresAt', 设备: 'deviceCount', 创建时间: 'createdAt' };
const isProtected = (user: UserRecord) => user.id === 'admin' || user.username === 'admin';
type UserApiFormValues = Omit<UserFormValues, 'apkId'>;

function displayTime(value: string | null, dateOnly = false) {
  if (!value) return '永久有效';
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return '—';
  return date.toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    ...(dateOnly ? {} : { hour: '2-digit', minute: '2-digit', hour12: false }) });
}

export type UsersPageProps = {
  users: UserRecord[];
  actor: UserRecord;
  onUsersRefresh: () => Promise<void>;
};

export default function UsersPage({ users, actor, onUsersRefresh }: UsersPageProps) {
  const [query, setQuery] = useState('');
  const [editing, setEditing] = useState<UserRecord | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [formActorId, setFormActorId] = useState(actor.id);
  const [refreshing, setRefreshing] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [enabledDraft, setEnabledDraft] = useState(true);
  const [saving, setSaving] = useState(false);
  const [initialValidity, setInitialValidity] = useState<number | null>(365);
  const [formSeed, setFormSeed] = useState<UserApiFormValues>({ username: '', password: '', role: 'user', validityDays: 365, userQuota: 5, parentId: actor.id });
  const [sort, setSort] = useState<{ key: SortKey; descending: boolean }>({ key: 'createdAt', descending: false });
  const [toast, toastHolder] = message.useMessage();
  const [modal, modalHolder] = Modal.useModal();
  const [form] = Form.useForm<UserApiFormValues>();
  const watchedRole = Form.useWatch('role', form) as UserRole | undefined;
  const watchedValidity = Form.useWatch('validityDays', form) as number | null | undefined;
  const selectedRole = watchedRole ?? formSeed.role;
  const selectedValidity = watchedValidity === undefined ? formSeed.validityDays : watchedValidity;
  const protectedEditing = !!editing && isProtected(editing);
  const records = users; // The server returns only records visible to the authenticated actor.
  const visibleUsers = useMemo(() => {
    const filtered = filterUsers(records, query);
    const comparable = (user: UserRecord): string | number => sort.key === 'username' ? user.username : sort.key === 'deviceCount' ? user.deviceCount : user[sort.key] === null ? Number.POSITIVE_INFINITY : new Date(user[sort.key]!).getTime();
    return filtered.sort((a, b) => { const first = comparable(a); const second = comparable(b); const difference = typeof first === 'string' && typeof second === 'string' ? first.localeCompare(second, 'zh-CN', { numeric: true }) : first === second ? 0 : Number(first) < Number(second) ? -1 : 1; return sort.descending ? -difference : difference; });
  }, [records, query, sort]);
  const now = new Date().toISOString();
  const stats = userStats(records, now);
  const actorActive = actor.enabled && (actor.expiresAt === null || new Date(actor.expiresAt).getTime() > Date.now());
  const canCreate = actor.role !== 'user' && actorActive;
  const administrators = actor.role === 'admin' ? [actor] : records.filter(user => user.enabled && user.id !== editing?.id && (selectedRole === 'superadmin' ? false : selectedRole === 'admin' ? user.role === 'superadmin' : user.role !== 'user'));
  const roleOptions = actor.role === 'admin' ? [{ label: '普通用户', value: 'user' }] : [
    { label: '普通用户', value: 'user' }, { label: '普通管理员', value: 'admin' },
    ...(editing?.role === 'superadmin' ? [{ label: '超级管理员', value: 'superadmin' }] : []),
  ];

  const openAdd = () => {
    if (!canCreate) { toast.error('当前账号无权创建用户'); return; }
    setEditing(null); setEnabledDraft(true); setFormActorId(actor.id); setInitialValidity(365);
    setFormSeed({ username: '', password: '', role: 'user', validityDays: 365, userQuota: 5, parentId: actor.id });
    setFormOpen(true);
  };
  const openEdit = (user: UserRecord) => {
    if (!canManageUser(actor, user, users)) { toast.error('当前账号无权修改此用户'); return; }
    const days = user.expiresAt === null ? null : Math.max(1, Math.ceil((new Date(user.expiresAt).getTime() - Date.now()) / DAY));
    setEditing(user); setEnabledDraft(user.enabled); setFormActorId(actor.id); setInitialValidity(days);
    setFormSeed({ username: user.username, password: '', role: user.role, validityDays: days,
      userQuota: user.role === 'admin' ? user.userQuota : 0, parentId: user.parentId });
    setFormOpen(true);
  };
  const closeForm = () => { setFormOpen(false); form.resetFields(); setEditing(null); };
  const saveUser = async (submitted: UserApiFormValues) => {
    if (formActorId !== actor.id) { closeForm(); toast.error('登录账号已变化，请重新打开表单'); return; }
    if (saving) return;
    const effectiveRole = actor.role === 'admin' ? 'user' : submitted.role;
    const values = { username: submitted.username.trim(), role: effectiveRole,
      userQuota: effectiveRole === 'admin' ? submitted.userQuota : 0,
      parentId: actor.role === 'admin' ? actor.id : effectiveRole === 'superadmin' ? null : submitted.parentId || null };
    let committed = false;
    setSaving(true);
    try {
      if (editing) {
        const current = users.find(user => user.id === editing.id);
        if (!current || !canManageUser(actor, current, users)) throw new Error('当前账号无权修改此用户');
        const enabled = protectedEditing ? current.enabled : enabledDraft;
        const changes = {
          ...(values.username !== current.username ? { username: values.username } : {}),
          ...(values.role !== current.role ? { role: values.role } : {}),
          ...(values.userQuota !== current.userQuota ? { userQuota: values.userQuota } : {}),
          ...(values.parentId !== current.parentId ? { parentId: values.parentId } : {}),
          ...(enabled !== current.enabled ? { enabled } : {}),
          ...(submitted.validityDays !== initialValidity ? { validityDays: submitted.validityDays } : {}),
        };
        if (!Object.keys(changes).length) { toast.info('资料未变化，无需保存'); closeForm(); return; }
        await apiRequest<UserRecord>('/users/' + encodeURIComponent(current.id), { method: 'PATCH', body: changes });
        committed = true; closeForm(); toast.success('用户资料已保存到服务器');
      } else {
        if (!canCreate) throw new Error('当前账号无权创建用户');
        const record = await apiRequest<UserRecord>('/users', { method: 'POST', body: {
          ...values, validityDays: submitted.validityDays, password: submitted.password,
        } });
        committed = true; closeForm(); toast.success('用户已创建，服务器分配 APK ID ' + record.apkId);
      }
      await onUsersRefresh();
    } catch (error) {
      toast[committed ? 'warning' : 'error'](committed ? '服务器已保存，但列表刷新失败，请点击刷新重新读取。' : error instanceof Error ? error.message : '保存失败，请稍后重试。');
    } finally { form.resetFields(['password']); setSaving(false); }
  };
  const disableUser = (user: UserRecord) => {
    if (isProtected(user) || !canManageUser(actor, user, users)) { toast.error('当前账号无权停用此用户'); return; }
    if (!user.enabled) { toast.info('该用户已停用'); return; }
    modal.confirm({ title: '停用用户「' + user.username + '」？', content: '服务器将停用该账号并撤销其所有登录会话。保留用户资料、设备归属与已分配 APK ID，不进行物理删除。',
      okText: '确认停用', cancelText: '取消', okButtonProps: { danger: true }, onOk: async () => {
        let committed = false;
        try {
          await apiRequest<void>('/users/' + encodeURIComponent(user.id), { method: 'DELETE' });
          committed = true; toast.success('用户已停用，登录会话已撤销'); await onUsersRefresh();
        } catch (error) {
          if (committed) toast.warning('服务器已停用该用户，但列表刷新失败，请点击刷新重新读取。');
          else { toast.error(error instanceof Error ? error.message : '停用失败，请稍后重试。'); throw error; }
        }
      } });
  };
  const refreshUsers = async () => {
    setRefreshing(true);
    try { await onUsersRefresh(); toast.success('已从服务器刷新用户资料'); }
    catch (error) { toast.error(error instanceof Error ? error.message : '刷新失败，请检查服务连接。'); }
    finally { setRefreshing(false); }
  };
  const exportUsers = async () => {
    setExporting(true);
    try {
      const fresh = await apiRequest<UserRecord[]>('/users');
      const rows = filterUsers(fresh, query);
      const blob = new Blob([userCSV(rows, fresh)], { type: 'text/csv;charset=utf-8' });
      const url = URL.createObjectURL(blob); const link = document.createElement('a');
      link.href = url; link.download = '用户报表.csv'; link.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
      toast.success('已导出 ' + rows.length + ' 位用户的当前授权资料');
    } catch (error) { toast.error(error instanceof Error ? error.message : '导出失败，请检查服务连接。'); }
    finally { setExporting(false); }
  };

  const summary = [
    { key: 'total', label: '总用户', value: stats.total, icon: Users, tone: 'blue' },
    { key: 'admins', label: '普通管理员', value: stats.admins, icon: ShieldCheck, tone: 'violet' },
    { key: 'regularUsers', label: '普通用户', value: stats.regularUsers, icon: UserRound, tone: 'cyan' },
    { key: 'tgBound', label: 'TG 已绑', value: stats.tgBound, icon: Send, tone: 'green' },
    { key: 'expired', label: '已到期', value: stats.expired, icon: Clock3, tone: 'orange' },
    { key: 'devices', label: '总设备', value: stats.devices, icon: Smartphone, tone: 'indigo' },
  ];

  return <section className="users-page" data-users-page>{toastHolder}{modalHolder}
    <div className="users-page-inner">
      <div className="users-page-topline"><div className="users-breadcrumb"><Users size={15}/><span>用户管理</span><ChevronRight size={13}/><span>用户列表</span></div><span className="users-actor-badge" data-user-actor={actor.id}><UserRound size={13}/>{actor.username}<span>{ROLE_LABELS[actor.role]} · 服务器已验证</span></span></div>
      <p className="users-scope-notice">{actor.role === 'superadmin' ? '当前账号可管理全部用户。' : actor.role === 'admin' ? '仅本人及直属普通用户；只能管理直属普通用户。' : '仅本人资料，只读，不提供用户管理权限。'} 数据范围与写入权限由服务器校验。</p>
      <div className="users-summary-grid">{summary.map(item => <div className="users-summary-card" key={item.label} data-user-stat={item.key}>
        <div><span className="users-summary-label">{item.label}</span><strong>{item.value}</strong></div><span className={`users-summary-icon tone-${item.tone}`}><item.icon size={23} strokeWidth={1.7}/></span>
      </div>)}</div>
      <div className="users-table-card">
        <div className="users-toolbar"><Input className="users-search" aria-label="搜索用户" placeholder="搜索用户名 / 所属..." prefix={<Search size={17}/>} allowClear value={query} onChange={event => setQuery(event.target.value)}/>
          <Button className="users-refresh" icon={<RefreshCw size={16} className={refreshing ? 'spinning' : ''}/>} loading={refreshing} onClick={refreshUsers}>刷新</Button><span className="users-total">共 <b>{visibleUsers.length}</b> 用户</span>
          <div className="users-toolbar-actions"><Button icon={<Download size={16}/>} onClick={exportUsers} loading={exporting}>报表 CSV</Button><Tooltip title={!canCreate ? '当前账号无权创建用户' : 'APK ID 由服务器自动分配'}><span><Button type="primary" icon={<Plus size={16}/>} onClick={openAdd} disabled={!canCreate || saving}>添加用户</Button></span></Tooltip></div>
        </div>
        <div className="users-table-scroll"><table className="users-table"><colgroup><col style={{ width: 165 }}/><col style={{ width: 132 }}/><col style={{ width: 155 }}/><col style={{ width: 82 }}/><col style={{ width: 76 }}/><col style={{ width: 84 }}/><col style={{ width: 104 }}/><col style={{ width: 115 }}/><col style={{ width: 115 }}/><col style={{ width: 116 }}/><col style={{ width: 166 }}/><col style={{ width: 172 }}/></colgroup>
          <thead><tr>{['用户名', '角色', '有效期', 'TG', '设备', 'APK ID', '服务器', '许可证', '所属', '普通用户配额', '创建时间', '操作'].map(label => { const key = SORTABLE_COLUMNS[label]; return <th key={label} data-user-column={label} aria-sort={key && sort.key === key ? sort.descending ? 'descending' : 'ascending' : undefined}>{key ? <button className="users-sort-button" aria-label={`按${label}排序`} onClick={() => setSort(old => ({ key, descending: old.key === key ? !old.descending : false }))}>{label}{sort.key === key ? <ArrowDown size={12} style={{ transform: sort.descending ? undefined : 'rotate(180deg)' }}/> : <ArrowDownUp size={12}/>}</button> : label}</th>; })}</tr></thead>
          <tbody>{visibleUsers.map(user => {
            const expired = user.expiresAt !== null && new Date(user.expiresAt).getTime() <= Date.now();
            const parent = records.find(item => item.id === user.parentId);
            const ownedUsers = records.filter(item => item.parentId === user.id && item.role === 'user').length;
            const manageable = canManageUser(actor, user, users);
            return <tr key={user.id} data-user-row={user.id} data-user-apk-id={user.apkId} className={!user.enabled ? 'is-disabled' : ''}>
              <td><div className="users-name-cell"><span className={`users-avatar role-${user.role}`}>{user.username.slice(0, 1).toUpperCase()}</span><div><b>{user.username}</b><small>{user.id === actor.id ? '当前账号' : user.enabled ? '已启用' : '已停用'}</small></div></div></td>
              <td><span className={`users-role-badge role-${user.role}`}><ShieldCheck size={12}/>{ROLE_LABELS[user.role]}</span></td>
              <td>{user.expiresAt === null ? <span className="users-expiry perpetual">永久有效</span> : <div className={`users-expiry${expired ? ' is-expired' : ''}`}><span>{displayTime(user.expiresAt, true)}</span><small>{expired ? '已到期' : `剩余 ${Math.max(1, Math.ceil((new Date(user.expiresAt).getTime() - Date.now()) / DAY))} 天`}</small></div>}</td>
              <td><span className={`users-tg-badge${user.tgBound ? ' is-bound' : ''}`}>{user.tgBound ? '已绑定' : '未绑定'}</span></td>
              <td><span className="users-device-count">{user.deviceCount}</span></td><td><span className="users-apk-badge">{user.apkId}</span></td>
              <td><span className={`users-server${user.serverMode === 'dedicated' ? ' dedicated' : ''}`}><Server size={13}/>{user.serverMode === 'dedicated' ? '专用' : '共享'}</span></td>
              <td><span className="users-license" title={user.license || undefined}>{user.license || '未分配'}</span></td>
              <td><span className="users-parent">{parent?.username || '—'}</span></td><td>{user.role === 'admin' ? <span className="users-quota"><b>{ownedUsers}</b> / {user.userQuota}</span> : <span className="users-muted">—</span>}</td>
              <td className="users-created">{displayTime(user.createdAt)}</td>
              <td><div className="users-row-actions"><Tooltip title={manageable ? '编辑用户资料' : '当前账号无权编辑此用户'}><span><button className="users-action-button" aria-label={`编辑用户 ${user.username}`} disabled={!manageable || saving} onClick={() => openEdit(user)}><Pencil size={15}/></button></span></Tooltip><Tooltip title="TG 服务未连接后端"><span><button className="users-action-button" disabled aria-label={`绑定用户 ${user.username} 的 TG，未连接后端`}><Send size={15}/></button></span></Tooltip><Tooltip title="密码修改界面尚未提供"><span><button className="users-action-button" disabled aria-label={`修改用户 ${user.username} 密码，界面尚未提供`}><KeyRound size={15}/></button></span></Tooltip><Tooltip title={isProtected(user) ? '系统 admin 账号不可停用' : !manageable ? '当前账号无权停用此用户' : !user.enabled ? '该用户已停用' : '停用用户并撤销登录会话'}><span><button className="users-action-button danger" disabled={isProtected(user) || !manageable || !user.enabled || saving} aria-label={`停用用户 ${user.username}`} onClick={() => disableUser(user)}><CircleOff size={15}/></button></span></Tooltip></div></td>
            </tr>;
          })}{!visibleUsers.length && <tr><td colSpan={12} className="users-empty"><Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有找到符合条件的用户"/><Button onClick={() => setQuery('')}>清空搜索</Button></td></tr>}</tbody>
        </table></div>
        <div className="users-table-footer"><span>显示 {visibleUsers.length ? 1 : 0}–{visibleUsers.length} 条，共 {visibleUsers.length} 条</span><span className="users-page-index">1</span></div>
      </div>
      <div className="users-local-notice"><Info size={15}/><span>身份、数据范围与写入权限均由服务器验证。APK ID 由服务器唯一分配且不可修改；密码仅提交至服务器处理，前端不将密码写入本地存储。</span></div>
    </div>
    <Modal className="users-form-modal" title={editing ? '编辑用户' : '添加用户'} open={formOpen && formActorId === actor.id} width={540} centered afterOpenChange={open => { if (open) { form.resetFields(); form.setFieldsValue(formSeed); } }} onCancel={() => { if (!saving) closeForm(); }} onOk={() => form.submit()} confirmLoading={saving} cancelButtonProps={{ disabled: saving }} closable={!saving} maskClosable={!saving} okText={editing ? '保存修改' : '创建用户'} cancelText="取消" destroyOnHidden>
      <Form form={form} layout="vertical" autoComplete="off" preserve={false} disabled={saving} onFinish={saveUser} initialValues={formSeed}>
        <Form.Item label="用户名" name="username" normalize={(value: string) => value.trim()} rules={[{ required: true, whitespace: true, message: '请输入用户名' }, { min: 2, max: 32, message: '用户名须为 2–32 个字符' }, { pattern: /^[a-zA-Z0-9_.-]+$/, message: '用户名仅支持字母、数字、下划线、点和连字符' }, { validator: (_, value: string) => {
          const key = value?.trim().toLocaleLowerCase();
          return key && users.some(user => user.id !== editing?.id && user.username.toLocaleLowerCase() === key)
            ? Promise.reject(new Error('用户名已存在')) : Promise.resolve();
        } }]}><Input placeholder="请输入用户名" autoComplete="off" maxLength={32} disabled={protectedEditing}/></Form.Item>
        {!editing && <Form.Item label="密码" name="password" rules={[{ required: true, message: '请输入密码' }, { min: 8, max: 128, message: '密码长度须为 8–128 个字符' }]} extra="将提交至服务器设置登录密码；前端不持久保存。 "><Input.Password placeholder="请输入至少 8 位密码" autoComplete="new-password" maxLength={128}/></Form.Item>}
        <Form.Item label="角色" name="role" rules={[{ required: true }]}><Select aria-label="用户角色" disabled={protectedEditing || actor.role === 'admin'} options={roleOptions} onChange={(role: UserRole) => {
          if (role === 'superadmin') form.setFieldValue('parentId', null);
          else { const parentId = form.getFieldValue('parentId'); const parent = records.find(user => user.id === parentId); if (!parent || (role === 'admin' && parent.role !== 'superadmin')) form.setFieldValue('parentId', actor.id); }
        }}/></Form.Item>
        {selectedRole === 'admin' && <Form.Item label="最大普通用户数" name="userQuota" rules={[{ required: true, message: '请输入普通用户配额' }]} extra="该普通管理员可创建的普通用户数量上限。"><InputNumber min={0} max={100000} precision={0} controls style={{ width: '100%' }} aria-label="最大普通用户数"/></Form.Item>}
        <Form.Item label="有效期" required><div className="users-validity-presets">{VALIDITY_OPTIONS.map(days => <button type="button" key={days ?? 'permanent'} className={selectedValidity === days ? 'is-active' : ''} aria-pressed={selectedValidity === days} disabled={protectedEditing || saving} onClick={() => form.setFieldValue('validityDays', days)}>{days === null ? '永久' : `${days}天`}</button>)}</div><div className="users-validity-input"><CalendarDays size={16}/><Form.Item name="validityDays" noStyle rules={[{ validator: (_, value: number | null) => value === null || (Number.isInteger(value) && value > 0) ? Promise.resolve() : Promise.reject(new Error('请输入正整数天数，或选择永久')) }]}><InputNumber aria-label="有效期天数" min={1} max={36500} precision={0} disabled={selectedValidity === null || protectedEditing} placeholder="永久有效" addonAfter="天" style={{ width: '100%' }}/></Form.Item></div></Form.Item>
        <div className="users-form-pair"><Form.Item label="APK ID"><Input aria-label="用户 APK ID" value={editing ? String(editing.apkId) : '系统分配'} readOnly aria-readonly="true"/></Form.Item><Form.Item label="所属管理员" name="parentId"><Select aria-label="所属管理员" disabled={selectedRole === 'superadmin' || protectedEditing || actor.role === 'admin'} allowClear={actor.role === 'superadmin'} placeholder={selectedRole === 'superadmin' ? '无所属管理员' : '选择所属管理员'} options={administrators.map(user => ({ label: user.username, value: user.id }))}/></Form.Item></div>
        {editing && !protectedEditing && canManageUser(actor, editing, users) && <div className="users-enabled-setting"><span><b>账号状态</b><small>停用将阻止登录，并撤销该账号现有会话。</small></span><Switch aria-label={`启用用户 ${editing.username}`} checked={enabledDraft} onChange={setEnabledDraft}/></div>}
        {protectedEditing && <p className="users-protected-note"><ShieldCheck size={15}/>当前 admin 账号受保护：用户名、角色及 APK ID 1 固定。</p>}
        <p className="users-apk-note">{editing ? 'APK ID ' + editing.apkId + ' 已由服务器固定，不可修改。' : 'APK ID 将在创建成功时由服务器原子分配，不能手动指定。'}{actor.role === 'admin' ? ' 新用户将归属当前管理员。' : ''}</p>
        <div className="users-form-notice"><Info size={16}/><p>{editing ? '修改将保存到服务器，实际权限和配额以服务器校验为准。此处不会修改登录密码。' : '创建将提交真实账号资料与密码。请仅在 HTTPS 或本机连接下操作；前端不保存密码，服务器负责安全存储与权限校验。'}</p></div>
      </Form>
    </Modal>
  </section>;
}
