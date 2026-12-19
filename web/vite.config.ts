import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// ykgo serves the console from /ykgo/ with exactly three assets:
// "/", "/ykgo/app.js" and "/ykgo/app.css" (see cmd/web/main.go).
export default defineConfig({
  base: '/ykgo/',
  plugins: [react()],
  build: {
    cssCodeSplit: false,
    sourcemap: false,
    rollupOptions: {
      output: {
        inlineDynamicImports: true,
        entryFileNames: 'app.js',
        assetFileNames: (f) => (f.name?.endsWith('.css') ? 'app.css' : '[name][extname]'),
      },
    },
  },
  server: {
    host: '127.0.0.1',
    port: 5175,
    strictPort: true,
    proxy: {
      '/api': { target: 'http://127.0.0.1:9101', changeOrigin: false },
      '/healthz': { target: 'http://127.0.0.1:9101', changeOrigin: false },
    },
  },
});
