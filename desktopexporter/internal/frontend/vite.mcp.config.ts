import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import tailwindcss from '@tailwindcss/vite'
import { viteSingleFile } from 'vite-plugin-singlefile'
import { fileURLToPath, URL } from 'node:url'

export default defineConfig({
  publicDir: false,
  plugins: [tailwindcss(), svelte(), viteSingleFile()],
  cacheDir: process.env.VIEWER_VITE_CACHE_DIR || 'node_modules/.vite-mcp',
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: 'dist-mcp',
    emptyOutDir: true,
    assetsInlineLimit: 100_000_000,
    cssCodeSplit: false,
    rollupOptions: {
      input: fileURLToPath(new URL('./mcp-app.html', import.meta.url)),
    },
  },
})
