import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen } from '@testing-library/react'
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
})
