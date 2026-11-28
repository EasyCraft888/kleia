import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

interface Usage {
  inputTokens: number
  outputTokens: number
  cost: number
  priced: boolean
  local: boolean
  /** A call of a sub-agent (E37-2): its model and the delegate call it was made for. */
  provider?: string
  model?: string
  callId?: string
}

const backend = vi.hoisted(() => {
  const state = { messages: [] as unknown[] }
  return {
    state,
    chat: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'x',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: state.messages,
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
  }
})
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice', () => ({
  Pending: () => Promise.resolve([]),
  Answer: () => Promise.resolve(),
}))

const feature = await loadFeature('./message-usage.feature')

const call = (inputTokens: number, outputTokens: number, cost: number, priced = true, local = false): Usage => ({
  inputTokens,
  outputTokens,
  cost,
  priced,
  local,
})
const answer = (text: string, usage?: Usage[]) => ({
  role: 'assistant',
  text,
  ...(usage === undefined ? {} : { usage }),
})
// A call of the sub-agent of the delegate call callId, on the model.
const subCall = (callId: string, model: string, usage: Usage): Usage => ({
  ...usage,
  provider: 'openai',
  model,
  callId,
})
// The delegate call callId, as the backend sends it, to the sub-agent name.
const delegation = (callId: string, name: string, model: string) => ({
  id: callId,
  name: 'core.delegate',
  args: { name, task: 'Compare my notes', tools: ['notes.read'], model: `openai/${model}` },
  status: 'success',
  result: 'Done.',
})

const open = async (locale: string) => {
  if (!isLocale(locale)) {
    throw new Error(locale)
  }
  renderInLocale(
    <ChatView
      conversationId="c1"
      createConversation={() => Promise.resolve('c1')}
      onConversationCreated={() => undefined}
      onShowSources={() => undefined}
    />,
    locale,
  )
  await screen.findAllByText(/Answer/)
}
// Intl uses non-breaking spaces: compare with plain spaces.
const text = (el: HTMLElement) => el.textContent.replace(/\s/g, ' ')
const firstLine = (): HTMLElement => {
  const [line] = lines()
  if (line === undefined) {
    throw new Error('no cost line')
  }
  return line
}
const lines = () => screen.queryAllByRole('group', { name: /Usage of this answer|Consommation de cette réponse/ })
const detail = () =>
  within(firstLine())
    .getAllByRole('listitem')
    .map((li) => text(li))

describeFeature(feature, ({ Scenario, ScenarioOutline }) => {
  ScenarioOutline('an answer shows its tokens and cost in the active locale', ({ Given, When, Then }, variables) => {
    Given('an answer that used 1240 input and 380 output tokens for 0.02 EUR', () => {
      backend.state.messages = [{ role: 'user', text: 'Hi' }, answer('Answer', [call(1240, 380, 0.02)])]
    })
    When('the conversation is opened in "<locale>"', () => open(String(variables['locale'])))
    Then('the answer shows "<line>"', () => {
      expect(text(firstLine())).toContain(String(variables['line']))
    })
  })

  Scenario('an answer made of several model calls shows the sum and the detail on demand', ({ Given, When, Then }) => {
    Given(
      'an answer made of two model calls of 800 → 120 tokens for 0.01 EUR and 440 → 260 tokens for 0.01 EUR',
      () => {
        backend.state.messages = [answer('Answer', [call(800, 120, 0.01), call(440, 260, 0.01)])]
      },
    )
    When('the conversation is opened in {string}', (_ctx, locale: string) => open(locale))
    Then('the answer shows {string}', (_ctx, line: string) => {
      expect(text(firstLine())).toContain(line)
    })
    When('I open the detail {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the detail lists {string} and {string}', (_ctx, a: string, b: string) => {
      const items = screen.getAllByRole('listitem').map((li) => text(li))
      expect(items).toEqual(expect.arrayContaining([a, b]))
    })
  })

  Scenario('a local model costs nothing, an unpriced remote model has an unknown cost', ({ Given, When, Then }) => {
    Given('an answer of a local model and an answer of a remote model missing from the price grid', () => {
      backend.state.messages = [
        answer('Answer local', [call(100, 10, 0, true, true)]),
        { role: 'user', text: 'Again' },
        answer('Answer remote', [call(100, 10, 0, false, false)]),
      ]
    })
    When('the conversation is opened in {string}', (_ctx, locale: string) => open(locale))
    Then('the answers show {string} and {string}', (_ctx, a: string, b: string) => {
      const shown = lines().map((l) => text(l))
      expect(shown[0]).toContain(a)
      expect(shown[1]).toContain(b)
    })
  })

  Scenario('a message recorded before per-message usage shows no cost line', ({ Given, When, Then }) => {
    Given('an answer without recorded usage', () => {
      backend.state.messages = [answer('Answer')]
    })
    When('the conversation is opened in {string}', (_ctx, locale: string) => open(locale))
    Then('the answer shows no cost line', () => {
      expect(lines()).toHaveLength(0)
    })
  })

  Scenario('the detail of an answer that delegated names the sub-agent and its model', ({ Given, And, When, Then }) => {
    Given(
      'an answer that delegated to the sub-agent "research", made of a call of 800 → 120 tokens for 0.01 EUR, a call of the sub-agent on "gpt-5" of 300 → 60 tokens for 0.01 EUR and a call of 100 → 20 tokens for 0.00 EUR',
      () => {
        backend.state.messages = [
          { role: 'user', text: 'Compare my notes' },
          {
            ...answer('Answer', [call(800, 120, 0.01), subCall('d1', 'gpt-5', call(300, 60, 0.01)), call(100, 20, 0)]),
            toolCalls: [delegation('d1', 'research', 'gpt-5')],
          },
        ]
      },
    )
    And('the conversation is opened in {string}', (_ctx, locale: string) => open(locale))
    When('I open the detail {string}', async (_ctx, name: string) => {
      await userEvent.click(within(firstLine()).getByRole('button', { name }))
    })
    Then('the answer shows {string}', (_ctx, line: string) => {
      expect(text(firstLine())).toContain(line)
    })
    And('the detail lists, in order:', (_ctx, table: { call: string }[]) => {
      expect(detail()).toEqual(table.map((r) => r.call))
    })
  })

  Scenario('each call of a sub-agent is named after its own delegation', ({ Given, And, When, Then }) => {
    Given(
      'an answer that delegated to the sub-agents "research" on "gpt-5" then "review" on "qwen-3", each call using 100 → 10 tokens for 0.00 EUR',
      () => {
        backend.state.messages = [
          { role: 'user', text: 'Compare then review my notes' },
          {
            ...answer('Answer', [subCall('d1', 'gpt-5', call(100, 10, 0)), subCall('d2', 'qwen-3', call(100, 10, 0))]),
            toolCalls: [delegation('d1', 'research', 'gpt-5'), delegation('d2', 'review', 'qwen-3')],
          },
        ]
      },
    )
    And('the conversation is opened in {string}', (_ctx, locale: string) => open(locale))
    When('I open the detail {string}', async (_ctx, name: string) => {
      await userEvent.click(within(firstLine()).getByRole('button', { name }))
    })
    Then('the detail lists, in order:', (_ctx, table: { call: string }[]) => {
      expect(detail()).toEqual(table.map((r) => r.call))
    })
  })
})
