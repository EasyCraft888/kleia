import path from 'node:path'
import { RuleTester } from 'eslint'
import { describe, it } from 'vitest'
import rule from './feature-boundaries'

RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

const root = path.resolve('/projet/src')
const at = (rel: string): string => path.join(root, rel)
const options = [{ root }]

const tester = new RuleTester({
  languageOptions: { ecmaVersion: 2022, sourceType: 'module' },
})

tester.run('feature-boundaries', rule, {
  valid: [
    { name: 'app compose les features par leur index', filename: at('app/App.tsx'), code: "import { Chat } from '../features/chat'", options },
    { name: 'index explicite', filename: at('app/App.tsx'), code: "import { Chat } from '../features/chat/index.ts'", options },
    { name: 'alias @/', filename: at('app/App.tsx'), code: "import { Chat } from '@/features/chat'", options },
    { name: 'feature vers shared', filename: at('features/chat/components/Thread.tsx'), code: "import { Button } from '../../../shared/ui'", options },
    { name: 'import interne à une feature', filename: at('features/chat/components/Thread.tsx'), code: "import { useThread } from '../hooks/useThread'", options },
    { name: 'shared vers shared', filename: at('shared/ui/Button.tsx'), code: "import { cx } from '../lib/cx'", options },
    { name: 'bindings depuis api/', filename: at('features/chat/api/chat.ts'), code: "import { ChatService } from '../../../bindings/github.com/easycraft/kleia'", options },
    { name: 'runtime depuis api/', filename: at('features/chat/api/events.ts'), code: "import { Events } from '@wailsio/runtime'", options },
    { name: 'paquet externe', filename: at('shared/ui/Button.tsx'), code: "import { useState } from 'react'", options },
    { name: "point d'entrée vers app", filename: at('main.tsx'), code: "import { App } from './app'", options },
  ],
  invalid: [
    {
      name: 'import entre features',
      filename: at('features/chat/components/Thread.tsx'),
      code: "import { TodoList } from '../../todo'",
      options,
      errors: [{ messageId: 'crossFeature' }],
    },
    {
      name: 'import entre features via alias',
      filename: at('features/chat/index.ts'),
      code: "export { TodoList } from '@/features/todo'",
      options,
      errors: [{ messageId: 'crossFeature' }],
    },
    {
      name: 'import profond depuis app',
      filename: at('app/App.tsx'),
      code: "import { Thread } from '../features/chat/components/Thread'",
      options,
      errors: [{ messageId: 'deepImport' }],
    },
    {
      name: 'import profond dynamique',
      filename: at('app/routes.ts'),
      code: "const Chat = import('../features/chat/components/Thread')",
      options,
      errors: [{ messageId: 'deepImport' }],
    },
    {
      name: 'shared importe une feature',
      filename: at('shared/ui/Button.tsx'),
      code: "import { Chat } from '../../features/chat'",
      options,
      errors: [{ messageId: 'sharedUpward' }],
    },
    {
      name: 'shared importe app',
      filename: at('shared/lib/x.ts'),
      code: "export * from '../../app'",
      options,
      errors: [{ messageId: 'sharedUpward' }],
    },
    {
      name: 'feature importe app',
      filename: at('features/chat/index.ts'),
      code: "import { App } from '../../app'",
      options,
      errors: [{ messageId: 'featureToApp' }],
    },
    {
      name: 'bindings hors de api/',
      filename: at('features/chat/hooks/useChat.ts'),
      code: "import { ChatService } from '../../../bindings/github.com/easycraft/kleia'",
      options,
      errors: [{ messageId: 'bindingsOutsideApi' }],
    },
    {
      name: 'bindings depuis app',
      filename: at('app/App.tsx'),
      code: "import { ChatService } from '@/bindings/github.com/easycraft/kleia'",
      options,
      errors: [{ messageId: 'bindingsOutsideApi' }],
    },
    {
      name: 'runtime Wails hors de api/',
      filename: at('shared/lib/events.ts'),
      code: "import { Events } from '@wailsio/runtime'",
      options,
      errors: [{ messageId: 'bindingsOutsideApi' }],
    },
  ],
})
