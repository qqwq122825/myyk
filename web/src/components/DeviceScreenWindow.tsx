import FloatingPanel from './FloatingPanel';
import { WindowControlRow, WindowSendBox } from './DeviceWindowControls';

type Props = { scope: string; deviceId: string; onClose: () => void };

/** The preview surface stays blank until a real frame source is connected. */
export default function DeviceScreenWindow({ scope, deviceId, onClose }: Props) {
  const serial = (deviceId.match(/\d+/g)?.join('') || '0000').slice(-4).padStart(4, '0');
  return <FloatingPanel
    id="screen"
    title="BM截图"
    icon={<span className="device-window-dot" aria-hidden="true"/>}
    headerContent={<span className="device-window-status">未接入 #{serial}</span>}
    scope={scope}
    size={{ width: 300, height: 223 }}
    initial={{ x: 32, y: 75 }}
    onClose={onClose}
    placement="left"
    testId="floating-screen"
  >
    <div className="device-window-stage device-window-stage-phone" data-unconnected-floating="screen">
      <strong className="device-window-sr-only">未接入画面</strong>
    </div>
    <WindowControlRow label="画面控制"/>
    <WindowSendBox label="画面" placeholder="输入文本…"/>
  </FloatingPanel>;
}
