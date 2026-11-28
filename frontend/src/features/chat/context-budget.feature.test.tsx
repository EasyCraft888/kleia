import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

interface Ref {
  id: string
  name: string
  overflow?: string
}

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state = {
    model: { provider: 'p', model: 'm' },
    next: [] as unknown[],
    messages: [] as unknown[],
    // The tokens of each file, by name, and by "name:choice" for a choice.
    tokens: {} as Record<string, number>,
    message: { tokens: 0, cost: 0, priced: false, local: false, currency: 'USD', exceedsWindow: false },
  }
  // Mock calls are cleared between steps: the estimates asked are recorded here.
  const calls = { estimated: [] as Ref[][] }
  return {
    listeners,
    state,
    calls,
    emit(name: string) {
      listeners.get(name)?.forEach((l) => {
        l({ data: undefined })
      })
    },
    chat: {
      Open: vi.fn(() =>
        Promise.resolve({
          id: 'c1',
          title: '',
          tainted: false,
          running: false,
          messages: state.messages,
          currency: 'EUR',
        }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      PickFiles: vi.fn(() => Promise.resolve(state.next)),
      RemoveAttachment: vi.fn(() => Promise.resolve()),
      EstimateMessage: vi.fn((_conversation: string, _text: string, refs: Ref[]) => {
        calls.estimated.push(refs)
        const attachments = refs.map((r) => ({
          id: r.id,
          name: r.name,
          tokens: state.tokens[r.overflow === undefined ? r.name : `${r.name}:${r.overflow}`] ?? 0,
        }))
        const tokens = state.message.tokens || attachments.reduce((s, a) => s + a.tokens, 0)
        return Promise.resolve({ ...state.message, tokens, attachments, contextTokens: 0, window: 200000 })
      }),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({
          ...state.model,
          local: false,
          capabilities: { reads: ['image'], maxImageBytes: 0, maxImages: 0 },
        }),
      ),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
      return () => set.delete(listener)
    },
  },
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice', () => ({
  Pending: () => Promise.resolve([]),
  Answer: () => Promise.resolve(),
}))

const feature = await loadFeature('./context-budget.feature')

