import { fileURLToPath } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import wails from '@wailsio/runtime/plugins/vite'
import { defineConfig, searchForWorkspaceRoot } from 'vite'

export default defineConfig({
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  server: {
    host: '127.0.0.1',
    port: Number(process.env['WAILS_VITE_PORT']) || 9245,
    strictPort: true,
    // Le guide utilisateur est lu dans docs/utilisateur, hors du frontend (ADR 0006).
    fs: { allow: [searchForWorkspaceRoot(process.cwd()), '../docs/utilisateur'] },
  },
  plugins: [react(), tailwindcss(), wails('./src/bindings')],
})
