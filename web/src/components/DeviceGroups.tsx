import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { CSSProperties, KeyboardEvent, PointerEvent as ReactPointerEvent } from 'react';
import { Input, Modal } from 'antd';
import { Check, Folder, GripVertical, Plus, X } from 'lucide-react';
import type { Device } from '../domain';
import { clampFloatingPosition } from './floating-position';
import type { Point } from './floating-position';
export { clampFloatingPosition } from './floating-position';
export type { Point, Size } from './floating-position';
import './device-groups.css';

export type DeviceGroupsProps = {
  storageScope?: string;
  devices: Device[];
  groupCounts?: Record<string, number>;
  selectedIds: string[];
  activeGroup: string;
  onActiveGroupChange: (name: string) => void;
  onMoveDevices: (group: string) => void;
};

const STORAGE_KEY = 'device-console-custom-groups-v1';
const BUILTIN_GROUPS = [
  { name: '待代', color: '#5c7df7' },
  { name: '已打', color: '#f5a348' },
  { name: '打废', color: '#4bbc88' },
  { name: '常查', color: '#ed6c7a' },
];
const EXTRA_COLORS = ['#9477dd', '#52a6bc', '#bd8b63', '#7b94bb'];

function readCustomGroups(key: string): string[] {
  try {
    if (typeof window === 'undefined') return [];
    const saved: unknown = JSON.parse(window.localStorage.getItem(key) || '[]');
    if (!Array.isArray(saved)) return [];
    return [...new Set(saved.filter((item): item is string => typeof item === 'string')
      .map(item => item.trim()).filter(item => item.length > 0 && item.length <= 20 && item !== '全部'))];
  } catch { return []; }
}

