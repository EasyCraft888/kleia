import path from 'node:path'
import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import { defineConfig } from 'eslint/config'
import globals from 'globals'
import tseslint from 'typescript-eslint'
import featureBoundaries from './eslint-rules/feature-boundaries'
import featureStructure from './eslint-rules/feature-structure'
import noLiteralUiText from './eslint-rules/no-literal-ui-text'

const srcRoot = path.join(import.meta.dirname, 'src')

export default defineConfig(
  { ignores: ['dist', 'src/bindings', 'node_modules', 'public/pyodide'] },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.strictTypeChecked,
      tseslint.configs.stylisticTypeChecked,
      reactHooks.configs.flat['recommended-latest'],
    ],
    languageOptions: {
      ecmaVersion: 2022,
      globals: globals.browser,
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      // No any, neither explicit nor introduced by an untyped value.
      '@typescript-eslint/no-explicit-any': 'error',
      '@typescript-eslint/no-unsafe-argument': 'error',
      '@typescript-eslint/no-unsafe-assignment': 'error',
      '@typescript-eslint/no-unsafe-call': 'error',
      '@typescript-eslint/no-unsafe-member-access': 'error',
      '@typescript-eslint/no-unsafe-return': 'error',
      '@typescript-eslint/ban-ts-comment': ['error', { 'ts-expect-error': 'allow-with-description' }],
    },
    linterOptions: { reportUnusedDisableDirectives: 'error' },
  },
  {
    // Feature architecture: app → features → shared, bindings only inside api/,
    // and one folder layout per feature.
    files: ['src/**/*.{ts,tsx}'],
    plugins: {
      kleia: {
        rules: {
          'feature-boundaries': featureBoundaries,
          'feature-structure': featureStructure,
          'no-literal-ui-text': noLiteralUiText,
        },
      },
    },
    rules: {
      'kleia/feature-boundaries': ['error', { root: srcRoot }],
      'kleia/feature-structure': ['error', { root: srcRoot }],
      // Logs go through the shared logger, which incognito can silence (E15-4).
      'no-console': 'error',
    },
  },
  {
    // UI text only through the locales (ADR 0008): tests may use literals.
    files: ['src/**/*.tsx'],
    ignores: ['src/**/*.test.tsx'],
    rules: {
      'kleia/no-literal-ui-text': 'error',
    },
  },
)
