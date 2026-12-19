import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

test('production CSS contains component styles without requiring inline styles', () => {
  const css = readFileSync(new URL('../dist/app.css', import.meta.url), 'utf8');
  assert.equal(css.split('Build-time Ant Design styles').length - 1, 1);
  assert.ok(css.includes('.css-axk4px'), 'production theme hash must match the browser');
  for (const selector of ['.ant-input-affix-wrapper', '.ant-input-password-icon', '.ant-btn-block',
    '.ant-form-item', '.ant-modal', '.ant-drawer', '.ant-select', '.ant-checkbox', '.anticon']) {
    assert.ok(css.includes(selector), `missing ${selector}`);
  }
  assert.ok(css.includes('.console-login-card'), 'project overrides must remain in the stylesheet');
  assert.ok(!css.includes('css-dev-only-do-not-override-'), 'SSR extraction must use production mode');
});
