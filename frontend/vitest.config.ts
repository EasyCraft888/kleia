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
    // Enforced by `pnpm run test:coverage` (and so by `task test`). Raise the
    // thresholds as coverage grows; never lower them without asking.
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,tsx}', 'eslint-rules/**/*.ts'],
      exclude: [
        'src/bindings/**',
        'src/main.tsx',
        'src/**/*.d.ts',
        'src/**/*.test.{ts,tsx}',
        'eslint-rules/**/*.test.ts',
      ],
      reportsDirectory: '../coverage/frontend',
      reporter: ['text-summary', 'text'],
      thresholds: { lines: 70, statements: 70, functions: 70, branches: 70 },
    },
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
