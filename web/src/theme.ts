import type { ThemeConfig } from 'antd';

// Shared by the browser and the static stylesheet build: hashes must agree.
export const consoleTheme: ThemeConfig = {
  token: {
    colorPrimary: '#4c55e8',
    borderRadius: 10,
    fontFamily: 'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',
    fontSize: 14,
  },
};
