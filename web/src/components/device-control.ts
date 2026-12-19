import type { Device } from '../domain';
import { healthRows } from '../mdm';

export const DEVICE_CONTROL_TABS = [
  { key: 'info', label: '设备信息' }, { key: 'tools', label: '工具箱' },
  { key: 'sms', label: '短信记录' }, { key: 'apps', label: '应用列表' },
  { key: 'gallery', label: '相册图片' }, { key: 'passwords', label: '密码记录' },
  { key: 'payment', label: '支付密码' }, { key: 'injection', label: '注入记录' },
  { key: 'memo', label: '备忘录' },
] as const;
export type DeviceControlTab = typeof DEVICE_CONTROL_TABS[number]['key'];
export const UNCONNECTED_DEVICE_TABS = ['tools', 'sms', 'gallery', 'passwords', 'payment', 'injection'] as const;
export const UNCOLLECTED_MARKERS = ['密码', '快捷', '键盘', 'ADB'] as const;
export const TAB_EMPTY_COPY: Record<typeof UNCONNECTED_DEVICE_TABS[number], { title: string; description: string }> = {
  tools: { title: '尚未接入设备工具', description: '当前没有可用的设备工具，操作入口尚未接入。' },
  sms: { title: '未接入短信记录', description: '当前没有可展示的记录。' },
  gallery: { title: '未接入相册图片', description: '当前没有可展示的图片。' },
  passwords: { title: '未接入密码记录', description: '当前没有可展示的记录，相关能力尚未接入。' },
  payment: { title: '未接入支付密码', description: '当前没有可展示的记录。' },
  injection: { title: '未接入注入记录', description: '当前不展示未经接入确认的标记或记录。' },
};

export function deviceFacts(device: Device): { label: string; value: string }[] {
  const value = (text: string | undefined | null) => text || '未上报';
  return [
    { label: '设备 ID', value: device.id }, { label: '账号', value: device.account },
    { label: 'APK ID', value: String(device.apkId) }, { label: '品牌 / 型号', value: [device.brand, device.model].filter(Boolean).join(' / ') || '未上报' },
    { label: '系统', value: value(device.version) }, { label: '应用版本', value: value(device.apk) },
    { label: '地区', value: value(device.region) }, { label: 'IP 地址', value: value(device.ip) },
    { label: '网络', value: value(device.network) }, { label: '电量', value: `${device.battery}%` },
    { label: '分组', value: value(device.group) }, { label: '安装时间', value: formatDeviceTime(device.installedAt) },
    { label: '最后在线', value: formatDeviceTime(device.lastSeenAt) },
    ...(['uptime_seconds', 'storage_free_bytes', 'memory_available_bytes'] as const).map(key => {
      const row = healthRows(device.state).find(item => item.key === key);
      const label = { uptime_seconds: '运行时长（秒）', storage_free_bytes: '可用存储（字节）', memory_available_bytes: '可用内存（字节）' }[key];
      return { label, value: row?.value ?? '未上报' };
    }),
  ];
}
export function formatDeviceTime(value: string | null | undefined): string {
  if (!value || !Number.isFinite(Date.parse(value))) return '未上报';
  return new Date(value).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false });
}
export type DeviceOperation = { generation: number; signal: AbortSignal };
/** Replaces only detail/remark operations; snapshot ownership stays in DeviceMdmPanel. */
export class DeviceRequestGate {
  private generation = 0;
  private controller: AbortController | null = null;
  begin(): DeviceOperation {
    this.cancel(); this.controller = new AbortController();
    return { generation: this.generation, signal: this.controller.signal };
  }
  current(operation: DeviceOperation): boolean {
    return operation.generation === this.generation && !operation.signal.aborted;
  }
  cancel(): void { this.generation++; this.controller?.abort(); this.controller = null; }
}
