import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

export default defineConfig({
  plugins: [svelte()],
  server: {
    port: parseInt(process.env.VITE_PORT || '5173', 10),
    // The API, its WebSocket and the in-app browser's frame come from the daemon through this
    // proxy, so the page and the API share an origin: the daemon sends no CORS headers and refuses
    // changes from another origin (decisions/234). No changeOrigin: the daemon compares the
    // Origin (the dev server's) with the Host, which must stay the dev server's too.
    proxy: {
      '/api': { target: process.env.VITE_DAEMON_URL || 'http://localhost:8091', ws: true },
      '/browser/vnc': { target: process.env.VITE_DAEMON_URL || 'http://localhost:8091', ws: true },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true
  },
  base: '/'
})
