import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { App } from './App'

const REQUEST = 'Make the deck from the brand template'

// A conversation whose assistant turn holds the code.run calls a scenario
// gives it, behind the generated bindings.
const backend = vi.hoisted(() => {
  const state: { toolCalls: Record<string, unknown>[] } = { toolCalls: [] }
  return {
    state,
    reset() {
      state.toolCalls = []
    },
    conversations: {
      List: () =>
        Promise.resolve([
          { id: 'c1', title: 'Brand deck', pinned: false, tainted: false, updatedAt: '2026-12-01T09:00:00Z' },
        ]),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'Brand deck',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [
            { role: 'user', text: 'Make the deck from the brand template' },
            { role: 'assistant', text: 'The deck is ready.', toolCalls: state.toolCalls },
          ],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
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

const feature = await loadFeature('./code-run-files.feature')

const SOURCE = 'deck = build("/in/Brand.potx")'

const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))
const toggle = () => screen.getByRole('button', { name: 'Show the steps' })

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    window.localStorage.clear()
    backend.reset()
    user = userEvent.setup()
  })

  /** The header's steps toggle, set as the user sets it. */
  const steps = (shown: boolean) => async () => {
    render(<App />)
    await screen.findByRole('navigation', { name: 'Sidebar' })
    if (!shown) {
      await user.click(toggle())
    }
    expect(toggle()).toHaveAttribute('aria-pressed', String(shown))
  }
  /** A code.run call whose structured result (coderun.View) is `data`. */
  const ranCode = (args: object, data: object) => {
    backend.state.toolCalls.push({
      id: `call-${String(backend.state.toolCalls.length + 1)}`,
      name: 'code.run',
      args: { code: SOURCE, ...args },
      status: 'success',
      // A built-in tool: it reads as its action (F1-8).
      known: true,
      result: 'Ran.',
      data: { code: SOURCE, ...data },
    })
  }
  const ranOnFiles = (_ctx: unknown, _title: string, input: string, output: string, size: number) => {
    ranCode(
      { inputs: [input], outputs: [output] },
      { outcome: 'ok', inputs: [input], outputs: [{ name: output, size }] },
    )
  }
  const openConversation = async (_ctx: unknown, title: string) => {
    await user.click(await screen.findByRole('button', { name: new RegExp(`^${title}`) }))
    await screen.findByText(REQUEST)
  }
  const block = async () => {
    // code.run reads as its action (F1-8).
    expect(await thread().findByRole('button', { name: 'Details of Ran code' })).toBeVisible()
    return thread()
  }
  const shownUnder = async (_ctx: unknown, _name: string, path: string, section: string) => {
    const region = (await block()).getByRole('region', { name: section })
    expect(region).toBeVisible()
    expect(region).toHaveTextContent(path)
  }

  Scenario('a run with one input and one output shows both, with the name and size', ({ Given, And, When, Then }) => {
    Given('the steps are shown', steps(true))
    And('in {string}, the assistant ran Python on {string} that produced {string} of {int} bytes', ranOnFiles)
    When('I open the conversation {string}', openConversation)
    Then('the {string} block shows {string} under {string}', shownUnder)
    And(
      'the block shows {string} under {string}, kept for this conversation',
      (_ctx, line: string, section: string) => {
        const region = thread().getByRole('region', { name: section })
        const [name = '', size = ''] = line.split(' · ')
        expect(region).toHaveTextContent(new RegExp(`${name.replace('.', '\\.')}\\s*·\\s*${size}`))
        expect(region).toHaveTextContent(/kept for this conversation/i)
      },
    )
    And('the block offers no {string} and no {string}', (_ctx, open: string, save: string) => {
      expect(thread().queryByRole('button', { name: open })).toBeNull()
      expect(thread().queryByRole('button', { name: save })).toBeNull()
    })
  })

  Scenario('with the steps hidden, nothing of the block shows', ({ Given, And, When, Then }) => {
    Given('the steps are hidden', steps(false))
    And('in {string}, the assistant ran Python on {string} that produced {string} of {int} bytes', ranOnFiles)
    When('I open the conversation {string}', openConversation)
    Then(
      'the thread shows no {string}, no {string}, no {string} and no {string}',
      async (_ctx, inputs: string, outputs: string, path: string, name: string) => {
        expect(await thread().findByText('The deck is ready.')).toBeVisible()
        expect(thread().queryByRole('region', { name: inputs })).toBeNull()
        expect(thread().queryByRole('region', { name: outputs })).toBeNull()
        expect(thread().queryByText(new RegExp(path.replace('.', '\\.')))).toBeNull()
        expect(thread().queryByText(new RegExp(name.replace('.', '\\.')))).toBeNull()
      },
    )
  })

  Scenario('a run without files shows no file section', ({ Given, And, When, Then }) => {
    Given('the steps are shown', steps(true))
    And('in {string}, the assistant ran Python that printed {string}', (_ctx, _title: string, printed: string) => {
      ranCode({}, { outcome: 'ok', output: printed })
    })
    When('I open the conversation {string}', openConversation)
    Then(
      'the {string} block shows {string} and {string}',
      async (_ctx, _name: string, code: string, printed: string) => {
        const shown = await block()
        expect(shown.getByRole('region', { name: code })).toBeVisible()
        expect(shown.getByRole('region', { name: 'Output' })).toHaveTextContent(printed)
      },
    )
    And('the block shows no {string} and no {string}', (_ctx, inputs: string, outputs: string) => {
      expect(thread().queryByRole('region', { name: inputs })).toBeNull()
      expect(thread().queryByRole('region', { name: outputs })).toBeNull()
    })
  })

  Scenario('a failed run that produced nothing shows its inputs only', ({ Given, And, When, Then }) => {
    Given('the steps are shown', steps(true))
    And(
      'in {string}, the assistant ran Python on {string} that failed with {string}',
      (_ctx, _title: string, input: string, error: string) => {
        ranCode({ inputs: [input], outputs: ['deck.pptx'] }, { outcome: 'error', error, inputs: [input] })
      },
    )
    When('I open the conversation {string}', openConversation)
    Then('the {string} block shows {string} under {string}', shownUnder)
    And('the block shows no {string}', (_ctx, outputs: string) => {
      expect(thread().queryByRole('region', { name: outputs })).toBeNull()
    })
  })
})
