import { fileURLToPath } from 'node:url'
import { searchForWorkspaceRoot } from 'vite'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  // Le guide utilisateur est lu dans docs/utilisateur, hors du frontend (ADR 0006).
  // Les projets n'héritent pas de l'autorisation implicite de la racine.
  server: {
    fs: { allow: [searchForWorkspaceRoot(process.cwd()), '../docs/utilisateur'] },
  },
  test: {
    projects: [
      {
        // Règles ESLint maison : pur Node, pas de DOM.
        extends: true,
        test: {
          name: 'eslint-rules',
          environment: 'node',
          include: ['eslint-rules/**/*.test.ts'],
        },
      },
      {
        // Interface React : DOM simulé par jsdom, matchers de Testing Library.
        extends: true,
        test: {
          name: 'interface',
          environment: 'jsdom',
          include: ['src/**/*.test.{ts,tsx}'],
          setupFiles: ['./test/setup.ts'],
        },
      },
    ],
  },
})
