import { fileURLToPath } from 'node:url'
import { searchForWorkspaceRoot } from 'vite'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  // The user guide is read from docs/user, outside the frontend (ADR 0006).
  // Projects do not inherit the root's implicit allowance.
  server: {
    fs: { allow: [searchForWorkspaceRoot(process.cwd()), '../docs/user'] },
  },
  test: {
    // `task check` runs these tests beside the Go tests: on a loaded machine a
    // heavy test (the user guide's rendering) can pass the 5 s default.
    testTimeout: 20_000,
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
        // Custom ESLint rules: plain Node, no DOM.
        extends: true,
        test: {
          name: 'eslint-rules',
          environment: 'node',
          include: ['eslint-rules/**/*.test.ts'],
        },
      },
      {
        // React interface: DOM simulated by jsdom, Testing Library matchers.
        extends: true,
        test: {
          name: 'interface',
          environment: 'jsdom',
          // With vitest-cucumber each step is a test: a mock's calls must
          // survive from one step to the next, as the render does
          // (test/setup.ts). Vitest 5 clears them before each test by
          // default; a scenario clears them itself (BeforeEachScenario).
          clearMocks: false,
          include: ['src/**/*.test.{ts,tsx}'],
          exclude: ['src/**/*.node.test.ts'],
          setupFiles: ['./test/setup.ts'],
        },
      },
      {
        // Code that runs outside the page, on the real files it ships with:
        // the Python interpreter of code.run on Pyodide (ADR 0087).
        extends: true,
        test: {
          name: 'engine',
          environment: 'node',
          include: ['src/**/*.node.test.ts'],
          testTimeout: 120_000,
        },
      },
    ],
  },
})
