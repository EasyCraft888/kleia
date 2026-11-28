import path from 'node:path'
import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'

// The project's own configuration forbids direct console.* (E15-4): logs go
// through the shared logger, which incognito can silence.
const eslint = new ESLint({ cwd: path.join(import.meta.dirname, '..') })

async function ruleIds(file: string, code: string): Promise<string[]> {
  const [result] = await eslint.lintText(code, { filePath: path.join(import.meta.dirname, '..', file) })
  return (result?.messages ?? []).map((m) => m.ruleId ?? '')
}

// Type-aware linting loads the TypeScript program: allow for a cold start.
const TIMEOUT = 60_000

describe('no-console', () => {
  it(
    'forbids console.* in the sources',
    async () => {
      const ids = await ruleIds('src/features/chat/model/useQuestions.ts', "console.error('x')\n")
      expect(ids).toContain('no-console')
    },
    TIMEOUT,
  )

  it(
    'accepts the shared logger',
    async () => {
      const ids = await ruleIds(
        'src/features/chat/model/useQuestions.ts',
        "import { logger } from '@/shared/logging'\nlogger.error('x')\n",
      )
      expect(ids).not.toContain('no-console')
    },
    TIMEOUT,
  )
})