// Intl writes non-breaking spaces: compare with plain spaces.
const plain = (s: string | null) => (s ?? '').replace(/\s/g, ' ')

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.model = { provider: 'p', model: 'm' }
    backend.state.next = []
    backend.state.messages = []
    backend.state.tokens = {}
    backend.state.message = { tokens: 0, cost: 0, priced: false, local: false, currency: 'USD', exceedsWindow: false }
    backend.calls.estimated.length = 0
    user = userEvent.setup()
  })

  const open = async (_ctx: unknown, locale: string) => {
    if (!isLocale(locale)) {
      throw new Error(locale)
    }
    renderInLocale(
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
      />,
      locale,
    )
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith('c1')
    })
  }
  const chip = (name: string) => {
    const list = screen.getByRole('list', { name: /^(Attachments|Pièces jointes)$/ })
    const item = within(list).getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const attach = async (info: Record<string, unknown> & { name: string }) => {
    backend.state.next = [{ name: info.name, attachment: info }]
    await user.click(screen.getByRole('button', { name: /^(Attach files|Joindre des fichiers)$/ }))
    await screen.findByTitle(info.name)
  }
  const attachImage = (_ctx: unknown, name: string) =>
    attach({ id: `id-${name}`, name, mediaType: 'image/png', size: 48000, kind: 'image' })
  const tokensOf = (_ctx: unknown, name: string, tokens: number) => {
    backend.state.tokens[name] = tokens
  }
  const priced = (_ctx: unknown, tokens: number, cost: number, currency: string) => {
    backend.state.message = { ...backend.state.message, tokens, cost, priced: true, currency }
  }
  const chipShows = async (_ctx: unknown, name: string, shown: string) => {
    await waitFor(() => {
      expect(plain(chip(name).textContent)).toContain(plain(shown))
    })
  }
  // The estimate is the text whose tooltip says it is approximate.
  const estimateLine = () => screen.getByTitle(/^Approximat/)
  const composerShows = async (_ctx: unknown, shown: string) => {
    await waitFor(() => {
      expect(plain(estimateLine().textContent)).toBe(plain(shown))
    })
  }
  const type = async (_ctx: unknown, text: string) => {
    await user.type(screen.getByRole('textbox'), text)
  }

  ScenarioOutline(
    'a chip shows the estimated tokens of its file, in the active locale',
    ({ Given, When, Then, And }, variables) => {
      Given('an open conversation in "<locale>"', (ctx: unknown) => open(ctx, String(variables['locale'])))
      And('Kleia estimates {string} at {int} tokens', tokensOf)
      When('I attach the image {string}', attachImage)
      Then('the chip {string} shows "<tokens>"', (ctx: unknown, name: string) =>
        chipShows(ctx, name, String(variables['tokens'])),
      )
    },
  )

  Scenario('the composer shows the total of the message and its estimated input cost', ({ Given, When, Then, And }) => {
    Given('an open conversation in {string}', open)
    And('Kleia estimates {string} at {int} tokens', tokensOf)
    And('Kleia estimates the message at {int} tokens, for an input cost of {number} in {string}', priced)
    When('I attach the image {string}', attachImage)
    Then('the composer shows {string}', composerShows)
    And('the estimate explains that it is approximate and that its cost is the estimated input cost', () => {
      const hint = estimateLine().title
      expect(hint).toMatch(/^Approximate/)
      expect(hint).toContain('estimated input cost of this message alone')
      expect(hint).toContain("the provider's real counts")
    })
  })

  Scenario('a tiny cost shows as below the smallest amount', ({ Given, When, Then, And }) => {
    Given('an open conversation in {string}', open)
    And('Kleia estimates the message at {int} tokens, for an input cost of {number} in {string}', priced)
    When('I type {string}', type)
    Then('the composer shows {string}', composerShows)
  })

  Scenario('a local model, or one missing from the price grid, shows no cost', ({ Given, When, Then, And }) => {
    Given('an open conversation in {string}', open)
    And('Kleia estimates the message at {int} tokens, without a price', (_ctx, tokens: number) => {
      backend.state.message = { ...backend.state.message, tokens }
    })
    When('I type {string}', type)
    Then('the composer shows {string}', composerShows)
    And('the composer shows no cost', () => {
      expect(estimateLine().textContent).not.toMatch(/[$€]|·/)
    })
  })

  Scenario('switching the model asks for a new estimate', ({ Given, When, Then, And }) => {
    Given('an open conversation in {string}', open)
    And('Kleia estimates the message at {int} tokens, without a price', (_ctx, tokens: number) => {
      backend.state.message = { ...backend.state.message, tokens }
    })
    When('I type {string}', type)
    Then('the composer shows {string}', composerShows)
    When(
      'the conversation switches to the model {string}, for which Kleia estimates the message at {int} tokens',
      (_ctx, model: string, tokens: number) => {
        const [provider = '', name = ''] = model.split('/')
        backend.state.model = { provider, model: name }
        backend.state.message = { ...backend.state.message, tokens }
        backend.calls.estimated.length = 0
        // Switching the model saves the conversation.
        act(() => {
          backend.emit('conversations:changed')
        })
      },
    )
    Then('Kleia is asked for a new estimate', async () => {
      await waitFor(() => {
        expect(backend.calls.estimated).toHaveLength(1)
      })
    })
    And('the composer shows {string}', composerShows)
  })

  Scenario('the estimate follows the choice made on a text over the budget', ({ Given, When, Then, And }) => {
    Given('an open conversation in {string}', open)
    And(
      'Kleia estimates {string} at {int} tokens, and at {int} tokens truncated',
      (_ctx, name: string, whole: number, truncated: number) => {
        backend.state.tokens[name] = whole
        backend.state.tokens[`${name}:truncate`] = truncated
      },
    )
    When('I attach {string}, a text over the budget', (_ctx, name: string) =>
      attach({
        id: `id-${name}`,
        name,
        mediaType: 'text/plain; charset=utf-8',
        size: 482130,
        kind: 'text',
        lines: 48213,
        overflow: { size: 482130, limit: 204800, lines: 48213, keptLines: 20480 },
      }),
    )
    Then('the chip {string} shows {string}', chipShows)
    When('I choose {string}', async (_ctx, name: string) => {
      await user.click(await screen.findByRole('button', { name }))
    })
    Then('Kleia is asked for the estimate of {string} truncated', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(backend.calls.estimated.at(-1)).toEqual([{ id: `id-${name}`, name, overflow: 'truncate' }])
      })
    })
    And('the chip {string} shows {string}', chipShows)
  })

  ScenarioOutline(
    'a message that may exceed the context window is warned about, and can still be sent',
    ({ Given, When, Then, And }, variables) => {
      Given('an open conversation in "<locale>"', (ctx: unknown) => open(ctx, String(variables['locale'])))
      And("Kleia estimates the message beyond the model's context window", () => {
        backend.state.message = { ...backend.state.message, tokens: 210000, exceedsWindow: true }
      })
      When('I type "<text>"', (ctx: unknown) => type(ctx, String(variables['text'])))
      Then('the composer warns "<warning>"', async () => {
        const warning = await screen.findByText(String(variables['warning']))
        // Announced: in the live region, mounted with the composer.
        expect(warning.closest('[aria-live="polite"]')).not.toBeNull()
      })
      And('"<send>" is enabled', () => {
        expect(screen.getByRole('button', { name: String(variables['send']) })).toBeEnabled()
      })
    },
  )

  Scenario("the usage of an answer keeps the provider's real counts", ({ Given, When, Then, And }) => {
    Given(
      'an open conversation in {string} whose answer used {int} input and {int} output tokens for {number} EUR',
      async (ctx, locale: string, input: number, output: number, cost: number) => {
        backend.state.messages = [
          { role: 'user', text: 'Question' },
          {
            role: 'assistant',
            text: 'Answer',
            usage: [{ inputTokens: input, outputTokens: output, cost, priced: true, local: false }],
          },
        ]
        await open(ctx, locale)
        await screen.findByText('Answer')
      },
    )
    And('Kleia estimates the message at {int} tokens, for an input cost of {number} in {string}', priced)
    When('I type {string}', type)
    Then('the composer shows {string}', composerShows)
    And('the answer still shows {string}', (_ctx, line: string) => {
      const usage = screen.getByRole('group', { name: 'Usage of this answer' })
      expect(plain(usage.textContent)).toBe(plain(line))
    })
  })
})
