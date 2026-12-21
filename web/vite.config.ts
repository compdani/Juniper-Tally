import tailwindcss from '@tailwindcss/vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'

// Production assets are served by cmd/lineledger from web/dist (--webDir).
// The dev server proxies /api so the browser still calls the page origin.
export default defineConfig({
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    // The largest chunk is DocsView: the built-in help text (src/docs/content.ts,
    // ~1.1 MB) in a lazy chunk loaded only on /docs. Every other chunk stays
    // well under Vite's 500 kB default.
    chunkSizeWarningLimit: 1200,
    // Vite 8 bundles with Rolldown, whose codeSplitting groups replace Rollup's
    // (deprecated) manualChunks. Long-lived vendor code gets its own chunks so
    // a view change does not bust the framework, PocketBase or chart caches.
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'vendor-vue', test: /[\\/]node_modules[\\/](@vue|vue|vue-router|vue-i18n|@intlify)[\\/]/, priority: 30 },
            { name: 'vendor-pocketbase', test: /[\\/]node_modules[\\/]pocketbase[\\/]/, priority: 20 },
            { name: 'vendor-chart', test: /[\\/]node_modules[\\/](chart\.js|@kurkle)[\\/]/, priority: 20 },
          ],
        },
      },
    },
  },
  server: {
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8090',
        changeOrigin: false,
      },
    },
  },
  test: {
    environment: 'node',
    include: ['src/**/*.test.ts'],
  },
})