/** Pointer capture keeps dragging stable when a pointer leaves the handle. */
function useFloatingDrag<T extends HTMLElement>(active: boolean, ignoreInteractive: boolean) {
  const elementRef = useRef<T | null>(null);
  const drag = useRef<{ pointerId: number; start: Point; origin: Point; moved: boolean; target: HTMLElement } | null>(null);
  const suppressClickUntil = useRef(0);
  const [position, setPosition] = useState<Point | null>(null);
  const [dragging, setDragging] = useState(false);
  const constrain = (point: Point) => {
    const node = elementRef.current;
    if (!node) return point;
    return clampFloatingPosition(point, node.getBoundingClientRect(), { width: window.innerWidth, height: window.innerHeight });
  };

  useEffect(() => {
    if (!active || !elementRef.current) return;
    const node = elementRef.current;
    const reclamp = () => {
      const bounds = node.getBoundingClientRect();
      setPosition(old => clampFloatingPosition(old ?? { x: bounds.left, y: bounds.top }, bounds,
        { width: window.innerWidth, height: window.innerHeight }));
    };
    reclamp();
    window.addEventListener('resize', reclamp);
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(reclamp);
    observer?.observe(node);
    return () => { window.removeEventListener('resize', reclamp); observer?.disconnect(); };
  }, [active]);

  const onPointerDown = (event: ReactPointerEvent<HTMLElement>) => {
    if (!event.isPrimary || event.button !== 0 || drag.current) return;
    const target = event.target as Element;
    if (ignoreInteractive && target.closest('button, input, select, textarea, a, [role="button"]')) return;
    const bounds = elementRef.current?.getBoundingClientRect();
    if (!bounds) return;
    const origin = constrain({ x: bounds.left, y: bounds.top });
    setPosition(origin);
    drag.current = { pointerId: event.pointerId, start: { x: event.clientX, y: event.clientY }, origin, moved: false, target: event.currentTarget };
    event.currentTarget.setPointerCapture(event.pointerId);
  };
  const onPointerMove = (event: ReactPointerEvent<HTMLElement>) => {
    const state = drag.current;
    if (!state || state.pointerId !== event.pointerId) return;
    const dx = event.clientX - state.start.x;
    const dy = event.clientY - state.start.y;
    if (!state.moved && Math.hypot(dx, dy) <= 5) return;
    state.moved = true;
    setDragging(true);
    setPosition(constrain({ x: state.origin.x + dx, y: state.origin.y + dy }));
    event.preventDefault();
  };
  const finishPointer = (event: ReactPointerEvent<HTMLElement>) => {
    const state = drag.current;
    if (!state || state.pointerId !== event.pointerId) return;
    drag.current = null;
    if (state.moved) suppressClickUntil.current = Date.now() + 350;
    setDragging(false);
    if (state.target.hasPointerCapture(event.pointerId)) state.target.releasePointerCapture(event.pointerId);
  };
  const blockDraggedClick = () => {
    if (Date.now() > suppressClickUntil.current) return false;
    suppressClickUntil.current = 0;
    return true;
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (!event.altKey || !['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)) return;
    const bounds = elementRef.current?.getBoundingClientRect();
    if (!bounds) return;
    event.preventDefault();
    const step = event.shiftKey ? 32 : 16;
    const delta: Record<string, Point> = { ArrowLeft: { x: -step, y: 0 }, ArrowRight: { x: step, y: 0 }, ArrowUp: { x: 0, y: -step }, ArrowDown: { x: 0, y: step } };
    const offset = delta[event.key];
    setPosition(constrain({ x: bounds.left + offset.x, y: bounds.top + offset.y }));
  };
  const style: CSSProperties | undefined = position ? { left: position.x, top: position.y, right: 'auto', bottom: 'auto' } : undefined;
  return { elementRef, dragging, style, blockDraggedClick, handlers: { onPointerDown, onPointerMove, onPointerUp: finishPointer, onPointerCancel: finishPointer, onLostPointerCapture: finishPointer, onKeyDown } };
}

export default function DeviceGroups({ storageScope, devices, groupCounts, selectedIds, activeGroup, onActiveGroupChange, onMoveDevices }: DeviceGroupsProps) {
  const storageKey = storageScope ? `${STORAGE_KEY}:${storageScope}` : STORAGE_KEY;
  const [open, setOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [customGroups, setCustomGroups] = useState(() => readCustomGroups(storageKey));
  const [newName, setNewName] = useState('');
  const [error, setError] = useState('');
  const panelId = useId();
  const titleId = useId();
  const helpId = useId();
  const panel = useFloatingDrag<HTMLElement>(open, true);
  const launcher = useFloatingDrag<HTMLButtonElement>(!open, false);
  const groups = useMemo(() => {
    const known = new Set(BUILTIN_GROUPS.map(group => group.name));
    const extras = [...customGroups, ...(groupCounts ? Object.keys(groupCounts) : devices.map(device => device.group.trim()).filter(Boolean))]
      .filter(name => name !== '全部' && !known.has(name) && !!known.add(name));
    return [...BUILTIN_GROUPS, ...extras.map((name, index) => ({ name, color: EXTRA_COLORS[index % EXTRA_COLORS.length] }))];
  }, [customGroups, devices, groupCounts]);
  const counts = useMemo(() => groupCounts ? new Map(Object.entries(groupCounts)) : devices.reduce((result, device) => {
    const name = device.group.trim(); result.set(name, (result.get(name) || 0) + 1); return result;
  }, new Map<string, number>()), [devices, groupCounts]);

  useEffect(() => {
    try { window.localStorage.setItem(storageKey, JSON.stringify(customGroups)); } catch { /* Local storage is optional. */ }
  }, [customGroups, storageKey]);

  const openCreate = () => { setNewName(''); setError(''); setCreateOpen(true); };
  const createGroup = () => {
    const name = newName.trim();
    if (!name) { setError('请输入分组名称'); return; }
    if (name.length > 20) { setError('分组名称最多 20 个字符'); return; }
    if (name === '全部' || groups.some(group => group.name.toLocaleLowerCase() === name.toLocaleLowerCase())) {
      setError('分组名称已存在，请换一个名称'); return;
    }
    setCustomGroups(old => [...old, name]); setCreateOpen(false); setNewName(''); setError('');
  };

  return <>
    <span id={helpId} className="device-groups-sr-only">拖拽可移动位置，也可以聚焦后按住 Alt 配合方向键移动，按住 Shift 可加速。</span>
    {!open && <button ref={launcher.elementRef} className={`device-groups-launcher${launcher.dragging ? ' is-dragging' : ''}`} style={launcher.style}
      {...launcher.handlers} data-group-launcher aria-label="打开设备分组，可拖拽移动" aria-expanded={false} aria-controls={panelId} aria-describedby={helpId}
      onClick={event => { if (launcher.blockDraggedClick()) { event.preventDefault(); return; } setOpen(true); }} title="设备分组 · 可拖拽移动"><Folder size={23} fill="currentColor" strokeWidth={1.5}/></button>}
    {open && <section ref={panel.elementRef} id={panelId} className={`device-groups-panel${panel.dragging ? ' is-dragging' : ''}`} style={panel.style}
      role="region" aria-labelledby={titleId} data-device-groups-panel>
      <header className="device-groups-header" tabIndex={0} aria-label="移动设备分组面板" aria-describedby={helpId} data-group-drag-handle {...panel.handlers}
        onClickCapture={event => { if (panel.blockDraggedClick()) { event.preventDefault(); event.stopPropagation(); } }}>
        <GripVertical size={18} className="device-groups-grip" aria-hidden="true"/>
        <div className="device-groups-heading"><h2 id={titleId}>设备分组</h2><p>当前 · <span>{activeGroup || '全部'}</span></p></div>
        <button className="device-groups-icon-button" aria-label="新建设备分组" title="新建分组" onClick={openCreate}><Plus size={18}/></button>
        <button className="device-groups-icon-button" aria-label="关闭设备分组" title="收起分组面板" onClick={() => setOpen(false)}><X size={18}/></button>
      </header>
      <div className="device-groups-list" aria-label="设备分组列表">
        <button className={`device-groups-item device-groups-all${activeGroup === '全部' || !activeGroup ? ' is-active' : ''}`} aria-pressed={activeGroup === '全部' || !activeGroup}
          onClick={() => onActiveGroupChange('全部')}><span className="device-groups-dot" style={{ backgroundColor: '#7182ec' }}/><span className="device-groups-name">全部</span><span className="device-groups-count">{groupCounts ? Object.values(groupCounts).reduce((a,b) => a+b, 0) : devices.length}</span>{(activeGroup === '全部' || !activeGroup) && <Check size={15} aria-hidden="true"/>}</button>
        {groups.map(group => <button key={group.name} className={`device-groups-item${activeGroup === group.name ? ' is-active' : ''}${selectedIds.length ? ' can-transfer' : ''}`}
          aria-label={selectedIds.length ? `将选中的 ${selectedIds.length} 台设备移入${group.name}` : `查看${group.name}分组，${counts.get(group.name) || 0}台设备`}
          aria-pressed={activeGroup === group.name} onClick={() => selectedIds.length ? onMoveDevices(group.name) : onActiveGroupChange(group.name)}>
          <span className="device-groups-dot" style={{ backgroundColor: group.color }}/><span className="device-groups-name">{group.name}</span><span className="device-groups-count">{counts.get(group.name) || 0}</span>{activeGroup === group.name && <Check size={15} aria-hidden="true"/>}
        </button>)}
      </div>
      <footer className="device-groups-footer"><p aria-live="polite">{selectedIds.length ? <>已勾选 <strong>{selectedIds.length}</strong> 台设备，点击分组即可转移</> : '提示：勾选设备可快捷转移'}</p><button className="device-groups-create" onClick={openCreate}><Plus size={16}/>新建分组</button></footer>
    </section>}
    <Modal title="新建设备分组" open={createOpen} onCancel={() => setCreateOpen(false)} okText="创建分组" cancelText="取消" onOk={createGroup} width={400} destroyOnHidden>
      <label className="device-groups-input-label" htmlFor={`${panelId}-name`}>分组名称</label><Input id={`${panelId}-name`} value={newName} maxLength={20} showCount placeholder="请输入分组名称，最多 20 个字符" autoFocus status={error ? 'error' : undefined}
        aria-invalid={!!error} aria-describedby={error ? `${panelId}-error` : undefined} onChange={event => { setNewName(event.target.value); setError(''); }} onPressEnter={createGroup}/>
      {error && <p className="device-groups-error" id={`${panelId}-error`} role="alert">{error}</p>}<p className="device-groups-modal-note">新分组仅保存在当前浏览器，不会连接设备服务。</p>
    </Modal>
  </>;
}
