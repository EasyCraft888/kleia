import path from 'node:path'
import { RuleTester } from 'eslint'
import { describe, it } from 'vitest'
import rule from './feature-boundaries'

RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

const root = path.resolve('/project/src')
const at = (rel: string): string => path.join(root, rel)
const options = [{ root }]

const tester = new RuleTester({
  languageOptions: { ecmaVersion: 2022, sourceType: 'module' },
})

tester.run('feature-boundaries', rule, {
  valid: [
    { name: 'app composes features through their index', filename: at('app/App.tsx'), code: "import { Chat } from '../features/chat'", options },
    { name: 'explicit index', filename: at('app/App.tsx'), code: "import { Chat } from '../features/chat/index.ts'", options },
    { name: '@/ alias', filename: at('app/App.tsx'), code: "import { Chat } from '@/features/chat'", options },
    { name: 'feature to shared', filename: at('features/chat/components/Thread.tsx'), code: "import { Button } from '../../../shared/ui'", options },
    { name: 'import inside a feature', filename: at('features/chat/components/Thread.tsx'), code: "import { useThread } from '../hooks/useThread'", options },
    { name: 'shared to shared', filename: at('shared/ui/Button.tsx'), code: "import { cx } from '../lib/cx'", options },
    { name: 'bindings from api/', filename: at('features/chat/api/chat.ts'), code: "import { ChatService } from '../../../bindings/github.com/easycraft/kleia'", options },
    { name: 'runtime from api/', filename: at('features/chat/api/events.ts'), code: "import { Events } from '@wailsio/runtime'", options },
    { name: 'external package', filename: at('shared/ui/Button.tsx'), code: "import { useState } from 'react'", options },
    { name: 'entry point to app', filename: at('main.tsx'), code: "import { App } from './app'", options },
  ],
  invalid: [
    {
      name: 'cross-feature import',
      filename: at('features/chat/components/Thread.tsx'),
      code: "import { TodoList } from '../../todo'",
      options,
      errors: [{ message: "Feature 'chat' cannot import feature 'todo': compose them in app/." }],
    },
    {
      name: 'cross-feature import through the alias',
      filename: at('features/chat/index.ts'),
      code: "export { TodoList } from '@/features/todo'",
      options,
      errors: [{ message: "Feature 'chat' cannot import feature 'todo': compose them in app/." }],
    },
    {
      name: 'deep import from app',
      filename: at('app/App.tsx'),
      code: "import { Thread } from '../features/chat/components/Thread'",
      options,
      errors: [{ message: "Deep import into feature 'chat': go through its index.ts." }],
    },
    {
      name: 'dynamic deep import',
      filename: at('app/routes.ts'),
      code: "const Chat = import('../features/chat/components/Thread')",
      options,
      errors: [{ message: "Deep import into feature 'chat': go through its index.ts." }],
    },
    {
      name: 'shared imports a feature',
      filename: at('shared/ui/Button.tsx'),
      code: "import { Chat } from '../../features/chat'",
      options,
      errors: [{ message: 'shared cannot import features or app.' }],
    },
    {
      name: 'shared imports app',
      filename: at('shared/lib/x.ts'),
      code: "export * from '../../app'",
      options,
      errors: [{ message: 'shared cannot import features or app.' }],
    },
    {
      name: 'feature imports app',
      filename: at('features/chat/index.ts'),
      code: "import { App } from '../../app'",
      options,
      errors: [{ message: 'A feature cannot import app.' }],
    },
    {
      name: 'bindings outside api/',
      filename: at('features/chat/hooks/useChat.ts'),
      code: "import { ChatService } from '../../../bindings/github.com/easycraft/kleia'",
      options,
      errors: [{ message: 'Wails bindings are only used in the api/ folder of a feature.' }],
    },
    {
      name: 'bindings from app',
      filename: at('app/App.tsx'),
      code: "import { ChatService } from '@/bindings/github.com/easycraft/kleia'",
      options,
      errors: [{ message: 'Wails bindings are only used in the api/ folder of a feature.' }],
    },
    {
      name: 'Wails runtime outside api/',
      filename: at('shared/lib/events.ts'),
      code: "import { Events } from '@wailsio/runtime'",
      options,
      errors: [{ message: 'Wails bindings are only used in the api/ folder of a feature.' }],
    },
  ],
})
