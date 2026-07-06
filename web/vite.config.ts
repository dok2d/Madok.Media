import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// In dev, proxy API + media to the Go server so cookies/same-origin work.
export default defineConfig({
  plugins: [svelte()],
  // Build stamp, printed to the console on startup: lets anyone verify which
  // frontend build a deployment actually serves (stale web/dist is invisible
  // otherwise — the Go binary and the bundle are built by separate steps).
  define: {
    __BUILD_TS__: JSON.stringify(new Date().toISOString()),
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:8080', changeOrigin: false },
      '/healthz': 'http://localhost:8080',
    },
  },
  test: {
    environment: 'jsdom',
    globals: true,
  },
});
