import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { toast } from 'sonner'
import { expect, vi } from 'vitest'
import { changeLanguage, i18n } from '@/shared/i18n'
import { App } from './App'

// Exporting a conversation as Markdown (F1-9), in the real App over fakes of
// the bindings: the conversation list holds one conversation, the chat
// service opens it as the Background saved it and records the exports. The
// native save dialog is Go's: the export answers what the scenario planned
// (written, cancelled or refused).

interface StoredCall {
  id: string
  name: string
  args: Record<string, string>
  status: string
  result: string
  known: boolean
  object: string
}

interface StoredMessage {
  role: string
  text: string
  at: string
  index: number
  attachments?: { id: string; name: string; mediaType: string; size: number; kind: string; available: boolean }[]
  toolCalls?: StoredCall[]
  parts?: { kind: string; text?: string; callId?: string }[]
  failure?: { code: string; params: Record<string, string> }
}

const backend = vi.hoisted(() => {
  // The conversation the list shows and the chat service opens.
  const conversation = { id: 'c1', title: '', messages: [] as unknown[] }
  // Each step is a test and mock calls are cleared between tests: the
  // exports are recorded here.
  const exports: [string, string, string][] = []
  // What the export answers: undefined, written (or cancelled: Go tells
  // nothing apart); else the error code it is refused with, and its name.
  const refusal = { code: undefined as string | undefined, name: '' }
  return {
    conversation,
    exports,
    refusal,
    conversations: {
      List: () =>
        Promise.resolve([
          {
            id: conversation.id,
            title: conversation.title,
            pinned: false,
            tainted: false,
            updatedAt: '2026-12-03T09:00:00Z',
          },
        ]),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: vi.fn((id: string) =>
        Promise.resolve({
          id,
          title: conversation.title,
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: conversation.messages,
        }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      Export: vi.fn((id: string, name: string, markdown: string) => {
        exports.push([id, name, markdown])
        if (refusal.code !== undefined) {
          return Promise.reject(new Error('refused', { cause: { code: refusal.code, params: { name: refusal.name } } }))
        }
        return Promise.resolve()
      }),
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice', () => ({
  Pending: () => Promise.resolve([]),
  Answer: () => Promise.resolve(),
}))

const feature = await loadFeature('./conversation-export.feature')

const at = '2026-12-03T09:00:00Z'

/** An attachment of a user message, as the backend lists it. */
function attachment(name: string) {
  return { id: `blob-${name}`, name, mediaType: 'application/pdf', size: 2048, kind: 'pdf', available: true }
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // The saved conversation: the Background sets it for every scenario.
  let messages: StoredMessage[] = []
  BeforeEachScenario(() => {
    toast.dismiss()
    backend.exports.length = 0
    backend.refusal.code = undefined
    backend.refusal.name = ''
    user = userEvent.setup()
  })
  AfterEachScenario(async () => {
    await changeLanguage('en')
  })

  Background(({ Given, And }) => {
    Given(
      'the conversation {string}, in which I asked {string} with the attachment {string}',
      (_ctx, title: string, text: string, name: string) => {
        backend.conversation.title = title
        messages = [{ role: 'user', text, at, index: 0, attachments: [attachment(name)] }]
        backend.conversation.messages = messages
      },
    )
    And(
      'the assistant wrote {string}, sent the email {string}, then wrote {string}',
      (_ctx, before: string, object: string, after: string) => {
        messages.push({
          role: 'assistant',
          text: `${before}\n\n${after}`,
          at,
          index: 1,
          toolCalls: [
            {
              id: 'call-1',
              name: 'email.send',
              args: { to: 'claire@example.com', subject: object, body: 'Here it is.' },
              status: 'success',
              result: 'Sent to claire@example.com.',
              known: true,
              object,
            },
          ],
          parts: [
            { kind: 'text', text: before },
            { kind: 'tool', callId: 'call-1' },
            { kind: 'text', text: after },
          ],
        })
      },
    )
    And('I then asked {string}', (_ctx, text: string) => {
      messages.push({ role: 'user', text, at, index: 3 })
    })
    And('the answer failed with the error code {string}', (_ctx, code: string) => {
      messages.push({ role: 'assistant', text: '', at, index: 4, failure: { code, params: {} } })
    })
  })

  /** Opens the app, then the menu of the only conversation, and chooses an item. */
  const chooseInMenu = async (_ctx: unknown, item: string) => {
    render(<App />)
    const list = await screen.findByRole('group', { name: i18n.t('conversations.list') })
    const trigger = await within(list).findByRole('button', {
      name: i18n.t('conversations.actions', { title: backend.conversation.title }),
    })
    // Radix menus open from the keyboard (pointer events are partial in jsdom).
    trigger.focus()
    await user.keyboard('{Enter}')
    await user.click(await screen.findByRole('menuitem', { name: item }))
  }
  /** The Markdown of the only export, once it was asked. */
  const exported = async () => {
    await waitFor(() => {
      expect(backend.exports).toHaveLength(1)
    })
    const [only] = backend.exports
    if (only === undefined) {
      throw new Error('nothing was exported')
    }
    return only
  }
  const hasLine = async (line: string) => {
    const [, , markdown] = await exported()
    expect(markdown.split('\n')).toContain(line)
  }
  /** The toasts of the app, once the export has answered. */
  const noNotice = async () => {
    await exported()
    await act(async () => {
      await Promise.resolve()
    })
    const notices = screen.queryByRole('region', { name: /^Notifications \S/ })
    expect(notices === null ? [] : within(notices).queryAllByRole('listitem')).toEqual([])
  }

  Scenario('Export saves the whole conversation as Markdown', ({ When, Then, And }) => {
    When('I choose {string} in the menu of the conversation', chooseInMenu)
    // A table, not a doc string: the Gherkin parser drops the lines of a doc
    // string that start with "#", Markdown's headings.
    Then(
      'the conversation is exported under the name {string}, as these blocks, one blank line apart:',
      async (_ctx, name: string, blocks: { block: string }[]) => {
        const markdown = `${blocks.map(({ block }) => block).join('\n\n')}\n`
        expect(await exported()).toEqual([backend.conversation.id, name, markdown])
      },
    )
    And('no notice is shown', noNotice)
  })

  ScenarioOutline(
    'what the model or a file named reads as plain text in the file',
    ({ Given, When, Then }, variables) => {
      Given('the <part> is "<text>"', () => {
        const text = String(variables['text'])
        switch (String(variables['part'])) {
          case 'title of the conversation':
            backend.conversation.title = text
            break
          case 'email the assistant sent': {
            const call = messages[1]?.toolCalls?.[0]
            if (call === undefined) {
              throw new Error('no email in the conversation')
            }
            call.object = text
            call.args = { ...call.args, subject: text }
            break
          }
          case 'name of the attachment': {
            const question = messages[0]
            if (question === undefined) {
              throw new Error('no question in the conversation')
            }
            question.attachments = [attachment(text)]
            break
          }
          default:
            throw new Error(`unknown part ${String(variables['part'])}`)
        }
      })
      When('I choose "Export" in the menu of the conversation', (ctx: unknown) => chooseInMenu(ctx, 'Export'))
      Then('the exported file has the line "<line>"', () => hasLine(String(variables['line'])))
    },
  )

  Scenario('an export Kleia refuses says why', ({ Given, When, Then }) => {
    Given('writing {string} is refused by my permission rules', (_ctx, name: string) => {
      backend.refusal.code = 'conversation.export_refused'
      backend.refusal.name = name
    })
    When('I choose {string} in the menu of the conversation', chooseInMenu)
    Then('the notice {string} is shown', async (_ctx, message: string) => {
      expect(await screen.findByText(message)).toBeVisible()
    })
  })

  Scenario('a cancelled save dialog says nothing', ({ Given, When, Then, And }) => {
    Given('I will cancel the save dialog', () => {
      // Go's dialog: a cancel answers as a write does, with nothing.
      backend.refusal.code = undefined
    })
    When('I choose {string} in the menu of the conversation', chooseInMenu)
    Then('the conversation is exported once', async () => {
      await exported()
    })
    And('no notice is shown', noNotice)
  })

  Scenario('the headings follow the language of the interface', ({ Given, When, Then, And }) => {
    Given('the interface is in French', async () => {
      await changeLanguage('fr')
    })
    When('I choose {string} in the menu of the conversation', chooseInMenu)
    Then('the exported file has the line {string}', (_ctx, line: string) => hasLine(line))
    And('the exported file has the line {string}', (_ctx, line: string) => hasLine(line))
  })
})
