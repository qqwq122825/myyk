import { Minus, Plus } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import FloatingPanel from './FloatingPanel';
import { WindowControlRow, WindowSendBox } from './DeviceWindowControls';
import { clampReaderFont, clampReaderWidth, READER_WIDTH_RANGE, stepReaderFont, stepReaderWidth } from './device-floating';

type Props = { scope: string; deviceId: string; onClose: () => void };

/** Font, raw mode, and width are local preview settings; no device commands are issued. */
export default function DeviceReaderWindow({ scope, deviceId, onClose }: Props) {
  const [font, setFont] = useState(16);
  const [width, setWidth] = useState(300);
  const [raw, setRaw] = useState(false);
  const drag = useRef<{ x: number; width: number } | null>(null);
  const size = useMemo(() => ({ width: clampReaderWidth(width), height: 826 }), [width]);
  const serial = (deviceId.match(/\d+/g)?.join('') || '0000').slice(-4).padStart(4, '0');

  return <FloatingPanel
    id="reader"
    title="阅读器"
    icon={<span className="device-window-dot" aria-hidden="true"/>}
    headerContent={<>
      <span className="device-window-status">#{serial}</span>
      <div className="device-window-font-tools" role="group" aria-label="阅读显示设置">
        <button type="button" className={`device-window-toggle ${raw ? 'is-active' : ''}`} aria-pressed={raw} onClick={() => setRaw(value => !value)}>原文</button>
        <button type="button" className="device-window-step" aria-label="缩小字号" onClick={() => setFont(value => stepReaderFont(value, -1))}>A-</button>
        <span className="device-window-readout" aria-live="polite">{Math.round((clampReaderFont(font) / 16) * 100)}%</span>
        <button type="button" className="device-window-step" aria-label="放大字号" onClick={() => setFont(value => stepReaderFont(value, 1))}>A+</button>
      </div>
    </>}
    scope={scope}
    size={size}
    initial={{ x: 346, y: 54 }}
    onClose={onClose}
    placement="right"
    testId="floating-reader"
  >
    <div className="device-window-width-tools" role="group" aria-label="阅读宽度">
      <button type="button" className="device-window-step" aria-label="缩小阅读宽度" onClick={() => setWidth(value => stepReaderWidth(value, -1))}><Minus size={12}/></button>
      <span className="device-window-readout" aria-live="polite">屏幕 {size.width}px</span>
      <button type="button" className="device-window-step" aria-label="放大阅读宽度" onClick={() => setWidth(value => stepReaderWidth(value, 1))}><Plus size={12}/></button>
    </div>
    <div className="device-window-stage" data-unconnected-floating="reader">
      <div className={`device-window-text ${raw ? 'is-raw' : ''}`} style={{ fontSize: clampReaderFont(font) }}>
        <strong className="device-window-sr-only">未接入页面文本</strong>
      </div>
    </div>
    <WindowControlRow label="阅读器控制"/>
    <WindowSendBox label="阅读器" placeholder="输入或粘贴文本…"/>
    <div
      className="device-window-resize"
      role="slider"
      tabIndex={0}
      aria-label="调整阅读器宽度"
      aria-valuemin={READER_WIDTH_RANGE.min}
      aria-valuemax={READER_WIDTH_RANGE.max}
      aria-valuenow={size.width}
      aria-valuetext={`${size.width} 像素`}
      onPointerDown={event => {
        if (event.button !== 0) return;
        drag.current = { x: event.clientX, width: size.width };
        event.currentTarget.setPointerCapture(event.pointerId);
      }}
      onPointerMove={event => {
        if (!drag.current || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
        setWidth(clampReaderWidth(drag.current.width + event.clientX - drag.current.x));
      }}
      onLostPointerCapture={() => { drag.current = null; }}
      onKeyDown={event => {
        if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
        event.preventDefault();
        if (event.key === 'Home') setWidth(READER_WIDTH_RANGE.min);
        else if (event.key === 'End') setWidth(READER_WIDTH_RANGE.max);
        else setWidth(value => stepReaderWidth(value, event.key === 'ArrowLeft' ? -1 : 1));
      }}
    />
  </FloatingPanel>;
}
