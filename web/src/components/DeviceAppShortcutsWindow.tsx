import { Grid2X2, RotateCw } from 'lucide-react';
import FloatingPanel from './FloatingPanel';
import './device-app-shortcuts.css';

type Props = { scope: string; onClose: () => void };

type PreviewApp = {
  name: string;
  badge: string;
  detail?: { time: string; category: string; note: string };
};

const PREVIEW_APPS: readonly PreviewApp[] = [
  { name: '文件管理', badge: 'F', detail: { time: '10:28', category: '工具', note: '本地文件浏览' } },
  { name: '日历', badge: 'C', detail: { time: '10:32', category: '效率', note: '查看日程概览' } },
  { name: '计算器', badge: 'K', detail: { time: '10:36', category: '工具', note: '基础计算' } },
  { name: '时钟', badge: 'T' },
  { name: '相册', badge: 'P' },
  { name: '记事本', badge: 'N' },
  { name: '天气', badge: 'W' },
  { name: '设置', badge: 'S' },
];

const READY_COUNT = PREVIEW_APPS.filter(app => app.detail).length;
const SHORTCUT_SIZE = { width: 340, height: 612 };

export default function DeviceAppShortcutsWindow({ scope, onClose }: Props) {
  return <FloatingPanel
    id="app-shortcuts"
    title="应用快捷"
    icon={<Grid2X2 size={14} aria-hidden="true"/>}
    headerContent={<>
      <span className="device-shortcuts-count">已就绪 {READY_COUNT}/{PREVIEW_APPS.length}</span>
      <button className="device-shortcuts-refresh" type="button" disabled aria-label="刷新（仅界面预览）"><RotateCw size={13}/></button>
    </>}
    scope={scope}
    size={SHORTCUT_SIZE}
    initial={{ x: 672, y: 70 }}
    onClose={onClose}
  >
    <ul className="device-shortcuts-list" tabIndex={0} aria-label="应用快捷示例">
      {PREVIEW_APPS.map(({ name, badge, detail }) => (
        <li key={name} className={`device-shortcuts-card${detail ? ' is-ready' : ''}`}>
          <div className="device-shortcuts-row">
            <span className="device-shortcuts-avatar" aria-hidden="true">{badge}</span>
            <div className="device-shortcuts-label">
              <strong>{name}</strong>
              <div className="device-shortcuts-meta">
                <span className="device-shortcuts-status">{detail ? '已就绪' : '待配置'}</span>
                {detail && <span>{detail.time}</span>}
              </div>
            </div>
            <div className="device-shortcuts-actions" role="group" aria-label={`${name}操作（仅界面预览）`}>
              <button type="button" disabled>跳过</button>
              <button type="button" disabled>打开</button>
              <button type="button" disabled>重试</button>
            </div>
          </div>
          {detail && <div className="device-shortcuts-detail">
            <strong>应用详情</strong>
            <dl>
              <div><dt>分类</dt><dd>{detail.category}</dd></div>
              <div><dt>用途</dt><dd>{detail.note}</dd></div>
            </dl>
          </div>}
        </li>
      ))}
    </ul>
    <footer className="device-shortcuts-footer">界面预览 · 示例数据 · 不会操作设备</footer>
  </FloatingPanel>;
}
