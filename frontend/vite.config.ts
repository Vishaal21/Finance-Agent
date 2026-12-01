import { defineConfig } from 'vite';

export default defineConfig({
  optimizeDeps: { include: ['onnxruntime-web/wasm'] },
  server: {
    port: 5173,
    strictPort: true,
    fs: { allow: ['.', '../backend/internal/portfolio/example.json'] },
    proxy: {
      // Go checks the browser's Origin against this Host on connection actions.
      '/api': { target: 'http://127.0.0.1:8080', changeOrigin: false, ws: true },
    },
  },
});
