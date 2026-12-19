import type { Device, DeviceFilter, deviceStats } from './domain';
import { apiRequest } from './api';

declare const __GO_INVENTORY__: boolean;
export const goInventory = typeof __GO_INVENTORY__ !== 'undefined' && __GO_INVENTORY__;

export type InventoryPage = {
  rows: Device[];
  matched: number;
  stats: ReturnType<typeof deviceStats>;
  groups: Record<string, number>;
};

export const sortKeys: Record<string, keyof Device> = {
  ID: 'id', 账号: 'account', 备注: 'remark', 备忘: 'memo', 应用: 'app', 品牌: 'brand',
  版本: 'version', APK: 'apk', 地区: 'region', 网络: 'network', 电池: 'battery',
  在线: 'online', 屏幕: 'screen', 无障: 'accessible', 注入: 'injected', 安装时间: 'installedAt',
  延迟: 'latency', 分组: 'group', online: 'online',
};

type Search = {
  pageNumber: number; pageSize: number; query: string; filters: DeviceFilter[];
  date: string; activeGroup: string; sort: { key: string; descending: boolean };
};

export function inventoryPath(input: Search): string {
  const params = new URLSearchParams({
    view: 'table', page: String(input.pageNumber), limit: String(input.pageSize),
    sort: sortKeys[input.sort.key] ?? 'id', dir: input.sort.descending ? 'desc' : 'asc',
  });
  if (input.query.trim()) params.set('q', input.query.trim());
  if (input.activeGroup !== '全部') params.set('group', input.activeGroup);
  if (input.date) params.set('date', input.date);
  for (const filter of input.filters) params.append('filter', filter);
  return '/devices?' + params.toString();
}

export async function fetchInventory(path: string, signal?: AbortSignal) {
  const result = await apiRequest<InventoryPage>(path, { signal });
  if (!result || !Array.isArray(result.rows) || !result.stats || !result.groups || !Number.isInteger(result.matched)) {
    throw new Error('设备分页响应不匹配，请检查 Go 查询服务和代理配置。');
  }
  return result;
}
