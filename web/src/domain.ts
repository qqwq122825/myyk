import type { HealthState, SupportRequest } from './mdm';

/** Console records come from the server. Legacy fixtures below are test-only. */
export type Device = {
  id: string;
  ownerId: string;
  apkId: number;
  account: string;
  remark: string;
  memo: string;
  app: string;
  brand: string;
  model: string;
  version: string;
  apk: string;
  region: string;
  network: string;
  battery: number;
  online: boolean;
  screen: boolean;
  accessible: boolean;
  injected: boolean;
  important: boolean;
  followUp: boolean;
  installedAt: string;
  latency: number;
  group: string;
  ip: string;
  enrolled?: boolean;
  clientRevoked?: boolean;
  lastSeenAt?: string | null;
  state?: HealthState;
  support?: SupportRequest | null;
};

export type DeviceFilter =
  | 'online'
  | 'accessible'
  | 'today'
  | 'yesterday'
  | 'injected'
  | 'important'
  | 'followUp';

const TODAY = '2026-11-20';
const YESTERDAY = '2026-11-19';

export const DEMO_DEVICES: Device[] = [
  { id: 'D1001', account: 'demo-admin', remark: '前台测试机', memo: '仅供本地页面演示', app: '设备助手', brand: '小米', model: 'Xiaomi 14', version: 'Android 15', apk: '2.1.0', region: '上海', network: 'Wi-Fi', battery: 86, online: true, screen: true, accessible: true, injected: false, important: true, followUp: false, installedAt: '2026-11-20 09:12:00', latency: 24, group: '测试设备', ip: '192.0.2.11' },
  { id: 'D1002', account: 'demo-operator', remark: '仓库巡检', memo: '下次检查网络配置', app: '设备助手', brand: '华为', model: 'Mate 60', version: 'Android 12', apk: '2.1.0', region: '深圳', network: '5G', battery: 62, online: true, screen: false, accessible: true, injected: false, important: false, followUp: true, installedAt: '2026-11-20 10:35:00', latency: 48, group: '运维设备', ip: '192.0.2.12' },
  { id: 'D1003', account: 'demo-store', remark: '门店备用机', memo: '离线待检查', app: '设备助手', brand: 'OPPO', model: 'Find X7', version: 'Android 14', apk: '2.0.8', region: '杭州', network: 'Wi-Fi', battery: 35, online: false, screen: false, accessible: false, injected: false, important: false, followUp: true, installedAt: '2026-11-20 11:08:00', latency: 0, group: '门店设备', ip: '192.0.2.13' },
  { id: 'D1004', account: 'demo-quality', remark: '兼容性测试', memo: '模板状态为本地模拟标记', app: '设备助手', brand: '三星', model: 'Galaxy S24', version: 'Android 15', apk: '2.1.0', region: '北京', network: 'Wi-Fi', battery: 94, online: true, screen: true, accessible: true, injected: true, important: true, followUp: false, installedAt: '2026-11-19 08:45:00', latency: 31, group: '测试设备', ip: '198.51.100.21' },
  { id: 'D1005', account: 'demo-field', remark: '外勤终端', memo: '设备已关机', app: '设备助手', brand: 'vivo', model: 'X100', version: 'Android 14', apk: '2.0.8', region: '成都', network: '4G', battery: 12, online: false, screen: false, accessible: true, injected: false, important: false, followUp: true, installedAt: '2026-11-19 14:20:00', latency: 0, group: '运维设备', ip: '198.51.100.22' },
  { id: 'D1006', account: 'demo-display', remark: '展厅演示机', memo: '展示用模拟设备', app: '设备助手', brand: '荣耀', model: 'Magic6', version: 'Android 14', apk: '2.1.0', region: '广州', network: '5G', battery: 73, online: true, screen: true, accessible: false, injected: false, important: false, followUp: false, installedAt: '2026-11-19 16:50:00', latency: 56, group: '门店设备', ip: '198.51.100.23' },
  { id: 'D1007', account: 'demo-lab', remark: '实验室终端', memo: '旧版本回归测试', app: '设备助手', brand: '一加', model: 'OnePlus 12', version: 'Android 14', apk: '2.0.5', region: '武汉', network: 'Wi-Fi', battery: 49, online: true, screen: false, accessible: true, injected: true, important: true, followUp: false, installedAt: '2026-11-18 13:05:00', latency: 18, group: '测试设备', ip: '203.0.113.31' },
  { id: 'D1008', account: 'demo-spare', remark: '备用终端', memo: '待重新充电', app: '设备助手', brand: '联想', model: 'Tab P12', version: 'Android 13', apk: '2.0.5', region: '南京', network: 'Wi-Fi', battery: 8, online: false, screen: false, accessible: false, injected: false, important: false, followUp: false, installedAt: '2026-11-17 09:30:00', latency: 0, group: '未分组', ip: '203.0.113.32' },
].map(device => ({ ...device, ownerId: 'admin', apkId: 1 }));

/** Filters combine with AND; date uses the fixture's local YYYY-MM-DD date. */
export function filterDevices(
  devices: Device[],
  query: string,
  filters: DeviceFilter[],
  date: string,
): Device[] {
  const needle = query.trim().toLocaleLowerCase();
  const matchFilter: Record<DeviceFilter, (device: Device) => boolean> = {
    online: (device) => device.online,
    accessible: (device) => device.accessible,
    today: (device) => device.installedAt.slice(0, 10) === TODAY,
    yesterday: (device) => device.installedAt.slice(0, 10) === YESTERDAY,
    injected: (device) => device.injected,
    important: (device) => device.important,
    followUp: (device) => device.followUp,
  };
  return devices.filter((device) => {
    const searchable = [device.id, device.account, device.remark, device.ip, device.region, device.brand, device.model, device.group];
    return (!needle || searchable.some((value) => value.toLocaleLowerCase().includes(needle)))
      && (!date || device.installedAt.slice(0, 10) === date)
      && filters.every((filter) => matchFilter[filter](device));
  });
}

export function deviceStats(devices: Device[]) {
  const forDay = (day: string) => {
    const installed = devices.filter((device) => device.installedAt.slice(0, 10) === day);
    return {
      installed: installed.length,
      offline: installed.filter((device) => !device.online).length,
      accessible: installed.filter((device) => device.accessible).length,
    };
  };
  return {
    online: devices.filter((device) => device.online).length,
    total: devices.length,
    today: forDay(TODAY),
    yesterday: forDay(YESTERDAY),
  };
}

/** Quote every CSV cell and neutralize spreadsheet formula prefixes. */
export function safeCSV(devices: Device[]): string {
  const escape = (value: string | number) => {
    let cell = String(value);
    if (/^\s*[=+\-@]/u.test(cell) || /^[\t\r\n]/u.test(cell)) cell = `'${cell}`;
    return `"${cell.replaceAll('"', '""')}"`;
  };
  const rows: (string | number)[][] = [
    ['ID', '账号', '备注', '品牌', '地区', '在线', '电量', '分组'],
    ...devices.map((device) => [device.id, device.account, device.remark, device.brand, device.region, device.online ? '在线' : '离线', `${device.battery}%`, device.group]),
  ];
  return `\uFEFF${rows.map((row) => row.map(escape).join(',')).join('\r\n')}\r\n`;
}
