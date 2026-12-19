import { Button, Input, Tooltip } from 'antd';
import { useState } from 'react';

/** Remote-control keys shared by both windows. Every key is inert until the channel exists. */
const KEYS = [
  { id: 'back', label: '返回', glyph: '◀' },
  { id: 'home', label: '桌面', glyph: '●' },
  { id: 'recent', label: '最近任务', glyph: '▪' },
  { id: 'lock', label: '锁屏', glyph: '🔒' },
  { id: 'wake', label: '点亮屏幕', glyph: '💡' },
  { id: 'mute', label: '静音', glyph: '🔕' },
  { id: 'ring', label: '响铃', glyph: '🔔' },
] as const;

const UNAVAILABLE = '通道未接入，点击不会发送任何指令';

export type WindowKeyId = typeof KEYS[number]['id'];

export function WindowControlRow({ label, only }: { label: string; only?: readonly WindowKeyId[] }) {
  const keys = only ? KEYS.filter(key => only.includes(key.id)) : KEYS;
  return <div className="device-window-keys" role="group" aria-label={label}>
    {keys.map(key => <Tooltip key={key.id} title={UNAVAILABLE}>
      <button type="button" className="device-window-key" data-window-key={key.id} aria-label={`${key.label}（未接入）`} aria-disabled="true" disabled>
        <span aria-hidden="true">{key.glyph}</span>
      </button>
    </Tooltip>)}
  </div>;
}

export function WindowSendBox({ placeholder, label }: { placeholder: string; label: string }) {
  const [text, setText] = useState('');
  return <div className="device-window-send" role="group" aria-label={label}>
    <Input
      aria-label={`${label}文本`}
      placeholder={placeholder}
      value={text}
      maxLength={200}
      onChange={event => setText(event.target.value)}
    />
    <Tooltip title="输入通道未接入，发送不会到达设备">
      <Button type="primary" disabled>发送</Button>
    </Tooltip>
  </div>;
}
