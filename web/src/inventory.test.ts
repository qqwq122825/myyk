import assert from 'node:assert/strict';
import test from 'node:test';
import { inventoryPath } from './inventory';

test('table paging preserves filters and literal user text, without owner or role parameters', () => {
  const path = inventoryPath({ pageNumber: 3, pageSize: 50, query: '  测试 & +% ', activeGroup: '组#一',
    date: '2026-11-20', filters: ['accessible', 'online'], sort: { key: '电池', descending: false } });
  const url = new URL(path, 'http://localhost');
  assert.equal(url.pathname, '/devices');
  assert.deepEqual([...url.searchParams], [['view','table'],['page','3'],['limit','50'],['sort','battery'],
    ['dir','asc'],['q','测试 & +%'],['group','组#一'],['date','2026-11-20'],['filter','accessible'],['filter','online']]);
});
