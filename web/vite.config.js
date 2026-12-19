import { defineConfig } from 'vite';

// Preserve the exact three routes supported by the already-running Go process.
export default defineConfig({
  base: '/ykgo/',
  publicDir: false,
  build: {
    cssCodeSplit: false,
    sourcemap: false,
    rollupOptions: {
      output: {
        inlineDynamicImports: true,
        entryFileNames: 'app.js',
        assetFileNames: file => file.name?.endsWith('.css') ? 'app.css' : '[name][extname]'
      }
    }
  }
});
