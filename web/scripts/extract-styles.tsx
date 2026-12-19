import React from 'react';
import { readFileSync, writeFileSync } from 'node:fs';
import { ConfigProvider, Drawer, Modal, Popconfirm, Popover, Tooltip, theme } from 'antd';
import { extractStyle } from '@ant-design/static-style-extract';
import { iconStyles } from '@ant-design/icons/lib/utils';
import { consoleTheme } from '../src/theme';

// The production page may enforce style-src 'self'. Ship component styles in
// the existing external app.css rather than requiring a weaker CSP at runtime.
const cssPath = new URL('../dist/app.css', import.meta.url);
const appCSS = readFileSync(cssPath, 'utf8');
const renderExtras = () => <><Modal open={false}/><Drawer open={false}/>
  <Tooltip title="preview"><span/></Tooltip><Popover content="preview"><span/></Popover>
  <Popconfirm title="preview"><span/></Popconfirm></>;
const root = extractStyle(node => <ConfigProvider theme={consoleTheme}>{node}{renderExtras()}</ConfigProvider>);
const nested = [theme.defaultAlgorithm, theme.darkAlgorithm].map(algorithm => extractStyle(node =>
  <ConfigProvider theme={consoleTheme}><ConfigProvider theme={{ algorithm }}>{node}{renderExtras()}</ConfigProvider></ConfigProvider>));
const generated = [iconStyles, root, ...nested].join('\n');
if (!generated.includes('.ant-input') || !generated.includes('.ant-btn')) {
  throw new Error('Ant Design stylesheet extraction produced incomplete output');
}
writeFileSync(cssPath, `/* Build-time Ant Design styles; works with style-src 'self'. */\n${generated}\n${appCSS}`);
console.log('Static component styles added to dist/app.css (light and dark themes)');
