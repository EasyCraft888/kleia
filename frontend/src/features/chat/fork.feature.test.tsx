import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { toast } from 'sonner'
import { expect, vi } from 'vitest'
import type { Locale } from '@/shared/i18n/language'
import { renderInLocale } from '@/shared/i18n/testing'
import { Toaster } from '@/shared/ui/sonner'
import { ChatView } from './components/ChatView'

// Forking a conversation from an answer (F1-7), over fakes of the chat and
// conversation services: the conversation opened is the Background's, the
// forks are recorded and answer what the scenario planned.

interface StoredMessage {
  role: string
  text: string
  at: string
  index: number
  forkable?: boolean
  toolCalls?: { id: string; name: string; args: string; status: string; result: string }[]
  failure?: { code: string; params: Record<string, string> }
}

const backend = vi.hoisted(() => {
  // The conversation the backend opens; the Background sets it.
  const conversation = { title: '', messages: [] as unknown[] }
  // Each step is a test and mock calls are cleared between tests: the
  // forks are recorded here.
  const forks: [string, number, string][] = []
  // The id of the copy a fork makes, and the error code it is refused with
  // (undefined: accepted).
  const fork = { id: 'c2', refusal: undefined as string | undefined }
  return {
    conversation,
    forks,
    fork,
    chat: {
      Open: vi.fn(() =>
        Promise.resolve({
          id: 'c1',
          title: conversation.title,
          tainted: false,
          running: false,
          messages: conversation.messages,
          currency: 'EUR',
        }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      Resume: vi.fn(() => Promise.resolve()),
      Edit: vi.fn(() => Promise.resolve()),
    },
    conversations: {
      Fork: vi.fn((id: string, index: number, title: string) => {
        forks.push([id, index, title])
        if (fork.refusal !== undefined) {
          return Promise.reject(new Error('refused', { cause: { code: fork.refusal, params: { id } } }))
        }
        return Promise.resolve({ id: fork.id, title, pinned: false, tainted: false, updatedAt: '2026-12-03T09:05:00Z' })
      }),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice', () => ({
  Pending: () => Promise.resolve([]),
  Answer: () => Promise.resolve(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./fork.feature')

const at = '2026-12-03T09:00:00Z'

/**
 * The conversation as the backend stores and shows it, from the table of
 * the feature: each turn carries the position of its first stored message
 * and whether the backend offers to fork from it. An answer that stopped on
 * a tool call is stored as two messages (the call and the tool's result).
 */
function storedConversation(table: Record<string, string>[]): StoredMessage[] {
  let index = 0
  return table.map((row) => {
    const message: StoredMessage = { role: row['author'] ?? '', text: row['text'] ?? '', at, index }
    if (row['forkable'] === 'yes') {
      message.forkable = true
    }
    const failure = row['failure'] ?? ''
    if (failure !== '') {
      message.failure = { code: failure, params: {} }
    }
    const tool = row['tool call'] ?? ''
    if (tool === '') {
      index += 1
      return message
    }
    message.toolCalls = [{ id: `call-${String(index)}`, name: tool, args: '{}', status: 'success', result: '3 events' }]
    index += 2
    return message
  })
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let locale: Locale = 'en'
  // The saved conversation: the Background sets it for every scenario.
  let messages: StoredMessage[] = []
  // The conversations the view asked to open.
  const opened: string[] = []
  BeforeEachScenario(() => {
    toast.dismiss()
    backend.forks.length = 0
    backend.fork.id = 'c2'
    backend.fork.refusal = undefined
    opened.length = 0
    locale = 'en'
    user = userEvent.setup()
  })

  Background(({ Given }) => {
    Given('a saved conversation {string}:', (_ctx, title: string, table: Record<string, string>[]) => {
      messages = storedConversation(table)
      backend.conversation.title = title
      backend.conversation.messages = messages
    })
  })

  const open = async () => {
    renderInLocale(
      <>
        <ChatView
          conversationId="c1"
          createConversation={() => Promise.resolve('c1')}
          onConversationCreated={(id) => opened.push(id)}
          onShowSources={vi.fn()}
          showDetails
        />
        <Toaster />
      </>,
      locale,
    )
    await waitFor(() => {
      expect(screen.getByText('Plan a trip to Lisbon')).toBeVisible()
    })
  }
  const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))
  /** The fork buttons of the thread, each with the turn it sits in. */
  const forkButtons = async (name: string) => {
    const buttons = await thread().findAllByRole('button', { name })
    return buttons.map((button) => ({ button, turn: button.closest('[role="toolbar"]')?.parentElement ?? null }))
  }
  const indexOf = (text: string) => {
    const message = messages.find((stored) => stored.role === 'assistant' && stored.text === text)
    if (message === undefined) {
      throw new Error(`no answer "${text}"`)
    }
    return message.index
  }
  const clickFork = async (name: string, answer: string) => {
    const found = (await forkButtons(name)).find(({ turn }) => turn?.textContent.includes(answer) === true)
    if (found === undefined) {
      throw new Error(`no "${name}" button on the answer "${answer}"`)
    }
    await user.click(found.button)
  }
  const forkedAs = async (answer: string, title: string) => {
    await waitFor(() => {
      expect(backend.forks).toEqual([['c1', indexOf(answer), title]])
    })
  }

  Scenario('only a finished answer offers to fork from it', ({ When, Then }) => {
    When('the conversation is opened', open)
    Then('only the answer {string} offers {string}', async (_ctx, answer: string, name: string) => {
      const found = await forkButtons(name)
      expect(found).toHaveLength(1)
      expect(found[0]?.turn).toHaveTextContent(answer)
    })
  })

  Scenario('forking makes a copy up to the answer and opens it', ({ Given, And, When, Then }) => {
    Given('the conversation is opened', open)
    And('the fork will be the conversation {string}', (_ctx, id: string) => {
      backend.fork.id = id
    })
    When('I click {string} on the answer {string}', (_ctx, name: string, answer: string) => clickFork(name, answer))
    Then(
      'the conversation is forked from the answer {string} under the title {string}',
      (_ctx, answer: string, title: string) => forkedAs(answer, title),
    )
    And('the conversation {string} is opened', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(opened).toEqual([id])
      })
    })
  })

  Scenario('the title of the copy follows the language of the interface', ({ Given, And, When, Then }) => {
    Given('the interface is in French', () => {
      locale = 'fr'
    })
    And('the conversation is opened', open)
    When('I click {string} on the answer {string}', (_ctx, name: string, answer: string) => clickFork(name, answer))
    Then(
      'the conversation is forked from the answer {string} under the title {string}',
      (_ctx, answer: string, title: string) => forkedAs(answer, title),
    )
  })

  Scenario('a fork that cannot be made says why, and the conversation stays open', ({ Given, And, When, Then }) => {
    Given('the conversation is opened', open)
    And('the forks are refused with the error code {string}', (_ctx, code: string) => {
      backend.fork.refusal = code
    })
    When('I click {string} on the answer {string}', (_ctx, name: string, answer: string) => clickFork(name, answer))
    Then('the notice {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('no other conversation is opened', () => {
      expect(opened).toEqual([])
      expect(screen.getByText('Three days in Lisbon.')).toBeVisible()
    })
  })
})
