import path from 'node:path'
import { RuleTester } from 'eslint'
import { describe, it } from 'vitest'
import rule from './feature-structure'

RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

const root = path.resolve('/project/src')
const at = (rel: string): string => path.join(root, rel)
const options = [{ root }]
const code = 'export {}'

const tester = new RuleTester({
  languageOptions: { ecmaVersion: 2022, sourceType: 'module' },
})

tester.run('feature-structure', rule, {
  valid: [
    { name: 'public index', filename: at('features/chat/index.ts'), code, options },
    { name: 'acceptance steps at the root', filename: at('features/chat/chat.feature.test.tsx'), code, options },
    { name: 'unit test at the root', filename: at('features/skills/SkillLoaded.test.tsx'), code, options },
    { name: 'api', filename: at('features/chat/api/chat.ts'), code, options },
    { name: 'components', filename: at('features/chat/components/Thread.tsx'), code, options },
    { name: 'model', filename: at('features/chat/model/useChat.ts'), code, options },
    {
      name: 'one subfolder',
      filename: at('features/projects/components/sections/ScopeSection.tsx'),
      code,
      options,
    },
    { name: 'kebab-case feature', filename: at('features/conversation-panel/index.ts'), code, options },
    { name: 'outside features', filename: at('shared/ui/deep/er/still/button.tsx'), code, options },
    { name: 'app', filename: at('app/App.tsx'), code, options },
  ],
  invalid: [
    {
      name: 'camelCase feature',
      filename: at('features/conversationPanel/index.ts'),
      code,
      options,
      errors: [{ messageId: 'featureName', data: { feature: 'conversationPanel' } }],
    },
    {
      name: 'source file at the root',
      filename: at('features/chat/helpers.ts'),
      code,
      options,
      errors: [{ messageId: 'rootFile', data: { feature: 'chat', file: 'helpers.ts' } }],
    },
    {
      name: 'unknown folder',
      filename: at('features/chat/hooks/useChat.ts'),
      code,
      options,
      errors: [{ messageId: 'unknownFolder', data: { feature: 'chat', folder: 'hooks' } }],
    },
    {
      name: 'two subfolders',
      filename: at('features/chat/components/a/b/Thread.tsx'),
      code,
      options,
      errors: [{ messageId: 'tooDeep', data: { feature: 'chat', file: 'components/a/b/Thread.tsx' } }],
    },
  ],
})
